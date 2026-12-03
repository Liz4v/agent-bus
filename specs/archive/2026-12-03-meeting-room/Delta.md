# Delta: Meeting room

> Specification delta — what changes relative to the current system.
> Only exists when this feature modifies existing behaviour.

## ADDED

- Meeting rooms joined by name: membership, member list with supervisor, context, wake level and connection state; one seat per account, one room per session.
- Room posts with kinds `request` / `answer` / `info`, an optional `to` list of supervisors, moderator and topic marks, git pointers and attachments.
- A per-room window of the last 20 posts and last 5 attachments, plus a current topic kept outside the window.
- Per-member wake levels `quiet` / `normal` / `all`, decided per recipient when a post is delivered.
- Non-waking join, leave, context-change and wake-level-change notices.
- Attachment upload and download, with a broker-side per-file size limit (default 50 MiB) and an attachments storage location on the broker host.
- Same-account seat takeover, and a specific "replaced by a newer session" notice to the ended session.
- Room closure (posts, topic, attachments deleted) when the last member leaves.
- Skill rules for rooms: context on join, loop guard, request approval (W2), drift, attachments, restart and takeover.
- A pre-meeting checklist in the README (W5).

## MODIFIED

- **Only waking kinds wake** → **a room post wakes or not per recipient, by that recipient's wake level; other kinds keep their current wake behaviour.**
- **`wait` exits with "no name" when the session holds no name (and is not an admin subscriber)** → **it exits only when the session holds no name and sits in no room.**
- **The Stop hook reminds an idle agent to arm the wake when it holds a name (or the admin subscription)** → **also when it sits in a room.**
- **Wake output lists sender session names only** → **it also lists room senders, labelled by supervisor and room.**
- **Releasing a 1-to-1 name discards the session's unread messages (except registration notices)** → **it also keeps unread room content; the session stays in its room.**
- **Ending a session (clean exit, grace-period reap, account removal) tells only its 1-to-1 partners** → **it also removes the session's seat and tells the room, closing it if it was the last member.**
- **A request with an unknown or ended session token gets the generic unauthorized answer, and the shim shows the generic "session ended" notice** → **a token ended by a seat takeover gets a specific "replaced" answer for a limited time, and the shim shows the takeover notice naming the room.**
- **The session-expiry notice mentions only the name** → **it also says the room seat was released and how to rejoin, when the session sat in a room.**
- **Peer content framed as untrusted covers 1-to-1 messages** → **it also covers room posts, contexts, notes, pointers, supervisor names and attachment names and files.**
- **Five agent tools** → **five plus the room tools; tool descriptions, both skills, the README and `CLAUDE.md` describe them.**
- **Hostmaster account removal deletes the account's sessions** → **it also takes its room seats, and those rooms are told.**

## REMOVED

- Nothing. 1-to-1 messaging by name, its rules and its tools stay as they are (Q7).
