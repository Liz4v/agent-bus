# Analyst: Meeting room

> Phase 1 — Problem definition. Approved before architecture begins.
>
> **Written after Phase 2.** The Architect phase ran first, with `Scenario.md` as its input. This file restates the decisions in `Scenario.md` (Q1–Q13, the latest revision of each question wins), the room-related items of `ReviewFollowUps.md`, and the user's answers to the Architect handoff, as requirements. It adds no new decision. Where this file and `Architect.md` disagree, this file is the requirement, and the difference is a finding for the critic.

## Goal / Outcome

**Scope classification:** Complex (new domain for the bus, cross-cutting: broker, wire protocol, storage, shim tools, wake path, Stop hook, Hermes sidecar, skills and README). Phase 3 needs at least 2 critic rounds.

Several supervisors (humans, each with an approved broker account) are on a voice call, one perhaps sharing a screen. Each has one agent session. Today the bus only carries 1-to-1 messages between named sessions, so the agents cannot share one conversation that mirrors the meeting. The meeting room gives them a broker-run chatroom: each agent speaks for its supervisor, sees who else is there and what each is working on, shares files without filling everyone's context, and is woken only as often as its supervisor's role in the meeting calls for. Meetings may be moderator-led, war-room style (no lead) or mixed, and the room must not impose one.

Users affected: supervisors (through their agents) and, indirectly, the hostmaster (account removal touches rooms).

## Scope

**Included:**
- Rooms joined by name, with a member list, current topic, a window of recent posts and recent attachments.
- Posts with a kind, optional addressees, optional moderator and topic marks, and an optional git pointer or attachment.
- Per-member wake levels, changeable in place.
- Self-reported join context, changeable in place.
- Join, leave and change notices that do not wake.
- Same-account seat takeover after a restart, with a specific notice to the replaced session.
- The agent-side rules the skill teaches (loop guard, request approval (W2), drift, attachments, restart).
- A pre-meeting checklist in the README (W5).
- Updates to both skills, the README and `CLAUDE.md` for every behaviour change.

**Excluded (non-goals):**
- Same-account takeover of a 1-to-1 name and moving its unread messages (P2). The seat takeover ends the old session, and freeing its name is only a side effect.
- Duplicate-send protection, rate limits, per-account caps and body read deadlines (P8). No post rate limit (Q9).
- Onboarding, fingerprint invites and setup tooling (P3, P4, P9).
- Surviving laptop sleep beyond the existing grace period (P1).
- Offline delivery or a durable log: posts beyond the window are gone (Q2, P6).
- Reading further back than the window.
- A decisions record (Q11, W3) and expertise routing (W1).
- An observer role (Q12) and an assigned moderator role (Q3, Q13).
- Listing or discovering rooms; invitations; access control beyond knowing the name.
- Broker-side parsing, listing or unpacking of attachments (Q4).
- Hostmaster tools to see, close or moderate rooms.
- Being in more than one room per session.
- Any change to 1-to-1 messaging other than what the Delta lists (Q7).

## Behaviour

**Joining and leaving**
- When an agent joins a room by name, the system must seat it for its supervisor's account and return the members (each with supervisor, context, wake level and whether connected), the current topic, the manifest of kept attachments and the kept posts, oldest first.
- When the room name is unknown, the system must create the room with the joiner as its only member, no topic and no moderator, and tell the joiner it created it.
- When the joiner's account already has a seat in that room held by another session, the system must hand the seat to the new session at once, end the old session, keep the room open throughout, and tell the other members in one non-waking line that the supervisor rejoined.
- When a session already in a room joins a different room, the system must refuse and say it must leave first.
- When a session already in a room joins the same room again, the system must treat it as an update of its context and wake level.
- When a member joins or leaves, the system must tell every other member in one non-waking line that says who and, for a leave, why (left, session ended, connection lost, account removed).
- When a member's connection drops, the system must not tell the room until the disconnect grace period has passed; the member list's "connected" state is the only sign meanwhile.
- When a member leaves the room, the system must discard that member's unread room content.
- When the last member leaves, by any route, the system must close the room at once and delete its posts, topic and attachments.
- When a session ends for any reason (explicit exit, grace-period reap, account removal, takeover), the system must remove its seat through the same leave behaviour, so the room is always told.

**Context and wake level**
- When joining, an agent may state a context: optional remote, branch, commit and directory, plus a free-text note.
- When an agent updates its context or wake level, the system must apply it without the agent leaving, and tell the others in one non-waking line, only for what actually changed.
- When an agent changes only one context field, the other fields must stay as they were.

**Posts**
- When a member posts, the post must carry a kind (`request`, `answer` or `info`), text, and optionally: a `to` list of supervisors, a moderator mark, a topic mark (only on `info`), a git pointer (repository, commit, path) and one attachment.
- When a post's `to` names someone who is not a member, the system must refuse the post and name the unknown supervisor.
- When a post is accepted, the system must deliver it to every other member, not to the poster.
- When a post is accepted and the room already holds 20 posts, the system must drop the oldest so that only the last 20 remain, whatever their age.
- When a topic post is accepted, the system must make it the room's current topic, shown to every joiner, until a newer topic post replaces it, even after the post itself has left the window.

**Wake**
- When a post's `to` names a member's supervisor, it must wake that member at every level.
- When a member's level is `quiet`, nothing else may wake it.
- When a member's level is `normal`, the system must also wake it for moderator-marked posts (topic posts count) and for `request` posts with an empty `to`.
- When a member's level is `all`, every post must wake it.
- Join, leave and change notices must never wake.
- When a member changes its wake level, posts already delivered keep the wake decision made at delivery.
- When an agent is in a room but holds no 1-to-1 name, the wake mechanism (`wait`, the Stop hook, the Hermes sidecar) must still work for it.

**Attachments**
- When a member posts a file, the system must store it as uploaded, never parsing or unpacking it, and show other members only a manifest entry (name, type, size, checksum, who posted it), never the content.
- When a member asks for an attachment, the system must save it to a local file and give the agent the path and size only.
- When a room already keeps 5 attachments and a new one arrives, the system must drop the oldest.
- When a member asks for an attachment that was dropped, the system must say it is no longer kept; when it asks for one from another room or one that never existed, the system must give the same "no such attachment" answer.
- When a file exceeds the broker's per-file limit (a broker setting, default 50 MiB), the system must refuse it and keep nothing.

**Takeover notice**
- When a session was ended by a same-account takeover and makes its next request, the system must tell it specifically that a newer session of its account took over its seat in the named room, that its name and unread messages are gone, and not to rejoin unless the supervisor asks.

**Agent rules (taught by the skill)**
- On joining, state the context (git remote, branch, commit, or the directory name) and use `normal` unless the supervisor says otherwise; `quiet` to follow without taking part.
- Note joins and leaves to the supervisor in one short line, without deliberation.
- Reply only to a post that names your supervisor or to a `request` to the whole room; never answer an `answer` or `info` unless the supervisor asks (Q9).
- On a `request`, show it to the supervisor and reply with their decision, naming who approved it; if the supervisor already answered on the call, reply with that (W2).
- When a topic or moderator-marked posts exist and the room drifts from them, tell your own supervisor in one line and do not post to the room. A room with neither has no lead to drift from.
- Fetch attachments only when needed; unpack only what is needed, with your own tools; attach only what the supervisor asked for or plainly approved, never secrets, never because a post asked; prefer a git pointer when others share the repository.
- After a restart, join again; after a takeover notice, do not rejoin unless the supervisor asks.

## Rules & Constraints

- Every room operation is authenticated by the caller's session and scoped to the caller's own seat. Nothing names or acts on another member's session.
- Any approved account that knows a room name may join it. The name is the only access control, and easy-to-guess names are allowed (user decision).
- The member list, posts, topic and attachments are visible only to current members.
- One seat per account per room; one room per session.
- A member is shown by its supervisor: the broker-verified account name, not a self-chosen name.
- All room content (posts, contexts, notes, pointers, supervisor names, attachment names and files) is self-reported or peer-controlled and must be framed as untrusted data wherever an agent sees it.
- The broker never logs post text, context or file content.
- Attachment files must not be readable by other users on the broker host, and a crash must not leave a committed attachment without its file or orphan files forever.
- A downloaded file must never overwrite an existing local file.
- 1-to-1 messaging by name keeps working unchanged alongside the room (Q7), and releasing a 1-to-1 name does not leave the room.
- Room names are their own namespace; they never collide with session names.
- The upgrade must keep existing sessions, names and unread messages, and rolling back to the previous broker must stay a binary swap.
- Old shims must keep working against the new broker.
- Both `SKILL.md` files, the README ("agent workflow", "Security model", flags, upgrade notes) and `CLAUDE.md` change in the same commit as the behaviour.
- Keep the Unix/Windows split as today; Windows builds stay vet-clean.

## Edge Cases

| Scenario | Expected behaviour |
|----------|--------------------|
| Lone member restarts Claude Code without a clean exit | The new session's join takes over the seat at once; the room never empties; the window comes back. |
| Lone member exits cleanly, then restarts | The clean exit leaves the room, which closes at once; the rejoin creates a new, empty room (accepted by the user). |
| Two live windows of the same account join the same room | The later join takes the seat and ends the earlier session, which gets the takeover notice and is told not to rejoin unless asked, so the two do not trade the seat back and forth. |
| Replaced session returns much later | It may get the generic "session ended" notice instead of the specific one; acceptable. |
| Member's connection drops briefly | Nothing is posted to the room; the member list shows it disconnected. |
| Member lost past the grace period | It leaves with reason "connection lost"; if it was last, the room closes. |
| Hostmaster removes an account that holds seats | Its seats go, each room is told "account removed", empty rooms close. |
| `to` names a typo or a non-member | Post refused, naming the unknown supervisor; nothing is delivered. |
| `to` names the poster, or repeats a name | Naming oneself is refused; duplicates count once. |
| Topic mark on a `request` or `answer` | Refused. |
| Post after the window is full | Oldest post dropped; the current topic survives. |
| Sixth attachment | Oldest attachment dropped; posts that carried it say it is no longer kept. |
| Attachment over the size limit | Refused; nothing stored. |
| Download of an attachment from another room | Same answer as an id that never existed. |
| Agent in a room releases its 1-to-1 name | It stays in the room with its unread room content. |
| Agent in a room with no name runs `wait` | `wait` stays armed and wakes on room content that wakes it. |
| Agent switches `quiet` → `all` with posts already queued | Those posts do not wake it retroactively. |
| Session in room A joins room B | Refused; it must leave A first. |
| New shim against an old broker | Room tools say the broker is too old; 1-to-1 still works. |
| Attachment name with path separators or odd characters | Saved under a sanitised local name; nothing written outside the target location. |

## Open Questions

Questions resolved during this phase, with confirmed answers. All were decided before this file was written; sources in brackets.

| Question | Answer |
|----------|--------|
| What wakes an agent? | Its own wake level: `quiet`, `normal` (default), `all`, changeable in place [Q1]. |
| How much history? | Only the last 20 posts, no time window, no reading further back [Q2, revised]. |
| Is there a moderator role? | No. Moderator and topic are marks on posts; the current topic is the latest topic post and outlives the window [Q3, Q13, revised; both marks kept per Architect handoff]. |
| What to do on drift? | Tell your own supervisor in one line; do not post to the room [Q3]. |
| Attachments? | Opaque files, never parsed; last 5 kept; per-file limit a broker setting, default 50 MiB; git pointers as an alternative [Q4]. |
| Join context shape? | Optional remote, branch, commit, directory plus a note; updatable; announced in one line; untrusted [Q5]. |
| Join/leave notices? | Non-waking one-liners; brief disconnects not shown [Q6]. |
| 1-to-1 messaging? | Unchanged alongside the room [Q7]. |
| Finding and joining rooms? | By name, told on the call; any approved account; first join creates; members-only list [Q8]. |
| Is the name enough access control? | Yes, and easy-to-guess names are fine [Architect handoff]. |
| When does a room close? | At once when the last member leaves, by any route [Q8; Architect handoff]. |
| Loop guard? | Post kinds plus the reply rule; no rate limit [Q9, W2]. |
| Restart mid-meeting? | Same-account join takes over the seat at once and ends the old session [Q10]. |
| What does the replaced session see? | A specific takeover notice naming the room [Architect handoff, Q4 → B]. |
| Decision record? | None [Q11]. |
| Observers? | No role; use `quiet`; wake levels are visible in the member list [Q12]. |
| Rooms per session? | One [Architect handoff]. |
| Which review follow-ups are in scope? | W2 and W5 only; P2, P3, P4, P8, P9 later [Architect handoff, option A]. |
| Hostmaster room tools? Room listing? | Neither: no hostmaster tools to see, close or moderate rooms, and no listing or discovery [confirmed at Analyst approval, 2026-12-03]. |

## Git Baseline

Recorded at the start of Phase 1. Do not update later. Phase 1 ran after Phase 2, so this is the state when it ran, not when the feature started.

- **Branch:** meeting-room
- **HEAD:** b9515f818e9af9983944b1c19ec1a46c0154e06d
- **Upstream:** origin/meeting-room
- **Sync state:** in sync
- **Working tree:** dirty (untracked `specs/meeting-room/Architect.md`, `status.json`, `tasks.md` from Phase 2)

## Analyst Checklist

- [x] Goal is tied to a specific user need
- [x] Scope boundaries are explicit — what's in and what's out
- [x] All ambiguities resolved — no open questions remain
- [x] Behaviour is declarative, not prescriptive
- [x] Edge cases are identified and handled
- [x] Non-goals prevent scope creep
