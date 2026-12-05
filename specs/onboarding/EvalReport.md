# Eval Report: Onboarding (P3 + P4)

> Round 1 is below (E1, E2). Round 2 (re-eval after fix round 1) follows at the end.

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
| E2 | NO EXTRAS | `adminErr` pin advice on admin calls is outside the spec | keep (user answered (a)): spec amended in Analyst.md ("Pin failures"); E1 tests it |

## Chosen for fix round

- E1: add tests for the error branches in `internal/enroll/admin.go` listed above, including the `adminErr` PinError branch (E2 answered keep; spec already amended).

## Verdict

- [ ] **PASS**
- [x] **PARTIAL PASS** — two ⚠️ (E1 to fix, E2 kept by the user's decision); not archived, not pushed
- [ ] **FAIL**


---

# Round 2 (re-eval after fix round 1)

## Computational Sensors

| Check | Result |
|-------|--------|
| `go vet ./...`, `GOOS=windows go vet ./...`, `gofmt -l .` | ✅ clean |
| `go test -race -cover ./...` | ✅ all pass; enroll 84.2%, broker 85.7%, client 93.0%, shim 92.3% |

## Semantic Evaluation

| Criterion | Verdict | Detail |
|-----------|---------|--------|
| CONTRACT | ✅ | All 7 new files and every modified file as described; 29/29 tasks in code. |
| BEHAVIOUR | ✅ | Every Analyst behaviour present. |
| EDGE CASES | ⚠️ | Two rows handled in code but without a direct test. |
| TESTS | ✅ | E1 closed: `adminErr` and `apiMsg` 100%. |
| PATTERNS | ✅ | README, both SKILL.md, CLAUDE.md consistent; no hostnames; no stale text. |
| COVERAGE | ✅ | Thresholds met; `cmd/agent-bus/main.go:305` `runInvite` 77.8% (minor). |
| NO EXTRAS | ✅ | `adminErr` advice is the recorded E2 decision. |

## Findings

- **EDGE CASES** — "`register --invite` against a pre-change broker, client must not claim active unless the broker says active": code is right (`internal/enroll/enroll.go:347-352`) but no test fakes an old broker answering pending to a register with `--invite` (`enroll_test.go:536` covers the new broker only).
- **EDGE CASES** — "`register --fingerprint` matching while the file already holds a credential: replacement confirmation still asked": code is right (`enroll.go` ~305-312) but the only credential-present tests (`enroll_test.go:339-355`) pass no fingerprint.
- **COVERAGE** — `cmd/agent-bus/main.go:305` `runInvite` 77.8%.

## Triage (round 2)

| ID | Criterion | Finding | Decision |
|----|-----------|---------|----------|
| E3 | EDGE CASES | No test: `register --invite` against an old broker answering pending must print pending, not active | fix |
| E4 | EDGE CASES | No test: `register --fingerprint` matching with an existing credential still asks the replacement confirmation | fix |
| E5 | COVERAGE | `runInvite` 77.8%; add a test for its uncovered error path(s) | fix (cheap, below the 80% bar) |

## Chosen for fix round

- E3, E4, E5 (tests only; no behaviour change).

## Verdict (round 2)

- [ ] **PASS**
- [x] **PARTIAL PASS** — three ⚠️ test gaps, all going to the coder; not archived, not pushed
- [ ] **FAIL**


---

# Round 3 (re-eval after fix round 2)

Only tests changed since round 2 (`cmd/agent-bus/main_test.go`, `internal/enroll/enroll_test.go`); no production code differs.

## Computational Sensors

| Check | Result |
|-------|--------|
| `go vet ./...`, `GOOS=windows go vet ./...`, `gofmt -l .` | ✅ clean |
| `go test -race -cover ./...` | ✅ all pass (changed packages re-run with `-count=1`); enroll 84.2%, broker 85.7%, client 93.0%, shim 92.3% |
| `runInvite` | ✅ 100% (was 77.8%) |

## Semantic Evaluation

| Criterion | Verdict | Detail |
|-----------|---------|--------|
| CONTRACT | ✅ | Unchanged since round 2. |
| BEHAVIOUR | ✅ | Unchanged. |
| EDGE CASES | ✅ | E3: `TestRegisterWithInviteAgainstOldBrokerReportsPending` (old broker answers pending; client sends the code, prints "waiting for the hostmaster's approval", never "active"). E4: `TestRegisterWithMatchingFingerprintStillConfirmsReplacement` (decline keeps the old credential and sends nothing; `yes` replaces). |
| TESTS | ✅ | Both new tests assert the behaviour, not just run the path. |
| PATTERNS | ✅ | No production change. |
| COVERAGE | ✅ | E5 closed. |
| NO EXTRAS | ✅ | Tests only. |

## Triage (round 3)

| ID | Criterion | Finding | Decision |
|----|-----------|---------|----------|
| E3 | EDGE CASES | old-broker pending test | closed |
| E4 | EDGE CASES | fingerprint with credential test | closed |
| E5 | COVERAGE | `runInvite` coverage | closed |

## Chosen for fix round

None.

## Verdict (round 3)

- [x] **PASS** — all criteria met; archived. Not pushed: the user's delivery decision is a PR from `onboarding`, opened after approving a push; branch `onboarding` also has no upstream, so the baseline push rule cannot apply.
- [ ] **PARTIAL PASS**
- [ ] **FAIL**
