# Critic Review: Capability negotiation

> Phase 3 — Plan stress-test, in rounds. Newest round first.

## Round 4 — 2026-12-04

**Summary:** No code outside `specs/` changed since round 3 (last code commit `64cf957`), so the earlier verifications still hold. Re-checked against the code:
- `Session.drop` takes `s.reg`;
- `start` reads the token under `m.mu`, so the lock order is `m.mu` then `s.mu`, and the planned `Note*` calls fit it;
- `Tracker.Forget` blocks the deferred `Touch`;
- the `sync` handler has one success write;
- `account` answers every status;
- `main.go` builds the shim client from `CheckSetup`'s config;
- both old-broker tests still use the wording that steps 14–15 replace.

This round found no blockers. The four warnings are gaps that would have stopped a coder or left a path undefined:
- `internal/client/accounts.go` calls `do` seven times and was in no step;
- step 8's Done could not compile against a `do` signature that only step 9 changes;
- step 16's old-broker stub assertion ("no request at all after the open") cannot hold while the mirror long-polls `/v1/sync`;
- `RequireFeature` had no defined outcome for a re-declaration that fails on transport or with a 5xx.

No 🔷 decisions.

Other lenses:
- Security: none found beyond N3.
- Data integrity: none (no schema).
- Scope: none found.
- Parallelisation: the declared locks hold. W1 adds `accounts.go` to step 9, which is already in the client track.

### Carried over from Round 3
| Item | User's answer | Where fixed |
|------|---------------|-------------|
| — | none (round 3 had no decisions) | — |

### Blockers (applied)
| ID | Lens | Finding | Where fixed |
|----|------|---------|-------------|
| — | — | none | — |

### Warnings
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| W1 | Verification (files) | `internal/client/accounts.go` calls `c.do` seven times (`Register`, `AccountStatus`, the admin methods). Step 9 changes `do`'s signature but named only `client.go` and `rooms.go`, and Files to Modify left it out. `client_test.go` also calls `c.do` directly. | Architect Files to Modify; tasks step 9 |
| W2 | Completeness (step order) | Step 8 has `DeclareFeatures` pass `DeclareTag` to `do`, but `do` takes a feature tag only from step 9, so step 8's Done (`go build ./...`) could not pass as written. | tasks step 8 (tags added in step 9) |
| W3 | Testing | Step 16 required that "no request at all reaches the stub after the open". The mirror starts at `onRegister` and long-polls `/v1/sync`, so that cannot hold. If the stub does not answer `/v1/sync`, each failed sync marks the view stale (D2), and the room call then declares, which would make the test fail for the wrong reason. | tasks step 16 (the stub answers `/v1/sync`; the assertion excludes it) |
| W4 | Correctness | C7 defined `RequireFeature`'s re-declaration outcomes for 200, 401, 426, a code-less 404/405 and the `ClientRequires` check, but not for a transport failure, a 5xx/503 or a 400. D2 makes re-declaration happen after every failed sync, so this path is common while a broker restarts. | Architect C7 (the error is returned unchanged, the view's flags are kept, nothing is dropped); tasks steps 11, 16 |

### Notes
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| N1 | Correctness | C3 said `features` is "non-nil even when the list is empty, so a mismatch can be told apart", but `encoding/json`'s `omitempty` drops an empty slice whether or not it is nil. Harmless today (`protocol.Features` has `rooms`), and the client decides by its own `SameBuild`. | Architect C3 (the claim is replaced by "the client never infers same build from the field") |
| N2 | Correctness | If `Ensure` stores the token before the view, the mirror's first `NoteBrokerVersion` can compare against an empty view and mark it stale, which costs one needless declaration. | Architect C7; tasks step 12 (one critical section, before `onRegister`) |
| N3 | Security / robustness | A build with a hand-stamped version that fails `ValidVersion` (a space, more than 64 bytes) would get `400` on every session open. As a broker, it would make every client reject its answers. | Architect C9; tasks step 19 (`main.go` falls back to `dev`, printing included) |
| N4 | Operational | When `OpenSession` rejects an open answer as `bad response` (an over-limit `broker_version`), the broker has already created the session. It lingers until the sweeper reaps it. | Skipped: the broker is trusted and pinned, so this needs a broken broker, and the sweeper already bounds it. |
| N5 | Security | `just release {{v}}` interpolates the argument into a shell line. | Skipped: only the human types it, and C10 check 1 rejects anything that is not `vX.Y.Z` before any write. |

### Decisions (for the user)
| ID | Severity | Finding | Options | Recommendation |
|----|----------|---------|---------|----------------|
| — | — | none | — | — |

### Overrides earlier rounds
- R2's step 16 wording "no request at all reaches the stub after the open" becomes "no request other than `/v1/sync`" (W3). The intent is unchanged: no declaration and no room route.

### Residual risks (couldn't be verified offline)
- Rounds 1–3's residual risks still apply:
  - Nix's dirty flag on staged files;
  - the `buildGoModule` check-phase scope;
  - the C2 suffix rule;
  - just/Nix parity only on a tree without untracked files;
  - the `tools/release` test isolation on the Windows and macOS CI runners.
- In a rollback from a new broker to a pre-negotiation build that still serves rooms, a shim seated in a room is treated as names-only, so `room_leave` refuses locally. The seat is released when the session ends. This follows the Analyst rule ("no version means names-only"); the README's "upgrade the broker first" wording (step 28) covers it.

### Verdict
Approved

---

## Round 3 — 2026-12-03

**Summary:** Rounds 1 and 2 hold against the code:
- `drop` takes `s.reg`, so the lock rule is still needed;
- `keeper.restore` is at `admin.go:316`;
- the mirror's generic error branch is the only one that sets `m.health`;
- `FetchAttachment` calls `apiError` outside `send`;
- `writeErr` writes only code and message;
- `deleteSelf` calls `tracker.Forget`;
- the server-side routes never answer a plain 404.

No decisions carried over. This round found one blocker. **B1:** C3 left `features` out of the open answer for a client with no version, while the Analyst says the broker includes them when either version "is `dev` or empty", and Architect.md lets the Analyst win outside C6 and C10.

The warnings are about details that would break during implementation:
- step 9 changes the client so that the old-broker wording tests fail, yet steps 12–13 required "existing tests green";
- the step-2 features source was left open, and every shim test client sends no version;
- `SetBuild` was not safe under `-race`;
- two drop paths would show the "expired while disconnected" notice.

No 🔷 decisions.

Other lenses:
- Security: none found beyond N1 and N7.
- Data integrity: none (no schema).
- Scope: none found.
- Parallelisation: the declared locks hold; the justfile lock named the wrong step (N2).

### Carried over from Round 2
| Item | User's answer | Where fixed |
|------|---------------|-------------|
| — | none (round 2 had no decisions) | — |

### Blockers (applied)
| ID | Lens | Finding | Where fixed |
|----|------|---------|-------------|
| B1 | Correctness (Analyst) | C3 set `features` only "when the request carried a version". The Analyst says: "When the build versions differ, or either is `dev` or empty, the broker must include its features in the answer." Architect.md lets the Analyst win except at C6 and C10. Including the field for a versionless client is harmless, because old shims ignore unknown fields and the client is still served as names-only, with no second step expected. | Architect C3, API Contract; tasks steps 4, 7 |

### Warnings
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| W1 | Completeness (Done gates) | From step 9 on, a plain 404 is a `MissingFeatureError`, and the old `brokerTooOld` no longer matches it. `TestOldBrokerWithoutNamesGetsTheUpgradeText` (`tools_test.go`) and `TestNewShimOnABrokerWithoutRoomsGetsTheRoomsUpgradeText` (`room_test.go`) fail until steps 14–15, so the "existing tests green" Done of steps 12 and 13 could not pass. | tasks steps 12, 13 (the known failures are named) |
| W2 | Correctness | C7 said "the features come from the answer" for a mismatch. Every shim test client (`testClient`, `tb.c`) has no version. Before B1, its open answer carried no features. A coder who kept the open answer's list over the step-2 answer would leave the view without `rooms`, and every room test against the real test broker would fail. | Architect C7 (on step-2 success the `FeaturesResponse` list wins); tasks step 12 |
| W3 | Testing | Steps 16 and 20 change a live test broker's build (version, `RequiredFeatures`) while shim long-polls read it in the `sync` handler. A plain field in `SetBuild` would trip `-race`. | Architect C5; tasks step 5 |
| W4 | Correctness (UX) | Two drops in `RequireFeature` had no defined notice: the step-2 426, and a client-required feature found missing after a re-declaration. A plain `Drop` of a session with a name or seat gives `dropNotice`'s "expired while this host was disconnected", which is wrong. Putting the upgrade text in both the notice and the result would duplicate it. | Architect C7; tasks steps 11, 16 |

### Notes
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| N1 | Security | `ValidVersion` allows `"` (0x21–0x7e), so a received version could close the `(version "X")` quote in a text shown to the agent. The Analyst rule says such strings are shown as quoted text. | Architect C8 (render with `%q`, also for C7 and C11); tasks steps 11, 16 |
| N2 | Parallelisation | Architect said steps 21 and 23 both edit `justfile`. It is 21 and 25 (step 23 creates `tools/release/main.go`). | Architect Parallelisation |
| N3 | Correctness | When `tok` is no longer current, `RequireFeature`'s result was unspecified. | Architect C7 (an `ErrUnauthorized`-matching error, so the existing session-gone paths apply); tasks step 11 |
| N4 | Testing | Step 16 did not cover the C6 426 at open, which R2 W1 mapped to `UpgradeError{Side: client}`. | tasks step 16 |
| N5 | Docs | The "Check at least" list in `CLAUDE.md` would not name the feature lists or the refusal texts, so later changes could drift from the skills. | tasks step 29 |
| N6 | Testing | In the e2e restart case the mirror's backoff usually gets a successful sync in before the room call, so that test seldom exercises the D2 window. | Skipped: step 16's D2 case covers the window deterministically with a stub. |
| N7 | Security | C3 validates the body before the credential, so an unauthenticated caller can tell a new broker (400 on a bad version) from an old one (401). | Skipped: route existence already shows the same thing (`/v1/sessions/self/features` and `/v1/room` answer a JSON 401 on a new broker and a plain 404 on an old one). No version string or feature list is served. |
| N8 | Correctness | On a detached HEAD, the release tool's push hint `git push origin <branch> vX.Y.Z` has no branch to name. | Architect C10 (tag-only hint with a note) |
| N9 | Correctness | `NoteBrokerVersion` and `NoteSyncFailure` are called outside `m.mu`, so a loop that a newer session replaced could still mark the new view stale. The only effect would be an extra declaration. | Architect C7; tasks steps 11, 13 (both take the loop's token) |

### Decisions (for the user)
| ID | Severity | Finding | Options | Recommendation |
|----|----------|---------|---------|----------------|
| — | — | none | — | — |

### Overrides earlier rounds
- R2's step 7 expectation for an open with no version ("no fields beyond `broker_version`") becomes "`broker_version` and the full `features` list" (B1).
- R2's `fakeRoomBroker` note ("the test client sends version `""`, so step 2 runs") still holds. Step 2 runs because `SameBuild("", "vtest")` is false.

### Residual risks (couldn't be verified offline)
- Round 1's residual risks still apply: Nix's dirty flag on staged files, the `buildGoModule` check-phase scope, the C2 suffix rule, and just/Nix parity only on a tree without untracked files.
- The `tools/release` tests run on the Windows and macOS CI runners. Their isolation (`GIT_CONFIG_GLOBAL`/`GIT_CONFIG_SYSTEM`, env-set author) is unverified there. Confirm in the first CI run.

### Verdict
Blockers fixed, verify next round

---

## Round 2 — 2026-12-03

**Summary:** Round 1's fixes hold against the code:
- `NewServer` defaults to `dev`;
- the account fields are shown only to active accounts;
- the lock rule matches `drop`, which takes `s.reg`;
- `main.go` sets `cfg.Version`;
- the e2e refusal case uses mismatched versions;
- `trim(read("VERSION"))` resolves from a subdirectory under just 1.59 (checked).

D1 and D2 were already applied in round 1, so nothing carried over. This round found two blockers.
- **B1:** a shim test stub serves rooms but no `broker_version`, so the new gate would break every `room_fetch` test.
- **B2:** C8 marked the view stale on every rendered missing-feature error, including the gate's own local refusal. Every room call on an old broker would then send a declaration first, against "refuse without reaching the broker".

The warnings fill gaps in C7:
- step-2 outcomes other than 426 and a transport failure;
- the `ClientRequires` check after a re-declaration;
- the 401 contract of `RequireFeature`;
- the admin keeper looping on an `UpgradeError`;
- which sync failures count for D2;
- a `nix build` `result` symlink that would make `just version` dirty in step 30.

No 🔷 decisions.

Other lenses:
- Security: none found. Validation runs before the credential, and nothing version-related is visible before auth.
- Data integrity: none (no schema).
- Parallelisation: the declared locks hold. Step 14 adds only `admin.go`, which is already in its track.
- Scope: none found.

### Carried over from Round 1
| Item | User's answer | Where fixed |
|------|---------------|-------------|
| D1 | (a) | Already applied in round 1 (Architect C9; tasks 21, 30). Verified present. |
| D2 | (a) | Already applied in round 1 (Architect C7, Risk 4; tasks 11, 13, 16, 20). Verified present. |

### Blockers (applied)
| ID | Lens | Finding | Where fixed |
|----|------|---------|-------------|
| B1 | Testing / Verification | `fakeRoomBroker` (`internal/shim/room_test.go:338`) answers `/v1/sessions` with no `broker_version`. A new shim takes it for a broker from before this change (names-only), so `room_fetch` is refused locally and `TestRoomFetchShaMismatchDeletesTheFile` and the other fetch tests fail. Step 15 said "update only the wording assertions". | tasks step 15 (the stub answers a version and features and serves the declare route) |
| B2 | Correctness (Analyst) | C8 marked the view stale whenever `brokerErr` rendered a `MissingFeatureError`, including the gate's own local refusal. The next room call on an old broker would then send `POST /v1/sessions/self/features` before refusing, against "refuse the call without reaching the broker", and step 16's "no room request reaches the stub" would not catch it. | Architect C7 (`Status == 0` = local refusal), C8 (stale only for a broker 404/405); tasks steps 8, 11, 14, 16 |

### Warnings
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| W1 | Correctness | `Ensure` handled only a step-2 426 and a transport failure. A 401, a 5xx/503, a 400 and a code-less 404/405 from the declare route had no defined outcome. A C6 426 from `OpenSession` would have reached the agent as a raw broker message. | Architect C7; tasks step 12 |
| W2 | Correctness (Analyst) | The `ClientRequires` check ran only in `Ensure`. After a broker downgrade, `RequireFeature`'s re-declaration could learn that a required feature is gone and keep using the session, against "the client must stop using the session". | Architect C7; tasks steps 11, 16 |
| W3 | Correctness | `keeper.restore` (`admin.go:316`) treats every `Ensure` error except `*AccountError` as retryable. With an `*UpgradeError`, it would open and delete a broker session every ≤ 60 s indefinitely. | Architect C7; tasks steps 14, 16 |
| W4 | Architecture fit | The 401 contract of `RequireFeature` was unstated. It must return the original error, so `withSessionOpt` (no retry on `session_replaced` for `room_join`) and `roomFail` (not-joined vs not-in-room) keep working. The double `DropAfter401` is a no-op (compare-and-clear). | Architect C7; tasks steps 11, 16 |
| W5 | Correctness | "After every failed sync" was ambiguous. `loop` has interrupted, 401, discarded-epoch and ctx/gen exits, and none of them is a broker failure. | tasks step 13 |
| W6 | Verification | Step 30's `nix build` creates an untracked, non-ignored `result` symlink (`.gitignore` has only `/dist` and `*.db`). Since D1, `just version` then reports `.dirty`, so the parity check would fail. | tasks step 30 (`--no-link --print-out-paths`) |

### Notes
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| N1 | Cross-file consistency | C7 returned a `*MissingFeatureError{Feature, BrokerURL, BrokerVersion}`, while C8 defines `client.MissingFeatureError{Broker, Feature, Status}`. | Architect C7 (one type, the client's; the version comes from the view) |
| N2 | Correctness | No rendering was given for the missing-feature text when the broker version is `""` (old broker). | Architect C8; tasks steps 14, 16 |
| N3 | Cross-file consistency | The API Contract showed account `features` as always present, while C5 makes both fields active-only and omitempty. | Architect API Contract |
| N4 | Completeness | "The declare route's tag" was never defined. | Architect C8 (`client.DeclareTag`); tasks step 8 |
| N5 | Rollback | No revert order was documented for a brownfield change. | Architect new "Rollback" section |

### Decisions (for the user)
| ID | Severity | Finding | Options | Recommendation |
|----|----------|---------|---------|----------------|
| — | — | none | — | — |

### Overrides earlier rounds
- C8's "Rendering also marks the view stale" (from the architect, kept in R1) is narrowed to broker-answered 404/405 (B2).

### Residual risks (couldn't be verified offline)
- The rest of round 1's residual risks still apply (Nix dirty flag on staged files, the `buildGoModule` check phase scope, the C2 suffix rule, and just/Nix parity only on a tree without untracked files).
- The mirror and stub tests that drop sync connections now also trigger `NoteSyncFailure`. That only adds declarations on the next room call, but request-count assertions in `mirror_test.go` may shift. Covered by step 16's "any request-count assertions".

### Verdict
Blockers fixed, verify next round

---

## Round 1 — 2026-12-03

**Summary:** The approach is sound and fits the codebase: authenticated routes, `s.auth`, `Store.DeleteSelf`, the mirror's sync loop, and `Session` owning the token. Checked against the code, six things would have broken during implementation or contradicted the Analyst:
- Every test broker built with `NewServer` would answer no version, so new shims would take it for a pre-negotiation broker and every existing room test would fail.
- `GET /v1/account` would show the broker's version to unapproved accounts.
- `RequireFeature` would deadlock by dropping while holding `s.reg`.
- The shim's real `client.Config` comes from `CheckSetup` and would never carry the version.
- The e2e refusal case could never refuse, because a same-version shim skips step 2.
- Nix cannot read an untracked `VERSION`.

Several smaller gaps were also patched: `FetchAttachment`, `APIError.Missing`, `brokerErr`'s missing session access, `tracker.Forget`, the C6 order relative to auth, and README sections the plan did not name. Two items were 🔷 decisions for the user: untracked files and dirtiness (D1), and the restart window (D2). Both were answered (a) and applied in this round. Data integrity: no schema change, and the refusal reuses `DeleteSelf`. Parallelisation: the declared locks hold, and step 14 now also touches `admin.go` (same track as 15). Scope: none found.

### Blockers (applied)
| ID | Lens | Finding | Where fixed |
|----|------|---------|-------------|
| B1 | Verification / Correctness | `NewServer` (used by the shim, e2e, client and enroll tests) never calls `SetBuild`, so `broker_version` defaults to `""` and is omitted. A new shim then treats every test broker as a pre-negotiation broker (names-only), and every existing room test in `internal/shim` and `internal/e2e` fails. It also breaks the Analyst's meaning of "no version = broker from before this change". | Architect C5 (new broker never answers an empty version; default `dev`); tasks step 5, step 7 test |
| B2 | Security / Scope | `GET /v1/account` answers pending, rejected, expired and removed accounts (`AccountByCredential`), so C5 would hand the broker version and features to an account that was never approved. The Analyst non-goals exclude that. | Architect C5, C11; tasks steps 6, 7, 17, 18, 28 |
| B3 | Correctness (deadlock) | C7 has `RequireFeature` run under the registration mutex and drop on a 401 or 426. `drop`/`DropAfter401` take `s.reg` (`session.go`), and `sync.Mutex` is not re-entrant. | Architect C7 "Lock rule"; tasks step 11 |
| B4 | Verification | The shim's `client.Config` is built by `shim.CheckSetup` (`tools.go:439`) with no version. Without an explicit assignment in `runShim`, the shim would always open with an empty version, contrary to "a client must state its build version". | Architect Files to Modify (`main.go`, `tools.go`); tasks step 19 |
| B5 | Testing | Step 20's refusal case used `RequiredFeatures: ["zz"]` with every side on `v9.9.9`. On the same build there is no step 2, so nothing is ever refused and the test cannot pass. The e2e harness also had no version options, no log capture and no restart. | tasks step 20 (mismatched versions, harness extensions); Architect Files to Modify (`e2e_test.go`) |
| B6 | Verification (build) | A flake sees only git-tracked files, so `builtins.readFile ./VERSION` fails while `VERSION` is untracked. That breaks step 22's `nix flake check` and step 30's `nix build`. | Architect C9; tasks steps 22, 30 |

### Warnings
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| W1 | Completeness | Step 10 tests read `Missing` from the 426, but no step added `APIError.Missing` or bounded it. The list is rendered to the agent, so it is data that must be bounded. | Architect C8; tasks steps 9, 10 |
| W2 | Architecture fit | `brokerErr`/`roomErr` are free functions without the session, yet C8 needs the session's broker version and has to mark the view stale. There are 19 call sites, including `admin.go`, which the plan did not list. | Architect C8, Files to Modify (`admin.go`); tasks step 14 |
| W3 | Correctness | `FetchAttachment` bypasses `send` and calls `apiError` itself, so its plain 404 would have stayed `http_404`. | Architect C8; tasks steps 9, 10 |
| W4 | Data integrity | The 426 path calls `Store.DeleteSelf`, which does not forget liveness: the `deleteSelf` handler calls `tracker.Forget` separately. Without it, the tracker keeps a deleted id. | Architect C4; tasks steps 4, 7 |
| W5 | Security | C6's refusal (with its `missing` list) had no stated order relative to the credential check. It must come after `SessionAccount`. Also, today's `decode` rejects an empty body (`io.EOF`), which C3 says reads as `{}`. | Architect C3; tasks step 4 |
| W6 | Testing | The test broker answers `dev` from step 5 on, so request counts in `session_test.go` change at step 12. Step 12's "existing tests green" would fail until step 16, which was where the plan made the adjustment. | tasks steps 12, 16 |
| W7 | Completeness (docs) | README "Upgrading to rooms" and step 3 of "Upgrading to name addressing" describe the old too-old messages and upgrade path, and step 28 did not list them. After this change, a broker built with rooms but before negotiation counts as names-only. `SKILL.md` line 45 has the same wording. | Architect C12; tasks steps 26, 28 |
| W8 | Correctness | `room_join` on a room the mirror already holds goes through `rejoinAsUpdate` (`Room` + `UpdateRoom`) before the planned gate. That breaks "refuse without reaching the broker" when the view lacks rooms. | tasks step 15 |

### Notes
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| N1 | Verification | `agent-bus version` prints `agent-bus <v>`, not the bare string `just version` prints, so the step 21 and step 30 comparisons were wrong as written. Step 21's "clean tree" check cannot pass mid-implementation. | tasks steps 21, 30 |
| N2 | Verification | On a Windows CRLF checkout, `read("VERSION")` would keep the `\r`. Use `trim`. `read` needs just ≥ 1.39, and `mise.toml` pins 1.59. | Architect C9; tasks step 21 |
| N3 | Testing | `tools/release` tests need a `git` binary, and `go test ./...` runs them on every CI OS. Skip them when git is absent. | Architect C10; tasks step 24 |
| N4 | Architecture fit | The `UpgradeError` texts need the client's own version. Add `(*client.Client).Version()`. | Architect C7; tasks step 8 |
| N5 | Correctness | Analyst edge case 1 calls a pre-negotiation broker a "meeting-room build", which does serve rooms, yet it is reported as names-only. That is consistent with the Analyst rule ("no version = names-only"). The consequence is an upgrade order: broker first. | Covered by W7's README and skill wording. Analyst text left as approved. |

### Decisions (for the user)
| ID | Severity | Finding | Options | Recommendation |
|----|----------|---------|---------|----------------|
| D1 | 🟡 | C9 ignores untracked files when deciding dirtiness, but `go build` (via `just`) compiles an untracked `.go` file. Two `just` builds of one commit can report the same clean version with different code, which is the false match the Analyst set out to prevent ("uncommitted changes must be marked dirty"). Changing this overturns an approved C9 choice. | (a) `just` counts untracked, non-ignored files as dirty, and Nix is unchanged (it never sees them); (b) keep C9 as is | (a): the only cost is an extra feature exchange for dev builds in a tree with stray files. **Answered (a) by the user, 2026-12-03; applied:** Architect C9; tasks steps 21, 30 |
| D2 | 🟡 | Risk 4 is still open ("Acceptable?"). Stale detection runs only on the next successful sync. A feature call between a broker restart and that sync uses the old view, so after an upgrade rooms are refused locally. The Analyst requires noticing the change "before its next tool call that depends on a feature". | (a) any failed sync marks the view stale, and the gate then always re-declares (a code-less 404/405 from the declare route means names-only); (b) accept the window and reword the Analyst to "within one sync" | (a): it meets the Analyst for one extra request after a network blip, and only on room calls. **Answered (a) by the user, 2026-12-03; applied:** Architect C7 (`NoteSyncFailure`, the gate always declares again, a 404/405 from the declare route means names-only), Risk 4, Files to Modify (`mirror.go`); tasks steps 11, 13, 16, 20 |

### Overrides earlier rounds
- none

### Residual risks (couldn't be verified offline)
- Nix's dirty flag on a staged-but-uncommitted file, compared with `git status --porcelain --untracked-files=no`. Both should report dirty. Confirm in step 30.
- `buildGoModule`'s check phase is limited to `subPackages`, so the `tools/release` tests (which need git) should not run inside the Nix sandbox. Confirm in step 30.
- The C2 suffix check relies on every dirty form ending in `dirty`. Re-check if the C9 formula changes.
- Since D1, `just` and Nix disagree on dirtiness when untracked, non-ignored files exist. Parity in step 30 holds only on a tree without them.

### Verdict
Blockers fixed, verify next round
