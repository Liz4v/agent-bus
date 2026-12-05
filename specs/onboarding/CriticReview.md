# Critic Review: Onboarding (P3 + P4)

> Phase 3 — Plan stress-test, in rounds. Newest round first.

## Round 2 — 2026-12-04

**Summary:** Round 1's fixes hold: the claim clears its invite before the reservation check, the refusal message and post-commit log are covered, and the flag re-parse fixes the positional order. Re-verified against the code: `Store.Register`, `SessionByToken` (returns `ErrSessionReplaced` itself), `AccountByCredential`, `migrate` (early return at `v >= 4`), `Sweep`, `client.send`, `SetBuild` (default `dev` build in `NewServer`, so `/v1/account` always lists features), the enroll `fixture`, the e2e harness and `identity.FingerprintSPKI` all match the plan. One blocker in a direction round 1 didn't check: a **new** client on an **old** broker. `client.Reject` gains a decoded response, but an old broker answers reject with an empty 204, and `client.send` still unmarshals the empty body into a non-nil `out`, so a new hostmaster shim would report a failed reject after the reject happened. Warnings: the signature changes in steps 6, 7, 12, 16 and 17 reach test files in five packages and `cmd/agent-bus/main.go`, which the steps didn't name and whose `go build` validations don't compile; the feature-list expectations in `e2e/negotiate_test.go`, `enroll_test.go` and `server_negotiate_test.go` were missed (step 2's grep finds none of them); and two README sections (the agent workflow's never-run list and the hostmaster paragraph) weren't in step 25. Data integrity: none new (migration and rollback re-checked). Security: none beyond keeping the unknown-bearer answer identical (N1). Scope: none found. No user decisions are needed.

### Carried over from Round 1
None (round 1 left no open decisions).

### Blockers (applied)
| ID | Lens | Finding | Where fixed |
|----|------|---------|-------------|
| B1 | Correctness (compatibility) | New client on an old broker: an old broker answers `POST /v1/admin/reject` with 204 and no body. `client.send` (`internal/client/client.go:165-174`) lets an empty 204 through, then runs `json.Unmarshal` on it whenever `out != nil`, which fails ("bad response"). The new `Reject` decodes `RejectResponse`, so a new hostmaster shim's `admin_reject` against an old broker would report a failure after the account was rejected (the retry then gets `no_such_account`). Mixed versions are a supported setup (capability negotiation). | tasks.md step 12 (`send` skips decoding on 204; `Reject` fills `{name, rejected}` when no body came), step 13 (test); Architect.md *API Contract* (*New clients on old brokers*), *Files to Modify* (`client.go`), *File locks* |

### Warnings
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| W1 | Completeness / parallelisation | `Store.Register` is called from tests in `internal/{broker,shim,client,e2e}`; `client.Register`/`Reject` from `internal/{client,shim,e2e}` tests; `enroll.Pin`/`Register` from `cmd/agent-bus/main.go` and `enroll_test.go`; `Store.Reject` from `accounts_test.go`. The steps said "test callers" or named only the shim and enroll, and validated with `go build`, which compiles no test file, so breakage would surface steps later (and step 16's `go build ./...` would fail on `main.go`'s `Pin` call). | tasks.md steps 6, 7, 12, 16, 17 (callers named, validation `go vet ./...`); Architect.md *File locks* |
| W2 | Testing | Adding `invites` to `protocol.Features` breaks `e2e/negotiate_test.go:42` (`client_features=[rooms]`), `enroll_test.go:393` (`features:   names, rooms`) and `server_negotiate_test.go:39,89` (`len(r.Features) != 1`). Step 2's grep `FeatureRooms}` matches none of them; steps 18 and 24 didn't mention them. | tasks.md step 2 (list and a better grep), steps 18 and 24 |
| W3 | Docs | README "The agent workflow" (line ~177) lists the commands the agent must not run (`pin`, `unpin`, `register`, `claim`) and "The hostmaster" paragraph (line ~203) describes the admin tools; neither was in step 25, though both restate behaviour that changes (`admin`/`invite` are human-only; invites in the list; reject cancels; requests while full). The Security model's refusal bullet also still listed "a full broker" and the entropy sentence omitted invite codes. | tasks.md step 25 |

### Notes
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| N1 | Security / compatibility | When neither lookup matches, `AccountByCredential` returns `ErrBadCredential` ("unknown credential"), so the admin routes' 401 message would change for a shim whose session ended. Keep today's `ErrUnauthorized`. Also: `SessionByToken` already returns `ErrSessionReplaced`, so the fallback runs on exactly `ErrUnauthorized`. | tasks.md step 9 |
| N2 | Consistency | Step 7 returns "the invite's stored name" as canonical, but step 5's `inviteFor` returned only the hash. | tasks.md step 5 (`inviteFor` returns the name) |
| N3 | Docs | CLAUDE.md's broker paragraph lists what is stored as hashes and what the sweeper handles; both gain invites. `enroll.go`'s package comment lists only pin, unpin, register, claim, status. | tasks.md steps 28 and 19 |
| N4 | Correctness (UX) | Go's `RawStdEncoding` accepts a non-canonical last character; such a value would pass `ValidFingerprint` and then report a "mismatch" instead of "malformed". | tasks.md step 3 (`.Strict()` and a test) |
| N5 | Correctness (text) | Analyst edge case: `pin --fingerprint` against a different existing pin "points to `unpin` only if the key is known to have changed"; step 16 didn't say so. | tasks.md step 16 |
| N6 | Docs | The hostmaster skill's tool table (line ~16) says `admin_reject` "Rejects ONE pending request"; it also cancels an invite. | tasks.md step 27 |
| N7 | Testing | No shim test that the list text stays true when `pending > pending_limit`. | tasks.md step 15 |

### Decisions (for the user)
None.

### Overrides earlier rounds
- Round 1 N5 / Architect.md *Old clients* said "No fallback is needed" for the 200 reject body. That remains true for **old clients**; B1 adds a fallback for the opposite direction (new client, old broker). The *Old clients* note stays; step 12's sentence was reworded so it no longer reads as "no change to `client.send`".

### Residual risks (couldn't be verified offline)
- Round 1's two residual risks stand (concurrent use of one invite code; the e2e enroll-with-fake-TTY wiring).
- Whether any other client method with a non-nil `out` relies on decoding a 204 is unlikely (every 204 route passes `nil` today), but step 13's test run will show it.

### Verdict
Blockers fixed, verify next round

---

## Round 1 — 2026-12-04

**Summary:** The plan holds up against the code: `Store.Register`, `adminAuth`/`auth`/`SessionByToken`/`IsReplaced`, `AccountByCredential`, `migrate`, the sweeper, `client.send` (nil `out` accepts a 2xx body), `SetBuild` (features always sent to active accounts), the enroll `fixture` and `testutil.TLSServer` all exist and behave as the spec assumes. The credential-auth fallback keeps `session_replaced` (it comes from `SessionByToken` itself) and adds no new privilege. One blocker: Go's `flag` stops at the first positional, so the hints the spec prints (`agent-bus admin max N --broker URL`) would not work. Warnings: a claim carrying a matching invite code slipped past the reservation, the broker's own refusal message still says "the broker may be full", the post-commit log would call an invite activation "registration pending", and several existing tests and doc places were not named. Data integrity: migration 5 is additive and the rollback is safe (wording corrected). Security: none beyond the `ps` note. Scope: none found. Parallelisation: file locks were incomplete (fixed). No user decisions are needed.

### Carried over from Round 0
None (first round).

### Blockers (applied)
| ID | Lens | Finding | Where fixed |
|----|------|---------|-------------|
| B1 | Verification (patterns) | `runEnroll`-style parsing with Go's `flag` stops at the first non-flag, so `agent-bus admin approve bob --broker URL` leaves `--broker` unparsed ("no broker URL", or the wrong broker via `AGENT_BUS_URL`). The spec's own hints put the flag after the positional (step 19: `agent-bus admin max N --broker URL`). | tasks.md step 22 (parse, take the positional, parse the rest again; leftovers are a usage error), step 23 (tests for both orders and an extra positional); Architect.md *Files to Modify* (`main.go`) |

### Warnings
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| W1 | Correctness | Step 6 said a claim "ignores" its invite, but the reservation check runs on `invite == ""`: a claim carrying the matching code would pass it, create the hostmaster under the reserved name and leave the invite behind (account and invite for one name). | tasks.md step 6 (a claim clears `invite` before the checks); step 11 test; Architect.md *Risks* |
| W2 | Correctness / docs | `ErrRegistrationRefused` in `internal/broker/accounts.go` says "the broker may be full; …". The spec only changed the client text. The API message would state a reason that no longer exists. | tasks.md step 6 (*Refusal message*); Architect.md *Risks* |
| W3 | Operational (audit) | After the transaction `Register` logs `registration pending` for every non-claim registration. An invite activation would be logged as pending, and the Analyst requires invite use to be audited. | tasks.md step 6 (*Log after commit*), step 11 test |
| W4 | Testing | Existing tests that will break were not named: `TestCapAtRegistrationAndApproval`, `TestDefaultCapIsFive`, the cap half of `TestIdenticalRefusalsAndLoggedReasons`; and the `user_version == 4` asserts in `store_test.go` (×4) and `rooms_test.go`. The uniform-refusal test did not cover the new reasons. | tasks.md step 4 (version asserts), step 11 (rewrites and the extended uniform-refusal test) |
| W5 | Docs | README places the spec missed: "Versions and capabilities" says "the only named feature is `rooms`"; the "Hostmaster" bullet says "Admin routes require a hostmaster session"; the "Audit trail" bullet lists the admin actions. | tasks.md step 25 |
| W6 | Docs | The skills list the never-run commands in more than one place: user skill line ~43 and line ~75; hostmaster skill rule 5 and "Unattended hostmasters" ("expires after 2 hours"). | tasks.md steps 26 and 27 |
| W7 | Parallelisation | Locks missed the cross-file caller updates: steps 6 and 7 edit `server_accounts.go`; step 12 edits `internal/shim/admin.go` and `internal/enroll/enroll.go`. | Architect.md *File locks* |

### Notes
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| N1 | Correctness (UX) | Invite-made pending accounts sit outside the pending limit, so `pending` can exceed `pending_limit`; today's shim text "%d of %d pending requests allowed" would read "22 of 20 allowed". | tasks.md steps 14 and 19 (reworded) |
| N2 | Audit | The Analyst asks for replacing an invite to be logged; `CreateInvite` did not say whether it replaced one. | tasks.md step 5 (`replaced` return), step 9 (`invite_replace`), step 11; Architect.md |
| N3 | Correctness (text) | The plain `invite` note told the caller to approve with `agent-bus admin approve`, but any pinned user may run `invite`. | tasks.md step 20 |
| N4 | Correctness (text) | `admin invite` had no plain sentence for `wrong_state` (name in use), which the Analyst requires. | tasks.md step 19 |
| N5 | Consistency | Step 12 told the coder to check `client.do` and apply "the fallback in Architect.md", which Architect.md says is confirmed unneeded (verified: `client.send`, `client.go:165-174`). | tasks.md step 12 |
| N6 | Consistency | Architect.md said invite codes are compared "by SQL equality"; step 6 compares hashes in Go. Rollback text said invites "become plain reserved names", but nothing reserves them on an old broker. | Architect.md *Risks*, *Rollback* |
| N7 | Security | `--invite CODE` is also visible in `ps` while `register` runs, not only in shell history. | tasks.md step 25; Architect.md *Risks* |
| N8 | Verification | Step 25's validation grep `at most 5` matches the unrelated attachment limit (README line ~48). | tasks.md step 25 validation |
| N9 | Operational | The request logger labels a credential bearer on `/v1/admin/*` as `session` (it only knows `/v1/sessions` and `/v1/account` as credential routes). | Skipped: the value is a short hash either way, as for `/v1/account`, and the label can't be known before auth; changing it adds a path list for no security gain. |
| N10 | Security | `/v1/admin/invite` also accepts a hostmaster session token, though invites are "human-only". | Skipped: the session token never reaches the agent and there is no MCP tool, matching the Analyst ("no route lets an agent see a code" holds). |

### Decisions (for the user)
None.

### Overrides earlier rounds
- none

### Residual risks (couldn't be verified offline)
- Concurrent use of one invite code: two transactions could both read the invite; the unique `name_key` on `accounts` (and SQLite's write lock) should make one fail. Confirm in step 11 if cheap.
- The e2e step 24 drives `enroll.Env` flows with a fake TTY against a real broker plus a real hostmaster shim; harness wiring is untested until written.

### Verdict
Blockers fixed, verify next round
