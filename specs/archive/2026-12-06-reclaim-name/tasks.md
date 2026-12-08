# Tasks: Reclaim a name (P2)

> Phase 2 output: the implementation checklist.
> Each step is atomic: one file per step.
> Design, dependencies and parallelisation are in Architect.md (D1-D11 refer to its decisions).

### Layer: Protocol
- [x] Step 1: `internal/protocol/protocol.go`: add `CodeNameOwnSession = "name_own_session"`, `ClaimNameRequest.Takeover` (`takeover,omitempty`), and `ClaimNameResponse.TakenOver` (`taken_over,omitempty`) and `Unread` (`unread,omitempty`). Done: `go build ./...` passes.
- [x] Step 2: `internal/protocol/rooms.go`: add `RoomView.TookName` (`took_name,omitempty`) and `TookUnread` (`took_unread,omitempty`). Reword the `CodeSessionReplaced` and `ReplacedKeep` comments to cover a name takeover too. Done: builds.
- [x] Step 3: `internal/protocol/features.go`: add `FeatureNameTakeover = "name_takeover"` and append it to `Features`. Both requirement lists stay empty. Done: builds.
- [x] Step 4: `internal/protocol/protocol_test.go`: a plain `ClaimNameResponse` and `ClaimNameRequest` marshal exactly as before (no new keys); a takeover response carries `taken_over` and `unread`. Done: test passes.
- [x] Step 5: `internal/protocol/features_test.go`: `name_takeover` matches the feature pattern and is in `Features`; `BrokerRequires` and `ClientRequires` are empty. The existing `TestFeaturesListsRoomsAndInvites` (line 83) asserts `Features` deep-equals `{FeatureRooms, FeatureInvites}` and fails once step 3 appends the new name: update it to the three-name list (and rename it to match). Done: `go test ./internal/protocol` passes.

### Layer: Broker
- [x] Step 6: `internal/broker/store.go`:
  - add `errNameOwnSession` (409, `name_own_session`, the D8 text);
  - add `reasonNameTaken` to `removeReason`, mapped to `protocol.LeaveEnded` in `deleteSession`;
  - add `tx.markReplaced(session, accountID int64)`: the `replaced` insert and prune, moved out of `JoinRoom`;
  - update the `ErrSessionReplaced` and `IsReplaced` comments.
  Done: builds; the existing tests pass.
- [x] Step 7: `internal/broker/names.go`: add `tx.takeOverName(old, new int64, name, key string) (unread int, err error)` exactly as D2: read `disconnected_at`; copy the non-room inbox rows in id order, then delete them; move partners; move departed; null the old name, then set the new one; delete departed by key; send `peer_reconnected` if the old session was disconnected; `bump(new)`. Done: builds.
- [x] Step 8: `internal/broker/names.go`: add `ClaimOptions`, `ClaimResult` and `Store.TakeName` (D3, D4).
  - The claim order is unchanged up to the holder check.
  - Holder of another account → `ErrNameTaken`. Own account, connected and no takeover → `errNameOwnSession`. Otherwise `takeOverName`, `markReplaced`, then `deleteSession(old, reasonNameTaken)`.
  - Log `"name taken over"` after commit (D6). A plain claim keeps its `"name claimed"` line.
  - `ClaimName` becomes a wrapper that returns only the name.
  Done: builds; the existing names tests pass.
- [x] Step 9: `internal/broker/rooms.go`: in the `JoinRoom` takeover branch:
  - call `markReplaced`;
  - when the new session holds no name and the held session holds one, call `takeOverName(held, session, heldName, heldKey)` before `deleteSession(held, reasonReplaced)`, and set `view.TookName` and `view.TookUnread` next to `view.Created, view.Replaced` (after `view` is assigned from `tx.roomView`, which would otherwise overwrite them);
  - log `"name taken over"` with `via=room`.
  Done: builds.
- [x] Step 10: `internal/broker/server.go`: `claimName` decodes the `takeover` field, calls `TakeName` with `Seen: s.tracker.Get`, calls `s.tracker.Forget(res.Replaced)` when it is set, and answers `ClaimNameResponse{Name, TakenOver, Unread}`. Done: builds.

### Layer: Broker Tests
- [x] Step 11: create `internal/broker/takeover_test.go` (fake clock as in `sweeper_test.go`). Cover:
  - **Auto takeover.** A disconnected same-account holder is taken over without the flag. Unread text and peer events move in order with `from`, `from_account`, `first_contact` and `at` kept, and wake the new session. `registration_pending` rows move. Room rows of the old session do not move. `Unread` counts the moved rows.
  - **Sync cursor.** The new session has synced past a higher id (it got a room row first) and still receives the moved rows on its next sync.
  - **Connected holder.** It gives `name_own_session` and nothing changes. With the flag it is taken over.
  - **Liveness via Seen.** A holder whose `disconnected_at` is set but which `Seen` reports after it counts as connected.
  - **Other account.** `name_taken` with an error value identical to `ErrNameTaken`, with and without the flag, whether that holder is connected or not.
  - **Existing rules.** `name_held` with the flag; the flag on a free name is a plain claim; claiming one's own name is a no-op.
  - **Partners.** No partner gets `peer_left`. A partner's next send to the name reaches the new session without first-contact. A later release by the new session sends that partner `peer_left`. `departed` rows move, so a send to a former partner that left still answers `peer_left`.
  - **Reconnect notice.** `peer_reconnected` goes to the partners when the old session was disconnected, and nothing when it was connected.
  - **Old session.** It is deleted. `SessionByToken` with its token gives `ErrSessionReplaced`.
  - **Seat.** The old session's seat is released with the `ended` line; a lone member's room closes.
  - **Spelling.** A claim takeover uses the claimed spelling.
  - **Race.** Two concurrent same-account claims of a disconnected holder: exactly one takes over, and the other gets `name_own_session`.
  - **Interleaving.** A sweeper reap racing the takeover in either order leaves a consistent state.
  - **Log.** With a captured logger (`Store.SetLogger`), a takeover writes one INFO `"name taken over"` line with `name`, `account`, `session`, `replaced`, `unread` and `via=claim`, and the line contains neither session token (D6; Analyst: logs never contain a token).

  Done: `go test -race ./internal/broker` passes.
- [x] Step 12: `internal/broker/rooms_test.go`: update the existing takeover tests.
  - A new session without a name now gets the old name, its unread rows and its partners. No `peer_left` is sent, and `TookName` and `TookUnread` are set in the view. The old spelling is kept.
  - Add: a new session that already holds a name keeps today's behaviour (`peer_left`, unread discarded, `TookName` empty).
  - Add: after a room takeover, `ClaimName` of the moved name is a no-op.
  - Add: when the held session was marked disconnected, its partners get `peer_reconnected` from the room path too (D2.6), and the `"name taken over"` log line has `via=room` and no token.
  - If `server_rooms_test.go` asserts the old behaviour, fix it in the same step.

  Done: `go test -race ./internal/broker` passes.
- [x] Step 13: `internal/broker/server_test.go`: HTTP tests.
  - `POST /v1/name` with `takeover`: 200 with `taken_over` and `unread`; 409 `name_own_session` without the flag.
  - The other-account answer is byte-identical (status and body) with and without `takeover`, and identical to a plain `name_taken`.
  - The old token then gets 401 `session_replaced` on `/v1/sync`.
  - A plain claim's JSON has no new keys.
  - The replaced session is forgotten by the tracker.

  Done: test passes.

### Layer: Client
- [x] Step 14: `internal/client/client.go`: add `ClaimNameWith(ctx, token, protocol.ClaimNameRequest) (protocol.ClaimNameResponse, error)`; `ClaimName` calls it with the name only. Done: builds.
- [x] Step 15: `internal/client/client_test.go`: `ClaimNameWith` sends `takeover` and decodes `taken_over` and `unread`. `name_own_session` comes back as an `APIError` with that code. Done: `go test -race ./internal/client` passes.

### Layer: Shim
- [x] Step 16: `internal/shim/tools.go` (D9):
  - add `claimArgs.Takeover` with its jsonschema text;
  - in `claimName`: the `ReplacedPending` refusal for every claim, plain or with `takeover` (D9, Critic round 4 W1); the `RequireFeature(FeatureNameTakeover)` gate inside the session call, only when `takeover` is set; send with `ClaimNameWith`;
  - every claim runs through `withSessionOpt(ctx, false, ...)` (no retry of a `session_replaced` 401; answer "Not claimed. Call claim_name again only if the user asks you to." with the notice prepended). Any other 401 still retries once (D9);
  - texts: the `name_own_session` text, the takeover success text with and without unread rows, the plain success unchanged;
  - descriptions: `claim_name` mentions the automatic takeover of a disconnected session of the same account, and that `takeover` ends a live one and needs the user's agreement; `release_name` notes that a newer session of the account can also take the name over;
  - add a `missingFeatureText` case for `name_takeover`.
  Done: builds.
- [x] Step 17: `internal/shim/session.go`: `replacedNotice` gets the D10 text covering a name or seat takeover, with "(room X)" when the room is known (D10). In `drop`, a replaced drop's unread suffix says the rows "are no longer in this session" instead of "were discarded" (D10); other drops keep their suffix. Done: builds.
- [x] Step 18: `internal/shim/roomtext.go`: `RenderRoomView` adds the "name came with the seat" sentence when `TookName` is set (D11), with `TookName` through `safeName`. Done: builds.
- [x] Step 19: `internal/shim/room.go`: `roomJoinDesc` says that a takeover also brings over the older session's name and unread messages when this session holds none. Done: builds.

### Layer: Shim Tests
- [x] Step 20: `internal/shim/tools_test.go`. Cover:
  - a claim with `takeover` against a broker without `name_takeover`: refused without a request, missing-feature text naming the hostmaster (the fake broker with a configurable feature list is in `negotiate_test.go`, same package; reuse it rather than `newTestBroker`, which always serves `protocol.Features`);
  - a plain claim against that broker still works;
  - `name_own_session` gives the shim's text with "Ask the user" and "takeover: true";
  - the takeover success text contains the unread count and "call read", and leaves that out when the count is 0;
  - a claim while `ReplacedPending` is refused without a request, both with `takeover` and plain, and the next claim after the notice was delivered is sent;
  - a claim whose first attempt gets 401 `session_replaced` is not retried (exactly one claim request reaches the broker) and answers "Not claimed" with the replaced notice, both with `takeover` and plain; a plain claim whose first attempt gets a plain 401 `unauthorized` still retries on a fresh session (Critic round 4, W1);
  - the `claim_name` tool schema lists `takeover`;
  - update the existing `TestInvalidNamesAndBadArgs` (line 168): `newShim` gives every shim the one `"shared"` account (`newTestBroker`, `session_test.go:101`), so shim `b` claiming `ALICE` while `a` holds it now gets `name_own_session`, not "already in use". Give the `name_taken` check a shim of another account (`newShimWith(t, tb, tb.newClient(tb.user("other")), nil, false)`) and keep "already in use"; the same-account case is the `name_own_session` check above (Critic round 3, B1).

  Done: `go test -race ./internal/shim` passes.
- [x] Step 21: `internal/shim/session_test.go`: update the replaced-notice assertions to the new text (both causes, "unless the user asks", and it names both `claim_name` and `room_join`). A replaced drop with unread rows says "no longer in this session" and not "discarded"; an account-gone drop still says "discarded". Done: test passes.
- [x] Step 22: `internal/shim/roomtext_test.go`: a view with `TookName` renders the sentence with the count, and without the count and "call read" when `TookUnread` is 0 (D11); a hostile `TookName` is neutralised by `safeName`. Done: test passes.
- [x] Step 23: `internal/shim/room_test.go`: update the assertions on the replaced flow and the `room_join` description that changed. Done: test passes.

### Layer: End to End
- [x] Step 24: create `internal/e2e/takeover_test.go`: a real broker, a peer shim B, and two shims A1 and A2 of one account.
  - A1 claims `alice`, and B sends to it while A1 has not read.
  - A2's `claim_name alice` gets the own-session text.
  - A2's `claim_name alice` with `takeover` succeeds and reports 1 unread; A2's `read` shows B's message.
  - B sends again: A2 receives it without first-contact, and B saw no `peer_left`.
  - A1's next tool call shows the replaced notice.
  - Room variant (A1 has ended by now, so it starts from A2): A2, holding `alice`, joins room `r`; B sends to `alice` without A2 reading; A3 (same account, nameless) joins `r`: the result says `alice` came with the seat and 1 unread; A3's `read` shows B's message; B saw no `peer_left`; A2's next tool call shows the replaced notice.

  Done: `go test -race ./internal/e2e` passes.
- [x] Step 24b: update the existing e2e expectations that this change breaks.
  - `internal/e2e/negotiate_test.go` line 42: the logged `client_features="[rooms invites]"` becomes `[rooms invites name_takeover]` (build the expected string from `protocol.Features` so a later feature does not break it again).
  - `internal/e2e/rooms_test.go` lines 144 and 152: the old replaced notice text "took over this session's seat" becomes a phrase of the D10 text (for example "took over this session's name or room seat").
  - Validation: `grep -rn "took over this session's seat\|\[rooms invites\]" internal/` returns nothing. (`internal/enroll/enroll_test.go:394` checks the substring "features:   names, rooms, invites", which still matches with `name_takeover` appended: no change needed.)

  Done: `go test -race ./internal/e2e` passes.

### Layer: Docs (same commit as the code)
- [x] Step 25: `skills/agent-bus/SKILL.md`:
  - step 2: drop the "about 6 minutes, retry later" advice. Say that a restarted session gets its name back at once if the old one was disconnected; otherwise `claim_name` says another session of the user's account holds it, and the agent asks the user before claiming again with `takeover: true`.
  - step 10: after a restart, `room_join` first, then `claim_name`.
  - step 11: "Replaced" covers a name or a seat, and says do not take either back unless the user asks.
  - the Facts bullets on room takeover and name lifetime.
  - "Avoid": the line "Calling `room_join` again after a "replaced" notice" also covers claiming that name again with `claim_name` (plain or with `takeover`: a plain claim takes the name over by itself once the newer session looks disconnected); add "Using `takeover: true` without the user's agreement".
  - the capability bullets (the "room tool saying the broker does not support meeting rooms" one): a `claim_name` with `takeover` can be refused the same way (the broker lacks `name_takeover`): tell the user the hostmaster must upgrade the broker; a plain `claim_name` still works. Match the `missingFeatureText` case from step 16 (CLAUDE.md: refusal texts vs both skills).
  - workflow step 8 ("First contact"): the flag marks the first text from a sender the agent has not exchanged messages with; after a same-account takeover the partnership carries over, so a reply from the new session under the same name is not flagged (Critic round 4, W2).
  - check every tool argument against `tools.go`.

  Done: text matches the code.
- [x] Step 26: `skills/agent-bus-hostmaster/SKILL.md`: the features line mentions `name_takeover`. An old broker makes a new shim refuse only the explicit takeover. Done: text matches the code.
- [x] Step 27: `README.md`. Update:
  - "Clean exit versus crash": drop "cannot reclaim for about 6 minutes"; describe the takeover.
  - "The agent workflow", step 1: the own-session answer.
  - "Versions and capabilities": `name_takeover` in the feature list; on a broker without it the shim refuses only a `claim_name` with `takeover`, without sending (like a room tool on a broker without rooms).
  - "Takeover" (rooms): the name and its unread messages move when the new session holds none.
  - "Addressing": a name's lifetime, including a takeover by the same account.
  - Hermes "Limits", "One account, one seat" (line 382): it says a child's `room_join` ends the gateway's session and "its name and unread messages go". Now, when the child holds no name, the gateway's name and unread messages move to the child (and are lost to the gateway; a child that then exits cleanly releases the name with `peer_left`). Also state that a child's `claim_name` of the gateway's name gets the own-session answer while the gateway is connected (Critic round 3, W2).
  - "Standing instructions for the agent" (Hermes): the prompt explains the own-session answer and asks the user before using `takeover`; the "old session keeps the name for up to about 6 minutes" sentence goes.
  - "Security model", "Names": a takeover only ever concerns the caller's own account; the answer about another account's name is unchanged (`name_taken`, same bytes). The sentence "neither names the holder's account" stays true but now has a nuance to state: a refused claim tells the caller whether the holder is its own account (`name_own_session`) or another one (`name_taken`), never which other account and never whether that holder is connected. A takeover is logged at INFO without tokens. The `first-contact` sentence ("the first text from a session that has not written before is flagged") gets the nuance that a same-account takeover carries the partnership over, so the partners of the old session see no `first-contact` from the new one; the sender's verified account is unchanged (Critic round 4, W2).
  - "The agent workflow", the `first-contact` sentence (line 265): the same nuance, in one clause.

  Done: every stated behaviour matches the code.
- [x] Step 28: `CLAUDE.md`: Architecture, the feature names (`rooms`, `invites`, `name_takeover`); `replaced` holds tokens of sessions a seat or name takeover ended; `names.go` also holds the takeover; in "Behaviours that span several files", the first-contact sentence notes that a same-account takeover carries the partnership over (Critic round 4, W2). Done: text matches the code.

### Layer: Verification
- [x] Step 29: Run `gofmt -l .` (empty), `go vet ./...`, `GOOS=windows go vet ./...` and `just test`. Grep `skills/`, `README.md` and the shim texts for "6 minutes" and "retry later" (none left about names). Done: all pass.
