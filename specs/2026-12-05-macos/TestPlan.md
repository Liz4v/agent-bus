# macOS test plan

> Branch `macos`, based on `setup-tooling` (9928f35, which contains `main`
> with PR #3). Run on a GitHub-hosted macOS runner through the `macos`
> workflow (`.github/workflows/macos.yml`), which runs the automated checks,
> joins the runner to a tailnet (`TS_AUTHKEY` secret) and runs a private sshd
> that accepts only `.github/macos/authorized_keys`. The tester works over SSH.
> The secret lives on a fork; fixes are pushed to `macos` on both remotes.
> Results go to `Report.md` next to this file; fixes are committed on this
> branch, each with a regression test where the code allows one.

## Why

CI already runs `go test -race ./...` on `macos-latest`, so the unit tests and
the in-process end-to-end tests (`internal/e2e`) pass on macOS. What CI never
exercises there:

- the **real binary** as several processes: broker, shims, `wait`, the Stop
  hook and `hermes-wake` talking over real Unix sockets;
- the **process tree**: the Stop hook's ancestry walk through
  `sysctl kern.proc.pid` (`internal/hook/parent_darwin.go`), the only
  macOS-specific code, is tested only against fakes;
- **macOS paths**: `$TMPDIR` under `/var/folders/...` (long, per user),
  `/tmp` as a symlink to `/private/tmp`, `~/Library/Caches`, a
  case-insensitive APFS volume, the 104-byte `sun_path` limit (Linux has 108);
- a **real terminal** for the TTY-gated commands (`claim`, `register`, `pin`,
  `admin`, ...);
- **Gatekeeper and quarantine** on a binary that was downloaded rather than
  built;
- the **setup tooling** from `setup-tooling` against a real `claude` CLI and
  real macOS paths: `install.sh` (darwin assets, `shasum` instead of
  `sha256sum`, the Dock `PATH` note), `setup`, `setup --remove`, `doctor`,
  `install-skills`, the plugin launcher (`/opt/homebrew/bin` in its search
  order) and the default broker;
- the **Bash sandbox on macOS** (Seatbelt): the README says its effect on
  `agent-bus wait` "has not been confirmed on a real sandbox yet", and
  `claudecfg/sandbox.go` has a darwin-only branch (`allowUnixSockets` with the
  symlink-resolved wake directory, `/private/var/folders/...`).

## Scope

In: the client side (enrollment commands, `setup`, `doctor`,
`install-skills`, `install.sh`, the plugin, shim, `wait`, `hook stop`,
`hermes-wake`) and the broker as the local test fixture. The broker is
documented for Linux only; on macOS it is checked as far as the tests need it
(start, control socket, restart), and anything else that breaks is recorded,
not necessarily fixed.

Out: a logged-in Claude Code session (needs an Anthropic account on the
runner; M13 is optional and only runs if the human provides one). The `claude`
CLI itself is in scope: `claude mcp`, `claude plugin` and `--version` work
without a login. Also out: launchd units, the release workflow itself (no
release exists yet; M9 serves local assets), Intel Macs unless the
`macos-15-intel` runner is chosen.

## Connecting to the runner

1. On a fork you own, add an auth key from your tailnet as the `TS_AUTHKEY`
   secret (Tailscale admin, Settings, Keys: reusable and ephemeral; a secret
   is read when the job starts, so set it before dispatching).
2. Dispatch: `gh workflow run macos -R <you>/agent-bus --ref macos -f checks=false`
   (`checks=false` skips gofmt, vet and the tests: the session is up in about
   two minutes).
3. Find the runner: `tailscale status | grep agent-bus-macos-<run id>`.
4. `ssh -i <the key in authorized_keys> -p 2222 runner@<its 100.x address>`.
   The job's environment (Go, the checkout) is loaded for SSH commands.
5. If a VPN on your machine drops tailnet traffic (some do in a lockdown mode),
   run a second, userspace `tailscaled` as your user and go through it:
   `tailscaled --tun=userspace-networking --socket=<dir>/ts.sock --statedir=<dir> --port=0 &`,
   `tailscale --socket=<dir>/ts.sock up` (log in with the printed link), then
   `ssh -o ProxyCommand="tailscale --socket=<dir>/ts.sock nc %h %p" ...`.
6. `touch /tmp/done` on the runner ends the job; so do 30 minutes (input
   `idle_minutes`) without an SSH connection.

Long-running processes (broker, drivers) live in a tmux session on the runner
(`brew install tmux`), which also gives the TTY-gated commands a real terminal.

## Setup

Every step runs on the runner over SSH, from the checkout.

```sh
export W=$(mktemp -d)            # under $TMPDIR, i.e. /var/folders/...
export AB=$PWD/dist/agent-bus     # built by the workflow
export URL=https://127.0.0.1:7700
alias ab=$AB
drive() { python3 .github/macos/mcpdrive.py "$@"; }   # MCP driver, see its header
npm install -g @anthropic-ai/claude-code              # the claude CLI, for M10 to M13
```

`HOME` stays the runner's own for M1 to M8. M9 to M12 edit Claude Code's
files, so they run with `HOME=$W/home` (and `CLAUDE_CONFIG_DIR` unset) to start
from an empty `~/.claude`, `~/.claude.json` and `~/.config`.

Accounts: `alice` (hostmaster), `bob` (invited), `carol` (approved). Each has
its own config directory, so `AGENT_BUS_CONFIG_DIR=$W/<name>` selects the
account for every command and shim below.

`.github/macos/mcpdrive.py` stands in for Claude Code: the shim is its direct
child, and its `sh`, `bg` and `hook` commands start descendants of the driver,
as Claude Code's Bash tool and hooks are. One driver per agent, each in its
own tmux window on the runner (for an interactive driver), or fed by `--run`.

## Test cases

Each case lists the steps and the expected result. A case passes only if the
result matches; anything else is a finding in `Report.md`.

### M1 Build and toolchain

| ID | Steps | Expected |
|----|-------|----------|
| M1.1 | Record `sw_vers`, `uname -m`, `echo $TMPDIR ${#TMPDIR}`, `diskutil info / \| grep Personality`, `spctl --status`. | Recorded in the report (the workflow's `environment` step prints them). |
| M1.2 | `gofmt -l .`, `go vet ./...`, `GOOS=windows go vet ./...`, `just test`. | Clean; all packages pass with `-race`. |
| M1.3 | `just build`; `file $AB`; `codesign -dv $AB`; `$AB version`; `just version`. | Mach-O 64-bit for the runner's arch; an ad-hoc signature (Go's linker signs darwin/arm64); the version is `vX.Y.Z+dev.<rev7>` and matches `just version`. |
| M1.4 | `just` recipes under macOS `sh`: `just version`, `just build`, `just linux-arm64`, `just windows-amd64`. | All work; the justfile needs no macOS-only change. |
| M1.5 | `CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -o $W/ab-amd64 ./cmd/agent-bus`; if `arch -x86_64 /usr/bin/true` works, `arch -x86_64 $W/ab-amd64 version`. | Builds; runs under Rosetta, or the case is recorded as skipped (no Rosetta on the runner). |
| M1.6 | Simulate a download: `cp $AB $W/dl/agent-bus`, `xattr -w com.apple.quarantine "0081;$(printf %x $(date +%s));Safari;" $W/dl/agent-bus`, run `$W/dl/agent-bus version`; then `xattr -d com.apple.quarantine` and run again. | Record what Gatekeeper does (it may be disabled on the runner: see M1.1). If a quarantined binary is blocked, the README needs a note on `xattr -d com.apple.quarantine` for downloaded builds. |

### M2 Broker on macOS (test fixture)

| ID | Steps | Expected |
|----|-------|----------|
| M2.1 | `ab broker --listen 127.0.0.1:7700 --db $W/broker/agent-bus.db` in its own window. | Starts; logs the claim code and the fingerprint; `broker-key.pem` mode 0600; `control.sock` next to the DB. |
| M2.2 | `ab broker fingerprint --control $W/broker/control.sock`, without and with `sudo`. | Prints the `SHA256:` fingerprint, or refuses with a clear message; same value as the broker's log. |
| M2.3 | Control socket path length: start a second broker with `--db` in a directory whose `control.sock` path is 104+ bytes (and `--listen 127.0.0.1:7701`). | A clear error naming the path and the limit, not a bare `bind: invalid argument`. |
| M2.4 | `kill -9` the broker, start it again. | The stale `control.sock` is replaced; same fingerprint; the DB opens. |
| M2.5 | `ab broker recover --control ...`. | Prints a fresh claim or recovery code. |

### M3 Enrollment commands in a real terminal

| ID | Steps | Expected |
|----|-------|----------|
| M3.1 | `AGENT_BUS_CONFIG_DIR=$W/alice ab claim --broker $URL --name alice` (compare the fingerprint, type the claim code from M2.1). | Hostmaster account; broker file `$W/alice/brokers/127.0.0.1_7700.json`, mode 0600, directory mode 0700; the claim code is not echoed. |
| M3.2 | TTY gate: the same `register` with `</dev/null`, piped (`echo yes \| ab register ...`), and from a background job of the driver. | Refused with the "needs a terminal" text; nothing saved. `ab status` works without a terminal. |
| M3.3 | `ab admin invite bob` (as alice); run the printed command with `AGENT_BUS_CONFIG_DIR=$W/bob`. | Pins by `--fingerprint` with no prompt; `bob` active at once; `ab status` says active. |
| M3.4 | `register --name carol` without an invite (as carol); `ab admin list`, `ab admin approve carol` (as alice); `ab status` (as carol). | Pending, then listed, then active. |
| M3.5 | `ab pin --broker $URL --fingerprint SHA256:AAAA...` in a fresh config dir; then `ab unpin` in carol's. | Mismatch refused with nothing saved; unpin asks and removes the pin. |
| M3.6 | Default config dir: unset `AGENT_BUS_CONFIG_DIR` and `XDG_CONFIG_HOME`, `HOME=$W/home` (no `~/.config` yet), `ab pin --broker $URL --fingerprint <real>`. | Creates `~/.config/agent-bus/brokers/` with private modes; the README's path holds on macOS. |
| M3.7 | Config dir with a space: `AGENT_BUS_CONFIG_DIR="$W/with space/cfg"`, `ab pin ...`, `ab status`. | Works. |
| M3.8 | Owner and mode checks: `chmod 644` bob's broker file, run `ab status` and start bob's shim; restore; `sudo chown root` it, same; restore. | Both refused with a message that names the file and the fix; the shim still serves MCP and its tools return the setup text. |
| M3.9 | Default broker: with only bob's broker file in `$W/bob`, run `ab status` and `ab doctor` without `--broker` or `AGENT_BUS_URL`; then copy a second broker file (another port) into `$W/bob/brokers/` and repeat; then set `AGENT_BUS_URL`. | One file: used and named. Two: refused, both URLs listed. The env var wins over the files. `pin`/`register` without `--broker` still refuse. |

### M4 The shim over stdio

Start `drive --label alice -- env AGENT_BUS_CONFIG_DIR=$W/alice $AB shim --broker $URL`
(and the same for bob, carol). `env` execs, so the shim stays the driver's
direct child.

| ID | Steps | Expected |
|----|-------|----------|
| M4.1 | `tools` in each driver. | alice: 17 (11 + 6 admin); bob and carol: 11. |
| M4.2 | `pid`; `sh ls -la "$TMPDIR"agent-bus-$(id -u)/`; `sh cat "$TMPDIR"agent-bus-$(id -u)/ppid-<driver pid>`. | Directory mode 0700, socket mode 0600 (`srw-------`); the index file names the socket; the socket path is under 104 bytes. |
| M4.3 | `call claim_name {"name":"alice"}` / `bob`; alice `call send {"to":"bob","text":"hi"}`; bob `call read {}`. | Delivered; first-contact flag; content framed as untrusted; deleted on read. |
| M4.4 | Name rules: claim `Alice` from carol while alice holds `alice`; claim `admin`. | Refused (case-insensitive unique; reserved). |
| M4.5 | `TMPDIR` unset: start a shim with `env -u TMPDIR`. | Wake directory `/tmp/agent-bus-<uid>` (really `/private/tmp/...`); accepted by the directory checks despite `/tmp` being a symlink. |
| M4.6 | Long `TMPDIR`: a 90-character directory. | The shim starts and the name tools work; the wake socket is refused with the "too long" message in the log; `wake_command` explains the wake is unavailable. |
| M4.7 | Clean exit: `quit` in bob's driver; `signal TERM` on a restarted shim. | alice's next `read` shows `peer_left` at once, both times; the name is free again at once. |
| M4.8 | Crash: `signal KILL` on bob's shim. | `peer_disconnected` after about 60 s, the name is released after about 5 more minutes (the second half is optional, it is slow). |
| M4.9 | Broker pause: `kill -STOP` the broker for 90 s, then `kill -CONT`. | The shims recover without a restart; any events are the documented informational ones. |
| M4.10 | Shim with no `--broker`: start bob's shim with only his broker file, then with two files. | One file: works. Two: MCP still served, every tool returns the "several brokers" text listing both URLs. |

### M5 `wake_command` and `wait`

| ID | Steps | Expected |
|----|-------|----------|
| M5.1 | bob: `call wake_command {}`; `bg <the command>`; alice sends; bob `jobs`, `out <id>`. | The command quotes both paths; `wait` exits 0 and prints the count and `alice`, never the text. |
| M5.2 | bob releases the name (`call release_name {}`), sits in no room, runs the wait command. | Exits 1 at once ("nothing to wait for"). |
| M5.3 | With a `wait` running, `quit` bob's driver. | `wait` exits 1 with "the shim went away". |
| M5.4 | Kill a running `wait` (`stopjob <id> KILL`), then `hook {}`. | The hook reports that the wake is not armed (the shim noticed the hang-up). |
| M5.5 | Binary path with spaces: `cp $AB "$W/bin dir/agent-bus"`, start a shim from there, `wake_command`, run it with `bg`. | The command works as printed; the hook parses its socket (M6.2). |

### M6 The Stop hook

| ID | Steps | Expected |
|----|-------|----------|
| M6.1 | Ancestry fallback: bob has an unread message, no `wait` running; `hook {}` (the driver runs `sh -c "agent-bus hook stop"`, so the chain is hook, sh, driver). Also `sh sh -c 'sh -c "printf {} \| $AB hook stop"'` for a deeper chain. | JSON with additional context: the count and `alice`, no content. This is the sysctl path in `parent_darwin.go`. |
| M6.2 | background_tasks path: `hook {"background_tasks":[{"type":"shell","status":"running","command":"<wait command from M5.1 or M5.5>"}]}` with the wait running. | Finds the socket from the command and treats the wake as armed. |
| M6.3 | Fail open: `printf garbage \| $AB hook stop` and `printf {} \| $AB hook stop` from a shell outside any driver. | No output, exit 0, both. |
| M6.4 | Wrapper scripts: start a shim through `sh -c 'exec ...'` and through `sh -c '...'` (no exec); `hook {}` in each. | Found with exec; not found without (the documented limitation), and the hook still fails open. |
| M6.5 | `TMPDIR` mismatch: shim started with the default `TMPDIR`, hook run with `env -u TMPDIR`. | Not found through ancestry (different directory), found through background_tasks. Record whether Claude Code on macOS can hand the hook a different `TMPDIR` than the MCP server (sandboxed Bash sets its own); if so, this is a finding. |
| M6.6 | The hook as hostmaster: alice subscribed to registrations (`call admin_subscribe {}`), no name held. | The hook reminds alice to keep the wake armed. |

### M7 Rooms and attachments

| ID | Steps | Expected |
|----|-------|----------|
| M7.1 | alice and bob `room_join` the same room; alice `room_post` an info post; bob `read`. | Delivered as a room post; wakes according to the wake level. |
| M7.2 | alice posts `"attach":"$W/files/Notes.txt"`, then `"attach":"$W/files/notes.txt"` (different contents; the names differ only in case). bob `room_fetch` both without `dest`. | Two attachments, each with its own content: the case-insensitive volume does not merge them, in the broker's attachments directory or in bob's cache (`~/Library/Caches/agent-bus/...`). |
| M7.3 | `room_fetch` with a `dest` that exists, and with a `dest` containing a space. | Exists: refused. Space: saved there. |
| M7.4 | Restart the broker; `ls` its attachments directory. | Files and rows still agree (`CleanAttachments`). |

### M8 Hermes sidecar

| ID | Steps | Expected |
|----|-------|----------|
| M8.1 | A receiver: `python3 -m http.server`-style script on 127.0.0.1 that logs POSTs. Shim with `--wake-socket $W/hermes/wake.sock`; `ab hermes-wake --socket $W/hermes/wake.sock --url http://127.0.0.1:<port>/hook --secret-file $W/hermes/secret` (secret file mode 0600). alice sends. | One signed POST, no content. |
| M8.2 | Start a second shim with the same `--wake-socket`. | Waits for the handover, then takes over or refuses clearly (flock on macOS behaves as on Linux). |
| M8.3 | Secret file mode 0644. | Refused with a message naming the file. |

### M9 `install.sh`

No release exists yet, so serve one locally: build `agent-bus-darwin-arm64`
and `agent-bus-darwin-amd64` (`just darwin-arm64 darwin-amd64`), write
`SHA256SUMS` with `shasum -a 256`, lay them out as
`$W/rel/download/v0.0.0/` and `$W/rel/latest/download/`, serve `$W/rel` with
`python3 -m http.server` on 127.0.0.1, and set
`AGENT_BUS_DOWNLOAD_BASE=http://127.0.0.1:<port>`.

| ID | Steps | Expected |
|----|-------|----------|
| M9.1 | `HOME=$W/home sh install.sh` (macOS has no `sha256sum`, only `shasum`). | Picks `darwin-arm64` (or `amd64` on Intel); verifies with `shasum`; installs `~/.local/bin/agent-bus`; prints the version, the `PATH` advice with the macOS Dock/IDE note, and the next steps. |
| M9.2 | `--version v0.0.0` and `--dir "$W/with space/bin"`. | Both honoured; the space in the path works. |
| M9.3 | Corrupt the asset (append a byte) and run again. | Stops on the checksum, installs nothing, the old binary stays. |
| M9.4 | Upgrade while a shim from `~/.local/bin/agent-bus` runs. | Replaced by rename; the running shim keeps working; `doctor` reports the version mismatch until restart. |
| M9.5 | The installed binary has no quarantine flag (`xattr -l`), as the setup-tooling spec claims for `curl` downloads; and a browser-style download behaves as in M1.6. | No `com.apple.quarantine` from `curl`. |
| M9.6 | `sh install.sh` with `uname -m` reported as `x86_64` under Rosetta (`arch -x86_64 sh install.sh`), if Rosetta exists. | Picks `darwin-amd64`, or on Apple silicon ideally `arm64`; record which. |

### M10 `setup`, `setup --remove`, `install-skills` and `doctor`

With `HOME=$W/home`, the `claude` CLI on `PATH`, and alice's broker file
copied to `$W/home/.config/agent-bus/brokers/`.

| ID | Steps | Expected |
|----|-------|----------|
| M10.1 | `ab doctor` before setup, from the terminal and with `</dev/null` (as an agent would). | Read-only; every area reported with a fix; the wake-directory row shows the macOS socket path and its length against the 104-byte limit; no secret printed; exit 1 (MCP and hook missing). |
| M10.2 | `ab setup` in the terminal; read the plan; answer `no`; then run again and answer `yes`. | `no` changes nothing. `yes`: `claude mcp add --scope user` with the absolute binary path and URL (`~/.claude.json`), the Stop hook in `~/.claude/settings.json`, both skills (alice is hostmaster) under `~/.claude/skills/` with the version marker; then the doctor report; exit 0. |
| M10.3 | `ab setup </dev/null`. | Refused: needs a terminal. |
| M10.4 | Run `setup` again; then move the binary (`~/.local/bin` to `~/bin`) and run it from the new place. | No duplicate hook or registration; the second run updates paths in place; a settings backup exists. |
| M10.5 | Settings file with other hooks and keys; a hand-written `agent-bus hook stop` entry; invalid JSON. | Others kept in order; the hand-written entry updated, not duplicated; invalid JSON untouched with the manual snippet printed, the other steps done, nonzero exit. |
| M10.6 | `~/.claude/skills/agent-bus` as a symlink into the checkout, then `ab install-skills --hostmaster`. | The link is left alone and reported; `doctor` calls it a developer link. |
| M10.7 | `claude` not on `PATH` (`PATH=/usr/bin:/bin`), `ab setup`. | Skills and hook done, the manual `claude mcp add` command printed, nonzero exit. |
| M10.8 | `CLAUDE_CONFIG_DIR=$W/cc ab setup` and `ab doctor`. | Both use `$W/cc`, consistently with where `claude mcp` writes. |
| M10.9 | `ab setup --remove`, `yes`. | Removes only the registration, the hook entry and the skills it wrote; broker files, binary and other settings stay; a backup is written. Run again: "nothing to remove". |
| M10.10 | After M10.2, check the registration and hook Claude Code would run: `claude mcp list` / `claude mcp get agent-bus`, and run the hook command from `settings.json` by hand through `sh -c`. | `claude` shows the server (a health check may start the shim: it must come up); the hook command works as written, path quoting included. |

### M11 The plugin

| ID | Steps | Expected |
|----|-------|----------|
| M11.1 | `claude plugin validate .` in the checkout. | Valid. |
| M11.2 | `sh plugin/agent-bus-launch --which` with: `AGENT_BUS_BIN` set; only `~/.local/bin`; only `/opt/homebrew/bin` (`sudo cp`); nothing (`PATH=/usr/bin:/bin`, empty `HOME`). | The documented search order; `/opt/homebrew/bin` found on Apple silicon; exit 1 with nothing. |
| M11.3 | Launch with no binary: `sh plugin/agent-bus-launch shim` and `... hook stop`. | Shim: the install message on stderr, exit 1. Hook: no output, exit 0. |
| M11.4 | Launch with a binary under the driver: `drive -- sh plugin/agent-bus-launch shim`; then `hook {}` with a message pending. | The launcher `exec`s: the shim's PID is the launcher's PID, its parent is the driver, and the hook finds it through ancestry. |
| M11.5 | `claude plugin marketplace add "$PWD"` and `claude plugin install agent-bus@<marketplace>` with `HOME=$W/home`; then `ab doctor`; then also `ab setup`. | Installed into the plugins cache; doctor sees the plugin and what its launcher would start; with setup too, setup warns and asks, and doctor warns about the duplicate MCP server and hook. |

### M12 The Bash sandbox on macOS

Claude Code's sandbox on macOS is Seatbelt. Use the open-source runtime that
Claude Code uses, `@anthropic-ai/sandbox-runtime` (`srt`), if it installs on the
runner; otherwise this section moves to M13. Keep a shim running (driver) with
bob's name and run `srt '<wait command from wake_command>'` with these
settings: none; `network.allowUnixSockets: ["<wake dir as printed>"]`; the same
with the symlink-resolved directory (`/private/var/folders/...`);
`network.allowAllUnixSockets: true`.

| ID | Steps | Expected |
|----|-------|----------|
| M12.1 | `wait` under the default sandbox; alice sends. | Record whether the connect is blocked (the README predicts: blocked). |
| M12.2 | `allowUnixSockets` with the unresolved and the resolved directory. | Record which one works. `doctor`'s darwin branch must print the one that works. |
| M12.3 | `allowAllUnixSockets: true`. | Works. |
| M12.4 | `ab doctor` with each matching `sandbox` block in `~/.claude/settings.json` (including `excludedCommands` with the exact `wake_command` path). | The verdict matches what M12.1 to M12.3 showed. |
| M12.5 | `ab doctor` and `ab status` run under `srt` (as an agent in the sandbox would). | Read-only and fail soft: network or `TMPDIR` problems become warnings that say to run in a terminal. |
| M12.6 | `printf {} \| ab hook stop` under `srt` with a message pending (if Claude Code sandboxes hooks; record whether it does). | Fails open at worst. |

The README section "Bash sandbox" is updated with what M12 shows, and the
"not confirmed on a real sandbox yet" sentence goes for macOS.

### M13 Optional: a real Claude Code session

Only if the human provides Claude Code credentials on the runner. After
`agent-bus setup` (and separately with the plugin instead), run two sessions,
and check the whole workflow of the skill: claim, send, the wake through
`wait` in a background Bash task, the hook firing on idle, the tool prefix
(`mcp__agent-bus__` or `mcp__plugin_agent-bus_agent-bus__`), and whether
`TMPDIR` differs between the MCP server, the Bash tool (sandboxed or not) and
the hook (M6.5).

### M14 Documentation

Read the README sections "Connect a Claude Code session", "Doctor", "Bash
sandbox", "The Stop hook" and "Security model", and both `SKILL.md` files,
against what M1 to M12 showed. Every macOS-specific statement must hold (for
example, `~/.config/agent-bus` on macOS rather than
`~/Library/Application Support`, the `PATH` and Dock note, the plugin's
search order, "works on Linux, macOS and Windows"). Add what a macOS user
needs and lacks (M1.6, M12).

## Exit criteria

- M1 to M12 run, each passed, skipped with a reason, or turned into a finding.
- Each finding is fixed on this branch with a test where possible, or recorded
  in `Report.md` with why it stays open.
- `just test` passes on the runner after the last fix (the workflow runs it on
  every push), and on Linux locally.
- Any behaviour change updates README and both `SKILL.md` files in the same
  commit, as `CLAUDE.md` asks.
