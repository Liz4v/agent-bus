#!/usr/bin/env python3
"""Drive an agent-bus shim over stdio MCP from a terminal, for manual tests.

The driver stands in for Claude Code: the shim is its direct child, so the
shim's ppid-<pid> index file names the driver, and every command started with
`sh`, `bg` or `hook` is a descendant of the driver, as Claude Code's Bash tool
and hooks are.

    python3 mcpdrive.py [--label NAME] [--log FILE] [--run FILE] -- <shim argv...>

Commands (one per line; blank lines and lines starting with # are ignored):
    tools                     list the tool names
    call TOOL [JSON]          call a tool and print its text
    sh CMD                    run CMD with sh -c, wait, print output and exit code
    bg CMD                    start CMD with sh -c in the background, print its job id
    jobs                      list background jobs and their state
    out ID                    print a background job's output so far
    stopjob ID [SIG]          signal a background job (default TERM)
    hook [JSON]               run `<agent-bus> hook stop` (through sh -c) with JSON on stdin
    pid                       print the driver's and the shim's PIDs
    signal SIG                send a signal to the shim (TERM, KILL, STOP, CONT, ...)
    quit                      close the shim's stdin, wait for it and exit
"""

import argparse
import json
import os
import shlex
import signal
import subprocess
import sys
import tempfile
import threading
import time


class Shim:
    def __init__(self, argv, log_path):
        self.log = open(log_path, "ab", buffering=0)
        self.proc = subprocess.Popen(argv, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=self.log)
        self.next_id = 1
        self.replies = {}
        self.cv = threading.Condition()
        threading.Thread(target=self._reader, daemon=True).start()

    def _reader(self):
        for raw in self.proc.stdout:
            try:
                msg = json.loads(raw)
            except ValueError:
                print(f"[shim stdout, not JSON] {raw!r}", flush=True)
                continue
            if "id" in msg and ("result" in msg or "error" in msg):
                with self.cv:
                    self.replies[msg["id"]] = msg
                    self.cv.notify_all()
            else:
                print(f"[notification] {json.dumps(msg)}", flush=True)
        with self.cv:
            self.cv.notify_all()

    def send(self, obj):
        self.proc.stdin.write((json.dumps(obj) + "\n").encode())
        self.proc.stdin.flush()

    def request(self, method, params=None, timeout=330):
        rid = self.next_id
        self.next_id += 1
        self.send({"jsonrpc": "2.0", "id": rid, "method": method, "params": params or {}})
        deadline = time.monotonic() + timeout
        with self.cv:
            while rid not in self.replies:
                left = deadline - time.monotonic()
                if left <= 0 or self.proc.poll() is not None:
                    raise RuntimeError(f"no reply to {method} (shim exit code {self.proc.poll()})")
                self.cv.wait(min(left, 1))
            return self.replies.pop(rid)

    def initialize(self):
        r = self.request("initialize", {
            "protocolVersion": "2025-06-18",
            "capabilities": {},
            "clientInfo": {"name": "mcpdrive", "version": "0"},
        }, timeout=60)
        self.send({"jsonrpc": "2.0", "method": "notifications/initialized"})
        return r


class Jobs:
    def __init__(self, outdir):
        self.outdir = outdir
        self.jobs = {}
        self.n = 0

    def start(self, cmd):
        self.n += 1
        path = os.path.join(self.outdir, f"job{self.n}.out")
        f = open(path, "wb")
        p = subprocess.Popen(["sh", "-c", cmd], stdout=f, stderr=subprocess.STDOUT, stdin=subprocess.DEVNULL)
        self.jobs[self.n] = (p, path, cmd)
        return self.n

    def list(self):
        for n, (p, _, cmd) in self.jobs.items():
            rc = p.poll()
            state = "running" if rc is None else f"exit {rc}"
            print(f"  {n}: pid {p.pid} {state}: {cmd}")

    def out(self, n):
        p, path, _ = self.jobs[n]
        with open(path, "rb") as f:
            sys.stdout.write(f.read().decode(errors="replace"))
        rc = p.poll()
        print(f"[job {n}: {'running' if rc is None else f'exit {rc}'}]")

    def signal(self, n, sig):
        self.jobs[n][0].send_signal(sig)


def sigval(name):
    name = name.upper()
    if not name.startswith("SIG"):
        name = "SIG" + name
    return getattr(signal, name)


def agent_bus_binary(argv):
    """The binary the hook command runs: $MCPDRIVE_AGENT_BUS, else the first
    argument named agent-bus (the shim argv may start with env or sh)."""
    if os.environ.get("MCPDRIVE_AGENT_BUS"):
        return os.environ["MCPDRIVE_AGENT_BUS"]
    for a in argv:
        if os.path.basename(a) == "agent-bus":
            return a
    return argv[0]


def run_line(line, shim, jobs, argv, label):
    line = line.strip()
    if not line or line.startswith("#"):
        return True
    cmd, _, rest = line.partition(" ")
    rest = rest.strip()
    if cmd == "tools":
        r = shim.request("tools/list")
        names = [t["name"] for t in r.get("result", {}).get("tools", [])]
        print(f"{len(names)} tools: {' '.join(names)}")
    elif cmd == "call":
        tool, _, args = rest.partition(" ")
        params = {"name": tool, "arguments": json.loads(args) if args.strip() else {}}
        r = shim.request("tools/call", params)
        if "error" in r:
            print(f"[error] {json.dumps(r['error'])}")
        else:
            res = r["result"]
            for c in res.get("content", []):
                print(c.get("text", json.dumps(c)))
            if res.get("isError"):
                print("[isError: true]")
    elif cmd == "sh":
        p = subprocess.run(["sh", "-c", rest], stdin=subprocess.DEVNULL)
        print(f"[exit {p.returncode}]")
    elif cmd == "bg":
        print(f"[job {jobs.start(rest)}]")
    elif cmd == "jobs":
        jobs.list()
    elif cmd == "out":
        jobs.out(int(rest))
    elif cmd == "stopjob":
        parts = rest.split()
        jobs.signal(int(parts[0]), sigval(parts[1] if len(parts) > 1 else "TERM"))
    elif cmd == "hook":
        stdin = rest or "{}"
        bin_ = shlex.quote(agent_bus_binary(argv))
        p = subprocess.run(["sh", "-c", f"{bin_} hook stop"], input=stdin.encode(), capture_output=True)
        print(f"[hook stdout] {p.stdout.decode(errors='replace').strip()}")
        if p.stderr:
            print(f"[hook stderr] {p.stderr.decode(errors='replace').strip()}")
        print(f"[exit {p.returncode}]")
    elif cmd == "pid":
        print(f"driver {os.getpid()} shim {shim.proc.pid}")
    elif cmd == "signal":
        shim.proc.send_signal(sigval(rest))
    elif cmd == "quit":
        try:
            shim.proc.stdin.close()
        except OSError:  # the shim is already gone
            pass
        try:
            rc = shim.proc.wait(timeout=15)
            print(f"[shim exit {rc}]")
        except subprocess.TimeoutExpired:
            print("[shim still running after 15 s]")
        return False
    else:
        print(f"unknown command {cmd!r}; see the top of {__file__}")
    return True


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--label", default="shim")
    ap.add_argument("--log", help="shim stderr log (default ./<label>.log)")
    ap.add_argument("--run", help="read commands from this file, then exit")
    ap.add_argument("argv", nargs=argparse.REMAINDER)
    a = ap.parse_args()
    argv = a.argv[1:] if a.argv[:1] == ["--"] else a.argv
    if not argv:
        ap.error("give the shim command after --")
    shim = Shim(argv, a.log or f"{a.label}.log")
    jobs = Jobs(tempfile.mkdtemp(prefix=f"mcpdrive-{a.label}-"))
    r = shim.initialize()
    info = r.get("result", {}).get("serverInfo", {})
    print(f"[{a.label}] driver pid {os.getpid()}, shim pid {shim.proc.pid}, server {info}", flush=True)
    src = open(a.run) if a.run else sys.stdin
    interactive = src.isatty()
    while True:
        if interactive:
            sys.stdout.write(f"{a.label}> ")
            sys.stdout.flush()
        line = src.readline()
        if not line:
            run_line("quit", shim, jobs, argv, a.label)
            break
        if not interactive:
            print(f"{a.label}> {line.rstrip()}", flush=True)
        try:
            if not run_line(line, shim, jobs, argv, a.label):
                break
        except Exception as e:  # keep the session alive on a bad line
            print(f"[driver error] {e}")
        sys.stdout.flush()


if __name__ == "__main__":
    main()
