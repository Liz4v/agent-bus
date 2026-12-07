# macOS test report

> Plan: `TestPlan.md`. Branch `macos` on `setup-tooling` (9928f35).
> Updated as each section finishes. Status: ✅ pass, ❌ fail (finding), ⏭ skipped, ⏳ not run yet.

## Environment

| Item | Value |
|------|-------|
| Runs | checks: every push to `macos` (all green); SSH sessions: three dispatched runs on a fork that holds the `TS_AUTHKEY` secret |
| Runner | macOS 26.7.2 (25G332), Apple M1 (Virtual), arm64; GitHub `macos-latest` |
| `TMPDIR` | `/var/folders/q2/.../T/` (49 chars) |
| Volume | APFS, case-insensitive |
| Gatekeeper | `spctl --status`: assessments enabled |
| Rosetta | present |

## Results

| Section | Status | Notes |
|---------|--------|-------|
| M1 Build and toolchain | ✅ | gofmt, vet (+windows), `just test -race` pass; arm64 Mach-O, `adhoc,linker-signed`; version `v0.1.0+dev.<rev7>` = `just version`; `just` cross recipes work; darwin-amd64 runs under Rosetta. M1.6: F1, README note in 7630739 |
| M2 Broker | ✅ | starts, key and control.sock 0600; `fingerprint` with and without sudo; 104-byte control path refused with a clear message (99 works); `kill -9` + restart replaces the stale socket, same fingerprint; `recover` prints a code |
| M3 Enrollment | ✅ ❌→✅ | M3.1 claim in a real TTY ✅ (files 0700/0600; the claim code is echoed, as on Linux: by design); M3.2 a pipe is refused ✅, `</dev/null` was accepted: **F2, fixed in f74abd7** and verified on the runner; M3.3 invite ✅; M3.4 register + approval (through `admin_approve`) ✅; M3.9 default broker for `status` ✅. M3.5 `pin` with a wrong `--fingerprint` refused, nothing saved ✅ (nit N1), `unpin` asks, drops the pin and keeps the credential, `status` then says "not pinned" ✅; M3.6 `pin` with `HOME` only creates `~/.config/agent-bus/brokers/` (0700, file 0600), nothing under `~/Library` ✅; M3.7 config dir with a space ✅; M3.8 mode 0644 refused by `status` and the shim with the file and `chmod 600` named, a root-owned 0600 file is unreadable and named ✅. M3.5–M3.7 typed by the tester with the user's explicit permission |
| M4 Shim | ✅ | 17/11 tools; wake dir `$TMPDIR/agent-bus-501` 0700, sockets 0600, index file, 84-byte path; send/read, first-contact, untrusted framing, delete on read; name rules (case, reserved, self); `TMPDIR` unset → `/tmp` (symlink to `/private/tmp`) accepted; long `TMPDIR` → no wake socket, clear text (nit F3); clean exit and SIGTERM → `peer_left` at once; `kill -9` → `peer_disconnected` after ~62 s; broker frozen 90 s → shims recover; no `--broker`: one file used, two refused with both URLs, `AGENT_BUS_URL` wins |
| M5 wake/wait | ✅ | `wait` exits 0 with names only (content never printed); armed state shown by `wake_command`; no name and no room → exit 1; shim exit → exit 1 "went away"; killed `wait` → hook says not armed; binary path with spaces: quoted command works as printed |
| M6 Stop hook | ✅ | ancestry through `sysctl kern.proc.pid` works through 1 and 4 `sh` levels; `background_tasks` path from outside the tree, also with a quoted path with spaces; fail open on garbage; wrapper with `exec` found, without `exec` not found (as documented); hook with another `TMPDIR` than the shim finds nothing through ancestry (expected; see M12/M13); hostmaster subscribed with no name is reminded |
| M7 Rooms | ✅ | join/post/info; `Notes.txt` and `notes.txt` (same name on the case-insensitive volume) stay apart: broker stores by id, the cache prefixes the id (`~/Library/Caches/agent-bus/rooms/<room>/1-Notes.txt`, 0700); existing `dest` refused, `dest` with a space works; broker restart keeps files and rows in step |
| M8 Hermes | ✅ | signed V2 webhook with count and sender only; a second shim on the same fixed socket waits the 5 s handover, then runs without a wake socket with a clear message (flock works on macOS); secret file 0644 refused |
| M9 install.sh | ✅ ⚠️ | local release through `AGENT_BUS_DOWNLOAD_BASE`: installs darwin-arm64, no quarantine xattr from `curl`, Dock/IDE note; `--version`, `--dir` with a space; `shasum` fallback (macOS 26 also has `/sbin/sha256sum`); corrupt asset refused, old binary kept; upgrade by rename while a shim runs from it; under Rosetta picks arm64 (`sysctl.proc_translated`). PATH advice named `~/.profile`: F4, fixed in 2c60b0f |
| M10 setup/doctor | ✅ | M10.1 `doctor </dev/null` before setup: read-only, every problem with a fix, no secret, exit 1 (MCP FAIL) ✅; M10.2 the plan lists MCP (absolute path, URL), hook, both skills; `no` changes nothing; `yes` writes them (`~/.claude.json`, `settings.json` 0600, skills with markers) and runs doctor, 0 failures ✅; M10.3 `setup </dev/null` refused, nothing created ✅; M10.4 second run: "already set up", no question; after moving the binary to `~/bin`: MCP replaced and hook updated in place (one entry), timestamped backup ✅; M10.5 other keys and hooks kept in order, a hand-written shell-form `/opt/old/agent-bus hook stop` updated to the exec form, not duplicated; invalid JSON left byte-identical, the snippet printed, the skill step still done, exit 1 ✅; M10.6 developer symlink left alone and reported ✅; M10.7 `claude` not on `PATH`: hook and skills done, the `claude mcp add` line printed, exit 1 ✅ (nit N2); M10.8 `setup` and `doctor` both use `CLAUDE_CONFIG_DIR` (`.claude.json`, `settings.json`, skills there, nothing in `HOME`) ✅; M10.9 `--remove` takes only its MCP entry, hook handler and skills (a foreign skill, the broker file, the binary and other settings stay), backup written; again: "Nothing to remove" ✅; M10.10 `claude mcp list/get` show the server; the exec-form hook (`command` + `args`) runs, exit 0 ✅. `setup` steps typed by the tester with the user's explicit permission |
| M11 Plugin | ✅ ❌→✅ | M11.1 `claude plugin validate .` passes; M11.2 search order `AGENT_BUS_BIN`, `~/.local/bin`, `/opt/homebrew/bin` (sudo cp), nothing → exit 1 ✅; M11.3 no binary: install text and exit 1 for the shim, silent exit 0 for the hook ✅; M11.4 the launcher `exec`s (shim's parent is the driver) and the hook finds it through ancestry ✅; M11.5 `claude plugin marketplace add` + `install` (scope user), `doctor` sees the plugin and its launcher's binary ✅, and with a user registration too it warns about two shims ✅; the hostmaster skill row was wrong: **F5, fixed in 238a585**. `setup` with the plugin installed warns (two shims, two hooks) and asks before its plan; `no` changes nothing |
| M12 Sandbox | ✅ ❌→✅ | `srt` 0.0.83 (`@anthropic-ai/sandbox-runtime`, the runtime of Claude Code's sandbox). M12.1 nothing allowed: `wait` exits 1, `connect: operation not permitted` ✅ (as the README predicted); M12.2 `allowUnixSockets` with the wake dir as printed, resolved (`/private/var/...`), or a parent: all connect; the socket file alone connects too, `/tmp` does not ✅; M12.3 `allowAllUnixSockets` connects ✅; M12.4 `doctor`'s verdict matches srt in every case; it warns for a single socket file, right since the name changes per session ✅; M12.5 `doctor` inside srt: FAIL live with a misleading fix and a wake check of the sandbox's `TMPDIR=/tmp/claude`: **F6, fixed in 7f8602a**; `status` inside srt fails with `operation not permitted` (exit 1, read-only, acceptable); M12.6 `hook stop` inside srt fails open (exit 0, silent). Whether Claude Code sandboxes hooks and `excludedCommands` need a real session (M13). README updated in e59da4f |
| M13 Real Claude Code | ⏭ | needs Claude Code credentials on a CI runner; not done |
| M14 Docs | ✅ | README: Gatekeeper note (F1), "Bash sandbox" confirmed for macOS with the srt facts, "Doctor" inside the sandbox (F6), `~/.zprofile` (F4). Checked against M1–M12: `~/.config/agent-bus` on macOS (not `~/Library/Application Support`), the cache at `~/Library/Caches/agent-bus`, the launcher's search order, the PATH/Dock note, the tool prefixes; both `SKILL.md` files hold (the sandbox paragraph already says to run `doctor` and not to change the settings) |

## Findings

### F1 (docs, fixed in 7630739) A browser-downloaded binary is rejected by Gatekeeper

`spctl -a -vv -t exec` on a copy with `com.apple.quarantine` set as a browser
sets it: `rejected`. Over SSH (no GUI session) the binary still ran, so the
runner cannot show the Terminal dialog, but on a desktop Mac a release binary
downloaded with a browser (instead of `install.sh`, whose `curl` sets no
quarantine) is expected to be blocked. The README's install step now says
so: use `install.sh`, or run `xattr -d com.apple.quarantine <path>` on a
binary downloaded with a browser (checked: that removes the flag).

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

### F5 (fixed in 238a585) doctor told a hostmaster with the plugin to install the hostmaster skill

With the plugin installed and enabled, `doctor` said "skill agent-bus: the
plugin carries it" but WARNed that the hostmaster skill was missing, with the
fix `install-skills --hostmaster`, which would add a second copy: the
plugin's root is the repository, so it carries both skills. Not
macOS-specific. `TestClaudePluginCarriesHostmasterSkill` fails before and
passes after.

### F6 (fixed in 7f8602a) doctor inside the Bash sandbox judged what it cannot see

Claude Code's sandbox runtime sets `SANDBOX_RUNTIME=1` and
`TMPDIR=/tmp/claude` (or `CLAUDE_CODE_TMPDIR`) in every sandboxed command
(`sandbox-utils.js`), while the shim runs outside the sandbox. Under `srt`,
`doctor` reported FAIL live with "check the broker's address and that it is
running" for a connect the sandbox refused, and checked the wake directory
(and would base the `allowUnixSockets` advice) on `/tmp/claude`. With
`SANDBOX_RUNTIME=1` the live and wake rows are now WARNs that say to run
`doctor` in a terminal (unless `XDG_RUNTIME_DIR` gives the wake directory).
Three tests fail before and pass after; on the runner `doctor` under srt now
ends with 0 failures. After review (PR #5) the sandbox row keeps its verdict
inside the sandbox: `excludedCommands` and `allowAllUnixSockets` are
settings-only, and only the `allowUnixSockets` judgement and fix, which
depend on the wake directory, say to run `doctor` in a terminal. The wait command itself is not affected:
`wake_command` passes the socket path.

### Nits (not fixed)

- N1: `pin --fingerprint` with a mismatch says "but the invite says", also
  when the fingerprint was typed by hand rather than taken from an invite. Issue #24.
- N2: with `claude` not on `PATH`, `setup`'s plan still says "add" for the
  MCP server; only the result says the CLI was missing (the manual command is
  printed, so nothing is lost). Issue #25.

## Human-only steps

Claude Code's auto-mode classifier refuses to let the tester (an agent) run
human-only commands on its own. With the user's explicit permission, for
this runner and its test broker only, the tester typed `setup`, `setup
--remove`, `pin` and `unpin` into the runner's terminal (M3.5–M3.7, M10,
M11.5). The `admin` commands were exercised through the `admin_*` tools.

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
