# Tasks: Setup tooling (P9)

> Phase 2 output: implementation checklist.
> Each step is atomic: one file or one closely bound unit, with its tests.
> Design references (D1–D20), dependencies, file locks and the commit plan are in Architect.md.
> Human verification H2–H3 is listed in Architect.md and isn't a coder step.
> Revision 1 (2026-12-04): Unix-only plugin; the Windows launcher, the grandparent index and the `ParentPID` move are dropped. Steps renumbered (33).
> Critic round 1 (2026-12-04): Steps 1, 3, 5, 11, 12, 14, 17, 18, 19, 20, 22, 24, 29 and 30 amended (see CriticReview.md). Still 33 steps.
> Critic round 3 (2026-12-04): Steps 5, 15 and 18 amended (see CriticReview.md). Still 33 steps.
> Critic round 2 (2026-12-04): Steps 5, 11, 12, 14, 15, 16, 17, 20, 22, 24, 28 and 30 amended (see CriticReview.md). Still 33 steps.

### Layer: Foundations

- [x] Step 1: `internal/brokerfile`: add `List(dir)` and `Resolve(dir, flagURL, envURL) (Resolved{URL, Source}, error)`, with `*NoBrokerError` and `*SeveralBrokersError` (D1).
  - Tests: flag beats env beats default; one file (complete, or without pin or credential); none (no `brokers/` dir, and an empty one); several (sorted list); dot-files ignored; a file with an empty or bad `url`; a file whose name isn't `PathFor(url)` (error names the path); a loose-mode file still resolves.
- [x] Step 2: Create package `skills` (`skills/skills.go`): `//go:embed */SKILL.md`, `Names()` (sorted), `Read(name)` and the `Hostmaster` name.
  - `skills/skills_test.go` checks the embedded set against the directories on disk, byte for byte.
  - The marketplace checks come in Step 24.

### Layer: Default broker (CLI and shim)

- [ ] Step 3: `internal/shim/tools.go`: add `ResolveSetupError(err) *SetupError` with the "none", "several" and fallback texts (D2), and the doctor hint in `setupTail`.
  - Tests check that each text names the cause, lists the URLs (several), passes any other `Resolve` error through with its path (fallback), and contains no credential.
- [ ] Step 4: `internal/shim/wake.go`: export `MaxSocketPath` and `SocketNameLen` and use them in `StartWake`; add a read-only `CheckWakeDir(opt) (string, error)`: a dir that exists must be trusted; a missing dir is fine when its parent exists; the length check applies. The index-file behaviour doesn't change.
  - Tests: `CheckWakeDir` on trusted, untrusted, missing and too-long paths; `StartWake` still refuses an over-long path.
- [ ] Step 5: `cmd/agent-bus/main.go`: the flag defaults become `""`. Resolve through `brokerfile.Resolve` for `status` (split out of the trust-command path), `admin`, `invite` and `shim`, the shim using `ResolveSetupError`. Print the stderr note on a default (D1). Leave `pin`, `unpin`, `register` and `claim` unchanged.
  - Tests in `main_test.go`: `status` and `invite` with one broker file and no flag; none and several give exit 2 with the messages; `register` without `--broker` still refuses; `AGENT_BUS_URL` still works.
  - Update the existing assertions that expect "no broker URL" where a default now applies: `TestAdminUsageErrorsExit2` ("no broker" case: still exit 2, now the no-broker-file message) and `TestInviteNeedsABrokerAndPrintsTheCommand`.
  - `runCLI` also sets `CLAUDE_CONFIG_DIR`, `CLAUDE_CODE_PLUGIN_CACHE_DIR` and `HOME` (`USERPROFILE` on Windows) to temp dirs, clears `CLAUDECODE` (critic round 3: the suite is often run from Claude Code's Bash tool), and sets `PATH` to an empty temp dir (critic round 2: doctor looks up `claude` and `agent-bus` on PATH and would otherwise run the developer's real `claude --version` and installed binary), so no test reads the developer's real Claude Code config or runs their `claude` CLI. The Nix build runs these tests in its sandbox, so none may need the network or `claude`.
  - Depends on Step 3 (`ResolveSetupError`).
- [ ] Step 6: `cmd/agent-bus/main.go`: rewrite the usage text. Mark which commands default to the single broker file, and add `doctor`, `setup [--remove]` and `install-skills [--hostmaster]`, with `setup` marked "(human only, needs a terminal)".
  - Update `TestUsage…` to assert these.

### Layer: Claude Code configuration (`internal/claudecfg`)

- [ ] Step 7: `paths.go`: `ConfigDir()` (`$CLAUDE_CONFIG_DIR`, else `~/.claude`), `UserSettingsPath`, `ClaudeJSONPath` (D9), `SkillsDir`, `PluginsRoot` (`$CLAUDE_CODE_PLUGIN_CACHE_DIR`, else `<config>/plugins`), plus project settings paths for a cwd.
  - Tests use env overrides.
- [ ] Step 8: `jsonedit.go`: the ordered raw-JSON object (decode, get, set, delete, encode with a 2-space indent) (D8).
  - Tests: key order and untouched raw values are kept (large numbers, unicode, nested); a top level that isn't an object, or invalid JSON, is an error.
- [ ] Step 9: `hooks.go`:
  - `FindStopHooks(settings []byte)`;
  - `ApplyStopHook(settings []byte, exe string) (out []byte, change string, err error)`;
  - `RemoveStopHooks(settings []byte)`;
  - the recognition rules (D6);
  - `WriteSettings(path, data)`: no-op on equal bytes, a timestamped 0600 backup, an atomic write, symlink targets followed, a missing file created.

  Tests:
  - add to a missing or empty file;
  - update in place: an exec form with an old path, a hand-written shell form `agent-bus hook stop`, a quoted Windows path;
  - duplicates collapse;
  - other hooks and events are untouched;
  - removal leaves other handlers alone and drops empty groups;
  - invalid JSON is refused;
  - a symlinked settings file;
  - no backup or write when nothing changed.
- [ ] Step 10: `mcp.go`: `Registrations(claudeJSONPath, cwd)` for user and local scopes, plus `<cwd>/.mcp.json`. `IsAgentBus(name, server)`, and the URL taken from `args --broker`, `--broker=` or `env.AGENT_BUS_URL` (D9).
  - Tests with fixture files, including other servers, a missing file and a malformed file.
- [ ] Step 11: `plugins.go`: `Plugins(pluginsRoot, settingsPaths, cwd)`, giving the installed agent-bus plugin ids with scope, installPath, version and enabled (D13).
  - Parse the v2 layout first (`{"version": 2, "plugins": {id: [records]}}`, an array of records per id), and accept a single record object per id (D13, critic round 2 B1).
  - Read the local settings file at the cwd and at the git root above it; `.git` may be a file (worktree) (D13).
  - A helper `SettingsEnv(settingsPaths, key)` returns the merged `env.<key>` and the file it came from (D15 broker source).
  - Tests: user-scope install in the v2 array layout; two records for one id (user plus a project for another cwd), only the user one counts; a single-object record; a project install for another cwd ignored; disabled in user settings; disabled in a git-root `.claude/settings.local.json` while the cwd is a subdirectory; a `.git` file as the root marker; an unknown format gives the "unknown" state; the file missing gives none; `SettingsEnv` with the local file winning.
- [ ] Step 12: `sandbox.go`: `Sandbox(settingsPaths, goos, wakeDir, waitPattern) SandboxState`, with the merged `sandbox.enabled`, `sandbox.network.allowAllUnixSockets`, `sandbox.network.allowUnixSockets` and `sandbox.excludedCommands`, and the blocked/allowed verdict and fix texts (D14). Settings paths as in D13 (cwd plus git-root local file).
  - The macOS socket match compares whole path components, against the wake dir as written and symlink-resolved (D14). The fix texts name the user settings file and, for an exe under `/nix/store/`, say the entry must follow upgrades.
  - Tests: off; on and blocked (darwin, linux); allowed by all-sockets, by a parent directory (darwin only), by the `/private/var` spelling of a `/var` dir, and by excludedCommands; a sibling prefix (`/tmp/a` vs `/tmp/ab`) does not allow; skipped for windows.
- [ ] Step 13: `skills.go`:
  - `InstallSkill(skillsDir, name, content, version) (Result, error)`;
  - `InspectSkill(skillsDir, name)` giving ours(version), devLink(target), foreign or missing;
  - `RemoveSkill`, which removes ours only, with the `.agent-bus-skill.json` marker (D12).

  Tests: fresh install; update of ours; a symlink left alone; a foreign dir left alone; a file in place of the dir; remove of ours versus foreign.
- [ ] Step 14: `cli.go`: `FindClaude()` (LookPath plus fallbacks; on Windows only a `.exe`, a `claude.cmd` counts as not found, D9), `Runner` (an injectable func), `MCPAddJSON(scope, name, json)` and `MCPRemove(scope, name)` building argv, `ClaudeVersion(runner)` (`claude --version`, 5 s timeout, parsed `X.Y.Z` or unknown) with `ExecHooksMin = 2.1.139` (D6), and `ManualAddCommand(goos, exe, url)` for the printed fallback: the `claude mcp add --scope user agent-bus -- <exe> shim --broker <url>` form with no JSON, POSIX-quoted, or PowerShell-quoted for `goos == "windows"` (D9, critic round 2 W4).
  - Tests: argv shape and the fallback text; the manual command for linux and for windows with a path containing a space and a `'`, and no `{` in either; version parsing (`2.1.337 (Claude Code)`, older, garbage → unknown); a `.cmd`-only Windows install is "not found".

### Layer: Doctor (`internal/doctor`)

- [ ] Step 15: `doctor.go` and `checks.go`: `Env` (I/O, dirs, cwd, GOOS, version, executable, LookPath, the version runner, the client factory, the launcher runner, and `Getenv` plus `RuntimeDir`/`TempDir` for `CLAUDECODE`, `XDG_RUNTIME_DIR` and `TMPDIR`; no direct `os.Getenv` in `internal/doctor`, D15, critic round 3 W1), the `Check{Area, Level, Msg, Fix}` model, the printer and summary, `Run(ctx, flagURL, envURL) int`. Add the binary, broker resolution and broker file checks (D15). Resolution falls back to the Claude Code settings `env.AGENT_BUS_URL` (via `claudecfg.SettingsEnv`) before the broker files (D15, critic round 2 W1).
  - Every doctor test sets `CLAUDECODE` explicitly through the Env (empty unless the case is about it), so the suite passes when run from Claude Code's Bash tool.
  - Tests for each OK, WARN and FAIL row of those areas, including two broker files with `AGENT_BUS_URL` in the user settings `env` (OK, source named) and the process env beating the settings env. No credential is ever printed: a test greps the output for the fixture credential.
- [ ] Step 16: `live.go` and the wake check: the live check through `client.New` and `AccountStatus` (states, 401, pin mismatch, unreachable with the `CLAUDECODE` sandbox hint, a version compare through `protocol.SameBuild`), and the wake check through `shim.CheckWakeDir`. Doctor writes nothing.
  - A version compare happens only when the answer carries `broker_version` (active accounts); pending shows no compare, an active account without a version is a WARN (D15).
  - Under `CLAUDECODE` with a `TMPDIR`-derived wake dir, the wake FAILs become WARNs with the "run doctor in a terminal" note (D15, critic round 2 W2).
  - Tests use `internal/testutil` and a real broker, as the enroll tests do: active, pending (no version compare, no version WARN), unreachable, versions differ. Wake: an over-long `TMPDIR` path FAILs, and WARNs with `CLAUDECODE=1`. A test asserts the broker file is unchanged after doctor.
- [ ] Step 17: `claude.go`: the MCP, Stop hook, plugin (incl. launcher `--which` through the injected runner), skills and sandbox checks, built on `claudecfg` (D12–D15).
  - Tests with a temp Claude config: setup-only; plugin-only; both (duplicate WARN); missing; a stale binary path; a different version; a URL mismatch; an `http://` URL; skills stamped old; a developer link; the hostmaster skill missing; sandbox blocked; the plugin installed with GOOS=windows gives a WARN pointing to `setup`; an exec-form hook with a fake `claude --version` of 2.1.100 FAILs, with 2.1.139 is OK, with no CLI adds nothing (D6).

### Layer: Commands (`install-skills`, `doctor`, `setup`)

- [ ] Step 18: `cmd/agent-bus/main.go`: the `doctor [--broker URL]` command wired to `doctor.Run`, with exit codes 0, 1 and 2.
  - Test in `main_test.go` (through `runCLI`, so the Claude config is a temp dir): one broker file and an unreachable URL give exit 1 with a FAIL live line, and no terminal is needed. The unreachable URL is a closed loopback port (for example a listener opened and closed by the test), never a DNS name, so the test needs no network (Nix sandbox).
- [ ] Step 19: `cmd/agent-bus/main.go`: the `install-skills [--hostmaster]` command, using `skills` and `claudecfg.InstallSkill`, one line per skill.
  - Test: writes into `CLAUDE_CONFIG_DIR`, a second run rewrites, a developer symlink is left alone with exit 0 (the symlink case skips where symlinks can't be made, as on Windows without developer mode).
- [ ] Step 20: `internal/enroll/setup.go`: `Setup` (D16). Cover the TTY gate, resolution, the refusals that name the next command, a pending account passing, the plan text, the plugin-clash prompt, the confirm, and the apply order skills → hook → MCP with `PartialError`. The settings and `.claude.json` paths and the CLI runner come through the Env, from new fields.
  - Tests in `setup_test.go`: no TTY; no, unpinned or credential-less file; decline changes nothing; success (fake runner records `mcp remove` and `add-json`; settings and skills written); idempotent second run (no backup, no CLI calls when the entry already matches); CLI missing (manual command without JSON, exit path, other steps done, the hook written with the minimum-version line; an old entry's extra `env` names listed, values not printed); `claude --version` below 2.1.139 (hook step in `PartialError` with the update fix, existing hook untouched, skills and MCP done); invalid settings JSON (left alone, snippet printed); plugin installed and declined; plugin state unknown asks the same question (D13, D16 step 4); hostmaster file adds the hostmaster skill; other-scope entries reported only.
- [ ] Step 21: `internal/enroll/setup.go`: `SetupRemove` (D17).
  - Tests: nothing to remove; full removal (CLI remove called, hook removed with backup, ours skills removed, foreign kept); plugin note; decline.
- [ ] Step 22: `cmd/agent-bus/main.go`: the `setup [--remove] [--broker URL]` command. It calls `enroll.Setup` or `SetupRemove`, runs `doctor.Run` after every `setup` that got past the refusals and the confirmation, including a run that changed nothing or failed in part (D16 step 7; not after `--remove`), prints the restart note, and maps exit codes. Doctor runs exactly when `Setup` returned nil or a `*PartialError` (D16 step 7).
  - Depends on Steps 18, 20 and 21.
  - Tests: no-terminal refusal exits 1; flag parsing (`--remove` with `--broker` is a usage error, exit 2).

### Layer: Plugin

- [ ] Step 23: `plugin/agent-bus-launch`, a POSIX `sh` launcher (D4): search order, `--which`, `exec`, hook fail-open, the install message. `.gitattributes` gets `eol=lf` for the launcher and `*.sh`.
  - Tests in `internal/scripttest/launch_test.go` (skip on Windows): finds the binary on PATH and in `$HOME/.local/bin`; `AGENT_BUS_BIN` wins; passes args and stdin through (a fake binary echoes them); `hook stop` with no binary prints nothing and exits 0; `shim` with no binary exits 1 with the install text; `--which`.
- [ ] Step 24: `.claude-plugin/marketplace.json`: the single Unix-only entry of D3 (marketplace and plugin name `agent-bus`, owner `agent-bus contributors`, a `description`, `version` `0.1.0`), with the exact `mcpServers` and shell-form `hooks` shape given in D3. Extend `skills/skills_test.go` with the marketplace invariants of D20, incl. the hook's shell form without `args`, the forbidden root components, no `engines` key, and the D11 version rule against `VERSION`.
  - Manual check where the CLI is present: `claude plugin validate .` passes, warnings allowed (the root `CLAUDE.md` warning is expected). The docs now name `"source": "./"` for a root plugin; if `validate` still rejects it, use `"."` and adjust the test. Record the output in the step's notes.
- [ ] Step 25: `tools/release/main.go`: before writing anything, check that `.claude-plugin/marketplace.json` exists and has one `"version": "X.Y.Z"` in its plugin entry (a new check 5). In the release commit, rewrite the versions and `git add` the file together with `VERSION`; leave them alone in the `+dev` commit. Rolling back on failure restores the file. The final message says that pushing the tag publishes the GitHub release through CI.
  - Update `main_test.go` fixtures to include the file. Test: rewritten in the release commit, unchanged in the dev commit; a missing file refuses before any write.

### Layer: Release and install

- [ ] Step 26: `justfile`: add the `linux-amd64`, `darwin-amd64` and `darwin-arm64` recipes in the existing style (D19).
  - Done when `just linux-amd64 darwin-arm64` builds and every line is valid in `sh` and PowerShell.
- [ ] Step 27: `install.sh` (D18).
  - Tests in `internal/scripttest/install_test.go` (skip on Windows): `httptest` server through `AGENT_BUS_DOWNLOAD_BASE`, with fake `uname`, `getconf` and `sysctl` on PATH. Cases: install to `--dir` and print the version; upgrade replaces by rename (inode changes, an open old file stays readable); checksum mismatch leaves the old binary and nothing new; unsupported platform lists the supported ones; `--version` picks the tagged path; PATH note when the dir isn't on PATH; armv7 on a 32-bit userland; the next steps printed; `sh -n` syntax check.
- [ ] Step 28: `install.ps1` (D18).
  - TLS 1.2 added to `SecurityProtocol` and `$ProgressPreference = 'SilentlyContinue'` set before the downloads (D18).
  - Tests in `internal/scripttest/install_windows_test.go` (Windows only, `powershell.exe -NoProfile -ExecutionPolicy Bypass -File`): install, upgrade over an existing exe (rename to `.old`), checksum mismatch, PATH note.
- [ ] Step 29: `.github/workflows/release.yml` (D18): the tag filter and regex re-check, the `VERSION` and `just version` checks, vet and test, the seven builds, the version check of the linux-amd64 binary, the scripts and `SHA256SUMS`, then the draft → publish flow with `GH_TOKEN: ${{ github.token }}` on the `gh` steps. `contents: write`, and concurrency per tag.
  - Done when `actionlint` passes if available, otherwise on review. Record which.

### Layer: Docs

- [ ] Step 30: `README.md`. Rewrite:
  - **Connect a Claude Code session:** install script, then the invite command, then `agent-bus setup` or the plugin (Linux and macOS only), then restart.
  - **Manual steps as a fallback:** `claude mcp add`, the hook JSON in exec form plus the old shell form, symlinked skills for developers.
  - **The Stop hook**, **The Claude Code skills** (`install-skills`) and **Windows** (`install.ps1`, then `agent-bus setup`; the plugin is Linux/macOS only).
  - **A new "Doctor" subsection**, and **a new "Bash sandbox" subsection** with the D14 findings and the three fixes.
  - **Default broker rules**, and **Releasing** (pushing the tag publishes; re-run semantics; the marketplace version).
  - **Minimum Claude Code version** for setup's exec-form hook: 2.1.139 (D6). The plugin's hook is shell form.
  - **Plugin users and several brokers:** set `AGENT_BUS_URL` in the shell or in the settings `env` block (the plugin's MCP entry can't take `--broker`); doctor reads the settings `env` too. Caveat: with `CLAUDE_CODE_MCP_ALLOWLIST_ENV=1` the plugin's shim may not see it (Architect risk 11). Claim the settings-`env` route only once checked by hand.
  - **Bash sandbox fixes** go in the user settings file; the `excludedCommands` entry names the exact binary path and must follow it after an upgrade where the path changes (Nix).
  - **Hermes:** re-check the Hermes section, since a shim without `--broker` now uses the single broker file.
  - **Development:** the plugin and marketplace test, and the script tests.

  Re-read "The agent workflow" and "Security model" and update them: agents may run `doctor`/`status` and never `setup`; the plugin passes no URL.
- [ ] Step 31: `skills/agent-bus/SKILL.md` and `skills/agent-bus-hostmaster/SKILL.md`:
  - the tool prefixes incl. the plugin form `mcp__plugin_agent-bus_agent-bus__`;
  - missing tools: the human runs `agent-bus setup` or installs the plugin, and the agent may run `agent-bus doctor` and pass on its report;
  - the human-only list includes `setup`; `install-skills` only when the human asks;
  - a `wait` connection error under the sandbox: run `doctor`, tell the user;
  - Facts: how the broker is chosen (D1);
  - hostmaster: `admin` and `invite` default to the single broker.

  Done when the `CLAUDE.md` check list was walked item by item.
- [ ] Step 32: `CLAUDE.md`:
  - commands (`doctor`, `setup`, `install-skills`; the release workflow);
  - architecture bullets: the `skills` package, `claudecfg`, `doctor`, `setup` in enroll, the Unix-only plugin, its marketplace and launcher, the release workflow and install scripts, the default-broker rule;
  - the "Important check" list extended with `marketplace.json`, the launcher, doctor texts, setup texts and `ResolveSetupError`.

### Layer: Verification

- [ ] Step 33: Full check:
  - `just test`;
  - `GOOS=windows go vet ./...` and `GOOS=darwin go vet ./...`;
  - `gofmt -l .` empty;
  - `just linux-amd64 linux-arm64 linux-armv7 darwin-amd64 darwin-arm64 windows-amd64 windows-arm64`;
  - grep the diff for hostnames and personal paths (only `broker-host` placeholders and the public repo slug);
  - confirm the final `feat` commit holds every user-visible step together with Steps 30–32 (Commit Plan).
