# Eval Report: Capability negotiation

> Phase 5 — Post-implementation evaluation. Run after sdd-coder completes.
> Evaluator had no access to the coder's reasoning — fresh context only.
> Evaluated at HEAD f3f9cda on branch meeting-room.

## Computational Sensors

| Check | Result |
|-------|--------|
| gofmt -l . | ✅ empty |
| go vet ./... | ✅ 0 errors |
| GOOS=windows go vet ./... | ✅ 0 errors |
| just test (go test -race -cover ./...) | ✅ all packages pass |
| Coverage | ✅ protocol 100%, shim 91.4%, client 91.3%, broker 84.9%, enroll 76.5%, tools/release 78.5%; cmd/agent-bus 16.5% (main wiring) |
| nix flake check / nix build parity | ✅ run by the operator with user authorisation: flake check passed (x86_64-linux only); `agent-bus version` from nix build = `v0.0.0+dev.f3f9cda` = `just version` |
| `just release` with a version | not run, by design (Risk 9) |

## Semantic Evaluation

| Criterion | Verdict | Detail |
|-----------|---------|--------|
| CONTRACT | ✅ | Every Architect.md file exists and matches C1–C12. |
| BEHAVIOUR | ✅ | All Behaviour items present. |
| EDGE CASES | ✅ | All 17 rows handled and tested (Nix/just parity checked by the operator). |
| TESTS | ⚠️ | Gaps listed under Findings. |
| PATTERNS | ✅ | Skills, README, CLAUDE.md updated; justfile valid by inspection (PowerShell not executed). |
| COVERAGE | ✅ | Within thresholds for touched packages. |
| NO EXTRAS | ✅ | Nothing outside the spec. |

## Findings

- **E1 (TESTS ⚠️)** `internal/shim/room.go:217-241`: the `RequireFeature` gate in `rejoinAsUpdate` (required by tasks step 15 when the mirror already holds a room) has no test; its three branches (session gone, replaced, local refusal) are at 0%.
- **E2 (TESTS ⚠️)** `internal/broker/server_negotiate.go:49-55`, `:74-76`: the malformed-JSON and oversized-body branches of `decodeOptional` and the open with no bearer credential are untested. `:101-104`, `:128-131` (store errors) also untested.
- **E3 (TESTS ⚠️)** `internal/client/negotiate.go:25-29`: `MissingFeatureError.Error()` never executed.
- **E4 (TESTS ⚠️)** `internal/shim/negotiate.go:123, 179, 239-248`: `NoteSyncFailure` with a non-current token, the 401 branch of `negotiateLocked`, and the gate's 401-drop and non-401 error returns are untested (the step-2 401 test covers only `room_join`); `tools.go` `missingFeatureText` default-feature branch uncovered.
- **E5 (TESTS ⚠️)** `tools/release/main.go:90-92, 99-101, 120-122, 129-135`: git-failure paths and the rollback after the tag was made are untested.
- **E6 (bookkeeping)** tasks.md step 24 is unchecked and missing from `status.json` `completed_steps`, although `tools/release/main_test.go` exists and covers every listed case.

## Triage

| ID | Criterion | Finding | Decision |
|----|-----------|---------|----------|
| E1 | TESTS | rejoinAsUpdate gate untested | fix |
| E2 | TESTS | broker open/decode error branches untested | fix |
| E3 | TESTS | MissingFeatureError.Error untested | fix |
| E4 | TESTS | shim gate/401 branches untested | fix |
| E5 | TESTS | release rollback after tag untested | fix |
| E6 | bookkeeping | step 24 unchecked | fix (check the box, add 24 to status.json) |

No 🔷 user decisions: all are missing tests or bookkeeping, no spec disagreement.

## Chosen for fix round

1. E1 add shim tests for the `rejoinAsUpdate` gate (session gone, replaced, local refusal).
2. E2 add broker tests: malformed JSON body, oversized body, no bearer credential at open; store-error branches where reachable without contortion.
3. E3 test `MissingFeatureError.Error()` (client side and local refusal).
4. E4 add shim tests for the `negotiateLocked` 401, the gate's 401 and non-401 returns on a non-`room_join` tool, `NoteSyncFailure` with a stale token, and the `missingFeatureText` default branch.
5. E5 add a release test for rollback after the tag exists (and a git-failure path if cheap).
6. E6 tick step 24 in tasks.md and add 24 to `status.json` `completed_steps`.

Fix tests only; change production code only if a test reveals a bug. Do not run `just release` or `nix`.

## Round 2 (HEAD 28eada0, after fix round 1)

Sensors: gofmt empty; go vet and GOOS=windows go vet clean; `go test -race -cover ./...` green (broker 85.2%, client 92.7%, shim 92.1%, tools/release 82.3%, protocol 100%); fresh `-count=1 -race` run of shim, broker, client and tools/release green. The nix results above (at f3f9cda) still hold: the fix commit changed only test files, tasks.md and status.json (production code diff f3f9cda..28eada0 is empty).

| ID | Result |
|----|--------|
| E1 | Fixed: `TestRejoinAsUpdateGateLocalRefusal`, `...Replaced`, `...SessionGoneJoinsNormally` |
| E2 | Fixed: `TestOpenMalformedOversizedAndCredentiallessBodies`. Store-error branches (`server_negotiate.go` ~101-104, 128-131) remain untested: accepted, they need a failing store and are defensive 500s outside this feature's behaviour |
| E3 | Fixed: `TestMissingFeatureErrorText` |
| E4 | Fixed: `TestNoteSyncFailureIgnoresAStaleToken`, `TestOpenStep2UnauthorizedStoresNoSession`, `TestGateUnauthorizedOnRoomInfoDropsTheSession`, `TestGateOtherErrorKeepsTheSession`, `TestMissingFeatureTextNamesAnUnknownFeature` |
| E5 | Fixed: `TestFailureAfterTheTagRemovesTheTagAndRollsBack`, `TestNotARepositoryFailsBeforeWriting` |
| E6 | Fixed: step 24 ticked, 24 in `completed_steps` |

All seven criteria now PASS. The semantic criteria were already clean in round 1 and no production code changed since.

## Verdict

- [x] **PASS** (the store-error gap in E2 is accepted with the reason above)
- [ ] **PARTIAL PASS**
- [ ] **FAIL**

Push: not eligible. The Analyst.md baseline HEAD is ce1f0ca, but upstream is now f3f9cda (the user pushed), so the upstream moved since the baseline.
