# macOS test report

> Plan: `TestPlan.md`. Branch `macos` on `setup-tooling` (9928f35).
> Updated as each section finishes. Status: ✅ pass, ❌ fail (finding), ⏭ skipped, ⏳ not run yet.

## Environment

| Item | Value |
|------|-------|
| Runs | checks: every run on `macos` (all green); sessions: fork runs 47611629543, 47612686322 |
| Runner | macOS 26.7.2 (25G332), Apple M1 (Virtual), arm64; GitHub `macos-latest` |
| `TMPDIR` | `/var/folders/q2/.../T/` (49 chars) |
| Volume | APFS, case-insensitive |
| Gatekeeper | `spctl --status`: assessments enabled |
| Rosetta | present |

## Results

| Section | Status | Notes |
|---------|--------|-------|
| M1 Build and toolchain | ✅ ⚠️ | gofmt, vet (+windows), `just test -race` pass; arm64 Mach-O, `adhoc,linker-signed`; version `v0.1.0+dev.<rev7>` = `just version`; `just` cross recipes work; darwin-amd64 runs under Rosetta. M1.6: finding F1 |
| M2 Broker | ✅ | starts, key and control.sock 0600; `fingerprint` with and without sudo; 104-byte control path refused with a clear message (99 works); `kill -9` + restart replaces the stale socket, same fingerprint; `recover` prints a code |
| M3 Enrollment | 🔶 ❌→✅ | M3.1 claim in a real TTY ✅ (files 0700/0600; the claim code is echoed, as on Linux: by design); M3.2 a pipe is refused ✅, `</dev/null` was accepted: **F2, fixed in f74abd7** and verified on the runner; M3.3 invite ✅; M3.4 register + approval (through `admin_approve`) ✅; M3.9 default broker for `status` ✅. M3.5–M3.8 pending (human-only commands, see below) |
| M4 Shim | ✅ | 17/11 tools; wake dir `$TMPDIR/agent-bus-501` 0700, sockets 0600, index file, 84-byte path; send/read, first-contact, untrusted framing, delete on read; name rules (case, reserved, self); `TMPDIR` unset → `/tmp` (symlink to `/private/tmp`) accepted; long `TMPDIR` → no wake socket, clear text (nit F3); clean exit and SIGTERM → `peer_left` at once; `kill -9` → `peer_disconnected` after ~62 s; broker frozen 90 s → shims recover; no `--broker`: one file used, two refused with both URLs, `AGENT_BUS_URL` wins |
| M5 wake/wait | ✅ | `wait` exits 0 with names only (content never printed); armed state shown by `wake_command`; no name and no room → exit 1; shim exit → exit 1 "went away"; killed `wait` → hook says not armed; binary path with spaces: quoted command works as printed |
| M6 Stop hook | ✅ | ancestry through `sysctl kern.proc.pid` works through 1 and 4 `sh` levels; `background_tasks` path from outside the tree, also with a quoted path with spaces; fail open on garbage; wrapper with `exec` found, without `exec` not found (as documented); hook with another `TMPDIR` than the shim finds nothing through ancestry (expected; see M12/M13); hostmaster subscribed with no name is reminded |
| M7 Rooms | ✅ | join/post/info; `Notes.txt` and `notes.txt` (same name on the case-insensitive volume) stay apart: broker stores by id, the cache prefixes the id (`~/Library/Caches/agent-bus/rooms/<room>/1-Notes.txt`, 0700); existing `dest` refused, `dest` with a space works; broker restart keeps files and rows in step |
| M8 Hermes | ✅ | signed V2 webhook with count and sender only; a second shim on the same fixed socket waits the 5 s handover, then runs without a wake socket with a clear message (flock works on macOS); secret file 0644 refused |
| M9 install.sh | ✅ ⚠️ | local release through `AGENT_BUS_DOWNLOAD_BASE`: installs darwin-arm64, no quarantine xattr from `curl`, Dock/IDE note; `--version`, `--dir` with a space; `shasum` fallback (macOS 26 also has `/sbin/sha256sum`); corrupt asset refused, old binary kept; upgrade by rename while a shim runs from it; under Rosetta picks arm64 (`sysctl.proc_translated`). PATH advice named `~/.profile`: F4, fixed in 2c60b0f |
| M10 setup/doctor | ⏳ | `claude` 2.1.337 installed on the runner; next: `doctor`, `install-skills`; `setup` is human-only |
| M11 Plugin | ⏳ | |
| M12 Sandbox | ⏳ | |
| M13 Real Claude Code | ⏳ | optional |
| M14 Docs | ⏳ | |

## Findings

### F1 (docs) A browser-downloaded binary is rejected by Gatekeeper

`spctl -a -vv -t exec` on a copy with `com.apple.quarantine` set as a browser
sets it: `rejected`. Over SSH (no GUI session) the binary still ran, so the
runner cannot show the Terminal dialog, but on a desktop Mac a release binary
downloaded with a browser (instead of `install.sh`, whose `curl` sets no
quarantine) is expected to be blocked. The README should say: use
`install.sh`, or run `xattr -d com.apple.quarantine <path>` on a binary
downloaded with a browser.

### F2 (security, fixed in f74abd7) `/dev/null` passed the human-only terminal gate

`enroll.isTerminal` accepted any character device. `/dev/null` is one, and it
is the stdin of Claude Code's Bash tool (checked: `/proc/self/fd/0 ->
/dev/null`). On the runner, `agent-bus register ... --fingerprint ... --invite
... </dev/null` over SSH with no TTY registered `bob` (the invite command asks
nothing). The same gate guards `pin`, `unpin`, `claim`, `setup` and `admin`,
so an agent could also run the admin commands that do not prompt. Not
macOS-specific (Linux the same; Windows `NUL` too). Fix: `isatty.IsTerminal`;
`TestIsTTYReaderRejectsNonTerminals` fails before the fix and passes after;
on the runner the same command is now refused and creates nothing.

### F3 (nit, fixed in 2c60b0f) The wake socket length message said "about 108 bytes"

`internal/shim/wake.go`: the check is at 100 bytes and macOS's limit is 104.

### F4 (fixed in 2c60b0f) install.sh told macOS users to edit ~/.profile

zsh, the macOS default shell, does not read `~/.profile`; the advice now names
`~/.zprofile` on macOS (test extended in `internal/scripttest`).

## Pending: human-only steps

Claude Code's auto-mode classifier refuses to let the tester (an agent) run
human-only commands (`admin ...`, and so `setup`, `pin`, `unpin`) even against
the test broker. These steps need a person or an explicit permission: M3.5
(`pin` mismatch, `unpin`), M3.6 and M3.7 (`pin` into the default and a spaced
config dir), M10.2–M10.9 (`setup`, `setup --remove`).

## Harness notes (not product findings)

- tmate from Homebrew (2.4.0, libssh 0.12) hangs before `tmate-ready` on the
  runner, and Homebrew disables tmate on 2026-12-11: replaced by Tailscale.
- `tailscale/github-action` on macOS sets every network service's DNS to
  `100.100.100.100` whatever `--accept-dns` says; with userspace networking
  (or a resolver that does not answer) the runner loses GitHub a few minutes
  later. `session.sh` restores the DHCP DNS.
- The action always passes `--accept-routes`; passing it again in `args`
  fails `tailscale up`.
- Python's `http.server` hangs at start on the runner (reverse DNS in
  `server_bind`); a plain `socketserver.TCPServer` works.
