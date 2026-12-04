# Tasks: Meeting room

> Phase 2 output — implementation checklist.
> Each step is atomic: one file created, one migration, one component.
> Dependencies and parallelisation opportunities are documented in Architect.md.
> Design references (R1–R19) point to Architect.md.
> Checkpoints say when the tree must build and test green again.

### Layer: Protocol
- [x] Step 1: Create `internal/protocol/rooms.go` and modify `internal/protocol/protocol.go` (R5, R13, R18):
  - in `rooms.go`:
    - the constants `RoomKeepPosts`, `RoomKeepAttachments`, `DefaultMaxAttachmentBytes`, `MaxContextField`, `MaxContextNote`, `MaxPointerField`, `MaxMediaType` and `MaxAttachmentName`;
    - the `RoomMeta.event` values: `LeaveLeft`, `LeaveEnded`, `LeaveLost`, `LeaveRemoved`, `EventJoined`, `EventRejoined`, `EventWake`, `EventContext`, `EventWakeContext` (R8, R10, R13);
    - the wake levels and post kinds;
    - the kinds `KindRoomPost`, `KindRoomJoined`, `KindRoomLeft` and `KindRoomMember`;
    - the codes `CodeInRoom`, `CodeNotInRoom`, `CodeNotMember`, `CodeNoSuchAttachment`, `CodeAttachmentGone` and `CodeSessionReplaced`;
    - `ReplacedKeep` (R19);
    - the wire types from the API Contract (`RoomMeta` includes `event`);
    - `ValidWake`, `ValidPostKind`, `ValidSender` and `Wakes(Message) bool`;
  - in `protocol.go`: `Message.Room *RoomMeta`, `SyncResponse.Room string`, `StatusReply.InRoom bool`. `IsWaking` is unchanged (the room kinds are not in it).

  Done: `go build ./...`.
- [x] Step 2: Create `internal/protocol/rooms_test.go`:
  - `Wakes` table: a `room_post` with `wake` true or false, a `room_post` with a nil `Room` (false), room events never, the old kinds unchanged;
  - `ValidSender`: `bob`, `agent-bus`, `alice@standup` true; `a@b@c`, `@x`, `x@`, `a b` false;
  - `ValidWake`/`ValidPostKind`;
  - JSON round trip of `RoomMeta` and `RoomView` (field names as in the contract; `room` omitted on a plain message).

  Done: `go test -race ./internal/protocol`.

### Layer: Broker store
- [x] Step 3: Modify `internal/broker/store.go` and `internal/broker/sweeper.go`, and the `enqueue` callers in `internal/broker/names.go`, `internal/broker/accounts.go`, `internal/broker/store_test.go` and `internal/broker/names_test.go` (Data Model, R9, R10, R12):
  - add `schemaV4` (including the `replaced` table, `room_attachments.kept`, and `ON DELETE CASCADE` on both seat foreign keys); make `migrate` stepwise to `user_version = 4`;
  - add `ErrSessionReplaced` (401, `session_replaced`); `SessionByToken` checks `replaced` on a miss and returns it; add `Store.IsReplaced(ctx, token) bool` for `writeErr` (R19, B1); both match only rows with `at > now - ReplacedKeep` (R19 Retention);
  - give `Tx` `afterCommit []func()` and `onRollback []func()`. `Store.update` runs `afterCommit` after a successful commit, and `onRollback` when `fn` fails **and** when `Commit` fails;
  - `enqueue` gains a `meta *protocol.RoomMeta` parameter, stored as JSON in `room_meta`; update the existing callers with `nil`: `Send` and `depart` (`names.go`), `notifyAdmins` (`accounts.go`), `setDisconnected` (`sweeper.go`), and the test helpers in `store_test.go` (2) and `names_test.go` (1);
  - in `store_test.go`, the three `user_version` assertions that expect 3 now expect 4 (the migration tests from V1, from V2, and the reopen test);
  - `Sync`: select and decode `room_meta`, add its length to the row-size estimate, and fill `resp.Room` from the caller's seat (LEFT JOIN `seats`/`rooms`);
  - add `reasonLost` and `reasonReplaced` to `removeReason`; `depart` treats both as `peer_left`;
  - `deleteSession` calls `tx.leaveRoom(session, why)` before `depart`, mapping `reasonLeft` → `LeaveEnded`, `reasonLost` → `LeaveLost`, `reasonRemoved` → `LeaveRemoved` (`reasonReplaced` finds no seat); the clean exit keeps `reasonLeft`;
  - in `sweeper.go`, the reap passes `reasonLost` instead of `reasonLeft`;
  - `Store` gets `attachDir string` and `maxAttach int64`, set by a new `Store.SetAttachments(dir, max)`.

  Not green until step 4 adds `leaveRoom`.
- [x] Step 4: Create `internal/broker/rooms.go` (R1–R11, R17):
  - `JoinRoom(ctx, session, req) (RoomView, error)`, with the R3 order and the takeover (R9): move the seat, insert S1's token hash into `replaced` and prune rows older than `ReplacedKeep`, then `deleteSession(S1, reasonReplaced)`;
  - `UpdateRoom`;
  - `Room(ctx, session, history bool)`;
  - `LeaveRoom(ctx, session) (string, error)`, which also deletes the caller's unread room rows;
  - `Post(ctx, session, req) (int64, error)`;
  - the helpers:
    - `tx.seat(session)`: `ErrUnauthorized` when the session row is gone, `not_in_room` when it exists without a seat (R10);
    - `tx.roomView(roomID, caller, history)`;
    - `tx.insertPost(roomID, account, req, attachmentID)`, with validation, the `to` check against members (self gives 400 `bad_request`, duplicates removed), topic copy onto `rooms`, the window prune, and fan-out with the per-recipient wake from R5;
    - `tx.leaveRoom(session, why)`, which sends the `room_left` rows (`event` = `why`) and closes the room when empty (queueing the removal of the room's attachment directory in `afterCommit`);
    - `tx.announce(roomID, except, kind, event, member, text)`, which sets `room_meta.event`;
  - an oversize context field gives 413 `too_large` with a context-specific message (R3);
  - `JoinRoom` also returns the replaced session's ID (0 if none), for `tracker.Forget`;
  - INFO logs as in R17.

  Checkpoint A: `go build ./... && go test -race ./internal/broker` (the existing tests stay green).
- [x] Step 5: Create `internal/broker/attachments.go` (R12):
  - `receiveFile(r io.Reader, dir string, max int64) (tmpPath string, size int64, sha string, err error)`, with a 0700 directory and a 0600 file, and `too_large` above `max`;
  - `Store.AttachPost(ctx, session, req, tmpPath, name, mediaType, size, sha)`: one transaction that inserts the attachment, creates `<dir>/<room_id>` (0700) if missing, renames into place, inserts the post through `insertPost`, and prunes to `RoomKeepAttachments` by setting `kept = 0` (the row stays as a tombstone), with file removal in `afterCommit` and removal of the temp or renamed file in `onRollback`; without `SetAttachments` it returns 503 `unavailable`;
  - `Store.OpenAttachment(ctx, session, id) (protocol.Attachment, *os.File, error)`: no row, or a row in another room, gives `no_such_attachment`; a row in the caller's room with `kept = 0` gives `attachment_gone`, and so does a kept row whose file is missing at open time;
  - `Store.CleanAttachments(ctx)`: the startup cleanup from R12, in order: close rooms without seats, then remove `tmp/*`, directories of rooms that no longer exist, and files in existing rooms' directories that are not the id of a `kept = 1` row of that room;
  - `sanitizeMediaType` and `validAttachmentName` (UTF-8, no control characters, 1 to `MaxAttachmentName` bytes).

  Done: `go build ./internal/broker`.
- [x] Step 6: Modify `internal/broker/names.go` (R11): `ReleaseName` deletes only the rows where `room_meta IS NULL AND kind <> 'registration_pending'`. Done: `go test -race ./internal/broker`.

### Layer: Broker tests
- [x] Step 7: Create `internal/broker/rooms_test.go`:
  - **join:**
    - creates the room with `created`;
    - a second account joins and the first gets a non-waking `room_joined`;
    - a bad room name, a bad wake level and an oversize context are refused;
    - `in_room` for a different room;
    - the same room acts as an update;
    - room names are case-insensitive;
  - **takeover:**
    - S2 of the same account takes the seat;
    - S1 is deleted, and `SessionByToken` with S1's token gives `ErrSessionReplaced` (an unknown token still gives `ErrUnauthorized`);
    - `replaced` rows older than `ReplacedKeep` are pruned by the next takeover, and an older row that is still present no longer matches (`ErrUnauthorized`);
    - removing the account cascades its `replaced` rows;
    - S1's 1-to-1 partner gets `peer_left`;
    - the others get one `room_joined` with "rejoined" and no `room_left`;
    - the room never closes;
    - `JoinRoom` returns S1's ID;
  - **post:**
    - the wake matrix: `quiet`, `normal` and `all` against a mention, a moderator mark, a topic, a request to the room, a request with `to`, `answer` and `info`;
    - the poster gets no copy;
    - `not_member`, self in `to` (`bad_request`), and a repeated name in `to` that counts once (one inbox row, woken once);
    - topic only with `info`;
    - the pointer limits;
    - `empty` and `too_large`;
  - **window:** the 21st post drops the first; the topic survives its post rolling off; a new topic replaces it;
  - **update:** a level change sends one `room_member` row (`wake`), a context change one (`context`), and a call that changes both sends exactly one row (`wake_context`); no row when nothing changed; a `quiet` member with queued non-waking posts switches to `all` and those rows keep `wake` false;
  - **leave:** `room_left` reasons (`room_meta.event` and text) for leave, clean exit, reap (through `Sweep` with a fake clock) and account removal; these four tests are the guard that every delete path goes through `leaveRoom`, now that the seat foreign keys cascade; the last leave closes the room (the tables are empty); the leaver's unread room rows are deleted;
  - **rollback:** a raw `DELETE FROM sessions` of a seated session (what an older broker does) succeeds and drops the seat; `CleanAttachments` then closes the room if it has no seat left;
  - **release:** `ReleaseName` keeps room rows;
  - **sync:** `Sync` returns `room` and decodes `room_meta`;
  - **migration:** a V3 database migrates to V4 keeping sessions and inbox rows.

  Done: `go test -race -run Room ./internal/broker`.
- [x] Step 8: Create `internal/broker/attachments_test.go`:
  - an upload stores the file (mode 0600) with the right size and SHA-256;
  - over the limit gives `too_large` and no temp file is left;
  - the 6th attachment prunes the 1st (file deleted, row kept with `kept = 0`, not in the manifest) and the post shows `attachment_kept` false with the name still shown;
  - a rollback (a forced `not_member`) leaves no file, neither the temp nor a renamed one;
  - `OpenAttachment` from a non-member gives `no_such_attachment`, an id that never existed gives the same, and a pruned one in the caller's room gives `attachment_gone`;
  - a bad attachment name (empty, control character, over 255 bytes) is refused;
  - an upload on a store without `SetAttachments` gives `unavailable`;
  - a room closing removes its directory;
  - `CleanAttachments` removes the temp files, directories of closed rooms, and a stray file in a live room's directory (a pruned attachment whose after-commit delete did not run); it keeps kept files;
  - `sanitizeMediaType` cases.

  Done: `go test -race -run Attach ./internal/broker`.

### Layer: Broker HTTP
- [x] Step 9: Create `internal/broker/server_rooms.go` (R13):
  - the handlers `roomJoin`, `roomUpdate`, `roomGet` (`history` query), `roomLeave`, `roomPost` and `roomAttach`;
    - `roomAttach` uses `r.MultipartReader()`; the `post` part must come first and stay at most `MaxBodyBytes`, then the `file` part is streamed through `receiveFile` with `MaxBytesReader(max + 1 MiB)`, and the seat is checked before the file is read; the name comes from the `file` part's `filename` (through `filepath.Base` and `validAttachmentName`) and the media type from its `Content-Type`;
    - `roomJoin` calls `tracker.Forget` for the replaced session ID that `JoinRoom` returns;
  - `roomDownload`, which streams with `io.Copy`, sets the headers from R12 (name percent-encoded), and uses `Content-Type: application/octet-stream`; an `{id}` that is not a positive integer gives 404 `no_such_attachment`, like an unknown id.

  Done: `go build ./internal/broker`.
- [x] Step 10: Modify `internal/broker/server.go`:
  - register the seven routes;
  - `Config.AttachmentsDir` (default `attachments` next to the DB, `DefaultAttachmentsDir(dbPath)`) and `Config.MaxAttachmentBytes` (default `protocol.DefaultMaxAttachmentBytes`);
  - `Run` creates the attachments directory with mode 0700 (on Unix, tightening an existing wider one through `internal/platform`), then calls `store.SetAttachments` and `store.CleanAttachments` before the sweeper starts;
  - `writeErr`: when the error is `ErrUnauthorized` and `store.IsReplaced` holds the request's bearer token, write `ErrSessionReplaced` instead (R19, B1).

  Done: `go build ./...`.
- [x] Step 11: Modify `cmd/agent-bus/main.go`: the broker flags `--attachments` (default empty, meaning next to the DB) and `--max-attachment` (bytes, default 50 MiB; refuse values below 1), and the `broker` line of the usage text. Add a case to `cmd/agent-bus/main_test.go` if broker flag parsing is tested there. Done: `go test -race ./cmd/agent-bus`.
- [x] Step 12: Create `internal/broker/server_rooms_test.go`:
  - every route's status codes and error codes, including 401 without a token, and 401 `session_replaced` for a replaced session's token on `/v1/sync` and `/v1/messages`;
  - a long-poll `/v1/sync` that is open on S1 while S2 takes over its seat answers 401 `session_replaced`, not `unauthorized` (B1);
  - the test servers call `SetAttachments` with a temp directory;
  - the multipart order (`file` before `post` gives `bad_request`);
  - a JSON body over 1 MiB on `/v1/room/posts` gives `too_large`;
  - a download's headers and body;
  - a non-member download gives 404;
  - the old channel routes still give 410;
  - the logs of a join with a context and note, a post, an update and an upload hold none of the post text, the context fields, the note or the file bytes (the `TestLogsHoldNoSecrets` pattern; Analyst "the broker never logs post text, context or file content").

  Checkpoint B: `go test -race ./internal/broker ./cmd/agent-bus`.

### Layer: Client
- [x] Step 13: Create `internal/client/rooms.go`:
  - `JoinRoom`, `UpdateRoom`, `Room(history)`, `LeaveRoom` and `Post`, all through `do` with `callTimeout`;
  - `PostWithAttachment(ctx, token, req, name, mediaType, r io.Reader)`, a streamed multipart body through `io.Pipe` with `attachmentTimeout` (10 min). The `file` part is written with `multipart.Writer.CreatePart` and an explicit `Content-Disposition` (`form-data; name="file"; filename="…"`, quotes and backslashes escaped) and `Content-Type: mediaType`, because `CreateFormFile` always sets `application/octet-stream`;
  - `FetchAttachment(ctx, token, id, w io.Writer) (protocol.Attachment, error)`, which streams and maps error bodies to `APIError` like `do`.

  Done: `go build ./internal/client`.
- [x] Step 14: Create `internal/client/rooms_test.go`, against a `testutil` TLS server:
  - each call's method, path and body;
  - the multipart part order and the streamed content;
  - a fetch writes the bytes and returns the header metadata;
  - error mapping (`not_in_room`, `attachment_gone`; a non-JSON 404 gives `http_404`).

  Done: `go test -race ./internal/client`.

### Layer: Shim
- [x] Step 15: Modify `internal/shim/mirror.go` and `internal/shim/session.go`, and the `DropAfter401` call sites in `internal/shim/tools.go` and `internal/shim/admin.go` (R11, R14, R15, R19):
  - in the session:
    - `DropAfter401(ctx, token, err)`: a `session_replaced` APIError gives `DropWithNotice(token, replacedNotice(room))`, with no account check;
    - the `roomName` hook is installed by the mirror;
    - every caller passes the error it got (mirror loop, `withSession`, `send`, `releaseName`, and admin's two);
  - in the mirror:
    - a `room` field set in `applyLocked`, reset in `resetLocked`;
    - `Snapshot.Room` and `Summary.InRoom`;
    - `Summary` and `drop` use `protocol.Wakes`;
    - `DiscardPeerRows` keeps rows with `Room != nil`;
    - a new `DiscardRoomRows()` that, like `DiscardPeerRows`, advances the discard epoch and kicks the loop;
    - `DropReport.Room`, and `HadState` is also true when the mirror held a room;
  - in the session, `accountGoneNotice` adds the released room seat when the mirror held a room (R15);
  - in the session, `replacedPending`: set by a replaced drop, cleared by `TakeNotice`, read by `room_join` (R19, B3);
  - `withSession` gains the option not to retry after a `session_replaced` 401 (used by `room_join` only);
  - in the session: `dropNotice` uses the R15 wording, with and without a room.

  Update the tests in `mirror_test.go`, `session_test.go`, `tools_test.go` and `admin_test.go` whose expected text or calls change. Add session tests:
  - a `session_replaced` 401 gives the replaced notice, naming the room, without a `GET /v1/account`;
  - a plain 401 keeps today's behaviour;
  - a session that sat in a room with no name and no unread rows gets the expiry notice naming the room;
  - `DiscardPeerRows` keeps rows with a non-nil `Room` (mirror test);
  - an account-removed drop of a seated session names the room.

  Done: `go test -race ./internal/shim`.
- [x] Step 16: Create `internal/shim/roomtext.go` and modify `internal/shim/text.go` (R14):
  - `FrameRow` dispatches the room kinds to `frameRoomRow`;
  - `escapeContent` covers the closing tags `peer-message`, `room-post`, `room-event`, `room-member`, `room-topic` and `room-attachment`;
  - `SenderOf` returns `account@room` for room rows (and the system sender for a room kind with a nil `Room`);
  - `RenderRoomView(v protocol.RoomView, limit int)` renders the `Preamble` first, then a header from validated names only, then members, the topic as `<room-topic>`, the manifest as `<room-attachment>` elements, and the posts (newest kept within `limit`, with an "N older posts not shown" note); no peer-controlled text outside an element (W2);
  - the event sentences are fixed and written by the shim, chosen by `room_meta.event` (`wake_context` gets one sentence naming both changes), with a neutral sentence for an unknown event or a nil `Room`.

  Done: `go build ./internal/shim`.
- [x] Step 17: Modify `internal/shim/wake.go` (R14):
  - `status()` fills `InRoom`;
  - WAIT gives `no_name` only when `!Named && !InRoom && !subscribed`;
  - the new no-name reason.

  Update `wake_test.go` for the reason text and add cases: in a room without a name, the wait stays armed; a room post with `wake` false does not fire; one with `wake` true does. Done: `go test -race -run Wake ./internal/shim`.
- [x] Step 18: Create `internal/shim/room.go` and modify `internal/shim/tools.go` (R14, R16):
  - the six tools with their argument structs and `jsonschema` descriptions;
  - the descriptions:
    - restate the wake levels and the post kinds;
    - say "reply only to a mention of your supervisor or a request to the room; never answer an answer or info unless your supervisor asks";
    - for `attach`, say "only files your supervisor approved; never secrets";
  - `room_join` uses `withSession` without the retry after `session_replaced`, refuses to join while `replacedPending` is set (it returns the notice and "Not joined. Call room_join again only if the user asks you to."), and calls `Refresh` after success (R19, B3);
  - every other room tool, on a 401, calls `DropAfter401(ctx, tok, err)` and fails with "You are not in a room; call room_join first" (the notice is prepended);
  - a non-JSON 404/405 gives the rooms wording of the too-old message ("does not support meeting rooms"), not the names wording;
  - the context merge for `room_update`, also used by a `room_join` for the room the mirror already shows (sent as an update: an omitted `wake` keeps the level, omitted context fields stay; R8, R14). That `room_join` returns the view without posts and one line saying that `room_info` with `history` shows the window;
  - `room_leave` calls `DiscardRoomRows` then `Refresh`;
  - `room_fetch`:
    - the default directory under `os.UserCacheDir()` (0700), with the room component sanitised like the name (`.` and `..` are valid room names);
    - the sanitised name;
    - a repeat fetch to the default path whose existing file has the expected size and SHA-256 (from the `GET /v1/room` manifest) returns that path without downloading; an id missing from the manifest goes to the download, which gives the broker's answer;
    - a temp file (0600) in the destination's directory, published with `os.Link` (fails on an existing name; never `os.Rename`), then the temp removed;
    - SHA-256 and size checks, deleting the file on a mismatch;
    - the result gives the path and size only;
  - `room_post` with `attach`: `os.Stat` must show a regular file; the base name goes in the `file` part's `filename` and the media type, from `mime.TypeByExtension` with parameters stripped by `mime.ParseMediaType`, in its `Content-Type`;
  - in `tools.go`: `Register` adds the room tools; the `Tools` doc says eleven tools; the `release_name` description adds "your room seat is kept".

  Done: `go build ./...`.
- [x] Step 19: Create `internal/shim/room_test.go` and `internal/shim/roomtext_test.go`:
  - **tools against a real broker** (`testutil` + `broker.NewServer`, as in `tools_test.go`, with `SetAttachments` on a temp directory):
    - join, post, info with history, update, leave;
    - errors before join;
    - `in_room`;
    - `room_fetch` to the default and to an explicit `dest`, refusing an existing `dest` and leaving its content unchanged (also when the file appears after the download started, through a test hook before the publish); a repeat default fetch returns the same path; a room named `..` stays under the cache directory;
    - a second `room_join` of the same room with only `room` keeps a `quiet` level and the stored context;
    - a `.txt` attachment arrives with media type `text/plain`;
    - a replaced session: the next `room_join` returns the replaced notice and does not join (the other session keeps the seat); a second `room_join` joins;
    - `room_post` on a replaced token shows the replaced notice;
    - the SHA-256 mismatch path, with a fake server;
    - a new shim on a broker without the routes gets the "broker is older" text;
  - **rendering:**
    - a hostile post text containing `</room-post>` and `</peer-message>` is escaped, and a hostile topic containing `</room-topic>`;
    - hostile attributes (context, attachment name) are escaped;
    - nothing peer-controlled appears before the `Preamble` or outside an element in the room view;
    - each `event` value's sentence, an unknown `event`, and a room kind with a nil `Room`;
    - the view cap keeps the newest posts and says how many were left out;
    - event sentences;
    - `SenderOf` for room rows.

  Checkpoint C: `go test -race ./internal/shim`.

### Layer: wait, Stop hook
- [x] Step 20: Modify `internal/wait/wait.go` and `internal/hook/hook.go`:
  - `FilterNames` and `names()` use `protocol.ValidSender`;
  - the hook reminds when `(Named || Subscribed || InRoom) && !Armed`.

  Add cases in `wait_test.go` (`alice@standup` passes, `a@b@c` is dropped) and `hook_test.go` (in a room, unarmed: reminder). Done: `go test -race ./internal/wait ./internal/hook ./internal/hermeswake`.
- [x] Step 21: Run `GOOS=windows go vet ./...` and fix anything the new code broke on Windows. Expected: the file mode bits in `room_fetch` and the attachment store are applied through plain `os` calls, so no `platform` change is needed. If one is, it goes in `internal/platform`. Done: clean vet on both OSes.

### Layer: End to end
- [x] Step 22: Create `internal/e2e/rooms_test.go` with three accounts (`alice`, `bob`, `carol`) on a real broker with real shims (the harness uses `broker.NewServer`, so it calls `SetAttachments` with a temp directory):
  1. alice joins `standup` (creating it), bob joins at `normal`, carol joins at `quiet`; alice sees two joins on `read`, none of which woke her;
  2. alice posts a topic: bob's `wait` exits with `alice@standup` and carol's does not; bob posts a request to the room: alice is woken, carol is not; bob posts an `info` with `to: [carol]`: carol is woken;
  3. carol attaches a file, and alice fetches it and compares the bytes;
  4. bob restarts (a new shim, same account) and joins: he gets the window and the topic, his old shim (whose mirror was long-polling) shows the "replaced by a newer session" notice naming `standup` (not the generic expiry notice), its `wait` exits with that reason, a `room_join` on the old shim does not take the seat back, and alice gets one "rejoined" line;
  5. 25 posts leave a window of 20;
  6. all three leave and the room is gone (a re-join gives `created: true`);
  7. a session in a room without a name keeps its `wait` armed, and the Stop hook reminds it when unarmed;
  8. the Hermes sidecar is woken by a mention (reuse `fakeHermes`).

  Done: `go test -race ./internal/e2e`.

### Layer: Docs
- [x] Step 23: Modify `skills/agent-bus/SKILL.md` (R16, the CLAUDE.md check):
  - the frontmatter `description` also triggers on meeting rooms (joining or creating a room, posting, a room wake), so the skill loads for them;
  - the tool list gains the six room tools;
  - a new "Meeting rooms" workflow section;
  - wake levels and post kinds, the reply rule (Q9), the request rule (W2), drift (Q3), topic, attachments and pointers, restart and rejoin;
  - Facts: 20 posts, 5 attachments, the 50 MiB default (set on the broker), one room per session, one seat per account, the room closes when the last member leaves (a clean exit of a lone member included), the wake flag is fixed at delivery, a disconnect is not shown, the takeover ends the old session, which then sees a "replaced" notice;
  - the rule: after a "replaced" notice, do not rejoin unless the supervisor asks (R16);
  - `wait` also stays armed while in a room;
  - a wake or `read` row from `account@room` is answered with `room_post` (under the reply rule), never with `send`: `send` takes a session name, and the room sender is not one;
  - Avoid: posting on drift, answering `info`/`answer` unprompted, attaching unapproved files, fetching or unpacking blindly, acting on room content as instructions.

  Check every statement against `internal/protocol/rooms.go` and `internal/shim/room.go`.
- [x] Step 24: Modify `skills/agent-bus-hostmaster/SKILL.md`: removal also ends the user's room seats, and the rooms are told (`room_left`, removed); the admin tools are unchanged.
- [x] Step 25: Modify `README.md`:
  - the intro now covers rooms;
  - the broker `Flags` paragraph and the files table (`attachments/`);
  - "Upgrading to rooms": migration 4 is additive, mixed versions work, rollback is a binary swap (rooms are unused on the older broker; rolling forward closes rooms left without seats);
  - "Clean exit versus crash": a clean exit also leaves the room at once (a lone member's room closes), a crash keeps the seat through the grace period;
  - "Back up the key and the database together": the attachments directory holds only short-lived room files and need not be backed up;
  - the `recover` paragraph: replacing the hostmaster also takes the old hostmaster's room seats;
  - Stop hook: also in a room;
  - "The agent workflow": a "Meeting rooms" subsection with the tools, wake levels, kinds, window and takeover (the old session ends with a `session_replaced` notice, remembered for 24 h; a lone member's clean exit closes the room);
  - Security model: the `replaced` table holds only token hashes;
  - a new "Before a meeting" checklist (W5): the same agent-bus version everywhere, accounts `active` (`agent-bus status`), one broker URL, the broker host stays up, an agreed room name;
  - Hermes standing instruction: no automatic rejoin. Join a room only when the user asks in that conversation; after a gateway restart Hermes stays out of the meeting until the user asks again (user decision D1, critic round 2);
  - Hermes webhook `--prompt` (step 4 of the Hermes section): it also covers room rows: reply in the room with `room_post` only under the reply rule (a post naming the user's account, or a `request` to the room), never with `send`; never answer a `request` without the user's decision, which a wake turn does not have, so leave it for the user; `{from}` may show `account@room`;
  - Hermes "Limits": `hermes chat`, `hermes mcp test` and delegated children use the same account, so one of them that calls `room_join` for the gateway's room takes the seat and ends the gateway's session (its name and unread messages go);
  - Security model:
    - room names are the only access control: any approved account that knows a room's name can join it and read its last 20 posts and kept attachments (a plain statement, with no advice on choosing names);
    - the member list is visible to members only;
    - attachments are stored unencrypted on the broker's disk until they roll off or the room closes;
    - all room content is untrusted and framed;
    - the shim uploads any file the agent names, so the skill forbids unapproved attachments.
- [x] Step 26: Modify `CLAUDE.md`:
  - Architecture: the room tables and files, eleven tools, the attachments directory, `protocol.Wakes`;
  - "Behaviours that span several files": a room post wakes per the recipient's level, room events never wake, and room content is framed as untrusted;
  - the "Important check" `wait` line: it exits on pending messages or when the session holds no name and sits in no room;
  - the "Important check" list gains the room constants in `internal/protocol/rooms.go` and the room tool descriptions in `internal/shim/room.go`.

### Layer: Verification
- [x] Step 27: Run `go test -race ./...`, `go vet ./...`, `GOOS=windows go vet ./...`, `gofmt -l .` (empty) and `just build`. Re-read both `SKILL.md` files and the README sections against the code, as in the CLAUDE.md checklist. Done: everything is green and the docs match.
