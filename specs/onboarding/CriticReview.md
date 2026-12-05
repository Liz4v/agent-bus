# Critic Review: Onboarding (P3 + P4)

> Phase 3 — Plan stress-test, in rounds. Newest round first.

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
