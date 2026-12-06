# Critic Review: Setup tooling (P9)

> Phase 3 — Plan stress-test, in rounds. Newest round first.

## Round 3 — 2026-12-04

**Summary:** Round 2's fixes hold across Architect.md and tasks.md: the `installed_plugins.json` v2 array layout (D13, Steps 11 and 20), doctor's broker lookup flag → process env → settings `env` → default (D15, Steps 11 and 15), the sandbox `TMPDIR` downgrade (D15, Step 16), `runCLI`'s PATH isolation (Step 5), the JSON-free manual `claude mcp add … -- <exe> shim --broker <url>` (D9, Steps 14 and 20), the step dependencies 3→5 and 20–21→22 (Architect dependencies, Steps 5 and 22), and no version compare for pending accounts (D15, Step 16). Symbols the plan builds on were re-checked in the code: `brokerfile.PathFor`/`Load`/`File.Hostmaster`, `shim.WakeOptions`/`WakeDir`/`CheckSocketDir`, `protocol.SameBuild`, `protocol.AccountResponse.BrokerVersion` (active only), `client.AccountStatus`, `enroll.Env`/`requireTTY`/`confirm`, the `runCLI` helper and the two `main_test.go` assertions Step 5 updates, `tools/release`'s checks 1–4, and the justfile's version formula (a clean CI checkout gives `vX.Y.Z`, `dist/` is ignored). One gap was the one the dispatch asked about: Analyst.md and Delta.md still gave doctor the plain flag → env → default precedence. The other was new: doctor read `CLAUDECODE` from the process, so its tests would change outcome when run from Claude Code's Bash tool, which is how this repo is usually tested. No blockers. Lenses with nothing found: Data integrity (no DB change), Security (no new path; doctor still prints no secret), Scope (the Analyst note records a refinement round 2 already made; nothing new is added), Parallelisation safety (the edits stay in steps that already own those files).

### Carried over from Round 2
none (round 2 left no decisions)

### Blockers (applied)
| ID | Lens | Finding | Where fixed |
|----|------|---------|-------------|
| — | — | none | — |

### Warnings
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| W1 | Testing | Doctor's `Env` (Step 15) injected dirs, runners and LookPath but not the environment. The W2 wake downgrade and the sandbox hint key on `CLAUDECODE`, and the wake dir on `XDG_RUNTIME_DIR`/`TMPDIR`. Claude Code sets `CLAUDECODE=1` in its Bash tool, and this repo's tests are routinely run from there, so Step 16's "over-long `TMPDIR` path FAILs" would see a WARN and fail. Step 18's `runCLI` test inherits the same variable. | D15 ("The environment is injected"): `Getenv` plus `RuntimeDir`/`TempDir` in the Env, no direct `os.Getenv` in `internal/doctor`, empty means unset. Step 15 (Env fields; every test sets `CLAUDECODE` explicitly). Step 5 (`runCLI` clears `CLAUDECODE`). |
| W2 | Cross-file consistency | Round 2's W1 gave doctor a fourth broker source (the Claude Code settings `env`), but Analyst.md's precedence rule ("`--broker`, then `AGENT_BUS_URL`, then the default", applied to doctor too), its "second broker" edge case and Delta.md's MODIFIED entry still described three. An evaluator checking doctor against Analyst.md would flag the settings lookup as a deviation. | Analyst.md: a "Doctor only" bullet under Default broker, and the edge case names the settings `env` route. Delta.md: the broker-resolution entry notes it. Recorded as a refinement, not a decision: it changes no command's resolution, only what doctor reports, and round 2 already explained why it doesn't touch Liz's default-broker rule. |

### Notes
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| N1 | Cross-file consistency | D15's Live row listed `pending` in both the OK and the WARN column. The Analyst edge case and Step 16 treat it as "wait for the hostmaster's approval". | D15: pending is WARN only, with the no-version-compare reason. |
| N2 | Testing | Step 18's "unreachable URL" didn't say how. A DNS name would need the network, which the Nix sandbox lacks (round 1, W5). | Step 18: a closed loopback port. |
| N3 | Architecture fit | `SettingsEnv` lives in `plugins.go` (Step 11) although it isn't about plugins. | Skipped: placement only; it shares the D13 settings-path search, which is in that file. |

### Decisions (for the user)
| ID | Severity | Finding | Options | Recommendation |
|----|----------|---------|---------|----------------|
| — | — | none | — | — |

### Overrides earlier rounds
- none

### Residual risks (couldn't be verified offline)
- Unchanged from round 2: the minimum Claude Code version for an entry-as-manifest with inline `mcpServers`/`hooks`; the macOS `allowUnixSockets` directory semantics (H2); the settings `env` reaching plugin MCP servers (H-check before the README claims it); the `installed_plugins.json` v2 shape (community sources, covered by the fallback and the "unknown" prompt); the 2.1.139 gate reading the CLI rather than an IDE's bundled Claude Code.

### Verdict
Approved

---

## Round 2 — 2026-12-04

**Summary:** Round 1's fixes hold and are consistent across Architect.md and tasks.md. The plugin hook is shell form in D3, D20 and Step 24. The exec-form gate on 2.1.139 appears in D6, D15 and Steps 14, 17 and 20. The other fixes, from W1 to W10, are each reflected in both files. This round checked the open plugin and sandbox questions against the current Claude Code docs: marketplace reference, plugin loading, components, sandboxing and env-vars. That settled two of them. `"source": "./"` is the documented form for a root plugin, and `excludedCommands` applies even when `allowUnsandboxedCommands` is `false`. It also turned up one new blocker. `installed_plugins.json` is version 2, with an *array* of install records per plugin id, and D13 described values as single objects. A parser written to D13 would read every real install as "unknown", so setup would never warn about a plugin clash. The warnings are diagnostic accuracy problems:
- doctor in a terminal can't see a settings-`env` `AGENT_BUS_URL`, which is the README's own fix for plugin users;
- under the Bash sandbox, `$TMPDIR` is rewritten, so an agent's doctor computes another wake directory;
- `runCLI` tests would run the developer's real `claude`;
- the Windows manual MCP command embedded JSON that PowerShell 5.1 mangles;
- two missing step dependencies;
- a version compare that a pending account can't answer.

Lenses with nothing found: Data integrity (no DB change), Scope (nothing beyond Analyst.md), Security (no new path; the excludedCommands advice stays an exact path, since a wildcard prefix would let any command that ends in the wait text run unsandboxed).

### Carried over from Round 1
none (round 1 left no decisions)

### Blockers (applied)
| ID | Lens | Finding | Where fixed |
|----|------|---------|-------------|
| B1 | Verification (config outside source) | `installed_plugins.json` is `{"version": 2, "plugins": {"<id>": [ {scope, installPath, version, projectPath, …}, … ]}}`. Each id maps to an *array* of records, one per scope or project. Sources: the plugin loading docs (fields) and public bug reports against Claude Code 2.1.x (the array and `version: 2`). D13 said to take the fields "from the values", which reads as one object, so a parser written to it would report every real install as "unknown". The plugin would then go undetected, which breaks Analyst's "setup warns when the plugin is installed" and doctor's duplicate checks. | D13: the v2 layout is spelled out, a single object is also accepted, and an "unknown" state makes setup ask the same clash question. D16 step 4. Steps 11 and 20 cover the array, two records for one id, and the unknown prompt. |

### Warnings
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| W1 | Correctness | Plugin users with several brokers are told to set `AGENT_BUS_URL` in the settings `env`. That reaches the plugin's shim but not a terminal, so `doctor` in a terminal would still FAIL "several brokers" after the fix. That contradicts the Analyst edge case ("the fix is to set `AGENT_BUS_URL`"). | D15: for doctor only, resolution is flag → process env → merged settings `env.AGENT_BUS_URL` → default, with the source named. Step 11 (`SettingsEnv`), Step 15 tests, Step 30. |
| W2 | Correctness | With filesystem isolation on, Claude Code sets `$TMPDIR` to a sandbox dir for sandboxed commands (sandboxing docs). An agent's `doctor` then computes a wake directory the shim doesn't use. That can give a false "path too long" FAIL and a macOS `allowUnixSockets` fix that names the wrong directory. | D15: under `CLAUDECODE` with a `TMPDIR`-derived dir, the wake FAILs become WARNs with "run doctor in a terminal", and the sandbox fix carries the caveat. Step 16 test. |
| W3 | Testing | `runCLI` isolated the Claude config and HOME but not `PATH`. The new doctor test through `runCLI` would run the developer's real `claude --version` and look up their installed `agent-bus`, which breaks round 1's "no test runs `claude`". | Step 5: `runCLI` also sets `PATH` to an empty temp dir. |
| W4 | Architecture fit / Windows | On Windows the manual MCP command is printed exactly when `claude.cmd` is the only CLI (W3 of round 1). It embedded the JSON for `add-json`, which Windows PowerShell 5.1 and `cmd.exe` mangle: the same trap. | D9: the manual command is `claude mcp add --scope user agent-bus -- <exe> shim --broker <url>` with no JSON, POSIX- or PowerShell-quoted per OS. Extra env is named (never valued). Steps 14 and 20. |
| W5 | Parallelisation safety | Step 5 uses `ResolveSetupError` (Step 3), and Step 22 calls `Setup`/`SetupRemove` (Steps 20 and 21). Neither dependency was declared, so a parallel run could start Step 5 or 22 too early. | Architect "Dependencies Between Steps". Steps 5 and 22 state them. |
| W6 | Correctness | The broker sends `broker_version` only to active accounts (`protocol.AccountResponse`), so doctor's "versions differ" compare would misfire for a pending account. A pre-v0.1.0 broker sends none either. | D15 Live row: pending gets no compare, and an active account without a version is a WARN. Step 16. |

### Notes
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| N1 | Cross-file consistency | D16 step 7's "unless the error is a refusal before any change" left the test to the coder. | D16 step 7 and Step 22: doctor runs exactly on nil or `*PartialError`. |
| N2 | Cross-file consistency | The API table gave "a resolution error gives 2" for status/admin/invite but didn't say what `setup` does. | API contract: for setup, "none"/"several" is a refusal (exit 1). |
| N3 | Operational | `install.ps1` on Windows PowerShell 5.1 may not offer TLS 1.2, and its progress bar makes `Invoke-WebRequest` very slow. | D18 and Step 28. |
| N4 | Verification | In a worktree, `.git` is a file. D13's git-root search said "a parent holds `.git`". | D13 and Step 11: a file or a directory. |
| N5 | Verification | An entry `engines` key makes Claude Code 2.0.15–2.1.75 reject the whole `marketplace.json` (marketplace reference). | D20 and Step 24: the test forbids `engines`. |
| N6 | Verification | The macOS `allowUnixSockets` check was a string prefix, so `/tmp/a` would cover `/tmp/ab`. On macOS, `$TMPDIR` is `/var/folders/…`, which is really `/private/var/folders/…`. | D14 and Step 12: whole components, both spellings, and the fix names the resolved dir. |
| N7 | Operational | When an administrator requires the sandbox, project and local `excludedCommands` are ignored, and a Nix store `<exe>` path changes with each upgrade. | D14 and Step 30: the fix goes in user settings, and the WARN notes a `/nix/store/` exe. |
| N8 | Verification | Residual risks from round 1. | Architect risk 1 (`"./"` confirmed), risk 10 (excludedCommands confirmed), new risks 11 (settings `env` to plugin MCP, `CLAUDE_CODE_MCP_ALLOWLIST_ENV`) and 12 (the running Claude Code may not be the CLI setup asked). README caveat in Step 30. |
| N9 | Operational | `CLAUDE_CODE_CHILD_SESSION` is a stricter "inside Claude Code" marker than `CLAUDECODE`, which IDE terminals also set. | Skipped: the "may be the sandbox" wording is harmless (round 1, N4), and stdio MCP children don't get the stricter marker. |

### Decisions (for the user)
| ID | Severity | Finding | Options | Recommendation |
|----|----------|---------|---------|----------------|
| — | — | none | — | — |

W1 lets doctor read `AGENT_BUS_URL` from the Claude Code settings. This doesn't change the default-broker rule Liz chose. It applies only to doctor's report, so that doctor sees the broker the plugin's shim gets. `setup`, `status`, `admin`, `invite` and `shim` keep D1 unchanged.

### Overrides earlier rounds
- Round 1 left "the manual command" as POSIX-quoted JSON (Step 14 test: "a POSIX-quoted JSON in the manual command"). This round replaces it with the JSON-free `claude mcp add … --` form, quoted per OS (W4), because the Windows case it serves can't pass JSON safely.

### Residual risks (couldn't be verified offline)
- From which Claude Code version a marketplace entry with no `plugin.json` can carry inline `mcpServers` and `hooks`. Still not in the docs.
- Whether a macOS `allowUnixSockets` directory covers the sockets in it, and in which spelling (H2).
- Whether the settings `env` reaches plugin MCP servers (strongly implied by the env-vars docs; H-check before the README claims it).
- The `installed_plugins.json` v2 shape comes from public bug reports and community docs, not from Anthropic's reference. D13's single-object fallback and the "unknown" prompt cover a change.
- The 2.1.139 gate reads the CLI's version, which may not match an IDE's bundled Claude Code (risk 12).

### Verdict
Blockers fixed, verify next round

---

## Round 1 — 2026-12-04

**Summary:** The plan is sound and fits the repo's shape: dispatch in `main.go`, injected `Env`s, one new package per concern, docs in the same commit. The architect's open plugin-format assumptions were checked against the current Claude Code docs and changelog, and almost all hold (see Residual risks). The main problem was the exec-form hooks. `args` only exists from Claude Code 2.1.139. On an older version, setup's hook would exit 2 on every stop, which *blocks* the stop and loops. The plugin's `sh` hook would also make `sh` read the hook JSON from stdin as a script, a command-injection path. Both are fixed: setup gates its hook on the version, and the plugin's hook is shell form. The other fixes are smaller: error mapping, test isolation, the Windows `claude.cmd` quoting trap, where the local settings file lives, the `gh` token, and a tighter plugin-root test. Lenses with nothing found: Data integrity (no DB or schema change), Scope (nothing beyond Analyst.md), Parallelisation safety (the file locks hold; new edits stay in steps that already own those files).

### Carried over from Round 0
none (first round)

### Blockers (applied)
| ID | Lens | Finding | Where fixed |
|----|------|---------|-------------|
| B1 | Security | The plugin's Stop hook was exec form with `command: "sh"`. Claude Code before 2.1.139 ignores `args` and runs `command` through a shell, so a bare `sh` reads the hook's JSON input from stdin as a script. A `$(…)` inside a JSON string (the last assistant message can carry peer-influenced text) then runs. | Architect D3: the plugin hook is shell form, `sh "${CLAUDE_PLUGIN_ROOT}/plugin/agent-bus-launch" hook stop`, with no `args`, and the entry's exact JSON shape is given (the MCP server keeps `args`). D20 and Step 24 test the form. |
| B2 | Correctness | Setup's exec-form hook on Claude Code before 2.1.139 runs `agent-bus` with no arguments: usage text and **exit 2**. For a Stop hook, exit 2 blocks the stop and feeds stderr back to Claude, on every stop, so the session loops. | Architect D6 (new "Minimum Claude Code version" bullet): setup reads `claude --version`. Below 2.1.139 the hook step fails with the update fix, and the other steps run. With an unknown version it writes the hook and prints the minimum. D15: doctor FAILs an exec-form hook on an old Claude Code, and may run `claude --version`. Steps 14, 17, 20 and 30. |

### Warnings
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| W1 | Correctness | `ResolveSetupError` mapped only "none" and "several". `Resolve` also fails on a file with a bad `url` or an unreadable `brokers/` dir, and the shim would then have no text for that error. | D2: a third, fallback text that carries the error and its path, plus the doctor hint. Step 3 tests it. |
| W2 | Correctness | A broker file whose name isn't `PathFor(url)` (hand-copied or renamed) would resolve, and then `Load` would look for another file and say "not set up". | D1: such a file makes the default fail, naming the path and URL. A missing `brokers/` dir is `NoBrokerError`. Step 1 tests it. |
| W3 | Architecture fit / Windows | On Windows, running `claude.cmd` (npm install) goes through `cmd.exe`, which mangles the quotes in the `add-json` JSON argument. | D9: only `claude.exe` is run. A `.cmd`-only install counts as "no usable CLI", so setup prints the manual command. Step 14. |
| W4 | Cross-file consistency | Step 22 ran doctor "after a setup that changed anything", while D16 and Analyst.md run it after every setup past the confirmation, including a no-change or partial run. | Step 22 reworded to match D16 step 7 (not after `--remove`). |
| W5 | Testing | Existing `main_test.go` assertions expect "no broker URL" (`TestAdminUsageErrorsExit2` "no broker", `TestInviteNeedsABrokerAndPrintsTheCommand`) and would break. `runCLI` isolates the broker dir but not the Claude config, so the new doctor and install-skills tests could read the developer's real `~/.claude` and run their `claude`. The Nix build also runs these tests in its sandbox. | Step 5: update both tests. `runCLI` also sets `CLAUDE_CONFIG_DIR`, `CLAUDE_CODE_PLUGIN_CACHE_DIR` and `HOME`/`USERPROFILE` to temp dirs, and no test may need the network or `claude`. Steps 18 and 19 use `runCLI`. Step 19's symlink case skips where symlinks can't be made. |
| W6 | Verification (config outside source) | Since Claude Code 2.1.211, inside a git repo `.claude/settings.local.json` lives at the repository root, not the cwd. Doctor's plugin-enabled (D13) and sandbox (D14) checks read only the cwd. | D13: also read the git-root local file, where the root wins, and name the directory checked. The WARN wording allows for managed settings that weren't read. D14 and Steps 11 and 12. |
| W7 | Operational | The release workflow's `gh release` steps had no token; `gh` needs `GH_TOKEN` in Actions. | D18: `GH_TOKEN: ${{ github.token }}` on the `gh` steps. Step 29. |
| W8 | Verification (paths) | The repo root is the plugin root, so any future root `agents/`, `commands/`, `output-styles/`, `themes/`, `workflows/`, `monitors/`, `.lsp.json` or root `SKILL.md` would silently become plugin components. D20 forbade only `.mcp.json`, `hooks/hooks.json`, `plugin.json` and `bin/`. | D20: the forbidden list is extended. Step 24. |
| W9 | Cross-file consistency | Step 20 tests "no CLI calls when the entry already matches", but D9 didn't say so. | D9 item 3. |
| W10 | Verification (symbols) | An entry's `hooks` must be an inline object mapping event names to matcher arrays. A path or an array passes `validate` but fails at load. D3 didn't give the shape. | D3: the exact `mcpServers` and `hooks` JSON. D20 tests that `hooks` is an inline object. |

### Notes
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| N1 | Verification | Architect risks 1–3 and 8 were open assumptions. | Risks updated with the checked facts and the docs they came from. What stays unconfirmed is listed below. |
| N2 | Verification | The sandbox keys are `sandbox.network.allowUnixSockets` and `sandbox.network.allowAllUnixSockets`. `excludedCommands` uses the `Bash(...)` rule syntax over the whole call text. | D14 and Step 12 name the full keys and the matching rule. |
| N3 | Completeness | README: plugin users with several brokers can't add `--broker` to the plugin's MCP entry. The Hermes section assumes `--broker` is required. | D2 text and Step 30: `AGENT_BUS_URL` via the shell or the settings `env`; re-check the Hermes section; state the minimum version. |
| N4 | Verification | `CLAUDECODE` is set in Bash, hooks and MCP children, and also in IDE terminals. | Risk 8: the hint may show in an IDE terminal, which is harmless with its "may be" wording. No design change. |
| N5 | Correctness | Doctor doesn't read managed settings, so a managed `enabledPlugins` could make the plugin verdict wrong. | Not fixed beyond the WARN wording in D13: managed sources vary by OS and MDM, and reading them is out of proportion for a diagnostic. |

### Decisions (for the user)
| ID | Severity | Finding | Options | Recommendation |
|----|----------|---------|---------|----------------|
| — | — | none | — | — |

B1 changes the plugin's hook from exec form to shell form. This doesn't overturn Liz's Phase 2 decision. That decision covers the hook *setup writes* (D6), which stays exec form, now gated on the version. The plugin hook's form was the architect's choice. Shell form is the only form that is safe on every Claude Code version, and `claude plugin validate` accepts it because the path is quoted.

### Overrides earlier rounds
- none

### Residual risks (couldn't be verified offline)
- That `"source": "./"` (as opposed to `"."`) is accepted. Step 24's `claude plugin validate .` settles it, with `"."` as the fallback.
- From which Claude Code version a marketplace entry with no `plugin.json` can carry inline `mcpServers` and `hooks`. Not in the docs.
- The exact nesting of `installed_plugins.json`. The docs name only `scope`, `installPath` and `version`, and there is no install on this machine to read. D13's lenient walk and the "unknown" WARN cover it.
- Sandbox (H2): whether a macOS `allowUnixSockets` directory prefix covers the sockets in it, and whether `excludedCommands` works when `allowUnsandboxedCommands` is `false` (Architect risk 10).
- Whether an `AGENT_BUS_URL` in the settings `env` block reaches plugin MCP server processes. The README text in Step 30 should be checked by hand (H-step) before it is claimed.

### Verdict
Blockers fixed, verify next round
