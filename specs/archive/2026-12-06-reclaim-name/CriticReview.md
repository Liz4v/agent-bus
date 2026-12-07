# Critic Review: Reclaim a name (P2)

> Phase 3 — Plan stress-test, in rounds. Newest round first.

## Round 4 — 2026-12-05

**Summary:** Round 3's fixes hold: Step 20 gives the `name_taken` check a shim of another account, D10 keeps "(room X)" for the three tests that assert it, and Step 27 covers the Hermes "One account, one seat" bullet. A fresh pass re-read `ClaimName`, `ReleaseName`, `depart`, `deleteSession` (the reason switch; `reasonReplaced` skips `leaveRoom`), `enqueue`/`bump`/`wakeOnly`, `Sync` (`id > After`, ack `id <= ack`), the sweeper (`sweepSession` reconnect test, the reap re-check, `setDisconnected`), `Tracker.Get`/`Forget`/`Init`, `JoinRoom`'s takeover branch, the server handlers (`decode` accepts unknown fields), the shim's `withSessionOpt`, `DropAfter401`, `drop`, `replacedNotice`, `room_join`'s `ReplacedPending` guard, the mirror's ack-on-`Commit` (so an unread row stays on the broker until the agent reads it, which the e2e count of 1 needs), `wake.go`'s `PeekNotice` (the pending flag survives the `wait` output), the shim stub broker in `negotiate_test.go` (it serves `/v1/name`), and every test that claims a held name (broker, client and e2e all use separate accounts; `TestHermesWakeEndToEnd` re-claims after a clean exit). No blockers. One warning in the shim: a replaced window's **plain** `claim_name` was neither guarded nor kept from retrying, so it could take the name back by itself from a newer session that looks disconnected. One docs warning: after a takeover the partners see no `first-contact` from the new session, which the README, the skill and CLAUDE.md state as a per-session rule. Security: none beyond W2 (wording). Data integrity: none found. Scope: none found. Parallelisation: none found (the fixes stay inside Steps 16, 20, 22, 25, 27, 28).

### Carried over from Round 3
None (round 3 left no decisions).

### Blockers (applied)
None.

### Warnings
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| W1 | Correctness / Rules | D9 guarded only a claim **with** `takeover` against `ReplacedPending`, and kept the plain claim's retry of a `session_replaced` 401 because "the newer holder is connected". That premise fails: once the mirror has seen the 401 (its long-poll is woken by `wakeOnly` at once), the token is cleared, so the next plain `claim_name` registers a fresh session with no 401 at all, and if the newer session looks disconnected (laptop asleep over 60 s) D3 takes the name back automatically. The replaced notice is only prepended to that result, after the fact. That is the reclaim "on its own" the Analyst rules out (Q10 rule; edge case "Old session comes back"). `room_join` already refuses any join while the notice is pending and never retries a `session_replaced` 401. | Architect.md D9 (guard and no-retry for every claim, one "Not claimed" text) and Risk 5; tasks.md Steps 16 and 20 |
| W2 | Completeness (docs) / Security | The partnership moves with a takeover (Analyst), so a partner's first text from the new session is not flagged `first-contact`. README "Security model" ("the first text from a session that has not written before is flagged"), README line 265, SKILL.md workflow step 8 and CLAUDE.md's "Behaviours" line state the flag per session. CLAUDE.md requires the README security model and the skill to match the code. | tasks.md Steps 25, 27 and 28 |

### Notes
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| N1 | Correctness (text) | D11's "came with the seat (N unread ...): call read" had no zero case, unlike D9's claim text. | Architect.md D11; tasks.md Step 22 |
| N2 | Correctness (text) | After `ReplacedKeep` (24 h) an old token gets a plain 401, and the generic expiry notice says "Claim it again with claim_name if the user still wants it", which could lead to an auto takeover of a newer session that is asleep. | Skipped: existing text, conditioned on the user, and only after 24 h; the D10 notice covers the window in which the replaced window is likely still in use. |
| N3 | Testing | Step 13's HTTP tests cover the explicit takeover and the refusal but not the automatic path through `Seen: s.tracker.Get`. | Skipped: the store tests (Step 11, "Liveness via Seen") cover the rule, and the server only passes `tracker.Get` through; the e2e test exercises the real wiring for the explicit path. |

### Decisions (for the user)
None.

### Overrides earlier rounds
- Round 1 W2 kept `withSession`'s retry for a plain claim ("a replaced shim's plain retry is safe"), and Step 20 planned a test that a plain claim still retries after a `session_replaced` 401. W1 here undoes both: every claim uses `withSessionOpt(ctx, false, ...)` and is refused once while the replaced notice is pending. Final state: Architect.md D9, tasks.md Steps 16 and 20. A plain 401 that is not `session_replaced` still retries, as before.

### Residual risks (couldn't be verified offline)
- A replaced window whose agent ignores the notice and claims again on the next call (the guard refuses only once, like `room_join`) can still take the name back from an asleep newer session. This is the agent disobeying the skill, as for `room_join`.
- The rest as in rounds 1-3 (old shims' replaced text, duplicate `registration_pending` for a hostmaster with two subscribed sessions, the `Seen` mutex inside the write transaction).

### Verdict
Approved

---

## Round 3 — 2026-12-05

**Summary:** Round 2's fixes hold (Step 5 updates `TestFeaturesListsRoomsAndInvites`, D10 forbids a plain reclaim too, the missing-feature refusal is in Steps 25 and 27, the log line is tested on both paths). A fresh pass re-checked the design against the code: `ClaimName`'s order, `depart`'s early return for a nameless session, `deleteSession`'s reason switch (a new `reasonNameTaken` must map to `LeaveEnded`; `reasonReplaced` falls through with no `leaveRoom`), `leaveRoom` and `members` (no session name involved, so nulling the old name first is safe), the inbox `AUTOINCREMENT` ids and `Sync`'s `id > After` / `id <= ack`, `setDisconnected` (sends to the partners of that moment), `Tracker.Init`/`Get`/`Forget`, `_txlock=immediate`, `decode` (no `DisallowUnknownFields`), and `JoinRoom`'s takeover branch and log. One blocker: the shim test harness gives every `newShim` the same account, so an existing assertion that a second shim gets "already in use" turns into `name_own_session`. The warnings are about texts: D10's notice dropped the room name that three existing tests assert, and the README's Hermes "Limits" bullet describes the old room-takeover outcome. Security: none found (the other-account answer is decided before anything else about the holder is read; the account comes from the session row). Data integrity: none found. Scope: none found. Parallelisation: none found (the B1 fix stays inside Step 20's file).

### Carried over from Round 2
None (round 2 left no decisions).

### Blockers (applied)
| ID | Lens | Finding | Where fixed |
|----|------|---------|-------------|
| B1 | Verification (test fixtures) | `internal/shim/tools_test.go:168` (`TestInvalidNamesAndBadArgs`): shim `a` claims `alice`, then shim `b` claims `ALICE` and the test expects "already in use". Both come from `newShim`, which uses `tb.c`, the one `"shared"` account (`session_test.go:101`). With D3, `a` is a connected holder of the same account, so `b` gets `name_own_session` and the test fails. No step touched it. (The broker, client and e2e `name_taken` tests all use separate accounts; re-checked.) | tasks.md Step 20 (new bullet) |

### Warnings
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| W1 | Correctness / test fixtures | D10 said the `room` argument "stays, for room X", but the quoted text had no place for it, so a coder copying it would drop the room. `internal/e2e/rooms_test.go:144` asserts "standup" in the notice, and `session_test.go:521` and `room_test.go:324` assert "room standup". | Architect.md D10 (exact placement: "(room X)", left out when unknown); tasks.md Step 17 |
| W2 | Completeness (docs) | README "Limits", "One account, one seat" (line 382) says a Hermes child's `room_join` ends the gateway's session and "its name and unread messages go". After D5, a nameless child takes the gateway's name and unread messages with the seat. CLAUDE.md requires the README to state the code's behaviour; Step 27 did not list this bullet. | tasks.md Step 27; Architect.md Files to Modify (README) |

### Notes
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| N1 | Correctness | A hostmaster whose old and new sessions were both subscribed to admin notifications gets each `registration_pending` notice twice after a takeover (the moved row and its own). | Skipped: informational duplicate; the Analyst asks for these rows to move, and the approve/reject tools are idempotent by name. Listed under residual risks. |
| N2 | Correctness | If the caller's own session still has `disconnected_at` set (it reconnected but the sweeper has not cleared it yet), the moved partners get one more `peer_reconnected` at the next sweep, possibly without a prior `peer_disconnected`. | Skipped: informational, never wakes, a window of at most one `SweepInterval`; same class as Architect Risk 2. |

### Decisions (for the user)
None.

### Overrides earlier rounds
- none

### Residual risks (couldn't be verified offline)
- A shim from before this change whose session is ended by a **name** takeover shows the old replaced notice, which forbids only `room_join`. If its agent then claims the name while the newer session looks disconnected, it takes the name back. Accepted by the Analyst's compatibility rule; it needs both an old shim and a sleeping newer session.
- Duplicate `registration_pending` rows for a hostmaster with two subscribed sessions (N1).

### Verdict
Blockers fixed, verify next round

---

## Round 2 — 2026-12-05

**Summary:** Round 1's fixes hold: Step 24b covers both e2e assertions, D9's no-retry path matches `withSessionOpt(ctx, false, ...)` and `room_join`'s `isReplaced` guard, and D10's drop suffix matches `Session.drop`. A fresh pass against the code confirmed the rest of the design: `writeErr` already maps an in-flight long-poll's `unauthorized` to `session_replaced` (so a live window replaced by a claim takeover gets the right notice, as the e2e room test shows), `auth` touches the tracker at both ends of a request and `Forget` makes a late touch harmless, the shim's `SameBuild` view uses this build's own `protocol.Features` (so `name_takeover` is present without a declaration), every non-room inbox kind is one `ReleaseName` already treats as 1-to-1, and the sweeper's guarded `setDisconnected` and reap re-check make a takeover racing a sweep safe. One blocker: a protocol unit test that pins the feature list breaks when step 3 appends the new name, and no step updated it. The warnings: the replaced notice forbade only `claim_name` *with* takeover, but a plain claim also takes the name over on its own once the newer session looks disconnected; the new missing-feature refusal was not in the skill or README, which CLAUDE.md requires; and the Analyst's "log, never a token" rule had no test. Security: none beyond N1 (wording). Data integrity: none found. Scope: none found. Parallelisation: none found.

### Carried over from Round 1
None (round 1 left no decisions).

### Blockers (applied)
| ID | Lens | Finding | Where fixed |
|----|------|---------|-------------|
| B1 | Verification (test fixtures) | `internal/protocol/features_test.go:83` (`TestFeaturesListsRoomsAndInvites`) asserts `Features` deep-equals `{FeatureRooms, FeatureInvites}`. Step 3 appends `name_takeover`, so `go test ./internal/protocol` and `just test` fail. Step 5 only added assertions. | tasks.md Step 5 |

### Warnings
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| W1 | Correctness / Rules | D10's notice and Step 25's "Avoid" line forbade only `claim_name` with `takeover` after a replaced notice. A plain `claim_name` of that name from the replaced window takes it over by itself as soon as the newer session looks disconnected (its laptop asleep for over 60 s), which is the reclaim "on its own" the Analyst (Q10 rule, edge case "Old session comes back") rules out. D9's "plain retry is safe" still holds for the in-call retry, which happens while the newer session is connected. | Architect.md D10; tasks.md Steps 21 and 25 |
| W2 | Completeness (docs) | CLAUDE.md requires the `missingFeatureText` refusal texts to match both skills and the README. Step 16 adds a `name_takeover` case, but Steps 25 and 27 did not mention that a `claim_name` with `takeover` can be refused on an old broker. | tasks.md Steps 25 (capability bullet) and 27 ("Versions and capabilities") |
| W3 | Testing | The Analyst requires an INFO log with account, name and both session ids, and never a token. No step tested the log line. | tasks.md Step 11 (claim path, `Store.SetLogger`) and Step 12 (room path) |

### Notes
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| N1 | Security (docs) | With `name_own_session`, a `name_taken` answer now also implies "held by another account". README "Names" still truthfully says the answer never names the account, but it should state the nuance. | tasks.md Step 27 ("Security model") |
| N2 | Testing | The room path's `peer_reconnected` (D2.6, when the held session was disconnected) was tested only on the claim path. | tasks.md Step 12 |
| N3 | Verification | `newTestBroker` in the shim tests always serves `protocol.Features`; the fake broker with a configurable feature list is in `internal/shim/negotiate_test.go`. Step 20's "broker without `name_takeover`" case needs it. | tasks.md Step 20 |
| N4 | Completeness (docs) | On a broker without `name_takeover` the old behaviour stays (a crashed session's name stays held for about 6 minutes), but the new skill text says a restarted session gets its name back at once. | Skipped: the hostmaster skill already says to upgrade the broker first, and the old-broker case is transitional. Step 29's "6 minutes" grep would also fight a caveat. Listed under residual risks. |
| N5 | Verification | `internal/enroll/enroll_test.go:394` checks the substring "features:   names, rooms, invites"; with `name_takeover` appended it still matches. | No change; recorded in Step 24b so the coder does not hunt for it |

### Decisions (for the user)
None.

### Overrides earlier rounds
- none (W1 narrows D10's wording from round 1's design; nothing round 1 fixed is undone)

### Residual risks (couldn't be verified offline)
- A new shim on a pre-`name_takeover` broker: the skill describes the immediate takeover, but such a broker still answers `name_taken` for up to about 6 minutes after a crash (N4).
- The hostmaster's admin keeper in a *replaced* window may open a fresh session to restore the admin subscription (existing behaviour after a room takeover). It holds no name, so it cannot take the name back, but it is an extra session to watch for in the e2e logs.

### Verdict
Blockers fixed, verify next round

---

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
