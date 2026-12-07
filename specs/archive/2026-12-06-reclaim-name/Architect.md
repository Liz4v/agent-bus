# Architect: Reclaim a name (P2)

> Phase 2: design decisions. Approved before coding begins.
> The implementation checklist is in tasks.md.

## Approach

A name takeover is one broker transaction that moves the old session's name-related state to the new session, then ends the old session as a room takeover already does (`replaced` row plus `deleteSession`). There is no new table and no migration. Every piece it needs already exists: the `replaced` table and the `session_replaced` 401 (Q10), `deleteSession` and `leaveRoom` for the seat, `partners`, `departed` and `inbox` for the state, and the capability-negotiation gate for the new request field.

**D1. One shared transaction helper, two callers.** `tx.takeOverName(old, new, name, key)` in `names.go` does the move. It is called from:
- the new `Store.TakeName` (the `claim_name` path), which then ends the old session with a new `reasonNameTaken`. That reason releases its seat with the `ended` line.
- `Store.JoinRoom`, on a seat takeover when the new session holds no name and the old one holds one. It then ends the old session with `reasonReplaced` as today; the seat has already moved.

The move must happen **before** `deleteSession`. Once the old session holds no name, `depart` is a no-op (it returns early for a nameless session), so partners get no `peer_left`. The old session's remaining inbox rows (room rows) and partner rows go with the `ON DELETE CASCADE`.

**D2. What `takeOverName` does, in order** (all inside the caller's `Tx`):
1. Read the old session's `disconnected_at`.
2. **Inbox.** `INSERT INTO inbox(session_id, from_name, from_account, kind, text, at, first_contact, room_meta) SELECT ?new, from_name, from_account, kind, text, at, first_contact, NULL FROM inbox WHERE session_id = ?old AND room_meta IS NULL ORDER BY id`, then `DELETE` those rows from the old session. Copying instead of `UPDATE session_id` is deliberate: the moved rows get **new ids above the new session's sync cursor** (`SyncRequest.After`), so the new shim sees them on its next sync. A plain `UPDATE` would keep ids lower than the cursor of a session that has already synced, and the rows would never be read. `ORDER BY id` keeps their order; `at`, `first_contact`, `from_name` and `from_account` are kept. The count of moved rows is returned (it becomes `Unread`). These are the 1-to-1 rows: `text`, the peer events and `registration_pending`, which is exactly the set `ReleaseName` keeps or deletes.
3. **Partners.** For each partner `o` of the old session with `o <> new`: `INSERT OR IGNORE INTO partners(lo, hi)` with `(min(new, o), max(new, o))`. Then `DELETE FROM partners WHERE lo = old OR hi = old`. A nameless new session has no partners (`ReleaseName` and `depart` delete them), so `INSERT OR IGNORE` is only a backstop.
4. **Departed.** `INSERT OR REPLACE INTO departed(session_id, name_key, kind) SELECT ?new, name_key, kind FROM departed WHERE session_id = ?old`. The old rows go with the cascade.
5. **Names.** `UPDATE sessions SET name = NULL, name_key = NULL WHERE id = old`, then `UPDATE sessions SET name = ?, name_key = ? WHERE id = new`. The order matters because of the `UNIQUE(name_key)`. Then `DELETE FROM departed WHERE name_key = key`, as `ClaimName` does today.
6. **Reconnect notice.** If the old session's `disconnected_at` was set, enqueue `peer_reconnected` to each moved partner, from the new name and account (informational, no wake). The sweeper sent `peer_disconnected` to every partner the old session had at that moment, so this answers them. A partner who first wrote to the old session after it was marked disconnected also gets it (see Risks).
7. `bump(new)`.

**D3. When a claim takes over** (`Store.TakeName`, step 4 of the claim order, which today answers `ErrNameTaken` at once):
- Read the holder's `id, account_id, disconnected_at`.
- Holder of another account → `ErrNameTaken`, the same value as today, whatever the request asked. No other column is read before this check, and nothing about the holder reaches the answer.
- Same account, and either `Takeover` was asked or the holder is **disconnected** → take over.
- Same account, connected, no `Takeover` → `errNameOwnSession`. Nothing changes.

"Disconnected" is `disconnected_at IS NOT NULL` **and** the tracker has not seen the holder since then (`!seen(holder).After(disconnected_at)`). This is the sweeper's own reconnect test. It closes the window of up to one `SweepInterval` (15 s) in which a woken laptop has reconnected but the sweeper has not yet cleared `disconnected_at`. The store gets the tracker as a function (`Seen func(int64) time.Time`, the server passes `tracker.Get`), so the store stays independent of the tracker. `nil` means "trust the column" (tests and the old `ClaimName` wrapper).

The claim order before step 4 is unchanged: invalid, reserved, then the caller already holds a name (no-op, or `name_held` whatever `Takeover` says). A free name with `Takeover` is a plain claim.

**D4. Ending the old session.** Shared helper `tx.markReplaced(session, accountID)`, extracted from `JoinRoom`: insert the old token hash into `replaced` and prune rows older than `ReplacedKeep`. Then `deleteSession(old, reason)`:
- **claim takeover:** a new `reasonNameTaken`, which `deleteSession` maps to `leaveRoom(LeaveEnded)` (seat released, "session ended" line, a lone member's room closes, its unread room rows cascade).
- **room takeover:** `reasonReplaced` as today (no `leaveRoom`; the seat was moved).
The server handler calls `tracker.Forget(old)`, as `roomJoin` does.

**D5. Room takeover hands over the name.** In `JoinRoom`'s takeover branch, after the seat `UPDATE` and before `markReplaced` and `deleteSession`: if `sessionName(new)` is empty and `sessionName(held)` is set, call `takeOverName(held, new, heldName, heldKey)` with the **old spelling**. The `RoomView` gets `TookName` and `TookUnread`, set next to `view.Created, view.Replaced`, after `view` is assigned from `tx.roomView` (an assignment before that line would be overwritten). If the new session already holds a name, nothing changes from today: `deleteSession(held, reasonReplaced)` runs `depart`, so partners get `peer_left` and the unread rows are discarded.

**D6. Logging.** After commit, at INFO: `"name taken over"` with `name`, `account`, `session` (new), `replaced` (old), `unread` (count), `via` (`claim` or `room`). Never a token. The room path keeps its `"room seat taken over"` line and adds this one when a name moved.

**D7. Capability negotiation.** A new feature name, `name_takeover`, is added to `protocol.Features` and to no requirement list. It covers only the explicit `takeover` field. An old broker ignores an unknown JSON field (`decode` does not reject unknown fields), so it would silently run a plain claim. The shim therefore runs `RequireFeature(name_takeover)` before sending a claim with `takeover: true`, and refuses without sending on a broker that lacks it. A plain claim is never gated. The automatic takeover needs nothing from the client, so an old shim on a new broker gets it.

**D8. The distinct refusal.** A new code, `name_own_session`, with 409, like `name_taken`. The broker's message is written for old shims, which show it unchanged: *"that name is held by another session of your own account that is still connected. A newer agent-bus can take it over (claim_name with takeover, after the user agrees), which ends that session; if that session has stopped, you can claim the name in a minute or two"*. A new shim replaces it with its own text (D9).

**D9. Shim behaviour (`claim_name`).**
- New argument `takeover` (bool, optional), described as: "take the name over from another session of your own account that still looks connected. That ends the other session (maybe another open window). Use it only after the user agrees."
- If `ReplacedPending()` is true, refuse **every** claim (plain or with `takeover`) without sending: "Not claimed. Call claim_name again only if the user asks you to." The replaced notice is prepended, as it is for `room_join`, which refuses any join while the notice is pending. A plain claim needs the guard too: once the mirror has seen the 401, the token is already cleared, so a plain claim would register a fresh session with no 401 at all, and if the newer session looks disconnected (a sleeping laptop) it would take the name back by itself before the agent saw the notice (Analyst, Q10 rule). (Critic round 4, W1.)
- If `takeover` is set: `RequireFeature(name_takeover)` inside `withSession`, then send. A refusal renders through `missingFeatureText`, which gets a specific case: "...does not support taking over a name from another session: ask the hostmaster to upgrade agent-bus. Tell the user. A plain claim_name still works."
- `name_own_session` → the shim's own text: "The name X is held by another session of your own agent-bus account that still looks connected: maybe another open window, or this computer's previous session if it stopped less than about a minute ago. Ask the user. Only if they agree, call claim_name again with takeover: true, which ends that session. Otherwise pick another name."
- A success with `TakenOver`: "You took over the name X from an earlier session of your account, which has now ended. N unread message(s) and event(s) came with it: call read now. If that session sat in a meeting room, its seat was released: rejoin with room_join only if the user asks." Then the usual wake_command hint. With `Unread == 0` the "call read" clause is left out.
- A plain success: the text is unchanged.
- **Every** claim (plain or with `takeover`) uses `withSessionOpt(ctx, false, ...)`, as `room_join` does: a `session_replaced` 401 on the first attempt is not retried. With `takeover`, a retry would carry the flag into a fresh session and could end the session that just replaced this one before the user saw the replaced notice (Critic round 1, W2). A plain retry is not safe either: the newer holder may look disconnected, and the retry would then take the name over by itself (Critic round 4, W1). The result is the "Not claimed. Call claim_name again only if the user asks you to." refusal, with the replaced notice prepended (the same check as `room_join`'s `isReplaced`). Any other 401 still retries once on a fresh session, as today.

**D10. The replaced notice** (`session.go` `replacedNotice`). The shim cannot tell which takeover ended it (the code is the same, and the broker's text is never shown), so one text covers both: "A newer session of your agent-bus account took over this session's name or room seat, so this session ended. The name, its unread messages and the seat may now be with that session, or were released. Do not claim that name again (claim_name, with or without takeover) or call room_join again unless the user asks: the other session holds them, and taking them back would end it in turn." The `room` argument stays: when the room is known, the first sentence reads "...took over this session's name or room seat (room X), so this session ended."; when it is not, the parenthesis is left out. The existing tests assert the room name in the notice (`internal/e2e/rooms_test.go:144` "standup", `internal/shim/session_test.go:521` and `internal/shim/room_test.go:324` "room standup"), so it must not be dropped (Critic round 3, W1). The notice names plain `claim_name` too because a plain claim takes the name over by itself once the newer session looks disconnected (a sleeping laptop), which would be a reclaim "on its own" (Analyst, Q10). (Critic round 2, W1.)

The unread suffix that `Session.drop` appends to a replaced notice ("N unread message(s)/event(s) from X were discarded.") is no longer true: after a name takeover those rows moved to the newer session. For a replaced drop (`replaced == true`) the suffix reads " N unread message(s)/event(s) from X are no longer in this session." The suffix of the other drops (account gone, generic expiry) is unchanged. (Critic round 1, W1.)

**D11. The room view** (`roomtext.go` `RenderRoomView`). When `TookName` is set, one more sentence after the "took over your account's seat" line: "The name X came with the seat (N unread message(s) and event(s)): call read." With `TookUnread == 0` the parenthesis and "call read" are left out ("The name X came with the seat."), as in D9 (Critic round 4, N1). `TookName` is broker data, so it is passed through `safeName`.

## API Contract

| Method | Route | Request body | Response | Auth required |
|--------|-------|-------------|----------|---------------|
| POST | `/v1/name` | `{"name": "bob", "takeover": true}`. `takeover` is optional (default false); an old client never sends it | 200 `{"name": "bob", "taken_over": true, "unread": 3}`. `taken_over` and `unread` are omitted when false or 0, so a plain claim answers exactly as today. 409 `name_taken` (another account; unchanged bytes). 409 `name_own_session` (own account, connected holder, no takeover). 409 `name_held`, 400 `bad_name` as today | session token |
| POST | `/v1/room/join` | unchanged | `RoomView` plus `took_name` (string) and `took_unread` (int), both omitted unless a name came with the seat | session token |
| any session route | | | 401 `session_replaced` for an old session's token, now after a name takeover too (same `ReplacedKeep`) | session token |
| POST | `/v1/sessions`, `/v1/sessions/self/features` | unchanged | `features` now also lists `name_takeover` | as today |

Error-check order in `POST /v1/name`: `bad_name` (invalid) → `bad_name` (reserved) → no-op / `name_held` → holder of another account `name_taken` → own connected holder without takeover `name_own_session` → takeover or claim.

## Data Model Changes

No schema changes and no migration. The design uses existing tables: `sessions.name/name_key/disconnected_at`, `inbox`, `partners`, `departed`, `replaced`, `seats`.

Go-level changes:
- `protocol.ClaimNameRequest.Takeover bool json:"takeover,omitempty"`.
- `protocol.ClaimNameResponse.TakenOver bool json:"taken_over,omitempty"` and `Unread int json:"unread,omitempty"`.
- `protocol.RoomView.TookName string json:"took_name,omitempty"` and `TookUnread int json:"took_unread,omitempty"`.
- `protocol.CodeNameOwnSession = "name_own_session"`, `protocol.FeatureNameTakeover = "name_takeover"`.
- `broker.removeReason`: a new `reasonNameTaken`.
- `broker.ClaimOptions{Name string; Takeover bool; Seen func(int64) time.Time}` and `broker.ClaimResult{Name string; TakenOver bool; Unread int; Replaced int64}`. `Store.ClaimName(ctx, session, name)` stays as a wrapper (`Takeover: false, Seen: nil`), so the existing callers and tests keep compiling.
- `client.ClaimNameWith(ctx, token, protocol.ClaimNameRequest)`. `ClaimName` becomes a wrapper.

## Files to Create

| File | Purpose |
|------|---------|
| `internal/broker/takeover_test.go` | Store-level tests of the name takeover (claim and room paths, liveness, state move, races) |
| `internal/e2e/takeover_test.go` | Real broker plus two shims of one account: the refusal, the explicit takeover, the replaced notice, moved messages, the room path |

## Files to Modify

| File | Change |
|------|--------|
| `internal/protocol/protocol.go` | `CodeNameOwnSession`; `ClaimNameRequest.Takeover`; `ClaimNameResponse.TakenOver`, `Unread` |
| `internal/protocol/rooms.go` | `RoomView.TookName`, `TookUnread`; the `CodeSessionReplaced` comment covers name takeovers |
| `internal/protocol/features.go` | `FeatureNameTakeover`, added to `Features` |
| `internal/protocol/protocol_test.go`, `features_test.go` | omitempty and wire-shape tests; the feature list and name pattern |
| `internal/broker/store.go` | `errNameOwnSession`; `reasonNameTaken` and its `deleteSession` mapping; `tx.markReplaced`; comments on `ErrSessionReplaced` and `IsReplaced` |
| `internal/broker/names.go` | `tx.takeOverName`; `Store.TakeName` with `ClaimOptions` and `ClaimResult`; `ClaimName` as a wrapper |
| `internal/broker/rooms.go` | `JoinRoom` uses `markReplaced` and hands over the name (D5); log line |
| `internal/broker/server.go` | `claimName` calls `TakeName` with `Seen: s.tracker.Get` and forgets the replaced session |
| `internal/broker/rooms_test.go` | Update the existing takeover expectations (name now moves when the new session holds none); add the "new session holds a name" case |
| `internal/broker/server_test.go` | HTTP: the new field and codes, the 401 for the old token, the other-account answer byte-identical with and without `takeover` |
| `internal/client/client.go`, `client_test.go` | `ClaimNameWith`; tests of the request and response fields |
| `internal/shim/tools.go` | `claimArgs.Takeover`; `claimName` flow and texts (D9); the `claim_name` and `release_name` descriptions; a `missingFeatureText` case |
| `internal/shim/session.go` | `replacedNotice` text (D10) |
| `internal/shim/roomtext.go` | `RenderRoomView` "name came with the seat" (D11) |
| `internal/shim/room.go` | `roomJoinDesc`: the takeover also brings the name |
| `internal/shim/tools_test.go`, `session_test.go`, `roomtext_test.go`, `room_test.go` | Tests for the above |
| `internal/e2e/negotiate_test.go` | Line 42 asserts the logged `client_features="[rooms invites]"`, which becomes `[rooms invites name_takeover]` |
| `internal/e2e/rooms_test.go` | Lines 144 and 152 assert the old replaced notice ("took over this session's seat"), which D10 rewords |
| `skills/agent-bus/SKILL.md` | Step 2 (claim and takeover; the 6 minute advice goes), restart order (rejoin, then claim), Replaced (both causes), the Facts bullets on takeover and name lifetime |
| `skills/agent-bus-hostmaster/SKILL.md` | The feature list (`name_takeover`) and the "upgrade the broker first" note |
| `README.md` | Clean exit versus crash (216), the agent workflow (258), versions and capabilities (263), Takeover (284), Addressing (293), Hermes standing instructions (374-376), Hermes Limits "One account, one seat" (382), Security model "Names" (own account only, other-account answer unchanged, INFO log) |
| `CLAUDE.md` | Architecture: the feature names (`rooms`, `invites`, `name_takeover`), and `replaced` (a seat or name takeover) |

## Dependencies Between Steps

- Steps 1-3 (protocol) come before everything else: broker, client and shim all use the new fields and constants. Steps 4-5 test them.
- Step 6 (`store.go` helpers) comes before 7 (`takeOverName`), which comes before 8 (`TakeName`) and 9 (`JoinRoom`).
- Step 10 (server) depends on 8.
- Steps 11-13 (broker tests) depend on 6-10.
- Step 14 (client) depends on 1. Step 15 depends on 14 and 10 (it uses a real test broker).
- Steps 16-19 (shim) depend on 3 and 14. Steps 20-23 (shim tests) depend on 16-19.
- Step 24 (e2e) depends on all the code steps. Step 24b (existing e2e expectations) depends on steps 3 and 17.
- Steps 25-28 (docs) depend on the final texts of 16-19 and land in the same commit as the code (the CLAUDE.md rule).
- Step 29 (full verification) is last.

## Parallelisation Opportunities

- After step 3: the client (14) and the broker chain (6-10) are independent.
- After 14: the shim steps 16 (`tools.go`), 17 (`session.go`), 18 (`roomtext.go`) and 19 (`room.go`) touch different files and can run in parallel with each other and with the broker chain.
- Steps 11, 12 and 13 touch different test files and can run in parallel. So can 20-23.
- Docs 25, 26, 27 and 28 are different files and can run in parallel once the texts are final.
- **File locks:** `names.go` (7, 8) and `rooms.go` (9) depend on the `store.go` helpers (6). Steps 7 and 8 share `names.go` and must not run concurrently. Step 16 is the only step that touches `tools.go`.

## Risks & Open Questions

For the Critic to scrutinise:

1. **Sync cursor.** The moved rows must get new ids (D2.2). A test must cover a new session that has already synced past some id (for example after a room post) and then receives the moved rows.
2. **Spurious `peer_reconnected`.** A partner who first wrote to the old session after it was marked disconnected never got `peer_disconnected`, but gets `peer_reconnected`. It is informational and never wakes. Being exact would need a per-partner record. Accepted unless the Critic objects.
3. **Old shim's half-handled rows.** Rows the dead shim read but did not ack move as unread (Analyst: accepted, at-least-once). The shim marks nothing special.
4. **A partner's view of the spelling.** A claim takeover with a different case (`Bob` over `bob`) changes the `from` of later messages. That is normal claim behaviour. The partner's shim matches names case-insensitively.
5. **Explicit takeover of a live window that is mid-tool-call.** Its in-flight request finishes or gets the 401. Its next tool shows the replaced notice. `claim_name` (plain or with takeover) and `room_join` are refused once while the notice is pending, so two windows cannot take the name back and forth without the user.
6. **Sweeper race.** The sweeper may be reaping the old session at the same moment. Both are `IMMEDIATE` transactions: either the reap runs first (the claim then finds a free name and makes a plain claim; the partners got `peer_left`, as the Analyst accepts), or the takeover runs first (the reap's re-check finds no row and its transaction does nothing). `setDisconnected` on a deleted id changes no row. One cosmetic leftover: `sweepSession` still calls `tracker.Forget(id)` (harmless, the id is gone) and logs `"session reaped"` for that id although the takeover deleted it. That is existing behaviour (the same happens when a clean exit races a reap), so it is accepted and not changed here (Critic round 1, N1).
7. **Seen across a broker restart.** `Tracker.Init` sets `last_seen = now` for sessions not marked disconnected. A session already marked disconnected stays so. After a restart, a dead session that was not yet marked looks connected for up to 60 s plus one sweep. A takeover then needs the explicit flag, which is the conservative direction.
8. **`registration_pending` rows moving to a session that is not subscribed.** They are still delivered (they wake). The subscription keeper re-subscribes the new hostmaster session. This matches the Analyst.
9. **Not reporting the released seat in the claim result.** The broker does not tell the claiming agent which room the old session sat in. The result text says generically that a seat, if any, was released. Reporting the room name would be a small addition (`ClaimNameResponse.RoomLeft`). Liz chose the generic wording (2026-12-05), so this is settled.

## Architect Checklist

- [x] Approach fits existing project patterns (the room-takeover pattern, `depart`/`deleteSession`, the feature gate)
- [x] API contract defined before any code
- [x] Schema changes identified (none)
- [x] Auth and ownership checks included in plan (the account comes from the session row; another account's holder gives the unchanged answer)
- [x] No step requires modifying multiple unrelated files
- [x] Parallelisation opportunities and file locks declared
- [x] Notification/event needs considered for mutations affecting live state (`bump` and wake for the new session, `wakeOnly` and 401 for the old, `peer_reconnected`, room lines)
