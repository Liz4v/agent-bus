# Critic Review: Meeting room

> Phase 3 — Plan stress-test, in rounds. Newest round first.

## Round 1 — 2026-12-03

**Summary:** The plan fits the codebase well: `Store.update` transactions, inbox fan-out, the mirror, `guard`ed tools and the wake socket are reused as they are, and the symbols and paths it cites exist (`deleteSession`, `depart`, `DropAfter401` with its six call sites, `brokerTooOld`, `escapeContent`, `FilterNames`, the hook's `names()`, `IsWaking` in `mirror.Summary`/`drop`). The main risks were in the takeover notice and the rollback promise. The replaced notice would have been missed on the usual path, because the shim's open long-poll ends in `Store.Sync` with the generic `ErrUnauthorized`. `room_join` through `withSession` would have rejoined at once after being replaced, causing the ping-pong the notice exists to stop. The `ON DELETE RESTRICT` seat keys would have broken every session delete of the previous broker after a rollback. `attachment_gone` was unreachable, because pruning deleted the row. Event rows carried no field from which the shim could write its fixed reason sentences. All five are fixed in the spec. Security: one rendering gap (topic and attachment names in a plain header), fixed. Scope: none found (no creep beyond Analyst.md; P2/P8 stay out). Parallelisation: `sweeper.go` and `server.go` were missing from the file locks, now added. No user decision is open.

### Blockers (applied)
| ID | Lens | Finding | Where fixed |
|----|------|---------|-------------|
| B1 | Correctness / verification | The takeover deletes S1 and wakes its open long-poll (`wakeOnly`). `Server.sync` then calls `Store.Sync`, which finds no session row and returns the generic `ErrUnauthorized` (store.go, `Sync`). The shim's mirror is almost always long-polling, so S1 would usually get the generic "expired while disconnected" notice, not the replaced one. The claim "every request with the old token gets the same code" was false. | Architect R19 *Mid-request* (`writeErr` maps `ErrUnauthorized` to `ErrSessionReplaced` through `Store.IsReplaced`), R9, Files to Modify (`server.go`); tasks step 3 (`IsReplaced`), step 10 (`writeErr`), step 12 (long-poll test), step 22.4 |
| B2 | Data integrity / rollback | `seats.session_id` and `seats.account_id` were `ON DELETE RESTRICT` with `foreign_keys(1)`. After a rollback, the previous broker's `deleteSession` (`DELETE FROM sessions`) and `deleteAccount` would fail for every seated session: reaps, clean exits and account removals would error. That breaks the Analyst rule "rolling back to the previous broker must stay a binary swap". | Architect R2, Data Model SQL and rollback note, R12 startup cleanup (close seatless rooms), R5/R14 (room rows without metadata from an old broker); tasks step 3, step 5 (`CleanAttachments`), step 7 (four leave-route tests as the guard, rollback test), step 25 (README) |
| B3 | Correctness | `room_join` uses `withSession`, which drops the session after a 401 and retries once on a fresh session. After a takeover, the replaced window's next `room_join` would rejoin at once and end the newer session, which is the ping-pong that Analyst ("do not rejoin unless the supervisor asks") and R15 exist to prevent. The notice would arrive prepended to a result that had already taken the seat. | Architect R19 *No automatic rejoin* (no retry on `session_replaced` for `room_join`; `replacedPending` makes the first `room_join` return the notice without joining), Files to Modify; tasks steps 15, 18, 19, 22.4 |
| B4 | Correctness | R12 promised 410 `attachment_gone` for a pruned attachment and 404 for another room or an unknown id, but pruning deleted the row (`attachment_id ON DELETE SET NULL`). With no row left, the broker cannot tell a pruned id from one that never existed, so the Analyst behaviour "say it is no longer kept" was unreachable. | Architect R12 (tombstone: `kept = 0`, row kept until the room closes), R6, Data Model (`kept` column, notes); tasks steps 3, 5, 8 |
| B5 | Correctness | R14 has the shim write event lines "from fixed sentences, never free text from the broker". But `RoomMeta` had no field for the leave reason (left / ended / lost / removed), for join versus takeover-rejoin, or for wake versus context. The shim could not render the reason that Analyst requires ("says who and, for a leave, why"). | Architect R7, R8, R9, R10, R13 (`RoomMeta.event`), R18 constants, API Contract; tasks steps 1, 3, 4, 16, 19 |

### Warnings
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| W1 | Correctness | R19 listed the six existing `DropAfter401` call sites but not the five room tools that use the current token, which are new 401 sites. Without them the room tools would not show the replaced or expiry notice. | Architect R19; tasks step 18 |
| W2 | Security | The room view header ("Topic: …. Attachments: ….") put peer-controlled text (the topic and attachment names) outside any framed element, and it was not clear that the `Preamble` came first. | Architect R14 (Preamble first, `<room-topic>`, `<room-attachment>`, `escapeContent` list); tasks steps 16, 19 |
| W3 | Data integrity | The startup cleanup only removed `tmp/*` and directories of closed rooms. Two crash windows would leave files in a live room's directory forever, breaking the Analyst rule "a crash must not … orphan files forever": the window after a prune commits but before its after-commit delete runs, and the window after the in-transaction rename but before the commit. Also, `Store.update` did not run `onRollback` when `Commit` itself fails. | Architect R12 (startup cleanup step 2, `onRollback` on a commit failure); tasks steps 3, 5, 8 |
| W4 | Correctness / security | The plan never said how the attachment name and media type travel (`PostRequest` has no such fields), and set no limit or charset rule for the name. Yet the name is stored, fanned out and rendered. | Architect R12 (*Name and media type*: the `file` part's `filename` and `Content-Type`; `MaxAttachmentName` 255, UTF-8, no control characters), R18; tasks steps 1, 5, 8, 9, 18 |
| W5 | Parallelisation / completeness | Step 3 changes the sweeper's reap reason, but `sweeper.go` was not in the step's file list or in the file locks. The leave reason for an explicit `room_leave` ("left") had no `removeReason` value, while `reasonLeft` meant "ended". | Architect R10 (`why`: a separate `Leave*` type, with the mapping from `deleteSession`), file locks; tasks step 3 |
| W6 | Security | The default `room_fetch` path used the room name as a directory, and `.` and `..` are valid names under `ValidName`, so a room named `..` would write outside `rooms/`. | Architect R14 (*Sanitised name* also for the room component); tasks steps 18, 19 |
| W7 | Correctness | On an old broker, `brokerTooOld` makes `brokerErr` say the broker "does not support names", which is wrong for the room tools (Analyst edge case "New shim against an old broker"). | Architect R13 (*Old brokers*: rooms wording); tasks step 18 |
| W8 | Testing | The shim tool tests and the e2e harness build the broker with `broker.NewServer`, not `Run`, so `SetAttachments` never runs there and the upload behaviour with no directory was undefined. | Architect R12 (*Unconfigured store*: 503 `unavailable`); tasks steps 5, 8, 12, 19, 22 |
| W9 | Correctness | `mirror.drop` sets `HadState` only for a name or unread rows. A session that sat in a room with no name and nothing unread would expire with no notice at all, against Delta ("the session-expiry notice … says the room seat was released"). | Architect R14 (Mirror); tasks step 15 (code and test) |

### Notes
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| N1 | Operational | After a takeover, the tracker keeps a liveness entry for the deleted S1. The admin removal and `deleteSelf` both call `tracker.Forget`. | Architect R9 step 5; tasks steps 4, 7, 9 |
| N2 | Correctness | A repeat `room_fetch` to the default path would fail, because the file exists and the create is exclusive. | Architect R14 (`room_fetch`: return the existing path when size and SHA-256 match); tasks steps 18, 19 |
| N3 | Security | `MkdirAll(0700)` does not tighten an attachments directory that already exists with wider permissions. | Architect R12 (*Storage*); tasks step 10 |
| N4 | Completeness | Three README sections name behaviour that changes but had no step: "Clean exit versus crash" (a clean exit closes a lone member's room), "Back up the key and the database together" (the attachments directory), and the `recover` paragraph (room seats). | tasks step 25 |
| N5 | Correctness | The rendered view is capped at `ReadPageBytes`, so with very long posts a joiner cannot see all 20. | Skipped as a change; recorded as Risk 12 in Architect.md (posts are normally short; reading further back is a non-goal) |
| N6 | Architecture fit | R19 adds a `roomName` hook on `Session` while `DropReport.Room` already carries the room. This is redundant but harmless. | Skipped: either works, and the coder may fold one into the other |
| N7 | Operational | A `quiet` member's inbox keeps every non-waking post until it reads. | Skipped; recorded as Risk 13 (bounded by the session's lifetime and sync paging, like informational events today) |

### Decisions (for the user)
| ID | Severity | Finding | Options | Recommendation |
|----|----------|---------|---------|----------------|
| — | — | none | — | — |

### Overrides earlier rounds
- none (first round). Within the Architect phase's own decisions: R2's `ON DELETE RESTRICT` on the seat keys becomes `ON DELETE CASCADE` (B2). It was an architect choice, made to catch missed call sites. The user's rollback requirement in Analyst.md outranks it, and the four leave-route tests in step 7 take over the job of catching a missed call site. Pruned attachment rows become tombstones instead of being deleted (B4).

### Residual risks (couldn't be verified offline)
- Go's `multipart.Reader` and `MaxBytesReader`: whether a refusal before the `file` part is read (seat check, `not_member`) closes the connection cleanly for a large streamed upload. Confirm in the step 12 tests.
- `os.UserCacheDir()` may fail on a headless Hermes host without `HOME`/`XDG_CACHE_HOME`; `room_fetch` should then say so and suggest `dest`. Confirm in step 18.
- On Windows, deleting an attachment file that is open for a download fails. The broker is expected to run on Linux, so this is not handled.
- The modernc SQLite driver: confirm that `ALTER TABLE … ADD COLUMN` and new tables with cascading foreign keys work inside the migration transaction, as V2/V3 do (step 7 migration test).

### Verdict
Blockers fixed, verify next round
