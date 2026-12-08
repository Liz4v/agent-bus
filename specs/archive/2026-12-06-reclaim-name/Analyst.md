# Analyst: Reclaim a name (P2)

> Phase 1: problem definition. Approved before architecture begins.

## Goal / Outcome

**Scope classification:** Large. It touches the broker (name, inbox, partner and seat state in one transaction), the protocol (a new answer code and a feature name), the shim (claim and replaced texts, wake), and the docs (both skills, the README, the Hermes prompt). It reuses the room-takeover pattern, so nothing is novel. Phase 3 runs at least 2 critic rounds.

A person who restarts Claude Code (after a crash, a kill or a lost connection) wants their agent back under the same name right away, with the messages that arrived meanwhile. Today the old, dead session keeps the name for up to about 6 minutes (60 s to notice the lost contact, plus the 5 minute `DisconnectGrace`). After that its unread messages are discarded and its partners are told `peer_left`, so a teammate's request can be lost. The team-readiness review (`specs/2026-11-30-team-readiness/Review.md`, P2) lists this among the four things blocking daily team use. Rooms already solved the same problem for seats (`specs/archive/2026-12-03-meeting-room/Scenario.md` Q10), and this spec brings 1-to-1 names in line, so a restarted agent gets its name, its seat and its backlog without waiting.

## Scope

**Included:**
- Taking over a name held by another session of the **same account**: automatically when that session is marked disconnected, and with an explicit, user-approved request when it still looks connected.
- Moving the old session's name-related state (unread 1-to-1 messages and events, partnerships, departure knowledge) to the new session, and ending the old session the way a room takeover does.
- A room takeover (`room_join` from a newer session of the account) also hands over the old session's name and that state, when the new session holds no name.
- A specific answer when the name is held by a still-connected session of the caller's own account.
- Capability negotiation for the explicit takeover, so the shim and the broker can each tell the other side is too old.
- Updating the tool descriptions, both `SKILL.md` files, the README (agent workflow, session lifecycle, addressing, takeover, security model) and the Hermes prompt text.

**Excluded (non-goals):**
- Taking over a name held by **another account**. That stays `name_taken`, and its answer reveals nothing new.
- Changing `DisconnectGrace`, the 60 s disconnect detection, or the reaping of sessions nobody takes over.
- Moving the old session's room seat in a **name** takeover (decided: it is released; see Open Questions).
- Moving the hostmaster admin subscription. The shim's subscription keeper already restores it in the new session.
- Offline delivery, keeping a name across a full reap, or reserving names per account.
- Listing an account's sessions or names.
- Any change for a session that holds a different name. A session still holds one name, and switching still means `release_name` and then claim.

## Behaviour

Terms: the **old session** holds the name. The **new session** is the caller. Both belong to the same account. A session is **disconnected** once the broker has marked it so (today after 60 s without contact) and has not seen it reconnect.

**Name takeover via `claim_name`**
- When a session that holds no name claims a name held by a disconnected session of the same account, the system must take the name over at once, in one atomic step, and report it as a takeover.
- When a session that holds no name claims a name held by a still-connected session of the same account without asking for a takeover, the system must refuse with a distinct answer. The answer says that another session of the caller's own account holds the name and that a takeover would end that session. Nothing changes.
- When a session that holds no name claims such a name and explicitly asks for a takeover, the system must take the name over at once, whether the holder is connected or not.
- When the name is held by a session of another account, the system must answer `name_taken` exactly as today, with or without a takeover request.
- When the caller already holds the name it claims, the claim must stay a no-op, as today. When the caller holds a different name, the claim must fail as today (`name_held`), with or without a takeover request.
- When the name is held by nobody, a takeover request must be harmless: a plain claim.

**What a name takeover does (claim or room)**
- The name must pass to the new session. A claim takeover uses the spelling in the claim, as any claim does. A room takeover keeps the old session's spelling.
- The old session's unread 1-to-1 messages and peer events must move to the new session in their original order, keeping their flags (first-contact, sender, account). So must its pending `registration_pending` notices. They wake the new session like any new arrival.
- The old session's partnerships must pass to the new session. Partners are not told `peer_left`, a later send from a partner is not flagged first-contact, and the partner's future departures reach the new session.
- The old session's departure knowledge (which former partners left or were removed) must pass to the new session, so its sends to those names give the same specific errors.
- A partner who was told `peer_disconnected` for the old session must be told `peer_reconnected` (informational, no wake). Other partners are told nothing.
- The old session must be ended. Its token then gets the same `session_replaced` answer as a room takeover, for the same `ReplacedKeep` period, and its shim shows a "replaced" notice and does not reclaim on its own.
- In a **name** takeover, the old session's room seat, if any, must be released as if that session had ended: the room gets the usual line, and a lone member's room closes. Its unread room rows go with the seat.
- The broker must log the takeover at INFO with the account, the name and both session ids, never a token.
- A message sent to the name while the takeover runs must reach either the old session's inbox before the move or the new session after it, never be lost or doubled.

**Room takeover also hands over the name**
- When `room_join` takes over a seat (the existing behaviour) and the new session holds no name while the old session holds one, the name and all the state listed above must pass to the new session, instead of being released with `peer_left` and the unread messages discarded.
- When the new session already holds a name, the old session's name must be released as today (partners see `peer_left`, unread messages discarded).
- The `room_join` result must say when a name came with the seat.

**What the agent sees**
- A successful takeover's `claim_name` result must say that the name was taken over from an earlier session of the same account, and how many unread messages and events came with it, so the agent reads them.
- The distinct "held by your own connected session" answer must tell the agent to ask the user before claiming again with a takeover, because the other session (maybe a live window) will be ended.
- The "replaced" notice an ended session shows must cover both causes (seat or name taken over by a newer session of the account), and must still say not to take it back unless the user asks.

**Compatibility**
- A shim from before this change, on a new broker: the automatic takeover of a disconnected holder must work for it, since it needs no new request field. The distinct answer for a connected holder must read sensibly as an error even to a shim that does not know its code.
- A new shim on a broker without this feature: an explicit takeover request must be refused by the shim without sending, with the usual missing-feature text naming the hostmaster. A plain claim must work as today.
- No side is required to have the feature. No existing client or broker gets refused.

## Rules & Constraints

- Several sessions of one account holding **different** names, on one computer or several, must keep working exactly as today. A takeover only ever concerns the one name being claimed.
- A session can only take over a name held by its **own account**. The account is the one the broker verified for the session, never anything the client states.
- Every takeover is one transaction. Either every effect above happens or none does.
- The answer to a claim of another account's name must be byte-for-byte the same as today. It must not reveal whether that holder is connected.
- A takeover never loses or duplicates an unread message, and never re-flags first contact for a partner who already exchanged messages with the old session.
- The session token never reaches the agent, and the logs never contain a token.
- Peer content carried over stays framed as untrusted data, unchanged.
- An explicit takeover of a connected holder happens only when the user asked for it. The skill must say so, and the tool description must say it ends the other session.
- The broker's rules for names, reserved names and case-insensitivity are unchanged.
- The room-takeover rules from Q10 stay: the room never closes on a room takeover, and the replaced session does not take the seat back on its own.
- Docs (both `SKILL.md`, README, Hermes prompt, tool descriptions) must state the same behaviour as the code, as `CLAUDE.md` requires.

## Edge Cases

| Scenario | Expected behaviour |
|---|---|
| One account, sessions on several computers, each with its own name | Unaffected: they message each other as today, and no takeover can happen between different names. This is the original single-user use case. |
| One account, two computers; the second claims the first's name while the first is online | Distinct answer. The agent asks the user before taking over. |
| One account, two computers; the second claims the first's name while the first has been asleep or offline for more than 60 s | Automatic takeover: the first computer's session ends and its unread messages move. A sleeping machine can't be told apart from a crashed one (accepted). |
| Restart more than 60 s after a crash, then `claim_name` | Automatic takeover. Unread messages arrive in the new session. |
| Restart within 60 s of a crash (old session still looks connected) | Distinct answer. The agent asks the user, then claims with takeover. |
| Two live windows of one account; the second claims the first's name | Distinct answer. No silent steal. If the user approves the takeover, the first window gets `session_replaced` and must not take it back on its own. |
| Hermes `chat` or a child claims the gateway's name | Distinct answer. The gateway keeps the name unless the user approves. |
| Another account holds the name | `name_taken`, same text as today, takeover flag or not. |
| Caller already holds a different name | `name_held` as today. No takeover. |
| Takeover requested for a free name | Plain claim. |
| Old session was reaped between the answer and the retry | The retry is a plain claim. Partners already got `peer_left` and messages were discarded, as today. |
| Two new sessions race for the same name | Transactions serialise. The first takes it over. The second now finds a connected holder (the first) and gets the distinct answer. |
| Old session comes back after the takeover | 401 `session_replaced` (within `ReplacedKeep`). The shim shows the notice and does not reclaim. |
| Old session sat in a room, then **name** takeover | The seat is released with a "session ended" line. A lone member's room closes. |
| Old session sat in a room, then **room** takeover, new session holds no name | The seat moves ("rejoined") and the name and its unread messages move too. A later `claim_name` of that name is a no-op. |
| Room takeover, new session already holds another name | The seat moves, and the old name is released as today (`peer_left`, unread discarded). |
| Old session's partner had seen `peer_disconnected` | The partner gets `peer_reconnected` (no wake). |
| A partner's send lands during the takeover | Delivered exactly once, to the new session or moved with the inbox. |
| Old session had unacked rows its dead shim had read but not acked | They move as unread. The agent may see a message it had partly handled (accepted: at-least-once). |
| Old session holds an admin subscription | Not moved. The new session's subscription keeper restores it if the hostmaster tool is in use. |
| Account removed during the takeover | Serialised. Either the takeover first, then the removal ends the new session, or the removal first, then the caller is unauthorised. |
| New shim on an old broker, explicit takeover | The shim refuses without sending: the broker lacks the feature, ask the hostmaster. |
| Old shim on a new broker, connected own holder | The shim shows the broker's distinct message as an error text. The agent can't send a takeover flag, so it waits or picks another name. |

## Open Questions

| Question | Answer |
|---|---|
| When does a same-account claim take over? | Automatically if the holder is disconnected. If the holder still looks connected, a distinct refusal, then an explicit takeover after the user approves. (Liz, 2026-12-05, from a scenario table.) |
| What happens to the old session? | It is ended, like a room takeover, with `session_replaced` for `ReplacedKeep`. (Liz) |
| The old session's room seat in a name takeover? | Always released (a "session ended" line; a lone member's room closes). The agent rejoins with `room_join`. (Liz) |
| Does a room takeover also hand over the name? | Yes, when the new session holds no name. The skill tells a restarted agent to rejoin its room first, then claim. (Liz, from a scenario table.) |
| Partners' view of a takeover | Nothing, or `peer_reconnected` if they had been told `peer_disconnected`. Proposed default, not contested. |
| Admin subscription | Not moved: the shim's keeper restores it. Proposed default. |
| Spelling of the name after a takeover | The spelling in the new claim, as for any claim. For a room takeover, the old spelling. Proposed default; Phase 2 may confirm. |
| Capability negotiation | A new feature name for the explicit takeover, required by nobody. The automatic path needs no client change. Proposed default. |

## Git Baseline

Recorded at the start of Phase 1. Do not update later.

- **Branch:** reclaim-name (created 2026-12-05 from setup-tooling, PR #4 pending)
- **HEAD:** e3c9182ec05a83cfbf3c2886b00def659bd56a3e
- **Upstream:** none
- **Sync state:** no upstream
- **Working tree:** clean

## Analyst Checklist

- [x] Goal is tied to a specific user need
- [x] Scope boundaries are explicit: what's in and what's out
- [x] All ambiguities resolved: no open questions remain
- [x] Behaviour is declarative, not prescriptive
- [x] Edge cases are identified and handled
- [x] Non-goals prevent scope creep
