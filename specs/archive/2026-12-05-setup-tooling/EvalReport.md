# Eval Report: setup-tooling

> Phase 5 — Post-implementation evaluation. Run after sdd-coder completes.
> Evaluator had no access to the coder's reasoning — fresh context only.

## Computational Sensors

| Check | Result |
|-------|--------|
| go vet ./... | ✅ clean |
| GOOS=windows / darwin go vet ./... | ✅ clean |
| gofmt -l . | ✅ empty |
| go test -race -cover ./... | ✅ all packages pass |
| Coverage (lowest) | cmd/agent-bus 58.9%, platform 38.5%, identity 69.1% (unchanged, no threshold in spec); new packages: doctor 92.2%, claudecfg 85.6%, enroll 84.9%, skills 92.3%, tools/release 83.1% |
| Frontend | n/a |

## Semantic Evaluation

| Criterion | Verdict | Detail |
|-----------|---------|--------|
| CONTRACT | ✅ | Every listed file exists and matches; CLI exit codes and `marketplace.json` match |
| BEHAVIOUR | ⚠️ | install.ps1 upgrade limit (E1); Windows scripts unverified (E4) |
| EDGE CASES | ⚠️ | E1; `runShim` single/multi-broker wiring untested end to end (E3) |
| TESTS | ✅ | Tests exist per area, error branches covered |
| PATTERNS | ⚠️ | Injected-GOOS branches outside `internal/platform` (E2); CLAUDE.md wording (E2) |
| COVERAGE | ✅ | No threshold in spec; suite passes |
| NO EXTRAS | ✅ | Extras are all Architect decisions (D4, D18, marketplace description) |

## Findings

- install.ps1 lines 87-94: a second upgrade fails with "`.old` is still in use" while a shim from the previous upgrade still runs, though the Analyst says the binary is replaced even while running. The code follows Architect D18 as written. Also, an interruption between the two renames leaves no `agent-bus.exe` (never half-written).
- Platform branches on GOOS outside `internal/platform`: `internal/enroll/setup.go` (98, 467), `internal/doctor/checks.go` 38, `internal/doctor/claude.go` (30, 256, 342, 364), `internal/claudecfg`, `cmd/agent-bus/main.go` 311. GOOS is injected and tested. CLAUDE.md still calls `internal/platform` "the only place".
- `runShim` (`cmd/agent-bus/main.go` 634-690) has 0% coverage; `shim.ResolveSetupError` itself is unit-tested.
- install.ps1 and the Windows tests were written without PowerShell (status.json, step 28); release.yml not linted (step 29). Both were recorded by the coder.

## Triage

| ID | Criterion | Finding | Decision |
|----|-----------|---------|----------|
| E1 | BEHAVIOUR | install.ps1 second upgrade fails while the previous `.old` is in use; Analyst says replace even while running, Architect D18 specifies the current flow | fix — user decided: unique `.old` name per upgrade, best-effort cleanup of stale ones, add a test |
| E2 | PATTERNS | GOOS string branches outside `internal/platform` | fix (docs only): reword the CLAUDE.md platform bullet to say the injected-GOOS branches (command quoting, config paths, claude lookup) live in enroll/doctor/claudecfg. The code stays: injected, tested, and the Analyst allows it |
| E3 | EDGE CASES | `runShim` wiring untested | accept — process entry point like `main`; the resolution logic (`Resolve`, `ResolveSetupError`) is unit-tested, so the gap is wiring only |
| E4 | BEHAVIOUR | Windows installer and release.yml unverified on real systems | accept — no Windows machine or actionlint here; recorded by the coder and the README, and the spec's H3 check is a human step. Stays open as a manual check |

## Chosen for fix round

- E2: CLAUDE.md wording only.
- E1: install.ps1 uses a unique `.old` name per upgrade, removes stale `.old*` files best-effort, and gets a test (user decision).

## Round 2 (after fix commit 147b7df)

- E1 verified: install.ps1 now uses a unique `agent-bus.exe.old-<guid>` name, removes stale `.old*` best effort, and the stale-running case has a test (`TestInstallPSSecondUpgradeWithStaleOldStillRunning`; Windows-only, compiles under `GOOS=windows go vet`, skipped here, so still part of the E4 manual check).
- E2 verified: the CLAUDE.md platform bullet now names the injected-GOOS branches in enroll, doctor and claudecfg.
- Sensors re-run: go vet (linux, windows), gofmt, `go test -race -cover ./...` all clean; coverage unchanged.
- Remaining: E3 and E4 accepted with stated reasons (above). E4 stays a manual check on a real Windows machine and a real tag release.

## Round 3 (E4: Windows validation, on a real Windows 11 machine)

`go test -race -cover ./...` on Windows (Go 1.26.6, MinGW gcc for `-race`) first failed 30 tests in four packages. Causes:

| ID | Finding | Kind | Fix |
|----|---------|------|-----|
| W1 | `~/.claude.json` project keys are `C:/dir` (and sometimes also `c:/dir`); `Registrations` looked up `C:\dir`, so doctor and setup missed local-scope MCP registrations on Windows | **real bug** | `platform.SamePath` (Windows: either slash, any case); `claudecfg.projectEntry` prefers an exact key, then the first equivalent key in sorted order; the plugin `projectPath` match uses it too; Windows-only regression test |
| W2 | install.ps1 tests: `Get-FileHash` not found | test harness | `go test` started from pwsh 7 hands its PSModulePath to `powershell.exe` 5.1, which then loads 7's Utility module. The test now removes PSModulePath (pwsh does the same when it starts powershell.exe). install.ps1 unchanged and still targets 5.1 |
| W3 | Fixtures spliced Windows paths into JSON without escaping | test fixtures | JSON-quote them (`jsonString`, `jq`) |
| W4 | Mode-bit checks (0600/0640) on Windows | test fixtures | `checkMode` skips them on Windows, as `platform.LooseMode` does |
| W5 | The fake `claude` CLI was named `claude`; on Windows `FindClaude` accepts only `claude.exe` | test fixtures | Name it per OS |
| W6 | Plugin and sandbox rows are Linux/macOS-only but the doctor tests used the host GOOS | test fixtures | `f.unixOnly()` sets GOOS to linux; the expected sandbox pattern is built with `ShellQuote` |
| W7 | Sandbox socket-path matching used `filepath.Clean`, which turns `/` into `\` on a Windows host | test-only on real systems (the sandbox is skipped on Windows) | `path.Clean` (the sandbox exists only on Linux and macOS) |
| W8 | Setup writes the exe with forward slashes on Windows (by design); tests compared against `f.exe` | test fixtures | Compare with `f.written()` |

After the fixes:
- `go test -race -cover ./...` on Windows: all 19 packages pass, including the five install.ps1 tests (`TestInstallPSSecondUpgradeWithStaleOldStillRunning` included) under real Windows PowerShell 5.1.
- `go vet ./...` for windows, linux and darwin, plus `gofmt -l .`: all clean.
- A real `agent-bus doctor` run on this machine read the actual `~/.claude.json` (duplicate-case project keys included) and reported correctly.
- Still open from E4: release.yml has not been linted (no actionlint) or exercised by a real tag release.

## Verdict

- [ ] **PASS**
- [x] **PARTIAL PASS**: E1 and E2 fixed and verified. E3 accepted. E4 verified on Windows (W1 fixed; W2 to W8 were test-harness issues), except release.yml, which stays a manual check at the first tag release
- [ ] **FAIL**
