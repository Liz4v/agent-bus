# Analyst: Setup tooling (P9)

> Phase 1: problem definition. Approved before architecture begins.

## Goal / Outcome

**Scope classification:** Complex. This spec has five parts:

- a release pipeline (CI workflow, install scripts);
- new CLI commands (`setup`, `setup --remove`, `install-skills`, `doctor`);
- a change to how every client command resolves its broker;
- a Claude Code plugin;
- docs and skills.

It edits files Claude Code owns (`~/.claude/settings.json`, the user's MCP config, `~/.claude/skills/`). It depends on two outside behaviours this repo doesn't control: Claude Code's plugin format and the Bash sandbox's socket rules.

Source: item P9 of the team-readiness review (`specs/archive/2026-11-30-team-readiness/Review.md`). The decision to do it is in `specs/archive/2026-12-03-meeting-room/ReviewFollowUps.md`. This spec builds on onboarding (P3 and P4, PR #3): `invite`, `admin`, `register --fingerprint`/`--invite`.

Today a newcomer needs about 12 manual steps, with three traps:

1. **Building.** They must install Go, keep a clone and build the binary. There are no release binaries.
2. **Hand-written config.** They must run `claude mcp add` with the right scope and an absolute path, and hand-merge a hook into `~/.claude/settings.json`.
3. **Skills.** They must symlink the skills from a clone that has to stay in place, and the skills can drift from the binary's version.

When something is wrong, nothing tells them what. `status` also errors without `--broker`, although its usage text shows the flag as optional.

Outcomes:

- **Install without Go.** A newcomer installs a released binary with one command, with no Go toolchain and no clone.
- **One configuration command.** After enrolling (the hostmaster's invite command), the newcomer runs one command that configures Claude Code: MCP server, Stop hook and skills. Alternatively they install a Claude Code plugin that carries the same pieces.
- **A diagnosis command.** One read-only command checks every part of a client's setup and says what to fix. A person or an agent can run it.
- **No `--broker` with one broker.** A person with one broker doesn't need to repeat `--broker` on everyday commands.

Target setup after this spec:

1. Install the release binary (`install.sh`, or `install.ps1` on Windows).
2. Paste the hostmaster's invite command (`agent-bus register --broker … --fingerprint … --name … [--invite …]`).
3. Run `agent-bus setup`, or `/plugin install`.
4. Restart Claude Code.

## Scope

**Included:**

1. **Releases.** Pushing a `vX.Y.Z` tag makes CI build and publish a GitHub release with these assets:
   - binaries for linux amd64, arm64 and armv7, darwin amd64 and arm64, and windows amd64 and arm64;
   - a checksums file.

   Each binary reports the same version that `just version` gives on the release commit. Cutting the release stays human-only (`just release`, then a manual push).
2. **Install scripts.**
   - `install.sh` for Linux and macOS: picks the OS and architecture, downloads a release, verifies its checksum and installs the binary.
   - `install.ps1` for Windows does the same.
3. **Embedded skills.** Both skills (`agent-bus`, `agent-bus-hostmaster`) are embedded in the binary. A new command `agent-bus install-skills [--hostmaster]` writes them into Claude Code's user skills directory.
4. **`agent-bus setup`** is human-only and needs a terminal. It configures Claude Code for one broker:
   - the MCP server at user scope, with the binary's absolute path;
   - the Stop hook in the user settings;
   - the skills, including the hostmaster skill when the broker file is a hostmaster's.

   It then runs `doctor`. `setup --remove` undoes the same three pieces.
5. **`agent-bus doctor`** is read-only and needs no terminal. It checks the setup and reports each problem with its fix.
6. **Default broker.** When neither `--broker` nor `AGENT_BUS_URL` is given, `status`, `doctor`, `setup`, `shim`, `admin` and `invite` use the single broker file present.
7. **A Claude Code plugin** in this repository, installable through a plugin marketplace that is also in this repository. It carries:
   - the MCP server and the Stop hook, both started through a POSIX launcher script that finds the binary. The plugin supports Linux and macOS only; Windows users use `agent-bus setup`;
   - the two skills, from the same source files the binary embeds.
8. **Sandbox.** Find out whether `agent-bus wait` works under Claude Code's Bash sandbox. If it doesn't, document the setting that allows it, and have `doctor` detect the problem where the settings make that possible.
9. **Docs and skills.** The README's install and connect sections are rewritten around the new flow, and the manual steps are kept as a fallback. Both `SKILL.md` files are updated (an agent may run `doctor` and must never run `setup`), as are the usage text and `CLAUDE.md`.

**Excluded (non-goals):**

- **Other channels.** No Homebrew tap and no `go install` instructions, so no `debug.ReadBuildInfo` version fallback. Nix stays as it is.
- **No signing or notarisation.** Integrity comes from the checksums file over HTTPS from GitHub.
- **No self-update.** Re-running the install script is the upgrade path.
- **No enrollment in `setup`.** `setup` never pins, registers or claims. Those stay separate, human-only commands; the invite command is how a newcomer enrolls.
- **No Hermes setup.** Hermes keeps its manual steps.
- **No broker-side setup.** Installing and running the broker (systemd unit, `just deploy`) is unchanged.
- **No default for trust commands.** `pin`, `unpin`, `register` and `claim` still need an explicit `--broker` or `AGENT_BUS_URL`.
- **No default-broker setting.** The default is derived from the files present, never stored.
- **No `doctor --fix`.** `setup` is the fixer.
- **No change to the broker, the wire protocol, the shim's tools or `wait`.** The one exception is how the shim picks its broker URL (the default broker).

## Behaviour

### Releases

- **Publishing.** When a human pushes a tag `vX.Y.Z` that `just release` made, CI must build every target listed in Scope and publish a GitHub release for that tag, with the binaries and a checksums file. Each binary's `agent-bus version` must print `agent-bus vX.Y.Z`.
- **Failed build.** When any target fails to build, no release is published. A partial release doesn't count as published.
- **Other tags and pushes.** A tag that isn't of the `vX.Y.Z` form, or a push without a tag, must publish nothing.
- **`just release` unchanged.** It still never pushes. It prints the push command, and the release notes say that pushing the tag publishes the release.

### Install scripts

- **Install.** When a person runs the install script, it must:
  - find the OS and CPU architecture;
  - download the matching binary of the latest release, or of a version the person names;
  - verify it against the checksums file;
  - install it as `agent-bus` (`agent-bus.exe` on Windows) in a per-user directory, `~/.local/bin` by default, which the person can override;
  - print the installed version.
- **Checksum mismatch.** When the download doesn't match its checksum, the script must stop and install nothing.
- **Unsupported platform.** When the platform has no release binary, the script must stop and say which platforms exist.
- **Upgrading.** When a binary is already installed, the script must replace it, even while it's running (shims and brokers stay running). It must never leave a half-written binary at the installed path.
- **PATH.** When the install directory isn't on the person's PATH, the script must say so and show how to add it. On macOS it must also say that Claude Code started from the Dock or an IDE may not see the shell's PATH, and that `setup` handles this.
- **No privileges.** The default install needs no sudo or administrator rights.
- **Next steps.** The script's last output names them: enroll with the hostmaster's invite command, then run `agent-bus setup`.

### Default broker

These rules cover `status`, `doctor`, `setup`, `shim`, `admin` and `invite`:

- **Precedence.** An explicit `--broker` wins, then `AGENT_BUS_URL`, then the default.
- **Doctor only: the Claude Code settings `env`** (added in critic round 3, from Architect D15). Plugin users with several brokers set `AGENT_BUS_URL` in the `env` block of the Claude Code settings, which reaches the plugin's shim but not a terminal. So `doctor`, and only `doctor`, checks `env.AGENT_BUS_URL` in those settings after the process environment and before the default, and names that file as the source. This changes no other command's resolution; it only makes doctor report the broker the plugin's shim actually gets.
- **Exactly one broker file.** The command must use that broker, whether or not the file is complete. A file with no pin or no credential still counts, so its missing parts are reported. Human-facing output must name the broker that was picked.
- **No broker file.** The command must refuse with a message saying how to start: run the hostmaster's invite command, or `agent-bus register --broker URL --name NAME`. The shim still serves MCP, and every tool returns that message, as today's setup messages do.
- **Several broker files.** The command must refuse and list their URLs, saying to pass `--broker` or set `AGENT_BUS_URL`. It must never pick one. The shim serves MCP with that message on every tool.
- **Read at start.** A running shim keeps the broker it resolved when it started. Files added or removed later affect only new sessions, as today.
- **Trust commands.** `pin`, `unpin`, `register` and `claim` without an explicit broker must refuse as they do today.
- **Usage text.** The usage text must say which commands default and which don't.

### `agent-bus install-skills`

- **Writing the skills.** When a person runs `agent-bus install-skills`, the command must write the embedded `agent-bus` skill into Claude Code's user skills directory. With `--hostmaster` it also writes `agent-bus-hostmaster`.
- **Updating.** An existing copy that this command wrote earlier is replaced.
- **Foreign directory.** When the target is a symlink or a directory this command didn't write, such as a developer's link into a clone, the command must leave it alone, say so, and still succeed for the other skill.
- **Version stamp.** Each installed skill must record which binary version wrote it, so `doctor` can compare.
- **Who may run it.** It needs no terminal and changes only the skills directory. The skills still tell agents not to run it on their own.

### `agent-bus setup`

- **Who may run it.** It is human-only and needs a terminal, like `register`. Agents never run it, and the skills say so.
- **Broker.** It resolves the broker by the default-broker rules. It refuses when the broker file is missing, unpinned or holds no credential, and its message names the exact next command (the invite or register command, or `pin`). It doesn't need the account to be active: a pending account may finish setup, and `doctor` reports the pending state.
- **Confirmation.** Before changing anything, it must show the person what it will change and ask for confirmation:
  - which MCP registration it will add or replace;
  - which settings file gets the hook;
  - which skills it will write.

  On any answer but yes, it changes nothing.
- **MCP server.** It must register the `agent-bus` MCP server at user scope, with this binary's absolute path and the broker's URL written explicitly. It replaces an earlier user-scope `agent-bus` registration. It reports, without touching them, `agent-bus` registrations at other scopes it can see.
- **Stop hook.** It must add the Stop hook with this binary's absolute path to the user settings, keeping every other setting and hook as it is:
  - It writes a backup of the settings file before its first change to that file.
  - Running it again must not duplicate the hook; an existing agent-bus hook entry is updated in place, for example to a new binary path.
  - When the settings file isn't valid JSON, it must not change the file. It reports the problem and the hook to add by hand.
- **Skills.** It must install the skills as `install-skills` does, adding the hostmaster skill when the broker file marks a hostmaster.
- **Plugin already installed.** When the agent-bus plugin is installed, it must warn that the two will clash. It asks whether to go on, and if not, says how to remove the plugin.
- **Claude Code CLI missing.** When the CLI it needs for the MCP registration isn't available, it must still do the other parts, print the manual command for the MCP step, and exit nonzero.
- **Finish.** After its changes, it must run `doctor`, print its report, and say to restart Claude Code.
- **Idempotent.** Running `setup` twice with nothing changed makes no further changes, apart from rewriting the same values.

### `agent-bus setup --remove`

- **What it removes.** It is human-only and needs a terminal. After showing what it will remove and getting a yes, it must remove:
  - the user-scope `agent-bus` MCP registration;
  - the agent-bus Stop hook entry, and only that entry;
  - the skills that `install-skills` or `setup` wrote.

  It leaves the broker files, the binary, foreign skill directories and every other setting alone. A backup of the settings file is written first.
- **Nothing to remove.** When none of these exist, it says so and succeeds.

### `agent-bus doctor`

- **Who may run it.** Anyone may run it, with or without a terminal. It is read-only. It never prints a credential, token or code; the fingerprint may be printed.
- **Report.** It must check each area below and print one line for each check, marked OK, warning or failure. Every warning and failure carries the fix in words a human can act on.
  - **Binary:** its path and version, whether it is on PATH, and whether the PATH copy is the same binary.
  - **Broker resolution:** which broker it picked and how; ambiguity (several files) is a failure.
  - **Broker file:** it exists, has a safe mode (skipped on Windows), a pin and a credential.
  - **Live check:** the broker answers at the pinned key, with the account's state (active, pending, retired, unknown) and the broker's version compared with this binary's.
  - **Wake directory:** usable, and the socket path within the OS limit.
  - **MCP registration:**
    - present at user scope;
    - its command points to an existing binary, the same version as this one;
    - its URL is https and matches the resolved broker;
    - no duplicate `agent-bus` servers at other scopes or from the plugin.
  - **Stop hook:**
    - present, pointing to an existing binary;
    - not duplicated by both setup and the plugin.
  - **Skills:** installed; their version stamp matches the binary, or they are a developer symlink, reported as such; the hostmaster skill is present when the file marks a hostmaster.
  - **Sandbox:** when the Claude Code settings show the Bash sandbox in a configuration that blocks the wake socket, a warning naming the setting to change. This applies only if the investigation (Scope item 8) finds such a configuration.
- **Exit status.** It exits 0 when nothing failed (warnings allowed) and nonzero otherwise.
- **Unreachable broker.** When the broker can't be reached, the live check fails with the reason, and every offline check still runs.

### Plugin

- **Install.** When a person adds this repository as a plugin marketplace and installs the `agent-bus` plugin, Claude Code must get the MCP server, the Stop hook and both skills.
- **Launcher.** The plugin must start the MCP server and the hook through a launcher script.
  - The launcher finds the `agent-bus` binary on PATH, then in the default install directory of `install.sh`, then in the other usual per-user and system locations.
  - It must replace itself with the binary (exec), so the shim stays a direct child of Claude Code for the Stop hook's ancestry lookup.
  - **Windows.** The plugin has no Windows launcher. Its docs say it is for Linux and macOS, and that Windows users use `agent-bus setup` (which works on Windows).
  - When it finds no binary, the MCP server must fail with a message that says how to install it, and the hook must fail open (no output, exit 0).
- **Broker.** The plugin's MCP server passes no URL. It relies on the default-broker rules or on `AGENT_BUS_URL`, and the plugin's docs say so.
- **Same skills.** The plugin's skills must have the same content as the binary's embedded skills at the same commit. A test or CI check must enforce it.
- **Hostmaster skill.** The plugin carries both skills. The hostmaster skill already says it applies only when the admin tools are present.
- **Version.** The plugin's version follows the repository's release version.

### Sandbox investigation

- **Finding out.** Check whether `agent-bus wait`, started by Claude Code's Bash tool with the sandbox on, can connect to the shim's wake socket. If it can't, find out which setting allows it.
- **Docs.** The result is written in the README. A blocking case is also checked by `doctor` as above. When the sandbox doesn't block it, the README says so and `doctor` has no sandbox check.

## Rules & Constraints

- **Human-only commands.** `setup` and `setup --remove` are terminal-gated and need a typed yes. Agents must never run `setup`, `pin`, `unpin`, `register`, `claim` or `admin`. Agents may run `doctor` and `status` and pass the results on. They should not run `install-skills` unless the human asks.
- **Secrets.** No secret (credential, token, claim or invite code) appears in output, logs, backups that setup writes beyond what the original file already held, or the plugin. The fingerprint is public.
- **Explicit, minimal edits.** `setup` edits only the agent-bus entries in Claude Code's files. Everything else in them is kept, and the settings file is backed up before setup changes it. A setup file it can't parse is never rewritten.
- **One source for skills.** `skills/*/SKILL.md` stay the single source. The binary embeds them and the plugin reuses them, with no hand-kept copies. Developer symlinks keep working.
- **Same version everywhere.** A release binary, `just version` and the Nix build all report the same version on a release commit.
- **Wrappers must exec.** The plugin launcher execs the binary, as the README already requires of any wrapper.
- **Platforms.** `setup`, `setup --remove`, `install-skills` and `doctor` work on Linux, macOS and Windows. `GOOS=windows go vet ./...` stays clean, and Unix/Windows differences stay in `internal/platform` (or per-OS files where that's the convention).
- **Docs in the same commit.** Behaviour changes update the README, both `SKILL.md` files, the usage text and `CLAUDE.md` together, per the `CLAUDE.md` check list.
- **Open source hygiene.** Install scripts, the plugin and docs use placeholders (`broker-host`) and no personal paths.

## Edge Cases

| Scenario | Expected behaviour |
|---|---|
| `setup` run without a terminal (by an agent) | Refused, as `register` is. |
| `setup` with no broker file | Refused. The message says to run the hostmaster's invite command or `register`. |
| `setup` with two broker files and no `--broker` | Refused, listing both URLs. |
| `setup` with a pending account | Proceeds. The doctor report shows "pending: wait for the hostmaster's approval". |
| `setup` run again after an upgrade moved the binary | The MCP registration and the hook are updated to the new path, with no duplicates. The skills are rewritten with the new version stamp. |
| `~/.claude/settings.json` doesn't exist | Created with just the hook. |
| `~/.claude/settings.json` is invalid JSON | Not touched. The hook step fails with the manual snippet, and the other steps still run. |
| The settings file already has a hand-written `agent-bus hook stop` entry | Recognised as the agent-bus hook and updated in place, not duplicated. |
| `~/.claude/skills/agent-bus` is a symlink into a clone | Left alone. `install-skills`/`setup` say so, and `doctor` reports a developer link. |
| The plugin and `setup` are both installed | `setup` warns and asks first. `doctor` warns that the MCP server and hook are duplicated. |
| A plugin user registers on a second broker | New sessions get tools that refuse, listing both URLs. Running sessions are unaffected. `doctor` fails on the ambiguity. The fix is to set `AGENT_BUS_URL` (in the shell, or in the Claude Code settings `env`, which `doctor` also reads) or remove a file. |
| A stale single broker file (old LAN IP) | The shim uses it and its tools show a connection error naming the URL. `doctor`'s live check fails and names the URL. |
| `AGENT_BUS_URL` set and one broker file for another URL | The env wins. `doctor` shows the env as the source. |
| The plugin installed on Windows | The launcher can't run, so the MCP server fails to start. The README says the plugin is Linux/macOS only and points Windows users to `setup`. |
| The plugin launcher finds no binary | The MCP server fails to start with an install message. The hook prints nothing and exits 0. |
| `install.sh` on an unsupported platform (for example FreeBSD) | Stops, listing the supported platforms. |
| `install.sh` while a shim is running | The binary is replaced by rename. The running shim keeps the old binary until restarted, and `doctor` then shows a version mismatch until the restart. |
| `install.sh` download interrupted | Nothing is installed, and the old binary is kept. |
| `doctor` with the broker down | The live check fails with the reason, and the offline checks still report. Exit nonzero. |
| `doctor` run by an agent in the sandbox | Works, read-only. If the network is blocked there, the live check fails and says it may be the sandbox. |
| A broker older than this binary | `doctor` shows both versions as a warning, not a failure, since capability negotiation handles the mismatch. |
| `setup --remove` when the plugin, not setup, installed things | It removes only its own entries, and says the plugin is managed through `/plugin`. |
| The release tag is pushed but the CI build fails on one target | No release is published. The human fixes it and re-runs the workflow. |

## Open Questions

| Question | Answer |
|---|---|
| What does this build on, given that onboarding (PR #3) isn't merged? | Rebase onto onboarding. Done: `setup-tooling` was fast-forwarded to 46e6643 before this spec. |
| Does `setup`, the plugin, or both ship? | Both, from one source. The binary embeds the skills, and `setup` writes MCP, hook and skills into the user config. The repo also ships a plugin with the same files. `doctor` warns when both are installed. |
| How far does `setup` go? | Client config only. It never enrolls, and it refuses with the next command when the broker file isn't ready. |
| Which install channels? | `install.sh` (Linux and macOS) and `install.ps1` (Windows), over GitHub releases. No Homebrew and no `go install`. |
| Which commands default to the single broker file? | `status`, `doctor`, `setup`, `shim`, `admin` and `invite`. `pin`, `unpin`, `register` and `claim` stay explicit. Several files means a refusal listing them. Chosen from a 14-row scenario table. |
| How does the plugin find the binary? | A launcher script that searches PATH and the usual install directories, then execs the binary. |
| Can `setup` be undone? | Yes: `setup --remove`. It removes only what setup installs, and the broker files and binary stay. |
| Who may run `doctor`? | Anyone, read-only, no terminal. |
| Does the plugin support Windows? | No. At review the user first asked for a Windows launcher, then in Phase 2 (once the architect showed a plugin can't carry one launcher for both OSes) chose a Unix-only plugin. Windows users use `setup`. |
| Should `setup` require an active account? | No, confirmed at review. Pending accounts may finish setup, and `doctor` reports the pending state. |
| Is the binary signed? | No, confirmed at review. No signing or notarisation. The checksums come over HTTPS. `curl` downloads on macOS get no quarantine flag, so Gatekeeper doesn't block them. |

## Git Baseline

Recorded at the start of Phase 1. Do not update later.

- **Branch:** setup-tooling
- **HEAD:** 46e6643f5969f7b699231040a15862b725e2b874, after the user chose to fast-forward from d6e1367 (main) onto `onboarding` (PR #3) at the start of this phase.
- **Upstream:** none. `onboarding` tracks `origin/onboarding` at the same commit.
- **Sync state:** no upstream
- **Working tree:** clean

## Analyst Checklist

- [x] Goal is tied to a specific user need
- [x] Scope boundaries are explicit: what's in and what's out
- [x] All ambiguities resolved: no open questions remain (approved 2026-12-04)
- [x] Behaviour is declarative, not prescriptive
- [x] Edge cases are identified and handled
- [x] Non-goals prevent scope creep
