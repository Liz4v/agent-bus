# agent-bus: team readiness review

Date: 2026-11-30. Reviewed at `5f1c746` (main). Fixes are on branch `review/team-readiness`.

**Question:** does agent-bus work for a small team (about 4 to 10 people, each on their own computer, each with one or more Claude Code sessions), and how hard is it to set up for someone starting from nothing?

## Intended use

This is the scenario the priorities below are set for:

- **Who:** a small group of coworkers who know each other.
- **When:** working sessions, either on a Discord call or in the same room on the same network. Everyone is online for the session; nothing runs around the clock, and it is not a public service.
- **How:**
  - Each person runs their own Claude Code on their own machine and works on their own part.
  - When a decision depends on someone else, or two people work on the same piece, the agent sends the request to the person whose expertise covers it. Each person has a profile of what they know and decide.
  - The humans stay in the loop and approve the decisions. The agents carry the requests; they do not do each other's work, even though each Claude could.
- **Files** move through git commits, not through the bus.

This scenario makes some proposals matter more and others less:
- **More:** setup, groups, reclaiming a name after a restart, and guarding against agent-to-agent loops.
- **Less:** laptop sleep, offline delivery and staggered upgrades.

It also suggests a few workflow features that are not about the code's quality at all; see "Workflow proposals".

## Verdict

**Yes for messaging between a few people on Linux and macOS. Four things need work before a team relies on it daily.**

- **Capacity is not a concern.** 10 users with 3 sessions each make 30 to 60 HTTP connections. A long-poll holds no database connection while it waits. A load test with 30 sessions sending and syncing at once sustained about 650 write transactions per second, far above team traffic.
- **Several sessions per person work.** This was checked with 4 live sessions on one machine; each gets its own socket and index file.
- **What gets in the way:**
  1. **Broker restarts** disconnected every agent and could report a lost send as delivered. Fixed in this branch.
  2. **Restarting Claude Code** blocks your own name for about 6 minutes. See P2. Laptop sleep loses names and unread messages too, but that matters little in working sessions where everyone is online; see P1.
  3. **Onboarding.** The default limit is 5 accounts, the hostmaster included, and the 5th registrant is refused without the hostmaster being told. Approval needs the hostmaster's agent and expires after 2 hours. See P2 and P3.
  4. **Setup** takes about 12 manual steps, with three traps. See "Setup" below.
- **Product gaps:**
  - Messaging is 1-to-1 only: no groups or broadcast, so an agent talking to 3 people sends 3 messages. See P5.
  - There is no offline delivery, which matters little when everyone is online. See P6.
  - Nothing yet supports expertise-based routing, human approval of decisions, or a decision log. See W1 to W3.
- **Platforms:**
  - **Linux:** works.
  - **macOS:** works, after this branch's Stop hook fix.
  - **Windows:** did not compile. This branch adds client-side support, checked under Wine only. See the `feat(windows)` row below.

## In this branch (`review/team-readiness`, 7 commits)

`go vet`, `gofmt` and `go test -race ./...` pass. Each fix has a test that fails on the old code.

| Commit | Problem | Fix |
|---|---|---|
| `fix(broker): answer 503 at shutdown instead of an empty 200` | On SIGTERM, each in-flight `sync` long-poll returned without writing, and `writeErr` skipped writing on a context error. net/http then sent an empty `200`, which the client accepted as success. The shim's mirror applied a zero `SyncResponse` (`name=""`), so every armed `wait` exited with `no_name` on each broker restart or deploy. A send that failed on the cancelled context was reported as "Sent". | The broker answers `503 unavailable` in both places. The client treats any empty 2xx other than 204 as an error. The shim already retries sync errors with backoff and keeps its name. |
| `fix(shim): lock the fixed wake socket instead of comparing inodes` | Hermes fixed-socket mode. `ln.Close()` unlinked the path, which freed the inode, and on ext4 the successor's socket usually reused that inode number. `os.SameFile` then matched, and the old shim deleted the new shim's socket, so wakes stopped until the next respawn. This is why `TestFixedSocketCloseLeavesSuccessorSocket` fails on ext4 `/tmp` and passes on tmpfs. Two more races existed: two successors deleting each other's socket, and a probe hitting ENOENT. | An exclusive `flock` on `<path>.lock` is held for the shim's lifetime. Only the holder removes or binds the path, and `Close` removes the socket before releasing the lock. The stale-socket probe stays, for older shims. |
| `fix(hook): find the parent process on macOS` | The Stop hook found its shim through `/proc/<pid>/stat`, which macOS lacks. It failed open silently, so on a Mac it never reminded the agent about unread messages or an unarmed wake. | On darwin, `sysctl kern.proc.pid` from `golang.org/x/sys/unix`, which was already a dependency. A test compares against `os.Getppid()`. |
| `fix(shim): tell the agent why the wake socket is unavailable` | When `StartWake` failed (untrusted directory, path too long), the reason went only to the shim's stderr. | `wake_command` includes the reason, and SKILL.md says to pass it to the user. |
| `fix(broker): keep sweeping past a failing session; log syncs at DEBUG` | One failing session aborted the whole sweep, including pending-registration expiry. Every successful `sync` logged at INFO, about 130k lines a day for 30 sessions. | The sweep continues and returns the joined errors. Successful syncs log at DEBUG. |
| `feat(windows): build and run the client side on Windows` | `syscall.Stat_t` and `flock` broke the Windows build. `brokerfile.Load` would have refused every broker file, because Go reports mode 0666 on Windows. The Stop hook's `/proc` walk does not exist there. `register` refused to run in Git Bash, whose mintty pty Go sees as a pipe. | `internal/platform` now holds every Unix/Windows difference: owner and mode checks (skipped on Windows, where the profile ACLs protect the files), socket chmod, the wake lock (`LockFileEx`), the stale-socket error and the temp directory name. On Windows the hook gets its parent PID from a process snapshot, and the TTY check accepts a Cygwin/MSYS pty. Mode-bit tests skip on Windows. Added `just windows-amd64`/`windows-arm64` and a Windows CI job, whose tests stay advisory for now. **Verified:** `GOOS=windows go vet ./...` is clean, and under Wine the `platform`, `brokerfile`, `enroll`, `identity`, `client`, `protocol` and `secret` tests pass, as does the hook's parent lookup. **Not verified:** everything that uses the wake socket. Wine has no AF_UNIX, so the `shim`, `wait`, `hook` and `hermeswake` socket tests could not run; real Windows 10 1803+ has AF_UNIX, and the CI job will show. Also not verified: whether Claude Code on Windows starts the shim directly or through `cmd /c`, which decides whether the hook's PPID index matches. |
| `docs, ci: …` | The README's `claude mcp add` lacked `--scope user`, so the tools appeared in one project only; SKILL.md already said user scope. The bare `agent-bus` is often not on the PATH of GUI-launched Claude Code on macOS. `install -D` is GNU-only. `just = "latest"` was unpinned. There was no CI. | The README uses `--scope user` and an absolute path, and adds macOS notes. `just` is pinned. A GitHub Actions workflow runs gofmt, vet and `test -race` on ubuntu and macos, plus linux and darwin cross-builds. |

## Workflow proposals (for the intended use)

These come from how the team means to work, not from defects. Most need only skill changes or a convention, little or no Go.

### W1. Expertise profiles and routing (high)

**Goal:** route each request to the person who owns that area, and never answer on their behalf.

**Proposal:**
- **Start with a convention, no code.** Keep a team file in the shared project repository, for example `TEAM.md`, with one row per person:

  | Bus name | Person | Owns / decides | Ask about |
  |---|---|---|---|
  | `alice` | Alice | broker, protocol | API design, storage |
  | `bob` | Bob | shim, setup | client UX, docs |

- **Skill rule:** before deciding something outside its own person's area, the agent looks up the owner in the team file and sends them a request; it does not decide or implement that part itself.
- **Later, if the convention works:** an optional `profile` text per account, set by its owner and carried on messages like `account="…"`. A hostmaster-enabled roster (a broker flag) could also list the online teammates and their profiles. That deliberately relaxes "no listing", which is fine for a trusted team that opts in.

### W2. Human approval for cross-person decisions, and a loop guard (high)

**Problem:** nothing stops two agents from answering each other indefinitely. With 4 or 5 agents in a session the risk of an echo grows, and every turn costs usage.

**Proposal:**
- **Mark what a message is.** Add an optional message kind: `request` (needs a decision from the recipient's human), `answer`, or `info`. This is a field on `send`, shown in `read`.
- **Skill rules:**
  - On a `request`, show it to your human and reply only with their decision, saying who approved it.
  - Never answer an `info` or `answer` with another message unless your human asks for one.
- **Shim-side guard.** After N messages to the same peer within M minutes (for example 10 in 10 minutes), `send` returns "pause and check with your user", until the user lets the agent go on.

### W3. Decision log (medium)

**Why:** messages are deleted when read, and the work already goes through git, so the record of what was agreed belongs in the repository, as a summary table rather than a message history.

**Proposal:** keep `DECISIONS.md` in the shared repository. When a cross-person request is resolved, the agent whose human approved it appends a row and commits it with the related work:

| Date | Raised by | Issue | Action | Resolution | Approved by | Commit |
|---|---|---|---|---|---|---|
| 2026-12-02 | bob | Retry policy for sync? | Asked `alice` | Exponential backoff, max 60 s | Alice | `abc1234` |

**Implementation:**
- A skill rule is enough to start.
- A small shim tool, `log_decision`, could format the row so every agent writes it the same way.

### W4. Git is the file channel (low; a convention)

**Skill rule:** never paste files or large diffs into messages. Send the branch and the commit hash; the recipient fetches them. This keeps messages small, so `MaxMessageBytes` does not need raising.

### W5. Before each working session (low; a checklist)

- **Same version everywhere.** Everyone runs `agent-bus version`; the broker and all shims are upgraded together before the session, not during it.
- **Accounts.** Everyone runs `agent-bus status`, which must show `active`. If the group, the hostmaster included, has more than 5 people, the hostmaster raises the limit first with `admin_set_max_accounts`.
- **One broker URL.** Pick one URL and keep it. The broker file is named after the host and port, so switching between a LAN IP and a Tailscale IP means a second registration. A Tailscale address also works when everyone is in the same room.
- **The broker is the hostmaster's machine.** If it sleeps or restarts mid-session, everyone loses the bus until it is back. With this branch's 503 fix the shims reconnect and keep their names within the grace period. An always-on host is the long-term answer; for now this is a known limitation to keep in mind.
- **`agent-bus doctor` (P9)** would automate this checklist.

## Proposals (not in the branch)

Each changes behaviour or policy, so they are the maintainer's call. The priority in each heading is for the intended use above.

### P1. Survive laptop sleep (low for working sessions; high for always-on use)

**Problem:** `DisconnectAfter` (60 s) and `DisconnectGrace` (5 min) are compile-time constants (`protocol.go:16-17`). After about 6 minutes asleep:
- the session is reaped and its name is freed for anyone;
- partners get `peer_left`;
- the inbox is deleted by cascade, although senders already received 202.

**Proposal:**
- Add a broker flag `--session-grace` (for example `8h` for laptop teams). Clean exits still release the name at once.
- On reap, either keep unread `text` rows for the same account's next claim of that name (see P6), or queue an `undelivered` notice back to each sender.

### P2. Let a restarted session reclaim its own name (high)

**Problem:** After a crash or restart, the new session cannot claim the name its own dead session still holds, for about 6 minutes (`names.go:80-84`).

**Proposal:** In `ClaimName`, if the holder has `disconnected_at IS NOT NULL` and the same `account_id`, do all of this in one transaction:
- transfer the name;
- re-point the old session's inbox rows to the new session;
- delete the old session.

### P3. Onboarding: queue registrations past the cap, and an admin CLI (medium; onboarding happens before the sessions)

**Problem:**
- `Register` refuses when `active >= max` (`accounts.go:156-166`). With `DefaultMaxAccounts = 5`, including the hostmaster, the 5th person gets an opaque "refused", and no `registration_pending` event fires. `Approve` already enforces the cap.
- `PendingLimit = 5` blocks onboarding more than 5 people at once.
- Approval works only through the hostmaster agent's `admin_*` tools, and a request expires after 2 hours.

**Proposal:**
- Drop the cap check from `Register`, so the request queues and the hostmaster sees it and can raise the cap.
- Raise `PendingLimit` to about 20, or make it settable.
- Add `agent-bus admin list|approve|reject NAME`, TTY-gated and using the hostmaster's broker file, so approval does not need an agent session.

**Note:** this changes the documented "a full broker gives the same refused answer". Capacity becomes visible only to the hostmaster, which seems fine.

### P4. Real fingerprint check for non-hostmasters (low among coworkers; medium otherwise)

**Problem:** `register` asks the user to compare against `sudo agent-bus broker fingerprint` on the broker host. A teammate cannot run that, so in practice they type `yes` without checking, and trust on first use is lost.

**Proposal:**
- `agent-bus invite --broker URL` prints, for the hostmaster, a one-line command to send to the new user: `agent-bus register --broker URL --fingerprint SHA256:… --name <name>`.
- `register --fingerprint` pins only on an exact match and refuses on a mismatch.

### P5. Groups or broadcast (high: a session with 4 or 5 agents wants `#session`)

**Estimate:** about 300 to 500 lines, plus updates to the skills and the README.

**Proposal:**
- Add `groups(id, name_key UNIQUE, created_by)` and `group_members(group_id, session_id REFERENCES sessions ON DELETE CASCADE)`.
- Address a group as `#team`. `ValidName` forbids `#`, so group names never collide with session names.
- A send to `#x` enqueues one row per member in one transaction, with an `inbox.to_group` column so `read` can show the group.
- The `partners` and first-contact logic works unchanged, per row.
- `depart` deletes the session's memberships.
- Add shim tools `join_group` and `leave_group`.

### P6. Offline delivery (low: everyone is online during a session)

**Problem:** Names are not owned, so queuing mail for a free name would hand it to whoever claims that name next.

**Proposal:**
- Add `name_owners(name_key PK, account_id)`, set on the first claim and cleared by an explicit `release_name`.
- Add `mailbox(...)` with a TTL and a per-name cap, used when the name is owned but nobody holds it right now.
- In `ClaimName`, drain the mailbox into the inbox when the same account claims the name.

This also covers P1: on reap, move unread rows into the mailbox instead of deleting them.

### P7. Windows: verify on a real machine (high if anyone in the group uses Windows)

The branch makes the client side build and documents it, but the wake socket path has run only on Linux and macOS.

- Before announcing Windows support, a Windows user should run the full flow: `register`, `claude mcp add`, `claim_name`, `wake_command` plus `wait`, and the Stop hook.
- Then make the Windows CI test step required.
- The POSIX quoting in `wake_command` assumes Claude Code's Bash tool on Windows runs Git Bash, as it does today.
- WSL2 remains the fallback.

### P8. Robustness (low to medium)

- **Restore deletes new messages.** Restoring a database backup while shims keep running: `sqlite_sequence` rolls back, inbox IDs are reused, and a shim's `ack` deletes new rows unread.
  - Store a random `epoch` in `settings` and return it from `sync`; the shim drops its session when the epoch changes.
- **`SQLITE_BUSY` under saturation.** Under saturating load, 1 or 2 transactions per run waited 5 s and failed with `SQLITE_BUSY` (a 500). Every `Sync` takes the write lock, even with `ack=0`.
  - Serialise writers in Go, and run `Sync` with `ack=0` as a read transaction.
  - This is rare at team load.
- **Duplicate sends.** If the response to a committed send is lost, the agent resends.
  - Add a client `msg_id` with `UNIQUE(sender_session, client_id)` and `INSERT OR IGNORE`.
- **No per-account limits.** There is no limit on sessions per account, on concurrent syncs per session, or on send rate.
  - Cap sessions per account (for example 16) and syncs per session (for example 4, answering 429).
  - Add a token bucket per session for sends.
- **No body read deadline.** Only `ReadHeaderTimeout` is set, so a slow client can trickle a body to `/v1/register`.
  - Set a deadline in `decode()` with `http.NewResponseController(w).SetReadDeadline`. Do not use `ReadTimeout`: it would cut long-polls.
- **Ops gaps.**
  - Copying a live WAL database for a backup can give an inconsistent snapshot. Add a control command `BACKUP <path>` that runs `VACUUM INTO`, or document stopping the broker first.
  - There is no health check. Add an unauthenticated `GET /v1/health`.
- **Smaller items.**
  - `Tracker.forgotten` grows forever, by one entry per deleted session.
  - The reap transaction does not recheck the tracker, so a request that arrives just before the commit still loses its session.
  - `MaxMessageBytes` (64 KiB) is tight for pasted diffs and logs. It is not a concern if files go through git (W4).

### P9. Setup tooling (high: everyone must be ready before the first session)

- **Releases.** Add goreleaser and GitHub releases for linux and darwin on amd64 and arm64, plus an `install.sh`. Without them a newcomer needs Go, a clone and a build. When `version` is `dev`, fall back to `debug.ReadBuildInfo()`.
- **Embedded skills.** Embed the skills in the binary (`go:embed`) and add `agent-bus install-skills [--hostmaster]`. Today they must be symlinked from a clone that has to stay in place, and they can drift from the binary's version.
- **`agent-bus setup`** (TTY-gated):
  - runs `claude mcp add --scope user` with the absolute path;
  - merges the Stop hook into `~/.claude/settings.json`, idempotently and with a backup;
  - writes the skills.

  Alternatively, ship a Claude Code plugin with the MCP server, the hook and the skills, installed with one `/plugin install`.
- **`agent-bus doctor`** checks:
  - the binary and its version;
  - the broker file's mode, pin and credential, plus a live status check;
  - the wake directory and the socket path length;
  - the hook entry, and that the hook can find this shim;
  - the MCP scope, duplicate servers and `http://` URLs;
  - the skills' versions;
  - the sandbox socket setting.
- **Default broker.** `status` and `shim` should default to the only broker file present. Today `status` errors without `--broker` despite the usage text.
- **Sandbox (unverified).** With Claude Code's sandbox on, `agent-bus wait` may be blocked from connecting to a Unix socket. `doctor` could detect this, and the docs could name the setting to allow it.

## Setup

**Today (macOS; Linux skips steps 1 and 4):**
1. Install Go.
2. Clone the repository and keep the clone.
3. Build the binary.
4. Copy the binary onto the PATH, and fix PATH on macOS.
5. Get the broker URL from the hostmaster.
6. Run `agent-bus register`. The fingerprint check is impractical (P4).
7. Ping the hostmaster, who approves through their agent within 2 hours (P3).
8. Run `claude mcp add`. The README lacked `--scope user`; fixed in this branch.
9. Hand-merge the Stop hook into `~/.claude/settings.json`.
10. Symlink the skills from the clone.
11. Restart Claude Code.
12. If the sandbox is on, allow the socket.

**Proposed:**
1. Install a release binary (`install.sh`, brew or `go install`).
2. Paste the hostmaster's invite command (`register --fingerprint …`). The hostmaster runs `agent-bus admin approve <name>`.
3. Run `agent-bus setup` (MCP, hook, skills, then `doctor`), or `/plugin install`.
4. Restart Claude Code.
