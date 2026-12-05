# Critic Review: Setup tooling (P9)

> Phase 3 — Plan stress-test, in rounds. Newest round first.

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
