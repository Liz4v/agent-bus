# Architect: Setup tooling (P9)

> Revision 1 (2026-12-04): Liz chose a Unix-only plugin (D3; D5 dropped) and confirmed exec-form hooks (D6).
> Critic round 1 (2026-12-04): the plugin's Stop hook is shell form (D3, B1); setup gates its exec-form hook on Claude Code ≥ 2.1.139 (D6, B2); further fixes in D1, D2, D9, D13, D14, D18, D20. See CriticReview.md.
> Critic round 3 (2026-12-04): doctor's environment is injected (D15, W1); Analyst/Delta record doctor's settings-`env` broker source (W2); D15 Live row and Step 18 clarified. See CriticReview.md.
> Critic round 2 (2026-12-04): `installed_plugins.json` v2 layout (D13, B1); doctor's broker source includes the Claude Code settings `env` (D15, W1); doctor under the Bash sandbox's `TMPDIR` (D15, W2); the Windows manual MCP command (D9, W4); further fixes in D14, D16, D18, D20, the API contract, dependencies and risks. See CriticReview.md.

> Phase 2: design decisions. Approved before coding begins.
> The implementation checklist is in tasks.md.

## Approach

Six pieces fit the existing shape of the repo: one binary with hand-rolled dispatch in `cmd/agent-bus/main.go`, thin `internal/*` packages with injected I/O, and docs that restate behaviour.

1. **Default broker** lives in `internal/brokerfile` (`List`, `Resolve`). The commands that may default (`status`, `doctor`, `setup`, `shim`, `admin`, `invite`) call `Resolve` in `main.go` before they do anything else. The trust commands (`pin`, `unpin`, `register`, `claim`) keep today's explicit check.
2. **Claude Code's files** get one new package, `internal/claudecfg`. It is the only code that knows where Claude Code keeps things and how they are shaped:
   - the config dir, user settings, `~/.claude.json` and the skills dir;
   - Stop-hook entries in a settings file;
   - MCP registrations;
   - installed plugins;
   - sandbox settings;
   - installed skills;
   - the `claude` CLI.

   It does pure parsing and editing on bytes, plus small file writers. `setup`, `doctor` and `install-skills` all build on it.
3. **`doctor`** is a new read-only package, `internal/doctor`. It holds a list of checks, each giving OK, WARN or FAIL plus a fix, a printer and an exit code. Everything it touches is injected, as in `enroll.Env` and `hook.Env`.
4. **`setup` and `setup --remove`** go into `internal/enroll` (`setup.go`), next to `register` and `admin`. They are human-only terminal flows and reuse `requireTTY`, `prompt` and `confirm`. `main.go` runs `doctor` after a successful or partial `setup`, so `enroll` doesn't import `doctor`.
5. **Skills are embedded** by a new Go package at `skills/` (`skills/skills.go`, `//go:embed */SKILL.md`). `go:embed` can't reach `..`, so the package must sit next to the files. `skills/*/SKILL.md` stay the single source.
6. **The plugin** is the repository root itself, listed once in `.claude-plugin/marketplace.json` as `agent-bus`. It is for **Linux and macOS only**; Windows users run `agent-bus setup` (decided by Liz in Phase 2).

   The entry has `source: "./"` and inline `mcpServers` and `hooks`. There is no `plugin.json` and no root `.mcp.json` or `hooks/hooks.json`. The plugin's skills are the repo's `skills/` directory, so they are *the same files* the binary embeds. The POSIX launcher lives in `plugin/` (not `bin/`, see D7).
7. **Releases** come from a new tag-triggered workflow, `.github/workflows/release.yml`, built with the existing `just` cross-build recipes plus three new ones. `tools/release` also writes the plugin version into `marketplace.json` in the release commit. `install.sh` and `install.ps1` are at the repo root and are also attached to each release.

### Design decisions

**D1. How a default is resolved.**

`brokerfile.Resolve(dir, flagURL, envURL string) (Resolved, error)` applies this precedence:

1. A non-blank `flagURL` gives `Source = "flag"`.
2. A non-blank `envURL` gives `"env"`.
3. Otherwise the broker files in `<dir>/brokers/*.json` decide. Names starting with `.` are skipped, because they are the temp files `Save` and `CheckWritable` write.
   - With exactly one file, its `url` field, normalised, gives `"default"`.
   - With none, the result is `*NoBrokerError`.
   - With several, the result is `*SeveralBrokersError{URLs}`, sorted.

More details:

- `Resolve` doesn't validate explicit URLs. `NormalizeURL` and `CheckSetup` keep today's `http://` and bad-URL messages.
- A file whose `url` is empty or invalid makes the default fail. The error names the path, because a filename can't be turned back into a URL.
- A file whose name isn't `PathFor(url)` (hand-copied or renamed) also makes the default fail, naming the path and the URL. Otherwise `Load(dir, url)` would look for another file and report "not set up", which misleads.
- The same goes for a `brokers/` directory that exists but can't be read. A missing `brokers/` directory is `*NoBrokerError`.
- Reading the URL of a file with a loose mode is allowed. `Load` still refuses that file later, so the mode problem is reported where it is today.
- Each of `status`, `admin`, `invite` and `setup` prints one line to **stderr** when the source is `default`: `agent-bus: using broker https://… (the only broker set up here)`. It goes to stderr so that `invite`'s stdout stays a clean command. `doctor` shows the source in its report.
- The flags' default changes from `os.Getenv("AGENT_BUS_URL")` to `""`, so `Resolve` can tell flag from env. The behaviour is the same as before.

**D2. The shim with no explicit URL.**

`main.go` resolves the broker first, then:

- With a URL, it calls the existing `shim.CheckSetup(url, dir)`.
- On a `Resolve` error, it maps the error through the new `shim.ResolveSetupError(err) *SetupError`, which has three texts:
  - none: not set up on this computer; a person runs the hostmaster's invite command or `agent-bus register --broker … --name NAME`;
  - several: list the URLs; a person adds `--broker` to this session's MCP configuration (or, for the plugin, sets `AGENT_BUS_URL` in the shell or in the `env` block of the Claude Code settings), or removes the broker file they no longer use;
  - any other error (a broker file with a bad `url` or a misnamed file, an unreadable `brokers/` directory): the error text, which names the path, plus "a person can run `agent-bus doctor` in a terminal". No error may reach the shim unmapped.

`setupTail` gains: "A person can run `agent-bus doctor` in a terminal to see what is missing." Agents may run `doctor` too (see the skill).

**D3. Plugin layout: one Unix-only marketplace entry over the repo root.**

Claude Code spawns a stdio MCP server with no shell and uses one config for all OSes. No single `command` runs a launcher on both platforms (`sh` isn't on PATH on Windows, and a `.cmd` file needs `cmd /c`, which doesn't exist on Unix). Liz chose a Unix-only plugin in Phase 2: Windows users use `agent-bus setup`, which works on Windows.

| Entry | MCP server `agent-bus` | Stop hook (shell form, no `args`; critic round 1, B1) |
|---|---|---|
| `agent-bus` | `command: "sh"`, `args: ["${CLAUDE_PLUGIN_ROOT}/plugin/agent-bus-launch", "shim"]` | `command: "sh \"${CLAUDE_PLUGIN_ROOT}/plugin/agent-bus-launch\" hook stop"`, `timeout: 10` |

The entry's shape, exactly (the entry `hooks` must be an inline object that maps event names to matcher arrays; a file path or an array there passes `claude plugin validate` but fails when the plugin loads):

```json
"mcpServers": { "agent-bus": { "command": "sh", "args": ["${CLAUDE_PLUGIN_ROOT}/plugin/agent-bus-launch", "shim"] } },
"hooks": { "Stop": [ { "hooks": [ { "type": "command", "command": "sh \"${CLAUDE_PLUGIN_ROOT}/plugin/agent-bus-launch\" hook stop", "timeout": 10 } ] } ] }
```

**Why the plugin's hook is shell form, unlike setup's (B1).** Exec-form hooks (`args`) arrived in Claude Code 2.1.139. An older Claude Code ignores `args` and runs `command` through a shell, so an exec-form `command: "sh"` would start a bare `sh` that reads the hook's JSON input from stdin *as a script*. A `$(…)` inside a JSON string (the last assistant message can carry peer-influenced text) would then run. The shell form above works on every version: the quoted path stays one word, and `claude plugin validate` only warns about an *unquoted* `${CLAUDE_PLUGIN_ROOT}`. The shell runs `sh`, which execs the launcher's binary; the hook already finds the shim through the PPID index or, when a shell sits in between, through process ancestry. The MCP server keeps `args`, which every version honours for MCP servers.

How the pieces behave:

- **`sh` runs the POSIX launcher.** It doesn't execute the script directly, so the script doesn't depend on the cache copy keeping the exec bit.
- **Process tree.** The launcher `exec`s the binary, so the shim stays a direct child of Claude Code and the Stop hook's existing PPID-index lookup works unchanged. No shim or hook change is needed for the plugin.
- **No manifest.** With no `plugin.json`, the entry *is* the manifest, which the plugin manifest reference allows ("No `plugin.json`: the entry is the manifest").
- **Skills.** The entry picks up the default `skills/` scan, so plugin users get both skills from the same files the binary embeds.
- **Why the repo root is the plugin root, and not a `plugin/` subdirectory with symlinked skills.**
  - A marketplace added from a local path skips symlinks that leave the plugin directory, so a developer testing from a clone would get no skills.
  - Using the root needs no symlinks and no copies at all, so "same skills" holds by construction.
- **The cost of using the root.**
  - The cache copy holds the whole source tree, which is a few MB.
  - `claude plugin validate` warns about the root `CLAUDE.md`. The root file isn't loaded as plugin context, so the warning is harmless.
  - No root `.mcp.json` and no `hooks/hooks.json` may ever be added, because a root `.mcp.json` would also register a project-scope server for developers working in the clone. The marketplace test enforces this.
- **Windows.** If someone installs the plugin on Windows anyway, `sh` isn't found and the MCP server fails to start; the hook fails too. The README's plugin section says Linux/macOS only and points Windows users to `setup`. `doctor` on Windows reports an installed plugin as a WARN with that fix.
- **Names.** The plugin id is `agent-bus@agent-bus`. The MCP tools appear as `mcp__plugin_agent-bus_agent-bus__<tool>`, and the skill text gets updated to match.
- **Version.** The entry's `version` follows D11.

**D4. Exec in the POSIX launcher.**

`plugin/agent-bus-launch` is a POSIX `sh` script. It takes the binary from the first of these that exists:

1. `$AGENT_BUS_BIN` (an override);
2. `command -v agent-bus`;
3. `$HOME/.local/bin/agent-bus` (the `install.sh` default);
4. `$HOME/bin/agent-bus`;
5. `$HOME/go/bin/agent-bus`;
6. `/opt/homebrew/bin/agent-bus`;
7. `/usr/local/bin/agent-bus`;
8. `/usr/bin/agent-bus`.

A candidate must be an executable regular file. The launcher then runs `exec "$bin" "$@"`. Its `--which` argument prints the chosen path and exits 0, or exits 1 when it finds nothing. `doctor` uses it.

When no binary is found:

- for `hook …` it exits 0 silently;
- otherwise it prints to stderr how to install (the `install.sh` one-liner, then `agent-bus register …`) and exits 1, so the MCP server fails to start with that message.

**D5. Dropped in revision 1.** The Windows launcher, `AGENT_BUS_LAUNCHER`, the shim's grandparent index file and the move of the parent-PID lookup into `internal/platform` are gone with the Windows plugin. Nothing else needed `ParentPID`: doctor doesn't walk processes, and the hook keeps its own per-OS `parent_*.go`. The shim and the Stop hook are unchanged apart from D2.

**D6. The Stop hook that `setup` writes is exec form.**

`{"type": "command", "command": "<abs exe>", "args": ["hook", "stop"], "timeout": 10}`

- Exec form needs no quoting and no particular shell: it works whether Claude Code uses `sh`, Git Bash or PowerShell, and with paths that contain spaces.
- On Windows the path is a real `.exe`, which exec form requires.
- `setup` recognises an existing agent-bus Stop handler in either of two forms:
  - exec form: the `command` base name is `agent-bus` or `agent-bus.exe` (any directory) and `args` is `["hook", "stop"]`;
  - shell form: `command` matches ``(^|[\s/\\'"])agent-bus(\.exe)?['"]?\s+hook\s+stop(\s|$)``.

  The first match is replaced in place by the new handler. Further agent-bus handlers are removed, and a matcher group left with no handlers is removed too. When no handler is found, a new group `{"hooks": [handler]}` is appended to `hooks.Stop`.
- **Minimum Claude Code version (critic round 1, B2).** Exec form (`args`) was added in Claude Code **2.1.139** (changelog: "Added hook `args: string[]` field (exec form)"). An older Claude Code ignores `args` and runs `<abs exe>` with no arguments: usage on stderr and **exit 2**, which for a Stop hook *blocks the stop* and feeds the usage text back to Claude, on every stop. So:
  - `setup` runs `claude --version` through the located CLI (5 s timeout) and parses `X.Y.Z`. Below 2.1.139 the hook step fails (it joins `PartialError`) with the fix "update Claude Code to 2.1.139 or later, then run `agent-bus setup` again"; the skills and MCP steps still run. An existing agent-bus hook is left as it is in that case.
  - When the version can't be read (no CLI, or unparseable output), setup writes the hook and prints one line: "the Stop hook needs Claude Code 2.1.139 or later".
  - `doctor` runs `claude --version` the same way. Below 2.1.139 with an exec-form agent-bus hook in the user settings, the Stop hook check FAILs with the same fix. An unknown version adds nothing.
  - The README states the minimum version next to the hook.

**D7. No `bin/` in the plugin.** A plugin's top-level `bin/` is put on the Bash tool's PATH, and claude.ai org sync rejects plugins that have one. The launcher sits in `plugin/`.

**D8. How `setup` edits JSON.**

- **Ordered edit.** `claudecfg` decodes the top-level object of `settings.json` into an ordered list of key/raw-value pairs (`json.RawMessage`). Only the `hooks` value is re-encoded, and inside it only `Stop`. The result is pretty-printed with 2-space indentation. Key order and every untouched value are kept, apart from whitespace. Numbers stay as raw text.
- **No change, no write.** When the new bytes equal the old, nothing is written. That keeps setup idempotent and avoids backups that hold nothing new.
- **Backup.** Before the first write in a run, the original is copied to `settings.json.agent-bus-backup-YYYYMMDD-HHMMSS` with mode 0600, and never overwritten.
- **Atomic write.** The new file is written to a temp file in the target's directory and renamed over it, with the original file's mode kept.
- **Symlinks.** A `settings.json` that is a symlink is resolved, and the write goes to its target. Dotfile managers keep it that way. A target that can't be written (a read-only Nix store, say) is reported with the manual snippet.
- **A file that doesn't exist** is created as `{"hooks": {"Stop": [...]}}` with mode 0600.
- **Invalid JSON** (including a top level that isn't an object) makes setup refuse to change the file. It prints the problem and the snippet, the other steps still run, and setup exits nonzero.

**D9. MCP registration goes through the `claude` CLI; reads go straight to the files.**

`~/.claude.json` is rewritten all the time by running sessions, so `setup` writes only through the CLI:

1. When a user-scope `agent-bus` exists and differs from the wanted entry, `claude mcp remove agent-bus --scope user` removes it.
2. Then `claude mcp add-json --scope user agent-bus '<json>'` adds the new one.
3. When the user-scope entry already equals the wanted entry, no CLI call is made (idempotence).

The JSON is `{"type": "stdio", "command": "<abs exe>", "args": ["shim", "--broker", "<url>"]}`, plus the old entry's `env` without `AGENT_BUS_URL`.

The CLI is found with `exec.LookPath("claude")`, then `~/.local/bin/claude` and `~/.claude/local/claude` (with `.exe` on Windows). Without one, setup prints the exact manual command, finishes the hook and skills, and exits 1.

On Windows only a real `claude.exe` is run. A `claude.cmd` (an npm install) would run through `cmd.exe`, whose parsing mangles the quotes of the JSON argument, so setup treats it as "no usable CLI": it prints the manual command and exits 1 (critic round 1, W3).

**The printed manual command carries no JSON** (critic round 2, W4). It is the `claude mcp add --scope user agent-bus -- <exe> shim --broker <url>` form the README already documents, quoted for the OS setup runs on: POSIX single quotes on Linux and macOS (the `shellQuote` rules), PowerShell quoting on Windows (the `psQuote` rules; a path needs no `&` here because it is an argument, not the command). A JSON argument would hit the same quote-mangling by Windows PowerShell 5.1 and `cmd.exe` that W3 avoids. When the old user-scope entry had `env` entries other than `AGENT_BUS_URL`, setup lists their *names* (never values) and says to re-add them with `-e NAME=VALUE`.

`doctor` and setup's plan read MCP registrations directly. The places they look:

- user scope: top-level `mcpServers` in `~/.claude.json`, or `$CLAUDE_CONFIG_DIR/.claude.json` when that variable is set;
- local scope: `projects[<cwd>].mcpServers` in the same file;
- project scope: `<cwd>/.mcp.json`.

An entry counts as agent-bus when it is named `agent-bus`, or when its command's base name is `agent-bus(.exe)` and its first argument is `shim`.

**D10. The binary path that setup writes.**

It starts from `os.Executable()`, with symlinks resolved.

- When `exec.LookPath("agent-bus")` resolves to the same file (`os.SameFile`), setup writes the absolute PATH entry instead, such as `~/.local/bin/agent-bus` or a Nix profile link. That path survives upgrades that move the real file.
- On Windows, setup writes forward slashes, as the README already advises.

**D11. Plugin version.**

- Each `marketplace.json` entry carries `"version": "X.Y.Z"`, the last release. `plugin.json` doesn't exist, so the entry is the only version source.
- `tools/release` rewrites every entry's `"version"` to the new `X.Y.Z` in the release commit. It uses a targeted regex replace of `"version": "<semver>"`, which must match exactly once per plugin entry. It leaves the value alone in the `+dev` commit, so main keeps advertising the last release.
- A Go test checks the invariant:
  - when `VERSION` has no `+dev`, every entry's version equals `VERSION`;
  - otherwise it is a valid `X.Y.Z` no greater than the `VERSION` base.
- The initial value is `0.1.0`, the current release.
- Users who want the files of a release add the marketplace as `Liz4v/agent-bus#vX.Y.Z`, as the README documents.

**D12. Skills: the version stamp and foreign directories.**

- **Writing.** `install-skills` writes `<skills>/<name>/SKILL.md` (atomically) and `<skills>/<name>/.agent-bus-skill.json` = `{"installed_by": "agent-bus", "version": "<build version>"}`. `<skills>` is `$CLAUDE_CONFIG_DIR/skills`, or `~/.claude/skills`.
- **Ownership.** A directory is "ours" when that marker exists. Anything else is left alone and reported:
  - a symlink is reported as a "developer link → `<target>`";
  - a directory without the marker, or a file, is reported as "foreign".

  The command still succeeds for the other skill.
- **Removing.** `setup --remove` deletes only "ours" directories.
- **Doctor's view.**
  - The stamp equals the binary version: OK.
  - The stamp differs: WARN (`agent-bus install-skills` or `setup`).
  - A developer link: OK, reported as such.
  - Foreign: WARN.
  - Missing: WARN, or OK when the plugin is installed and enabled, because the plugin carries the skills.
  - The hostmaster skill missing while the broker file marks a hostmaster: WARN.

**D13. Detecting the plugin.**

`claudecfg.Plugins` reads `<plugins root>/installed_plugins.json`. The root is `$CLAUDE_CODE_PLUGIN_CACHE_DIR`, or `<config dir>/plugins`.

- **The layout** (critic round 2, B1). The current file is version 2: `{"version": 2, "plugins": {"<name>@<marketplace>": [ {"scope": …, "installPath": …, "version": …, "projectPath": …, "installedAt": …, …}, … ]}}`, with an **array** of install records per id, one per scope or project. The parse reads that shape first. It also accepts a single record object in place of the array (the older layout). Each record gives `scope`, `installPath`, `version` and `projectPath` where present.
- The parse is lenient beyond that: ids are matched by `^agent-bus@`, unknown keys are ignored, and a file it can't map to either shape is "unknown" (below), never an error.
- **Which installs count:**
  - user scope;
  - a project or local scope whose `projectPath` equals the cwd.
- **Enabled.** Whether the plugin is enabled comes from `enabledPlugins[id]` in user settings, then the cwd's `.claude/settings.json` and `.claude/settings.local.json`, with the later file winning. When none of them sets it, the plugin counts as enabled, because `defaultEnabled` is true.
- **Where the local settings file is (critic round 1, W6).** Since Claude Code 2.1.211, inside a git repository `.claude/settings.local.json` lives at the repository root, not the starting directory. `claudecfg` therefore reads the project files at the cwd and, when a parent holds `.git`, also the local file at that root (the root's value wins). The report names the directory it checked. Managed settings aren't read; a managed `enabledPlugins` value can make the verdict wrong, which the WARN wording allows for ("as far as the user and project settings show").
- **An unrecognised format** is reported as "plugin state unknown" (WARN), never as a failure. `setup` treats "unknown" like "installed": it prints that it couldn't tell whether the plugin is installed and asks the same "Continue anyway?" (D16 step 4), so a format change never hides a clash silently.
- **`.git`** may be a directory or a file (a worktree); either marks the repository root for the local settings file.

**D14. Sandbox: what the investigation found and what doctor checks.**

From the current Claude Code docs (`settings-reference`, `sandboxing`, fetched 2026-12-04):

- The Bash sandbox is off by default (`sandbox.enabled`).
- **macOS.** When the sandbox is on, Seatbelt blocks every Unix socket unless:
  - the path is listed in `sandbox.network.allowUnixSockets` (macOS only), or
  - `sandbox.network.allowAllUnixSockets` is `true`.
- **Linux and WSL2.** The seccomp filter blocks `socket(AF_UNIX)` when the filter is installed, and `allowAllUnixSockets: true` is the only allowance. `allowUnixSockets` is ignored there.
- **Excluded commands.** Commands matching `sandbox.excludedCommands` run unsandboxed, after the normal permission prompt.

So with the sandbox on, `agent-bus wait` (run by the Bash tool, `run_in_background` included) **can't connect to the wake socket** by default on macOS, nor on Linux and WSL2 when seccomp is present. The investigation therefore finds a blocking configuration, and doctor gets a sandbox check.

`doctor` merges `sandbox` from the user settings, the cwd's project settings and its local settings (found as in D13). The check is skipped on Windows, which has no Bash sandbox. The keys are `sandbox.enabled`, `sandbox.excludedCommands`, and `sandbox.network.allowUnixSockets` / `sandbox.network.allowAllUnixSockets` (under `network`). When `enabled` is true and none of these holds, doctor reports a WARN:

- `network.allowAllUnixSockets` is `true`;
- on macOS, a `network.allowUnixSockets` entry is the wake directory or one of its parents, compared by whole path components after expanding `~`, and matched against both the directory as written and its symlink-resolved form (`$TMPDIR` under `/var/folders` is really `/private/var/folders`);
- an `excludedCommands` entry matches the wait command, `<exe> wait --socket *`. Entries use the `Bash(...)` rule syntax and match the text of the whole call: a pattern without a wildcard is exact, and a trailing ` *` matches any arguments.

The WARN names the exact fixes, in order of preference:

1. `"excludedCommands": ["<exe> wait --socket *"]`, with `<exe>` quoted the way `wake_command` quotes it;
2. on macOS, `"allowUnixSockets": ["<wake dir>"]`, with the symlink-resolved directory;
3. `"allowAllUnixSockets": true`, which also opens other sockets.

The WARN says to put the entry in the **user** settings (`~/.claude/settings.json`): when an administrator requires the sandbox, Claude Code ignores `excludedCommands` from the project and local files (sandboxing docs). `excludedCommands` still applies when `allowUnsandboxedCommands` is `false` (same docs). `<exe>` is this binary's `os.Executable()`, the value the shim's `wake_command` prints; where that path changes with every upgrade (a Nix store path), the entry has to follow it, and the WARN says so when the path lies under `/nix/store/`.

On Linux the WARN says "blocks the wake socket if the seccomp filter is installed (`/sandbox` → Dependencies)". The settings alone can't tell whether it is installed.

The empirical confirmation on a real sandbox is a human verification step. The docs-based finding is what the README states.

**D15. Doctor's checks and their severity.**

| Area | OK | WARN | FAIL |
|---|---|---|---|
| Binary | path and version; on PATH as the same file | not on PATH (with the PATH line to add); a different `agent-bus` first on PATH (both versions shown) | — |
| Broker resolution | URL and source (flag, env, Claude Code settings `env`, default) | — | none, several (listing them) |
| Broker file | exists, mode safe (skipped on Windows), pinned (fingerprint shown), credential present (never shown) | the hostmaster hint differs from the live state (`agent-bus status` refreshes it) | missing, loose mode, unparseable, no pin, no credential |
| Live | the broker answers at the pin; account `active`; the broker version equals this binary's (`protocol.SameBuild`) | `pending` ("wait for the hostmaster's approval"; no version compare, because the broker reports its version only to active accounts); the versions differ (both shown; negotiation handles it); a dev or dirty build; an active account whose broker reports no version (a broker older than v0.1.0) | unreachable (reason, plus a sandbox hint when `CLAUDECODE` is set); pin mismatch; 401 credential unknown; `rejected`, `expired` or `removed` |
| Wake | the dir would be usable (exists and trusted, or can be created) and the socket path fits | the Bash-sandbox case below | an untrusted dir; a path over the limit (with the fix: a shorter `TMPDIR`/`XDG_RUNTIME_DIR`) |
| MCP | user-scope registration (or the plugin) present; command exists; same version; URL https and equal to the resolved broker (or no URL, which relies on the default) | registered both by setup and by the plugin; other-scope duplicates; a different version; the URL differs from the resolved broker | none at all; the command missing; the URL `http://` |
| Stop hook | present (settings or plugin); command exists | missing; duplicated (setup plus plugin, or two settings entries) | a settings hook whose binary is missing; an exec-form agent-bus hook with `claude --version` below 2.1.139 (D6) |
| Plugin | installed and enabled: `--which` shows the binary it will start | the state can't be read; the launcher finds no binary; installed on Windows (Unix-only plugin: use `setup`) | — |
| Skills | see D12 | see D12 | — |
| Sandbox | off, or allowed | blocks the wake (D14) | — |

- **Broker source from the Claude Code settings** (critic round 2, W1). The README tells plugin users with several brokers to set `AGENT_BUS_URL` in the `env` block of the Claude Code settings, which reaches the plugin's shim but not a terminal. So doctor resolves `flag → process env → settings env → default`: when its own environment has no `AGENT_BUS_URL`, it reads `env.AGENT_BUS_URL` from the merged user, project and local settings (found as in D13, later file wins) and uses it with the source "Claude Code settings env (<path>)". This applies to doctor only; `setup` and the other commands keep D1 (setup writes `--broker` explicitly anyway).
- **Doctor run inside the Bash sandbox** (critic round 2, W2). With filesystem isolation on, Claude Code sets `$TMPDIR` to a sandbox directory for sandboxed commands (sandboxing docs), so an agent's `doctor` can compute a different wake directory than the shim's. When `CLAUDECODE` is set and the wake directory comes from `TMPDIR` (no `XDG_RUNTIME_DIR`), the wake check's FAILs become WARNs ending "this process may not see the shim's temp directory; run `agent-bus doctor` in a terminal to be sure", and the sandbox check's macOS `allowUnixSockets` fix carries the same caveat.
- **The environment is injected** (critic round 3, W1). Doctor reads `CLAUDECODE`, `XDG_RUNTIME_DIR` and the temp dir (`TMPDIR`) only through its `Env` (a `Getenv` func plus the `RuntimeDir`/`TempDir` fields, as in `hook.Env`), never `os.Getenv` directly; an empty value counts as unset. This repo's tests are routinely run from Claude Code's Bash tool, where `CLAUDECODE=1` is inherited, and the W2 downgrade and the sandbox hint must not depend on that.
- **Exit code.** It is 1 if any check FAILs, else 0. Exit 2 means a usage error.
- **Output.** There is one line per check, `OK  `, `WARN` or `FAIL`, then `area: message`. Under a WARN or FAIL comes an indented `fix: …`. The last line is a summary.
- **Secrets.** Doctor never prints a credential, token or code. It never writes anything: it doesn't refresh the broker file the way `status` does, and it creates no wake directory.
- **Other binaries.** It runs another `agent-bus` binary (`<path> version`), the launcher (`--which`) or the `claude` CLI (`claude --version`, D6) with a 5 s timeout, and runs nothing else.

**D16. `setup` flow** (`enroll.Env.Setup(ctx, rawURL, envURL)`; `main.go` passes the flag and the env):

1. Run `requireTTY("setup")`, then `Resolve`. Print the default-source note.
2. `Load` the broker file. Refuse, changing nothing, when:
   - it is missing: give the invite or `register` command;
   - it is unusable: say why;
   - it has no pin: give the `pin` command;
   - it has no credential: give the `register` command.

   A pending account passes.
3. Build the plan by reading:
   - the user-scope MCP entry, and those at other scopes;
   - the settings file and its hook state;
   - the skills' state.
4. If the plugin is installed, or its state is unknown (D13): warn about the clash (or say the state couldn't be read), and `confirm("Continue anyway?")`. On no, print `/plugin uninstall agent-bus@agent-bus` (or `claude plugin uninstall …`) and return `ErrDeclined`.
5. Print the plan:
   - MCP: add, or replace (old command shown);
   - other-scope `agent-bus` entries, reported only;
   - the settings path and the hook change (add, update or none) and backup;
   - the skills to write, skip or leave.

   Then `confirm`. Anything but yes changes nothing.
6. Apply the steps in this order: skills, hook, then MCP. Each step's failure is collected and doesn't stop the others. Setup returns `*PartialError` listing the failed steps with their manual fixes.
7. `main.go` then:
   - runs `doctor` (same broker flags) exactly when `Setup` returned nil or a `*PartialError`; every other error (a refusal, `ErrDeclined`, a failed prompt) skips it;
   - prints "Restart Claude Code (every running session) so it loads the changes.";
   - exits 1 on a partial error or a doctor FAIL, else 0.

**D17. `setup --remove`** (`enroll.Env.SetupRemove(ctx)`):

- It runs `requireTTY` and doesn't resolve a broker.
- Its plan:
  - the user-scope `agent-bus` MCP entry, if any;
  - the agent-bus Stop handlers in user settings (backup);
  - the "ours" skill directories.
- With nothing to remove it says so and returns nil.
- It notes when the plugin is installed: "the plugin is managed with `/plugin`".
- It asks `confirm`. Steps run in the same order, with the same partial-failure handling.

**D18. Releases and the install scripts.**

- **Asset names.** The assets are `agent-bus-{linux-amd64, linux-arm64, linux-armv7, darwin-amd64, darwin-arm64}`, `agent-bus-windows-{amd64,arm64}.exe`, `install.sh`, `install.ps1` and `SHA256SUMS` (`sha256sum` format, covering every other asset). The binaries are raw, not archives.
- **Workflow trigger.** `release.yml` runs on `push: tags: ['v[0-9]+.[0-9]+.[0-9]+']` and re-checks the tag against `^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`. A tag that doesn't match is a no-op job that exits 0.
- **Workflow steps**, on ubuntu with `jdx/mise-action`:
  1. Require `VERSION` == tag without the `v`, and `just version` == tag.
  2. `go vet` and `go test ./...`.
  3. `just linux-amd64 linux-arm64 linux-armv7 darwin-amd64 darwin-arm64 windows-amd64 windows-arm64`.
  4. Run `dist/agent-bus-linux-amd64 version` and require `agent-bus <tag>`.
  5. Copy the install scripts and write `SHA256SUMS`.
  6. Delete any existing **draft** release for the tag; a re-run after a failure starts clean.
  7. `gh release create <tag> --draft --verify-tag` with all assets.
  8. `gh release edit <tag> --draft=false`.

  The `gh` steps get `GH_TOKEN: ${{ github.token }}` in their `env`; `gh` doesn't read the token from the checkout.

  A draft isn't published, so a failure at any step publishes nothing. The workflow has `permissions: contents: write` and `concurrency: release-<tag>`.
- **Install-script download base.** Both scripts download from `https://github.com/Liz4v/agent-bus/releases/{latest/download | download/<tag>}/<asset>`. The base can be overridden by `AGENT_BUS_DOWNLOAD_BASE`, which is for tests and mirrors; the scripts print it whenever it is set.
- **`install.sh`** (POSIX `sh`):
  - **Options.** It takes `--version vX.Y.Z` and `--dir DIR`, or the env vars `AGENT_BUS_VERSION` and `AGENT_BUS_INSTALL_DIR`. The default dir is `$HOME/.local/bin`.
  - **OS and architecture.** `uname -s` must be Linux or Darwin. `uname -m` is mapped as follows:
    - x86_64/amd64 → amd64;
    - aarch64/arm64 → arm64, but `getconf LONG_BIT` = 32 gives armv7, for a 32-bit userland on a 64-bit kernel;
    - armv7l/armv8l → armv7;
    - on macOS, x86_64 with `sysctl -n sysctl.proc_translated` = 1 (Rosetta) → arm64.

    Anything else stops the script with the list of supported platforms.
  - **Tools.** It downloads with `curl -fsSL`, falling back to `wget -qO`, and verifies with `sha256sum`, falling back to `shasum -a 256`.
  - **Download and verify.** Everything goes to a `mktemp -d` dir (removed by a trap). The asset's line is taken from `SHA256SUMS`, and a mismatch or a missing line stops the script with nothing installed.
  - **Install.** It runs `mkdir -p "$dir"`, copies to `"$dir/.agent-bus.new.$$"`, does `chmod 755`, then `mv -f` over `"$dir/agent-bus"`. The rename is atomic and keeps running processes alive.
  - **Finish.** It prints `"$dir/agent-bus" version`. When the dir isn't on PATH, it shows the PATH line for the user's shell. On macOS it adds the Dock and IDE note, which says `setup` writes absolute paths. Last come the next steps.
- **`install.ps1`** (Windows PowerShell 5.1 and pwsh):
  - **Options.** It reads `$env:AGENT_BUS_VERSION` and `$env:AGENT_BUS_INSTALL_DIR`, because `irm | iex` can't pass parameters. The default dir is `$env:USERPROFILE\.local\bin`.
  - **Architecture.** It comes from `[System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture` (X64 or Arm64). Anything else stops the script with the supported list.
  - **Download and verify.** It first adds TLS 1.2 to `[Net.ServicePointManager]::SecurityProtocol` (Windows PowerShell 5.1 on an older .NET may not offer it, and GitHub requires it) and sets `$ProgressPreference = 'SilentlyContinue'` (5.1's progress bar slows `Invoke-WebRequest` badly). It downloads with `Invoke-WebRequest -UseBasicParsing` into a temp dir, and verifies with `Get-FileHash -Algorithm SHA256` against `SHA256SUMS`.
  - **Install.** It writes `agent-bus.exe.new` in the target dir, then:
    1. removes an old `agent-bus.exe.old`, ignoring a failure if that file is still in use;
    2. renames `agent-bus.exe` → `agent-bus.exe.old`, since Windows allows renaming a running exe;
    3. renames `.new` → `agent-bus.exe`.
  - **Finish.** It prints the version. When the dir isn't on the user PATH, it shows the `[Environment]::SetEnvironmentVariable('Path', …, 'User')` line and doesn't change PATH itself. Last come the next steps.

**D19. The justfile** gains `linux-amd64`, `darwin-amd64` and `darwin-arm64`, written in the same style as the existing per-target recipes (env attributes, valid in both shells). `test.yml`'s cross-build loop stays as it is.

**D20. Where the tests live.**

- `skills/skills_test.go`:
  - the embedded set equals the `skills/*/SKILL.md` on disk, byte for byte;
  - the `marketplace.json` invariants:
    - exactly one entry, `agent-bus`, with `source "./"`, the MCP server with `command` `sh` and the launcher path plus `shim` in `args`;
    - `hooks` is an inline object (not a path or an array) whose only event is `Stop`, with one handler whose `command` is exactly the D3 shell-form string and which has **no** `args` (B1);
    - no `skills`, `commands` or `agents` override;
    - no `engines` key in any entry: Claude Code 2.0.15 to 2.1.75 reject the whole `marketplace.json` when an entry has one (marketplace reference);
    - the launcher paths exist;
    - nothing at the root that Claude Code would load as another plugin component: no `.mcp.json`, `.lsp.json`, `hooks/hooks.json`, `.claude-plugin/plugin.json`, `SKILL.md`, and no top-level `bin/`, `agents/`, `commands/`, `output-styles/`, `themes/`, `workflows/` or `monitors/`;
    - the D11 version rule.

  These run in `go test` on every OS in CI. That is the "plugin skills match the embedded skills" check.
- **Script tests** are Go tests in a small package, `internal/scripttest`. They run in `go test` and skip when the shell they need is absent:
  - POSIX launcher and `install.sh`: skipped on Windows. `install.sh` is tested against an `httptest` server through `AGENT_BUS_DOWNLOAD_BASE`, with a fake `uname`, `getconf` and `sysctl` on a temp PATH.
  - `install.ps1`: Windows only.

## API Contract

The broker's HTTP API, the wire protocol and the MCP tools don't change. These are the new CLI contracts:

| Command | Args | Output | Exit | Terminal |
|---|---|---|---|---|
| `agent-bus doctor` | `[--broker URL]` | report (D15) on stdout | 0 with no FAIL, 1 with any FAIL, 2 on bad usage | no |
| `agent-bus setup` | `[--broker URL]` | plan, prompt, results, then the doctor report and the restart note | 0 on success; 1 on a refusal (a broker-resolution failure included: setup resolves inside `enroll.Setup`, so "none" or "several" is a refusal, not a usage error), decline, partial failure or doctor FAIL; 2 on bad usage | **yes** |
| `agent-bus setup --remove` | none | plan, prompt, results | 0 on success or nothing to remove; 1 on a decline or partial failure | **yes** |
| `agent-bus install-skills` | `[--hostmaster]` | one line per skill: written, unchanged, or left alone (developer link or foreign) | 0 unless a write fails (1) | no |
| `status`, `admin …`, `invite`, `shim` | `--broker` is now optional (D1) | the stderr note when the default is used | as today; a resolution error gives 2 | as today |
| `pin`, `unpin`, `register`, `claim` | unchanged: `--broker` or `AGENT_BUS_URL` required | as today | as today | as today |

New environment variables:

- `AGENT_BUS_BIN` is a launcher override (D4).
- `AGENT_BUS_DOWNLOAD_BASE`, `AGENT_BUS_VERSION` and `AGENT_BUS_INSTALL_DIR` are read by the install scripts (D18).

Files written on the user's machine:

- `<claude config>/skills/{agent-bus,agent-bus-hostmaster}/{SKILL.md,.agent-bus-skill.json}`;
- `<claude config>/settings.json`, plus its timestamped backups;
- the user-scope `mcpServers.agent-bus` entry, written through the `claude` CLI.

## Data Model Changes

There are no schema changes: no broker DB change and no migration. The broker file format is unchanged.

## Files to Create

| File | Purpose |
|---|---|
| `skills/skills.go` | package `skills`: `//go:embed */SKILL.md`, `Names()`, `Read(name)`, `Hostmaster` const |
| `skills/skills_test.go` | embedded == on disk; the `marketplace.json` invariants (D20) |
| `internal/claudecfg/paths.go` | config dir, user settings, `.claude.json`, skills dir, plugins root |
| `internal/claudecfg/jsonedit.go` | the ordered raw-JSON object edit (D8) |
| `internal/claudecfg/hooks.go` | finding, applying and removing the agent-bus Stop handler; the settings writer with backup and symlink handling |
| `internal/claudecfg/mcp.go` | reading MCP registrations at user, local and project scope (D9) |
| `internal/claudecfg/plugins.go` | detecting the plugin (D13) |
| `internal/claudecfg/sandbox.go` | reading sandbox settings and judging the wake socket (D14) |
| `internal/claudecfg/skills.go` | installing, inspecting and removing skills with the stamp (D12) |
| `internal/claudecfg/cli.go` | finding the `claude` CLI; the `mcp add-json` and `mcp remove` invocations through an injected runner |
| `internal/claudecfg/*_test.go` | one test file per source file |
| `internal/doctor/doctor.go` | `Env`, the check and report model, the printer, `Run` |
| `internal/doctor/checks.go` | the binary, broker, file and wake checks |
| `internal/doctor/live.go` | the live check |
| `internal/doctor/claude.go` | the MCP, hook, plugin, skills and sandbox checks |
| `internal/doctor/*_test.go` | tests |
| `internal/enroll/setup.go` | `Setup`, `SetupRemove`, plan types, `PartialError` |
| `internal/enroll/setup_test.go` | tests |
| `internal/scripttest/scripttest.go` (package doc only) and `*_test.go` | tests of the launchers and install scripts |
| `plugin/agent-bus-launch` | the POSIX launcher (D4) |
| `.claude-plugin/marketplace.json` | the marketplace with one Unix-only plugin entry (D3) |
| `install.sh`, `install.ps1` | the install scripts (D18) |
| `.github/workflows/release.yml` | the release workflow (D18) |

## Files to Modify

| File | Change |
|---|---|
| `internal/brokerfile/brokerfile.go` (+ test) | `List`, `Resolve`, `Resolved`, `NoBrokerError`, `SeveralBrokersError` |
| `internal/shim/tools.go` (+ test) | `ResolveSetupError`, the `setupTail` doctor hint |
| `internal/shim/wake.go` (+ test) | `CheckWakeDir(opt) (dir string, err error)`, read-only, with exported `MaxSocketPath`/`SocketNameLen` used by `StartWake` too. No index-file change |
| `cmd/agent-bus/main.go` (+ test) | resolution for `status`/`admin`/`invite`/`shim`; new `doctor`, `setup`, `install-skills` commands; usage text |
| `internal/enroll/enroll.go` | `Env` gains the fields `setup` needs: Claude config paths, cwd, executable, LookPath, the `claude` runner, and a clock for backup names. `Status` and the admin functions keep their signatures and get an already-resolved URL from `main.go` |
| `tools/release/main.go` (+ test) | update the `marketplace.json` versions in the release commit; the final message says pushing the tag publishes the GitHub release |
| `justfile` | `linux-amd64`, `darwin-amd64`, `darwin-arm64` |
| `.gitattributes` | `plugin/agent-bus-launch text eol=lf`; `*.sh text eol=lf` |
| `README.md` | install (scripts), connect (invite, then `setup` or the plugin; manual steps as fallback), Stop hook, skills (`install-skills`; symlinks for developers), plugin section (Linux/macOS only; Windows users use `setup`), sandbox section, Windows (`install.ps1` and `setup`), Releasing (the tag publishes), Development; "agent workflow" and "Security model" re-checked |
| `skills/agent-bus/SKILL.md` | tool prefix incl. plugin form; missing tools → the human runs `agent-bus setup` or installs the plugin; the agent may run `doctor`/`status` and never `setup` or `install-skills` unasked; a `wait` socket error → `doctor` (sandbox); Facts: the broker default |
| `skills/agent-bus-hostmaster/SKILL.md` | the `admin`/`invite` default broker; the human-only list incl. `setup` |
| `CLAUDE.md` | commands, architecture (skills package, claudecfg, doctor, setup, the Unix-only plugin and its launcher, release workflow, install scripts), the check list (plugin and marketplace, doctor, setup texts) |

## Dependencies Between Steps

Step numbers are those of tasks.md (revision 1: 33 steps).

- Step 1 (`Resolve`) comes before Steps 3, 5, 15 and 20.
- Step 3 (`ResolveSetupError`) comes before Step 5, which wires it into the shim (critic round 2).
- Steps 20 and 21 (`Setup`, `SetupRemove`) come before Step 22, which calls them.
- Step 2 (the skills package) comes before Steps 13, 19, 20 and 24.
- Steps 7–14 (`claudecfg`) come before Steps 15–17 (`doctor`) and Steps 19–21 (`install-skills`, `setup`).
- Step 4 (`CheckWakeDir`) comes before Step 16 (doctor's wake check).
- Steps 15–17 come before Step 18 (the `doctor` command) and Step 22 (`setup` runs doctor).
- Step 23 (the launcher) comes before Step 24 (the marketplace test checks that the launcher path exists).
- Step 24 comes before Step 25 (release rewrites `marketplace.json`).
- Step 26 (justfile) comes before Step 29 (the workflow uses the recipes).
- Step 27 (`install.sh`) and Step 28 (`install.ps1`) come before Step 29 (the workflow attaches them).
- The docs (Steps 30–32) come after every behaviour step. Step 33 (full verification) is last.

## Parallelisation Opportunities

- **Independent after Step 1:**
  - Steps 2, 7–14 (each its own file in `claudecfg`);
  - Step 23 (launcher);
  - Steps 26, 27 and 28 (justfile, install scripts).
- **Inside `claudecfg`:** Steps 8–14 touch different files. Step 9 depends on Step 8 (`jsonedit`), and Steps 12 and 13 depend on Step 7 (paths).
- **File locks:**
  - `cmd/agent-bus/main.go` and `main_test.go` are touched by Steps 5, 6, 18, 19 and 22, so these run strictly in sequence.
  - `internal/shim/tools.go` is touched only by Step 3, `internal/shim/wake.go` only by Step 4.
  - `internal/enroll/setup.go` is touched by Steps 20 and 21, in sequence.
  - `internal/doctor/*` is touched by Steps 15–17, in sequence: they share `doctor.go`.
  - `README.md` is touched by Step 30, `skills/*/SKILL.md` by Step 31 and `CLAUDE.md` by Step 32. Each has a single owner.
  - `.claude-plugin/marketplace.json` is created in Step 24 and touched by Step 25 only through its test fixture.

## Commit Plan

These rules follow the "docs in the same commit" rule in `CLAUDE.md`.

- Internal-only steps that change no user-visible behaviour may each be committed alone, with their tests: Steps 1, 2, 4, 7–17.
- Every user-visible step goes into one final `feat` commit, together with Steps 30–32 (README, both skills, `CLAUDE.md`): Steps 3, 5, 6, 18–29.
- The coder leaves those steps uncommitted, or squashes them into that commit before finishing.

## Human verification (not coder steps)

These need hardware or accounts the coder doesn't have. The docs must not claim them until they are done. (H1, the real-Windows plugin check, was dropped with the Windows plugin in revision 1; the numbering keeps H2 and H3.)

- **H2: the sandbox.** With `sandbox.enabled: true`, check that `agent-bus wait` fails to connect on macOS, and on Linux with seccomp. Then check that the doctor-suggested `excludedCommands` entry (or `allowAllUnixSockets`) fixes it. Record the result in the README.
- **H3: the release.** After merge, cut a release with `just release`, push it, and check:
  - the seven binaries, the scripts and `SHA256SUMS`;
  - `agent-bus version` on at least one binary;
  - `install.sh` on Linux and macOS, and `install.ps1` plus `agent-bus setup` and `doctor` on Windows.

## Risks & Open Questions

The Critic should scrutinise these:

1. **Plugin format details verified only from docs.**
   - That an entry with no `plugin.json` may carry inline `mcpServers` and `hooks`.
   - That `source: "./"` (the marketplace root) works for a GitHub marketplace.
   - That `${CLAUDE_PLUGIN_ROOT}` is substituted in MCP `args` and exec-form hook `args`.

   Mitigation: `claude plugin validate .` is a manual check in Step 24 (when the CLI is available).

   *Critic round 2:* the marketplace reference now names `"source": "./"` for "a plugin at the marketplace root" (and `"."` alone also means the root), so the `"./"` question is settled. The minimum version for an entry-as-manifest with inline `mcpServers` is still undocumented.

   *Critic round 1, checked against code.claude.com (marketplace reference, plugin components, hooks), 2026-12-04:* an entry with no `plugin.json` is the manifest "regardless of `strict`", and its `mcpServers` and inline `hooks` apply; a relative source must start with `./` (`"."` alone is the root), and relative paths resolve for `github`/`git` marketplace sources; `${CLAUDE_PLUGIN_ROOT}` is substituted in MCP `command`, `args` and `env` and in hook `command` and `args`; a root `CLAUDE.md` is not loaded and `validate` warns about it; a top-level `bin/` is put on the Bash PATH and blocks claude.ai/Cowork installs. Still unconfirmed: that `"./"` itself (rather than `"."`) is accepted, which Step 24's `validate` run settles (use `"."` if it isn't), and from which Claude Code version an entry-as-manifest with inline `mcpServers` works.
2. **Exec-form hooks: the minimum Claude Code version.** *Resolved in critic round 1:* `args` arrived in Claude Code 2.1.139 (changelog). Setup's hook is gated on it (D6, B2), and the plugin's hook is shell form so it doesn't depend on it (D3, B1). The README states 2.1.139 as the minimum for setup's hook.
3. **Where `~/.claude.json` lives with `CLAUDE_CONFIG_DIR`, and the `installed_plugins.json` schema.** *Critic round 1:* the docs (`claude-directory`) say that with `CLAUDE_CONFIG_DIR` set, `.claude.json` lives under that directory, so D9 is right; `CLAUDE_CODE_PLUGIN_CACHE_DIR` sets the plugins root (default `<config>/plugins`), so D13 is right. The docs give `installed_plugins.json` only as "each install with its `scope`, `installPath`, and `version`"; the exact nesting isn't documented (no install on the critic's machine to read), so the lenient walk in D13 stays, and doctor degrades to WARN "unknown".
4. **The Unix-only plugin installed on Windows (D3).** It fails to start (`sh` not found). The README and doctor point to `setup`; there is no way to hide the entry from Windows users in a marketplace.
5. **Repo root as the plugin root (D3).** It copies the whole tree into the cache, and a future root `.mcp.json` or `hooks/hooks.json` would silently become part of the plugin. The test in D20 forbids both.
6. **The plugin version on main** advertises the last release (D11). Someone who installs from main between releases gets main's skills labelled with the old version. Pinning the marketplace with `#vX.Y.Z` is the documented way to match a binary exactly.
7. **Concurrent writes.** `settings.json` might be written by a running Claude Code while setup rewrites it. The window is small and the backup exists. `~/.claude.json` is only ever written through the CLI.
8. **The `CLAUDECODE` env var** used for doctor's sandbox hint. *Critic round 1:* the docs say it is set to `1` in the Bash tool, hooks and stdio MCP servers, and also in IDE integrated terminals, so the hint can appear in an IDE terminal too; it is worded as "may be the sandbox", so that is harmless.
9. **Release workflow re-run semantics.**
    - A failed run leaves a draft, which the next run deletes.
    - A run that succeeded can't be re-run without deleting the published release by hand.

    The README documents this.
10. **Sandbox details only H2 can settle** (critic round 1): whether a macOS `allowUnixSockets` directory covers sockets inside it, and in which spelling (`/var/…` or `/private/var/…`). If H2 shows it doesn't work, doctor drops that fix from its list and the README says so. *Critic round 2:* the sandboxing docs settle the other half: `excludedCommands` applies when `allowUnsandboxedCommands` is `false`, except that an admin-required sandbox ignores project and local entries (D14).
11. **`AGENT_BUS_URL` in the settings `env`** (critic round 2). The env-vars docs say Claude Code copies the `env` block into its own environment, and stdio MCP servers inherit that environment by default, so the value reaches the plugin's shim. Not stated in so many words, so the README claim stays an H-check. With `CLAUDE_CODE_MCP_ALLOWLIST_ENV=1`, stdio MCP servers get only a baseline environment plus their configured `env`; the plugin's server configures none, so `AGENT_BUS_URL` (and a custom `AGENT_BUS_CONFIG_DIR` or `XDG_CONFIG_HOME`) may not reach it. The README says so.
12. **Which Claude Code runs the hook** (critic round 2). Setup and doctor read `claude --version` from the CLI they find. An IDE extension or a desktop app can run its own bundled Claude Code of another version, so the 2.1.139 gate (D6) is a best effort; the README states the minimum next to the hook.

## Architect Checklist

- [x] Approach fits existing project patterns (dispatch in main.go, injected Env, platform split, per-target just recipes)
- [x] API contract defined before any code (the CLI contract; no HTTP change)
- [x] Schema changes identified (none)
- [x] Auth and ownership checks included in plan (TTY gate and typed yes for setup; doctor read-only; no secret printed; only "ours" skills removed)
- [x] No step requires modifying multiple unrelated files
- [x] Parallelisation opportunities and file locks declared
- [x] Notification/event needs considered (none: no broker or event change; the restart note covers the session reload)
