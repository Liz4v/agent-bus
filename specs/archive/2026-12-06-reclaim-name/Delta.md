# Delta: Reclaim a name (P2)

> Specification delta: what changes relative to the current system.

## ADDED

- An explicit takeover option on `claim_name`, which ends a still-connected session of the caller's own account that holds the name. The agent uses it only after the user approves.
- A distinct refusal when the claimed name is held by a still-connected session of the caller's own account. It differs from `name_taken`, which is still the answer for another account's holder.
- Moving name-related state from the old session to the new one: unread 1-to-1 messages and peer events (order and flags kept), pending `registration_pending` notices, partnerships, and departure records.
- `peer_reconnected` for partners who had been told `peer_disconnected` about the old session, when a takeover replaces it.
- The `claim_name` result reports a takeover and how many unread items came with it. The `room_join` result reports when a name came with the seat.
- A broker INFO log line for a name takeover (account, name, both session ids).
- A capability feature name for the explicit takeover, required by nobody.

## MODIFIED

- **`claim_name` on a name held by a disconnected session of the same account fails with `name_taken` until the session is reaped (up to about 6 minutes)** → **the name is taken over at once, with its unread messages and partners, and the old session is ended.**
- **`claim_name` on a name held by a connected session of the same account: `name_taken`** → **a distinct refusal. With an explicit takeover, the name is taken over and the holder is ended.**
- **A room takeover ends the old session, releasing its name (partners see `peer_left`, unread 1-to-1 messages discarded)** → **when the new session holds no name, the name, unread messages, partnerships and departure records pass to it, and partners see nothing (or `peer_reconnected`). When the new session holds a name, the old behaviour stays.**
- **`session_replaced` means "a newer session took this session's room seat"** → **it means "a newer session of the account took this session's room seat or name". The shim's notice text covers both.**
- **Ending a session for a takeover only happens in `room_join`, and releases no seat (the seat was moved)** → **a name takeover also ends the old session, and releases that session's seat as a normal session end would (a "session ended" line; a lone member's room closes).**
- **Skill and README: "`name_taken` right after a restart may be the old session: retry later or pick another name"; "a restarted session cannot reclaim its old name for about 6 minutes"** → **a restarted session takes its name back at once (automatically if the old session was marked disconnected, else after asking the user). After a restart, rejoin the room first, then claim.**
- **Hermes prompt: "if it says the name is taken, your old session still holds it: retry later"** → **the gateway takes its name back. The prompt explains the distinct answer and tells the agent to ask the user first.**
- **README "Takeover" (rooms): "its name is released, its unread messages are discarded, its 1-to-1 partners see `peer_left`"** → **the name and its unread messages move to the new session when it holds no name.**
- **`claim_name` and `release_name` tool descriptions** → **they mention the takeover, and that it ends the other session.**

## REMOVED

- The roughly 6 minute wait before a restarted session of the same account can reclaim its name (the documented behaviour and the skill's advice to retry later). The reaping of untaken sessions after `DisconnectGrace` itself is unchanged.
