# Eval Report: Onboarding (P3 + P4)

> Phase 5 — Post-implementation evaluation. Run after sdd-coder completes.
> Evaluator had no access to the coder's reasoning — fresh context only.

## Computational Sensors

| Check | Result |
|-------|--------|
| `go vet ./...` | ✅ clean |
| `GOOS=windows go vet ./...` | ✅ clean |
| `gofmt -l .` | ✅ no files |
| `just test` (`go test -race -cover ./...`) | ✅ all packages pass |
| Coverage | ✅ broker 85.7%, enroll 81.0%, client 93.0%, shim 92.3%; spec thresholds met (invites.go 82.8%, enroll/admin.go 82.2%, enroll/invite.go 93.3%, all >= 80%) |

## Semantic Evaluation

| Criterion | Verdict | Detail |
|-----------|---------|--------|
| CONTRACT | ✅ | All 7 new files exist; every modified file changed as described; all 29 `[x]` tasks present in code. |
| BEHAVIOUR | ✅ | Every Analyst behaviour present (cap removal, invites, admin CLI, `--fingerprint`, TOFU hint, audit lines). |
| EDGE CASES | ✅ | Each Analyst edge-case row has code and a test. |
| TESTS | ⚠️ | `adminErr` untested; `AdminMax` broker-error branch and `apiMsg` partly untested. |
| PATTERNS | ✅ | README, both SKILL.md files, shim texts and CLAUDE.md updated; no hostnames or personal paths; platform code untouched. |
| COVERAGE | ✅ | Stated thresholds met. |
| NO EXTRAS | ⚠️ | `adminErr` pin advice on admin calls is not in the spec. |

Accepted by the user before this eval (not a finding): `admin invite` prints the broker URL from the hostmaster's own broker file; if that URL is reachable only by the hostmaster, the printed command won't work for others.

## Findings

- **TESTS** — `internal/enroll/admin.go:82` `adminErr` is 0.0% covered (the `PinError` branch has no test). `admin.go:216` `AdminMax` (75%): broker-error branch untested. `admin.go:95` `apiMsg` (75%). `AdminReject`/`AdminRemove` (83%/80%): `wrong_state` / `no_such_account` refusal branches only partly covered. Broker DB-error branches in `invites.go` (`CreateInvite` 80%, `inviteFor` 83%, `listInvites` 82%) are untested; acceptable, no non-error path is missing.
- **NO EXTRAS** — `internal/enroll/admin.go:82-88` `adminErr` appends "run `agent-bus unpin --broker URL` only if you know the broker's key changed" to pin failures on admin calls. The Analyst asks for pin advice only on `pin`/`register`.

## Triage

| ID | Criterion | Finding | Decision |
|----|-----------|---------|----------|
| E1 | TESTS | Untested error branches in `internal/enroll/admin.go`: `adminErr` PinError branch, `AdminMax` broker-error branch, `apiMsg`, wrong_state/no_such_account in `AdminReject`/`AdminRemove` | fix |
| E2 | NO EXTRAS | `adminErr` pin advice on admin calls is outside the spec | 🔷 user decides: keep it and add it to the spec (then E1 tests it), or remove it |

## Chosen for fix round

- E1: add tests for the error branches in `internal/enroll/admin.go` listed above. If E2 is answered "remove", drop `adminErr` and its call sites and test only the remaining branches. If "keep", test `adminErr` and amend the spec.

## Verdict

- [ ] **PASS**
- [x] **PARTIAL PASS** — two ⚠️ (E1 to fix, E2 awaiting user); not archived, not pushed
- [ ] **FAIL**
