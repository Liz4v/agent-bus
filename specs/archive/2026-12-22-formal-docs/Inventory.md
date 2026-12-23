# Inventory: the old README, statement by statement

> Phase 2 output. The record behind "no lost facts" (Analyst). The coder writes from it, the critic and the evaluator check against it.

**Source:** `git show 1f361bb:README.md` (the Git baseline). `L` numbers are its lines.

**How to use it**
- One row covers every statement on its source lines. The "Facts" column names them so that they can be ticked off; the wording, limits and qualifiers come from the source line itself, which must be open while writing.
- The destination is the one place with the full explanation. Other pages link to it. `docs/security.md` may repeat facts.
- Destinations are written without the `docs/` prefix. `CONTRIBUTING.md` and `README.md` are at the root.
- `Cn` = corrected, `Nn` = dropped, `An` = added. See the tables at the end. Any further correction or drop found while writing gets a new row there; none is made silently.

## Introduction (L1-24)

| ID | Lines | Facts | Destination |
|---|---|---|---|
| I1 | 3, 5 | cross-host 1-to-1 messages by name; built-in peer messaging is same-host only; any hosts that reach a small broker; claim a name, the user tells one session the other's name; rooms for more than two agents, joined by name; no secret to copy between sessions | `README.md` "What it is"; `concepts.md` "The parts" |
| I2 | 5 | rooms: last 20 posts, 5 attachments, wake level per member | `guide/rooms.md` |
| I3 | 7 | multi-user, trusted; hostmaster approves accounts and is the person who claimed the broker; TLS with a pinned key; each message shows the verified account | `README.md` (brief); `concepts.md` "Accounts and the hostmaster" |
| I4 | 9-22 | one Go binary; the command table: 10 rows with where each runs, who runs it and its role | `reference/commands.md` "Commands" (C2, C3) |
| I5 | 24 | target client: the Claude Code CLI only | `concepts.md` "The parts"; `README.md` |
| I6 | 24 | every release carries `install.sh` and `install.ps1`, which download and verify | `guide/install.md` |

## Broker (L26-94)

| ID | Lines | Facts | Destination |
|---|---|---|---|
| B1 | 28-32 | cross-build on a dev machine, pure Go, no cgo; `just linux-arm64`, `linux-armv7`, other targets plain `go build` | `operator/broker.md` "Install" (source variant, C7), link to `CONTRIBUTING.md` "Build" |
| B2 | 34-41 | install the binary and the unit, `daemon-reload`, `enable --now`; adjust to the distribution; arm64 and armv7 suit a Raspberry Pi, any matching Linux host works | `operator/broker.md` "Install" (A1) |
| B3 | 43 | dynamic unprivileged user; `:7700`, all interfaces, HTTPS only; state in `/var/lib/agent-bus/` (really `/var/lib/private/agent-bus`, 0700) | `operator/broker.md` "Files" |
| B4 | 45-50 | the four state files with modes; reaching the control socket is the proof of host access; attachments are short-lived | `operator/broker.md` "Files" |
| B5 | 52 | the six flags with defaults (50 MiB, at least 1); a room holds at most 5 times the limit on disk | `operator/broker.md` "Flags" |
| B6 | 54 | logs to stderr, level info; `AGENT_BUS_LOG` values; `systemctl edit` with `Environment=`; sync about every 20 s logged only at debug, the level to see when a session was last alive | `operator/broker.md` "Logs" |
| B7 | 54 | the shim and `hermes-wake` read `AGENT_BUS_LOG` too | `reference/commands.md` "Environment variables" |
| B8 | 58 | no hostmaster on a new broker; one-time claim code at WARN, `journalctl -u agent-bus`, valid until restart; fingerprint logged at every start; the code is the one secret logged, anyone who reads the journal first can claim: claim promptly; a claimed broker logs no code | `operator/broker.md` "Claim the broker" |
| B9 | 60-61 | the two steps: `broker fingerprint` (control socket, `--control` for another path), then `claim` in a terminal on your own machine | `operator/broker.md` "Claim the broker" |
| B10 | 63 | `broker recover`: fresh code through the control socket, not logged; on a claimed broker it replaces the hostmaster, ends its sessions, tells partners (`peer_removed`), takes its room seats (`room_left`, account removed); one valid code at a time | `operator/broker.md` "Recover or replace the hostmaster" |
| B11 | 67 | back up `broker-key.pem` and `agent-bus.db*` as one set; restoring one forces a re-pin or leaves credentials without accounts; `attachments/` need not be backed up; after a restore unreferenced files are removed and a room whose members are gone closes at start | `operator/broker.md` "Back up" |
| B12 | 69-76 | Upgrading from a single-user broker | N1 |
| B13 | 78-86 | Upgrading to name addressing | N2 |
| B14 | 90 | migration 4 is additive; what survives; shims from before rooms keep working | N3; the general rule is A2 |
| B15 | 90 | a new shim on a broker from before capability negotiation counts it as names-only, even if built with rooms; the refusal text; no request is sent; name tools still work | `reference/versions.md` "Refusals" |
| B16 | 90 | upgrade the broker first, then the hosts | `operator/upgrading.md` "Upgrade" |
| B17 | 92 | rollback is a binary swap; an older broker opens the upgraded database, ignores what it does not know, and its session and account deletes keep working | `operator/upgrading.md` "Roll back" |
| B18 | 92 | rolled back to before rooms: rooms unused, seats vanish silently, unread room messages arrive as plain events | N4 |
| B19 | 92 | on rolling forward the broker closes rooms left without seats at start | `operator/upgrading.md` "Roll back" |
| B20 | 92 | migration 6 adds one column that marks a room kept open after a name takeover; an older broker ignores it and closes such a room at its next start | `operator/upgrading.md` "Roll back" |
| B21 | 92 | copy `agent-bus.db*` first anyway | `operator/upgrading.md` "Before you upgrade" (A3) |
| B22 | 94 | `BROKER_HOST=... BROKER_ARCH=... just deploy`; uploads to `.new` and renames because of `ETXTBSY`; the ssh user needs write access to `/usr/local/bin`; rename and restart use `sudo` | `operator/upgrading.md` "Deploy from a checkout" |

## Connect a session (L96-216)

| ID | Lines | Facts | Destination |
|---|---|---|---|
| S1 | 98 | four steps; account and configuration are done by a person in a terminal, never by an agent | `docs/README.md` "Start here"; `reference/commands.md` "Human-only commands" |
| S2 | 102-106 | the `install.sh` line; `~/.local/bin/agent-bus`; `--dir`, `--version` | `guide/install.md` "Linux and macOS"; `README.md` |
| S3 | 108-112 | the `install.ps1` line; the target path; the two `$env:` options | `guide/install.md` "Windows" |
| S4 | 114 | binary and `SHA256SUMS` from the same release; refusal on mismatch; PATH line; rename, so running sessions are not disturbed | `guide/install.md` "What the scripts do" |
| S5 | 114 | the checksum catches a corrupt download, not a compromised release; read a script before piping it | `guide/install.md` "What the scripts do" |
| S6 | 114 | the seven builds; from source `just build` | `guide/install.md` "Builds and building from source" |
| S7 | 114 | macOS: not notarized, quarantine flag, `install.sh` or `xattr` | `guide/install.md` "Linux and macOS" |
| S8 | 118-127 | the account command block, incl. `admin` and `invite` forms | user commands: `guide/account.md`; hostmaster commands: `operator/hostmaster.md` |
| S9 | 129 | first contact shows the fingerprint and asks to compare (trust on first use); `pin` and `unpin` do just the pin step; a pin that no longer matches is refused; `unpin` only if you know the key changed | `guide/account.md` "Check the broker's key" |
| S10 | 129 | `--fingerprint` on `register` and `pin`: exact match only, no prompt, a mismatch saves nothing | `guide/account.md` "Check the broker's key" |
| S11 | 130 | `claim` prompts for the code; never a flag or an environment variable | `operator/broker.md` "Claim the broker" |
| S12 | 131 | a pending account; approval; 24 h expiry; 20 pending; default 5 active; a full broker still queues, approving fails with `account_limit` | `guide/account.md` "Without an invite" (what the user sees); numbers in `operator/hostmaster.md` "Limits" |
| S13 | 131 | the same "refused" answer for taken, reserved, invalid, too many pending, wrong or used invite, by design | `guide/account.md` "Without an invite" |
| S14 | 132 | invites: terminal, printed command with `--fingerprint` and `--invite`, send privately; bound to the name, once, 24 h, 20 outstanding, name reserved; active at once or pending when full; listed without codes; `admin reject` cancels | `operator/hostmaster.md` "Invite someone"; the invitee's view in `guide/account.md` "With an invite" |
| S15 | 133 | the broker file: path, mode 0600, the two directory variables, what it holds | `guide/account.md` "The broker file" |
| S16 | 133 | copy that one file (same path, mode 0600) for the same account elsewhere, or `register` there | `guide/account.md` "Use the account on another computer" |
| S17 | 134 | the shim reads the file once, at start; restart Claude Code or Hermes after these commands | `guide/account.md` "The broker file" |
| S18 | 138-148 | `setup`: plan, typed `yes`, three steps each on its own line; skills (hostmaster's when marked); Stop hook (exec or shell form, key order, backup name, symlink followed, invalid JSON left alone with the snippet); MCP server through `claude mcp add-json` and why; absolute path and URL; an existing entry replaced keeping other `env` entries, values never printed; no usable `claude` prints the command | `guide/claude-code.md` "With setup" (C4) |
| S19 | 150 | runs `doctor` at the end, reminds to restart; idempotent; asks when the plugin is installed; `--remove` and what it leaves | `guide/claude-code.md` "With setup", "Remove it" |
| S20 | 152-159 | the plugin: Linux and macOS only; the two commands; the one-line form from 2.1.275; what it supplies; launcher search order (eight places, `$AGENT_BUS_BIN` first); the binary is needed, and what happens without it; `main` advertises the last release, `#vX.Y.Z`; never with `setup` | `guide/claude-code.md` "With the plugin" |
| S21 | 161 | the plugin passes no URL; several broker files: `AGENT_BUS_URL` in the shell or the settings `env`; that route is **not checked by hand yet**; `CLAUDE_CODE_MCP_ALLOWLIST_ENV=1` | `guide/claude-code.md` "With the plugin" |
| S22 | 163 | minimum 2.1.139 for the exec form and why; `setup` refuses, `doctor` fails; unknown version gives the shell form and keeps an existing handler; a bundled Claude Code may differ; the plugin works on any version | `guide/claude-code.md` "Minimum Claude Code version" |
| S23 | 167-173 | manual registration, `--scope user`, absolute path and why; the hook and the skills by hand; `AGENT_BUS_URL` instead of `--broker` | `guide/claude-code.md` "By hand" |
| S24 | 173 | a missing or unusable broker file, or `http://`: the shim starts and every tool says what the human must do | `guide/claude-code.md` "By hand" |
| S25 | 173 | a wrapper script must `exec` the shim, and why | `guide/claude-code.md` "By hand" |
| S26 | 177 | broker resolution order for six commands, the stderr note, none or several files; `doctor` and the settings `env`; four commands always need the URL and why | `reference/commands.md` "Which broker a command uses" |
| S27 | 181 | `doctor`: no terminal, changes nothing (not even the broker file, unlike `status`); one line per check, `fix:`, exit 1 | `guide/troubleshooting.md` "Run doctor" |
| S28 | 183-186 | the four areas in full, incl. the project `.mcp.json` rule and how a shell-form command is read | `guide/troubleshooting.md` "What doctor checks" |
| S29 | 188 | inside the Bash tool; inside the sandbox (`SANDBOX_RUNTIME=1`, `/tmp/claude`): which rows defer, what the sandbox row still judges, the macOS part; the wait command is not affected | `guide/troubleshooting.md` "Doctor inside Claude Code" |
| S30 | 192 | sandbox off by default; what it blocks; macOS and Linux/WSL2 rules from the documentation; `doctor` warns; which settings files it reads | `guide/troubleshooting.md` "The Bash sandbox" |
| S31 | 192 | confirmed on macOS with `@anthropic-ai/sandbox-runtime` 0.0.83 and how; Linux and `excludedCommands` **read from the documentation, not yet confirmed** | `guide/troubleshooting.md` "The Bash sandbox" |
| S32 | 192-196 | the three fixes in order, in the **user** settings and why; literal match, Nix store path; the directory and not the socket file; what `allowAllUnixSockets` opens | `guide/troubleshooting.md` "The Bash sandbox" |
| S33 | 200 | Windows 10 (1803) and 11, AF_UNIX; tested, incl. CI and two real sessions; hooks through Git Bash; still new; WSL2 is the proven alternative; the broker is documented for Linux only | `guide/windows.md` |
| S34 | 202 | install, account, `setup`; supported terminals and PowerShell versions; forward slashes; building there | `guide/windows.md` |
| S35 | 203-204 | no plugin; a real `claude.exe` only, and why `claude.cmd` gets a printed command | `guide/windows.md` |
| S36 | 205-206 | two wait command forms; the Stop hook reads both; file locations; mode checks skipped, ACLs instead | `guide/windows.md` |
| S37 | 210-212 | `wait_seconds` cap 300 and the note; background task after about 2 minutes, harmless; tool idle timeout 30 min, not below 300 s | `guide/messaging.md` "Timing and limits" |
| S38 | 216 | clean exit: name released, `peer_left` at once, room left, a lone member's room closes | `guide/messaging.md` "When a session ends"; room part in `guide/rooms.md` "When a room closes" |
| S39 | 216 | crash: `peer_disconnected` after 60 s, ends after 5 more minutes; a reconnect keeps name, seat and queue; disconnect events never wake | `guide/messaging.md` "When a session ends" |
| S40 | 216 | the seat during the grace period (`connected` flag), the line when it ends | `guide/rooms.md` "When a room closes" |
| S41 | 216 | a restarted session takes its old name over at once, with unread messages and partners | `guide/messaging.md` "Take a name over" |
| S42 | 216 | the kept room: posts and files, named in the claim result, visitors do not close it, when it becomes ordinary, when it closes | `guide/rooms.md` "When a room closes" |

## Hook and skills (L218-254)

| ID | Lines | Facts | Destination |
|---|---|---|---|
| H1 | 220 | what the hook says and when, incl. a subscribed hostmaster and a room seat without a name; fails open | `guide/claude-code.md` "The Stop hook" (C5) |
| H2 | 220-234 | the JSON snippet with the absolute path | `guide/claude-code.md` "The Stop hook" |
| H3 | 236 | exec form: no quoting, spaces, `.exe` with forward slashes; the shell form for older versions and its PATH caveat; both are recognised; the plugin uses the shell form | `guide/claude-code.md` "The Stop hook"; the version rule only links to "Minimum Claude Code version" |
| H4 | 238 | safe in user settings; three platforms; prints only a count and sender names | `guide/claude-code.md` "The Stop hook" |
| H5 | 242-247 | the two skills; one source for repo, binary and plugin; `install-skills`, `--hostmaster` | `guide/claude-code.md` "The skills" |
| H6 | 249 | the `.agent-bus-skill.json` marker; `doctor` warns when older; unmarked directories and symlinks left alone and reported | `guide/claude-code.md` "The skills" |
| H7 | 249-254 | linking the skills for editing | `CONTRIBUTING.md` "Work on the skills" |

## Workflow, rooms, hostmaster (L256-293)

| ID | Lines | Facts | Destination |
|---|---|---|---|
| W1 | 258 | claim a name; the name rules; reserved names; taken: ask the user | `guide/messaging.md` "Names" |
| W2 | 258 | `name_own_session`, `takeover: true` with the user's agreement ends that session; a disconnected holder is taken over by a plain claim | `guide/messaging.md` "Take a name over" |
| W3 | 259 | the user tells each agent the other's name; names are not secrets; no list | `guide/messaging.md` "The workflow" (links to the trust section) |
| W4 | 260 | the wake command: background, per shell on Windows, re-run after each wake, no timeout, prints who and never content, nothing to wait for, then `read` | `guide/messaging.md` "Wake an idle session" |
| W5 | 261 | `send`, `read`, `release_name`; a session needs a name to send | `guide/messaging.md` "The workflow" |
| W6 | 263 | versions stated at open; same release (not `dev`, empty or dirty) ends it; otherwise features and `POST /v1/sessions/self/features`; the names-only baseline; a silent side counts as names-only | `reference/versions.md` "How the two sides agree" |
| W7 | 263 | the three features and what each covers; nothing is required today; `upgrade_required` and who must upgrade | `reference/versions.md` "Features", "Refusals" |
| W8 | 263 | the tool list never changes; which calls the shim refuses without a request; a plain claim is never gated | `reference/versions.md` "Refusals" |
| W9 | 263 | when it re-negotiates (three causes); the broker logs versions and features; `status` shows them | `reference/versions.md` "How the two sides agree" |
| W10 | 263 | a version is just a name; the forms; equality only | `reference/versions.md` "Version names" |
| W11 | 265 | `account="…"`: verified, context and not authority, content still untrusted | `guide/messaging.md` "Read a message" |
| W12 | 265 | `first-contact="true"` and the note; a takeover carries the partnership over | `guide/messaging.md` "Read a message" |
| W13 | 265 | which events wake; departure news only from sessions you exchanged a message with; what `peer_left` and `peer_removed` mean and what the agent does | `guide/messaging.md` "Events" |
| W14 | 265 | setup problems come back as tool errors for the human; the seven commands an agent must not run, and `install-skills` only when asked; `doctor` and `status` are allowed | `guide/messaging.md` "When a tool reports a setup problem"; the list itself in `reference/commands.md` "Human-only commands" |
| W15 | 265 | tools missing altogether; the two tool prefixes; `wait` cannot connect: maybe the sandbox, run `doctor` | `guide/troubleshooting.md` "Common problems" |
| R1 | 269-278 | a room is joined by name, created by the first, closed by the last; eleven tools plus six admin ones; the six-row tool table | `guide/rooms.md` "The tools" |
| R2 | 280 | members are supervisors, shown by verified account; one room per session, one seat per account and room; no name needed | `guide/rooms.md` "Members" |
| R3 | 281 | the three wake levels; what never wakes; decided per recipient at delivery, no re-wake; `account@room` | `guide/rooms.md` "Wake levels" |
| R4 | 282 | 20 posts, 5 attachments; the topic outlives its post; the window on join | `guide/rooms.md` "Posts, topic and attachments" |
| R5 | 283 | attachments unencrypted on the broker's disk; never opened, unpacked or sniffed; `room_fetch` checks size and SHA-256 | `guide/rooms.md` "Posts, topic and attachments" |
| R6 | 284 | seat takeover: both cases (with and without a name), "rejoined", `session_replaced`, 24 h hash, the notice, no automatic rejoin and why, how a restarted agent gets its seat back | `guide/rooms.md` "Join from another session" |
| R7 | 285 | room content is untrusted; `room_post` and never `send`; only when named or a `request` to the room | `guide/rooms.md` "Who answers a post" |
| R8 | 287 | the five "before a meeting" checks | `guide/teamwork.md` "Before a working session" |
| M1 | 291 | the six admin tools; only after a restart following `claim`; `status` refreshes the hint | `operator/hostmaster.md` "The admin tools" |
| M2 | 291 | one account each, confirmed with the human unless pre-authorised | `operator/hostmaster.md` "The admin tools" |
| M3 | 291 | `account_limit`; the list shows invites without codes; `admin_reject` cancels one; the terminal commands do the same, and the agent never runs them | `operator/hostmaster.md` "Approve or reject a request", "Invite someone" |
| M4 | 291 | `admin_subscribe`: wakes, stays armed without a name, restored after a drop | `operator/hostmaster.md` "Be told about requests" |
| M5 | 291 | what removing an account does, incl. `peer_removed` and `room_left` | `operator/hostmaster.md` "Remove an account" |
| M6 | 291 | the INFO log line of admin actions, never a credential; replacement is host-side only | `operator/hostmaster.md` "The audit trail"; link to "Recover or replace the hostmaster" |
| M7 | 293 | `peer` is just the name; a send to a name nobody holds fails and keeps nothing; no listing tool | `guide/messaging.md` "Names" |
| M8 | 293 | how long a name is held; about 6 minutes (60 s plus 5 min) | `guide/messaging.md` "When a session ends" |
| M9 | 293 | takeover by another session of the account; no `peer_left` | `guide/messaging.md` "Take a name over" |
| M10 | 293 | `release_name` tells partners and discards unread; one name at a time | `guide/messaging.md` "Names" |

## Hermes (L295-401)

| ID | Lines | Facts | Destination |
|---|---|---|---|
| E1 | 297 | tested with 2026.9.24, read from its source and `--help`, check again after an upgrade; how the wake works; names and a count only; no broker change | `hermes.md` (intro) |
| E2 | 299-306 | step 1, per-user install, `just build` | `hermes.md` "Install the binary" |
| E3 | 308-324 | the YAML and all five bullets | `hermes.md` "Register the MCP server" |
| E4 | 326-336 | the webhook platform; **the `host` line is required** and why; port 8644; `platform_toolsets.webhook`; no terminal | `hermes.md` "Enable the webhook platform" |
| E5 | 338-349 | the secret and route commands with the prompt **verbatim**; `--secret` visible; secret file rules; `[SILENT]` and the 200 characters; `{from}` | `hermes.md` "Create the secret and the route" |
| E6 | 351-361 | the unit commands, linger, the socket path, `--url` and `--secret-file` defaults | `hermes.md` "Start the sidecar" |
| E7 | 363-370 | idle exit and the two ways; what happens if the gateway exits | `hermes.md` "Keep the gateway alive" |
| E8 | 372-378 | why, and the two standing instructions **verbatim** | `hermes.md` "Standing instructions" |
| E9 | 380-387 | the six limits | `hermes.md` "Limits" |
| E10 | 389-401 | the troubleshooting table and its two lead sentences | `hermes.md` "Troubleshooting" |

## Security (L403-420)

All in `security.md`, self-contained. Every sentence of the source keeps its meaning (see D7 in Architect.md). Sections named below are its headings.

| ID | Lines | Source bullet | Section |
|---|---|---|---|
| X1 | 405 | introduction | (intro) |
| X2 | 407 | Accounts | "Accounts and credentials" |
| X3 | 408 | Hostmaster | "The hostmaster" |
| X4 | 409 | Registration answers reveal nothing | "Registration" |
| X5 | 410 | Transport and trust on first use | "Transport and trust on first use" |
| X6 | 411 | Human-only setup | "Human-only commands" (C1) |
| X7 | 412 | Rooms | "Meeting rooms" |
| X8 | 413 | Names: not a secret; who can send and claim; the token stays in the shim; what protects the receiver; takeover; logging; what a refusal reveals; delivery only to held names; no limit on unread | "Names" |
| X9 | 414 | Versions and features | "Versions and features" |
| X10 | 415 | Account visibility | "Who sees what" |
| X11 | 416 | Untrusted content | "Untrusted content" |
| X12 | 417 | Invites | "Invites" |
| X13 | 418 | Setup, the plugin and the installers | "Setup, plugin and installers" |
| X14 | 419 | Audit trail | "Audit trail" |
| X15 | 420 | Unchanged: deleted on read, no history, no end-to-end encryption, operator can read; wake socket modes; Windows | "What the broker operator can read", "Local files and sockets" (C6) |

## Contributing and license (L422-448)

| ID | Lines | Facts | Destination |
|---|---|---|---|
| K1 | 424 | SemVer tags; `VERSION`; what `just version`, `just build`, the flake and a plain `go build` report | `CONTRIBUTING.md` "Versions" |
| K2 | 426-432 | `just release`: a human, a clean tree; the refusals; two commits; put back on failure; the plugin version; never pushes; the push command | `CONTRIBUTING.md` "Cut a release" |
| K3 | 432 | what `release.yml` does; draft first; re-running; a published release; a branch from a tag; Nix and `VERSION` | `CONTRIBUTING.md` "Cut a release" |
| K4 | 436 | `mise.toml`, `mise install`; CI on three systems; recipes in `sh` and PowerShell | `CONTRIBUTING.md` "Set up", "Test" |
| K5 | 438-442 | the three recipes | `CONTRIBUTING.md` "Build", "Test" |
| K6 | 444 | what `go test ./...` also checks; `claude plugin validate .` | `CONTRIBUTING.md` "Test" (A6) |
| K7 | 448 | copyright and license | `README.md` "License" |

## Corrections (the code decides)

| ID | Old statement | What the code does | New statement |
|---|---|---|---|
| C1 | L411: `pin`, `unpin`, `register`, `claim`, `setup` and `admin` "need an interactive terminal and typed confirmation" | All six need the terminal (`requireTTY`). A typed yes is asked for a first pin without `--fingerprint`, for replacing a stored credential, and for `unpin`, `setup`, `admin reject` and `admin remove`. `register` with `--fingerprint`, and `admin list`, `approve`, `max` and `invite` ask nothing (`internal/enroll/enroll.go`, `admin.go`) | All six need an interactive terminal. A typed `yes` is asked only for: a first pin without `--fingerprint`, replacing a credential stored on this computer, `unpin`, `setup` (and `--remove`), `admin reject` and `admin remove`. `claim` with a recovery code replaces the hostmaster with no `yes` where the broker is already pinned and no credential is stored. The rest of the bullet is unchanged |
| C2 | L15: `invite` runs on "the hostmaster's host, run by a human in a terminal" | It needs no terminal and no network and works for anyone who has the broker pinned (`internal/enroll/invite.go`). That agents must not run it is a rule, not a check | Any host with a pin; for humans by rule; no terminal check |
| C3 | L16: `status` is "read-only" | It changes nothing on the broker but may rewrite the hostmaster hint and account name in the local broker file (`Status`); L181 and L291 already say so | Read-only towards the broker; refreshes the local hint |
| C4 | L148: an existing entry is replaced through `claude mcp add-json`, keeping its other `env` entries | When there are such entries, `setup` prints the commands instead of running them, because the values would show in the process list (`internal/enroll/setup.go`); L418 already says so | Say it in "With setup" too |
| C5 | L220: on any error the hook "prints nothing and exits 0" | It writes the error to stderr and nothing to stdout, and exits 0 (`internal/hook/hook.go`, `Run`) | It adds nothing to the agent's context and exits 0; an error goes to stderr |
| C6 | L420: the bullet is titled "Unchanged" | The title refers to a design that predates v0.1.0 | Two topic headings; the content is the same |
| C7 | L31: "other targets: plain `go build`" | `just` has recipes for all seven builds, `linux-amd64` included (`justfile`). Only `just deploy` is limited to `arm64` (the default) and `armv7` | Name `just linux-amd64`, `linux-arm64` and `linux-armv7`; say in "Deploy from a checkout" that it takes only `arm64` and `armv7` |
| C8 | L418: the install scripts "put the binary into a user directory and need no root" | True by default. `--dir` takes any directory, and the broker installation (A1) runs `install.sh` with `sudo` | By default they do. For the broker host the script runs with `sudo` and writes to `/usr/local/bin`; whoever runs it that way trusts it with root. The other statements of the bullet are unchanged |
| C9 | L291: of the six admin tools, "Each names exactly one account and should be confirmed with the human first" | `admin_list_accounts` takes no argument, `admin_set_max_accounts` a number and `admin_subscribe` a boolean (`internal/shim/admin.go`; the hostmaster skill's table) | `admin_approve`, `admin_reject` and `admin_remove` name one account; a change is confirmed first |

## Dropped

| ID | Lines | What | Why |
|---|---|---|---|
| N1 | 69-76 | Upgrading from a single-user broker | Predates v0.1.0 (Analyst decision). Git history keeps it |
| N2 | 78-86 | Upgrading to name addressing | Same |
| N3 | 90 | "Migration 4 only adds tables ...", shims from before rooms | v0.1.0 already has migration 4 and rooms (`git show v0.1.0:internal/broker/store.go`, `features.go`), so no released version is upgraded across it |
| N4 | 92 | What a broker from before rooms does with an upgraded database | Same: no released broker lacks rooms |

## Added (not in the old README; each checked against the code)

| ID | What | Source | Where |
|---|---|---|---|
| A1 | Install the broker from a release: `install.sh --dir /usr/local/bin` with `sudo`, and the unit from the repository | `install.sh`; the unit's `ExecStart` | `operator/broker.md`, `README.md` |
| A2 | Since v0.1.0 every migration only adds (5: a table for invites, first in v0.2.0; 6: one column, after v0.2.0). Accounts, sessions, names, rooms and unread messages survive an upgrade. v0.1.0 and v0.2.0 start on a database that a newer broker has migrated | `store.go` `schemaV5`, `schemaV6`, `migrate`; tried with real builds of v0.1.0, v0.2.0 and `main` during Phase 2 | `operator/upgrading.md` |
| A3 | Stop the broker for the copy, and take the key and the database together | the database runs in WAL mode; L67; issue #18 | `operator/upgrading.md` |
| A4 | A rejected, expired or removed account is remembered for 7 days; afterwards the credential is simply unknown | `RetiredKeep`; the `status` text | `operator/hostmaster.md` "Limits" |
| A5 | One message or post is at most 64 KiB of text | `MaxMessageBytes` | `guide/messaging.md` "Timing and limits" |
| A6 | `go test ./...` also checks the links between the documents | the new test (Architect D9) | `CONTRIBUTING.md` "Test" |
| A7 | Two sessions of one account cannot sit in one room together, so one person's own sessions use names | `seats` primary key (R2) | `guide/rooms.md` "Members" |
| A9 | Upgrade a broker installed from a release: run `install.sh --dir /usr/local/bin` with `sudo` again and `sudo systemctl restart agent-bus`; roll back the same way with `--version vX.Y.Z`. v0.2.0 is the first GitHub release; v0.1.0 is only a tag, so it must be built from source | `install.sh`; the GitHub release list | `operator/upgrading.md` |
| A10 | `AGENT_BUS_DOWNLOAD_BASE` replaces the releases address in the install scripts (mirrors and tests) and is printed when set | `install.sh`, `install.ps1` | `reference/commands.md` "Environment variables" |
| A11 | Upgrade the binary on a client host: run the install script again; a running session keeps the old binary until Claude Code is restarted; `doctor` warns when the installed skills are older than the binary, and `agent-bus setup` or `agent-bus install-skills` rewrites them. The broker is upgraded first (link to `operator/upgrading.md`) | `install.sh` (rename); S4, H6, B16; `internal/doctor/claude.go` | `guide/install.md` "Upgrade the binary" |
| A12 | Variables that are not agent-bus's own but that it reads: `CLAUDE_CONFIG_DIR` (where Claude Code's settings and skills are), `XDG_RUNTIME_DIR` and else `TMPDIR` (where the wake socket directory is); `CLAUDE_CODE_PLUGIN_CACHE_DIR` (where installed plugins are) | `internal/claudecfg/paths.go`, `internal/shim/wake.go` | `reference/commands.md` "Environment variables" |
| A8 | The team guide, the trust section and the ethos | Analyst; issues #12 to #15 | `guide/teamwork.md`, `concepts.md`, `README.md` |
| A13 | A room `request` is answered only with the supervisor's decision (teamwork.md links to it) | `skills/agent-bus/SKILL.md` "Requests" | `guide/rooms.md` "Who answers a post" |
