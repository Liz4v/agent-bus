# Critic Review: Meeting room

> Phase 3 — Plan stress-test, in rounds. Newest round first.

## Round 3 — 2026-12-03

**Summary:** The fixes of rounds 1 and 2 hold against the code. `writeErr` is still the one exit for every session route's `ErrUnauthorized`. All `deleteSession` callers (`DeleteSelf`, the sweeper reap, `deleteAccount` for removal, rejection, expiry and `recover`) run inside `Store.update`. The old broker's `migrate` returns early at `user_version >= 3`, so a V4 database stays a binary-swap rollback. `hermes-wake` sends its `from` list through `wait.FilterNames`, so `ValidSender` reaches it without a code change, as the plan says. The shipped systemd unit (`StateDirectory=agent-bus`, default `--db` under it) makes the default attachments directory writable under `ProtectSystem=strict`, so no unit change is needed. This round found no blocker. It found three warnings, all about whether the tree builds and the planned tests pass. Step 3 changes `enqueue`'s signature, but four of its seven callers live in files the step did not name (`names.go`, `accounts.go` and two test files). The existing migration tests assert `user_version == 3`, so Checkpoint A ("the existing tests stay green") was unreachable. And Go's `multipart.Writer.CreateFormFile` always sets `application/octet-stream`, which would silently drop the media type the plan sends in the part header. The notes are small contract gaps: an update that changes both wake and context sent two lines where Analyst says one, the source of the expected checksum for a repeat fetch, and a few doc and ordering fixes. Correctness otherwise: none found. Security: none found beyond N5 (a log test). Data integrity: none found (N8 skipped). Scope: none found. Parallelisation: the file locks were missing the `enqueue` callers (W1), and step 21 sat in Track C although it vets every package (N7). No decision for the user.

### Carried over from Round 2
| Item | User's answer | Where fixed |
|------|---------------|-------------|
| D1 (Hermes rejoin) | (a), already applied in round 2 | Architect Files to Modify (README); tasks step 25. Checked: still in place |

### Blockers (applied)
| ID | Lens | Finding | Where fixed |
|----|------|---------|-------------|
| — | — | none | — |

### Warnings
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| W1 | Completeness / parallelisation | Step 3 gives `tx.enqueue` a new `meta` parameter and says "update the existing callers with `nil`", but it named only `store.go` and `sweeper.go`. The callers are `names.go:201` (`Send`), `names.go:265` (`depart`), `accounts.go:213` (`notifyAdmins`), `sweeper.go:268`, `store_test.go:91,235` and `names_test.go:324`. The package would not compile after step 3 as scoped, and `names.go` (also step 6) and `accounts.go` were missing from the file locks. | tasks step 3 (file list and caller list); Architect Files to Modify (`names.go`, `sweeper.go`, `accounts.go`, `store_test.go`, `names_test.go`), file locks (`names.go` steps 3 then 6; the `store.go` line also said step 6 touches it, which it does not) |
| W2 | Testing | `store_test.go` asserts `user_version == 3` at lines 121, 578 and 749 (reopen, migration from V1, migration from V2). With migration 4 they fail, so Checkpoint A after step 4 ("the existing tests stay green") could not pass, and no step updated them. | tasks step 3; Architect Files to Modify (`store_test.go`) |
| W3 | Architecture fit | R12 carries the media type in the `file` part's `Content-Type`, but `multipart.Writer.CreateFormFile` hard-codes `application/octet-stream`. A client built the usual way would label every attachment `application/octet-stream`, and step 19's `.txt` → `text/plain` test would fail, with a risk that the test gets "fixed" instead of the client. | tasks step 13 (`CreatePart` with an explicit `Content-Disposition`, escaped filename, and `Content-Type`) |

### Notes
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| N1 | Correctness | R8 sent one `room_member` row per change, so a `room_update` that changes both the wake level and the context told the others in two lines. Analyst: "tell the others in one non-waking line, only for what actually changed". | Architect R7, R8, R13 (`event` values), R18 (`EventWakeContext`); tasks steps 1, 7, 16 |
| N2 | Consistency | The `room_join` tool row promised "the room view with the last ≤20 posts", but a same-room `room_join` goes through `POST /v1/room/update` (round 2, W1), which returns no posts. | Architect R14 tool table (view without posts, plus a pointer to `room_info` with `history`); tasks step 18 |
| N3 | Completeness | A repeat `room_fetch` to the default path compares the existing file with "the expected size and SHA-256", but the plan did not say where the shim gets them before downloading: `FetchAttachment` returns the metadata only after it has streamed the body. | Architect R14 `room_fetch` (from the `GET /v1/room` manifest; an id not in it goes to the download); tasks step 18 |
| N4 | Correctness | `GET /v1/room/attachments/{id}` did not say what a non-numeric or non-positive `{id}` returns. | tasks step 9 (404 `no_such_attachment`, like an unknown id) |
| N5 | Security / testing | Analyst: "the broker never logs post text, context or file content". R17 says so, but no test checked it, while `TestLogsHoldNoSecrets` already checks the same thing for secrets. | tasks step 12 |
| N6 | Completeness | A wake from `alice@standup` tempts an agent to reply with `send`, which rejects the name. The README's Hermes prompt covers this (round 2, W2), but the agent-bus skill step did not. | tasks step 23 |
| N7 | Parallelisation / consistency | Step 21 (`GOOS=windows go vet ./...`) was listed in Track C, but it vets the broker and client code too, so it must run after all three tracks. Architect's Files to Modify row for `text.go` listed three closing tags while R14 and step 16 list six. | Architect Parallelisation (step 21 after all tracks), Files to Modify (`text.go`) |
| N8 | Data integrity | The child-key columns `seats.account_id`, `room_posts.attachment_id` and `replaced.account_id` have no index, so an account delete or a room close scans those tables. | Skipped: the tables hold at most a few rows per account and 20 posts per room, so the scans cost nothing worth a schema line |
| N9 | Operational | Checked whether the attachments directory needs a systemd change: `deploy/agent-bus.service` uses `DynamicUser`, `StateDirectory=agent-bus` and `ProtectSystem=strict`, with the default `--db` under `/var/lib/agent-bus`, so `attachments/` next to the DB is writable and private. | No change needed |

### Decisions (for the user)
| ID | Severity | Finding | Options | Recommendation |
|----|----------|---------|---------|----------------|
| — | — | none | — | — |

### Overrides earlier rounds
- none. N2 makes round 2's W1 (a same-room `room_join` is an update) consistent with the tool table; it does not change the behaviour.

### Residual risks (couldn't be verified offline)
- Go's multipart parser and non-ASCII attachment names: `CreatePart` with a raw UTF-8 `filename` and the broker's `Part.FileName()` should round-trip, but confirm with a test name such as `résumé.pdf` in step 12 or 19.
- The residual risks of rounds 1 and 2 still apply (`os.Link` on filesystems without hard links, refusing a large upload before its `file` part is read, `os.UserCacheDir()` on a headless Hermes host, deleting an open file on Windows, cascading keys in the modernc migration).

### Verdict
Approved

---

## Round 2 — 2026-12-03

**Summary:** Round 1's five blockers hold up against the code: `writeErr` is the one place every session route's `ErrUnauthorized` passes through (`auth`, `Store.Sync`'s second pass), the seat cascades keep the previous broker's `deleteSession`/`deleteAccount` working, the tombstones make `attachment_gone` reachable, `RoomMeta.event` gives the shim its fixed sentences, and `room_join`'s no-retry path stops the ping-pong. All `deleteSession` callers (`DeleteSelf`, the sweeper reap, `deleteAccount` for removal, recovery and expiry) run inside `Store.update`, so `afterCommit`/`onRollback` cover them, and no code deletes sessions any other way. This round found one blocker: `room_fetch`'s "temp file and a rename" replaces an existing file on Unix, which breaks the Analyst rule that a download never overwrites a local file. The warnings are a same-room `room_join` that would reset a `quiet` member to `normal` and wipe its context, the Hermes integration (the webhook prompt tells a woken agent to answer with `send`, and another Hermes process with the same config would take the gateway's seat), the skill's trigger description, which does not mention rooms, and Analyst edge cases with no test. The notes are small contract gaps. Correctness, data integrity and security otherwise: none found beyond the items below. Scope: none found. Parallelisation: the file locks still hold (no new files touched). One user decision was raised (D1, Hermes rejoin); the user chose (a), no automatic rejoin, and it is applied.

### Carried over from Round 1
| Item | User's answer | Where fixed |
|------|---------------|-------------|
| — | none (round 1 left no decision open) | — |

### Blockers (applied)
| ID | Lens | Finding | Where fixed |
|----|------|---------|-------------|
| B1 | Security / correctness | `room_fetch` wrote "exclusively … through a temp file and a rename". `os.Rename` replaces an existing destination on Unix, so the exclusive create only protected the temp name, and an existence check before the rename is a race. A `dest` that exists (or appears during a 10-minute download) would be overwritten, against the Analyst rule "A downloaded file must never overwrite an existing local file". | Architect R14 (`room_fetch`: temp in the destination's directory, published with `os.Link`, never `os.Rename`); tasks step 18, step 19 (a test where the file appears before the publish) |

### Warnings
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| W1 | Correctness | `JoinRoomRequest` has plain `wake` and `context` fields, and the tool defaults `wake` to `normal`. A second `room_join` of the same room with only `room` would reset a `quiet` member to `normal` and clear its context. Analyst says a same-room join is "an update" and that the other fields "must stay as they were". | Architect R8, R14 tool table (a same-room `room_join` goes through the `room_update` merge); tasks steps 18, 19 |
| W2 | Correctness / security | The README's Hermes webhook `--prompt` tells a woken agent to "Reply to the peer with mcp__agent_bus__send". A room wake would make the agent answer an `account@room` sender with `send` (which fails) or answer a `request` on its own. A wake turn has no user to ask, so that breaks the W2 request rule. | Architect Files to Modify (README); tasks step 25 (webhook prompt covers room rows) |
| W3 | Completeness | The `agent-bus` skill's frontmatter `description` mentions only names and peer messages, so Claude Code would not load the skill when the user asks to join a meeting room. Then the loop guard, drift and attachment rules would never reach the agent. | Architect Files to Modify (SKILL.md); tasks step 23 |
| W4 | Correctness / docs | README "Limits" says `hermes chat`, `hermes mcp test` and delegated children run their own shim with the same config, so with the same account. Any of them that calls `room_join` for the gateway's room takes the seat and ends the gateway's session (R9). That is new and destructive (today a second claim only gets `name_taken`), and nothing documented it. | tasks step 25 (Hermes Limits bullet). The rejoin wording follows decision D1 (a) |
| W5 | Testing | Three Analyst edge cases had no test: `quiet` → `all` with queued posts (no retroactive wake), a repeated name in `to` counting once, and the mirror keeping room rows on `release_name`. | tasks step 7 (first two), step 15 (`DiscardPeerRows`) |

### Notes
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| N1 | Correctness | `ReplacedKeep` (24 h) was enforced only by pruning inside the next takeover, so with no later takeover an old row kept matching, while the README says 24 h. | Architect R19 Retention (lookup filters on `at`); tasks steps 3, 7 |
| N2 | Correctness | A room request resolved by `auth` just before a takeover deleted its session would get `not_in_room` from `tx.seat`, not 401 `session_replaced`, so the shim would show "not in a room". | Architect R10 (*Gone session versus no seat*); tasks step 4 |
| N3 | Correctness | `OpenAttachment` reads the row, then opens the file. A prune or a close committed in between makes the open fail, which would be a 500. | Architect R12 Download (missing file is `attachment_gone`); tasks step 5 |
| N4 | Completeness | `accountGoneNotice` (removal through the `DropAfter401` account check) said only "your name was released" for a seated session. | Architect R15; tasks step 15 (code and test) |
| N5 | Consistency | R3 gave an oversize context field 400 `too_large`, while `too_large` is 413 everywhere else, and `errTooLarge()`'s message is about message text. | Architect R3; tasks step 4 |
| N6 | Correctness | R4 refused self in `to` without naming the code. | Architect R4 (400 `bad_request`); tasks steps 4, 7 |
| N7 | Correctness | `mime.TypeByExtension(".txt")` returns `text/plain; charset=utf-8`, which fails the broker's `type/subtype` charset rule, so most text files would be labelled `application/octet-stream`. | Architect R14 (`mime.ParseMediaType` strips parameters); tasks steps 18, 19 |
| N8 | Completeness | `cmd/agent-bus/main.go`'s usage text lists the broker flags, and step 11 did not update it. | Architect Files to Modify; tasks step 11 |
| N9 | Completeness | CLAUDE.md's "Behaviours that span several files" lists which kinds wake, and its "Important check" `wait` line says "exits on … no name". Both change, and step 26 did not name them. | Architect Files to Modify; tasks step 26 |
| N10 | Completeness | The upload transaction renames into `<dir>/<room_id>/`, but no step created that directory. | Architect R12 Upload step 3; tasks step 5 |

### Decisions (for the user)
| ID | Severity | Finding | Options | Recommendation |
|----|----------|---------|---------|----------------|
| D1 | 🟡 | The planned Hermes standing instruction says "rejoin the room after a gateway restart". Hermes memory applies to every Hermes process with that config: `hermes chat`, which is how the user usually talks to it, runs its own shim and so its own bus session, and so do delegated children. Following the instruction from such a process takes the gateway's seat and ends the gateway's session (W4). | (a) No automatic rejoin: the standing instruction says to join a room only when the user asks in that conversation, and after a restart Hermes stays out of the meeting until asked; (b) keep "rejoin after a restart" as planned and rely on the new Limits bullet; (c) drop room guidance from the Hermes section entirely and leave it to the skill | (a): an automatic rejoin from the wrong process silently knocks the gateway out of the meeting, while a missing rejoin only costs the user one request. **User's answer: (a), applied in this round:** Architect Files to Modify (README), tasks step 25 |

### Overrides earlier rounds
- none. B1 tightens round 1's N2 (repeat fetch to the default path) without undoing it: a matching existing file is still returned without a download.

### Residual risks (couldn't be verified offline)
- `os.Link` needs a filesystem that supports hard links (NTFS, ext4, APFS do; FAT/exFAT and some network shares do not). On such a `dest`, `room_fetch` fails with the link error and the agent can pick another path. Confirm the error text is clear in step 19.
- Round 1's residual risks still apply (multipart refusal before the `file` part, `os.UserCacheDir()` on a headless Hermes host, deleting an open file on Windows, the modernc migration with cascading keys).

### Verdict
Blockers fixed, verify next round

---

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
