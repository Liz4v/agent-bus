# Critic Review: Reclaim a name (P2)

> Phase 3 — Plan stress-test, in rounds. Newest round first.

## Round 1 — 2026-12-05

**Summary:** The design holds up against the code. Every symbol it builds on exists where it says (`deleteSession`, `depart`'s early return for a nameless session, the `replaced` insert and prune in `JoinRoom`, `Tracker.Get`, `withSessionOpt`, `ReplacedPending`, `RequireFeature`, `missingFeatureText`), the `room_meta IS NULL` filter selects exactly the 1-to-1 rows (every room event and post is enqueued with metadata), copying the inbox rows to fresh ids correctly sidesteps the sync cursor, and the D3 liveness test mirrors the sweeper's own reconnect check. The existing broker, client and shim tests that expect `name_taken` all use a separate account per session, so they keep passing. The two blockers are existing e2e assertions that the planned changes break and that no step covered. The warnings are about the shim: a takeover claim could be retried on a fresh session after a `session_replaced` 401, and a replaced shim's notice would still say its unread messages were discarded when they moved. Security: none found (the other-account answer is checked before anything else is read, the account comes from the session row, no token is logged). Data integrity: none found (one transaction, no schema change, cascades cover the old session's leftovers). Scope: none found. Parallelisation: none found beyond the new step's dependency.

### Carried over from Round 0
None (first round).

### Blockers (applied)
| ID | Lens | Finding | Where fixed |
|----|------|---------|-------------|
| B1 | Verification (test fixtures) | `internal/e2e/negotiate_test.go:42` asserts the logged `client_features="[rooms invites]"`. Appending `name_takeover` to `protocol.Features` (step 3) makes it `[rooms invites name_takeover]`, so `just test` fails. No step touched this file. | tasks.md Step 24b; Architect.md Files to Modify; Dependencies |
| B2 | Verification (test fixtures) | `internal/e2e/rooms_test.go:144` and `:152` assert the replaced notice contains "took over this session's seat". D10 rewords it to "took over this session's name or room seat", so both assertions fail. Steps 21 and 23 cover the shim unit tests only. | tasks.md Step 24b; Architect.md Files to Modify |

### Warnings
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| W1 | Correctness | `Session.drop` appends " N unread message(s)/event(s) from X were discarded." to the replaced notice. After a name takeover those rows were moved to the newer session, not discarded, so the old window would tell its user something false. | Architect.md D10 (new paragraph); tasks.md Steps 17 and 21 |
| W2 | Correctness / Rules | D9 kept `withSession`'s retry of a `session_replaced` 401 for every claim. With `takeover: true`, the first attempt can find this session already replaced (the pending flag is only set by that very 401), and the retry would send the takeover from a fresh session, possibly ending the session that just replaced this one before the user saw the notice. That breaks "the replaced session does not take it back on its own" (Analyst, Q10). The same guard `room_join` uses applies. | Architect.md D9 (last bullets); tasks.md Steps 16 and 20 |
| W3 | Completeness (docs) | `skills/agent-bus/SKILL.md` "Avoid" has "Calling `room_join` again after a "replaced" notice"; Step 25 did not cover it, so the skill would not forbid an unapproved `takeover`, which the Analyst requires the skill to say. | tasks.md Step 25 |

### Notes
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| N1 | Verification | Architect Risk 6 said the reap "finds no row and returns". In `sweepSession` the transaction does nothing, but it then still calls `tracker.Forget` and logs `"session reaped"` for the id the takeover deleted. Harmless and already true for a clean exit racing a reap. | Architect.md Risk 6 corrected; no code change (out of scope, cosmetic) |
| N2 | Verification | `JoinRoom` assigns `view, err = tx.roomView(...)` near the end; setting `TookName`/`TookUnread` earlier, where the takeover runs, would be overwritten. | Architect.md D5; tasks.md Step 9 |
| N3 | Testing | The e2e room variant in Step 24 started from A1, which the earlier part of the same test had already ended, and did not check that the unread message moved. | tasks.md Step 24 (the variant starts from A2 and checks the moved message, no `peer_left`, and A2's notice) |

### Decisions (for the user)
None.

### Overrides earlier rounds
- none

### Residual risks (couldn't be verified offline)
- The SQLite driver assigns `AUTOINCREMENT` ids to `INSERT ... SELECT ... ORDER BY id` in select order (D2.2). This is SQLite's documented behaviour for a single-statement insert; the Step 11 ordering test confirms it.
- Old shims on a new broker show the old replaced notice text ("its unread messages were discarded") after a name takeover. Accepted by the Analyst's compatibility rule (no side is required to upgrade); the text is only inaccurate, not unsafe.
- The `Seen` closure calls `Tracker.Get` (a mutex) inside the write transaction. No path takes the tracker mutex and then waits on the database, so there is no lock-order problem; to watch for during implementation.

### Verdict
Blockers fixed, verify next round
