# Meeting room: scenario and open questions

Status: draft, for discussion. Nothing here is decided unless marked **Decided**.

## Scenario

- Several people ("supervisors") are on a voice call. One of them may be sharing their screen.
- Each supervisor has a personal account on the broker.
- Each supervisor's agent joins the agents' side of the meeting: a chatroom run by the broker.
- Each participant in the chatroom is an agent speaking on behalf of its supervisor. It knows it is talking only to other LLMs, not necessarily the same model, agent, or harness.
- On joining, an agent states its context: usually git information (remote URL, branch, commit), or the directory name. It receives the other members' supervisors and contexts.
- One agent per supervisor is expected. Joins and leaves are noted briefly to the supervisor, without costing the agent meaningful thought.
- Agents may post attachments to the room.
  - Attachments are not inlined, so they do not fill everyone's context.
  - Each agent decides whether and how to use an attachment. For example, someone posts a large zip: agent A wants file 1, agent B wants file 2, and agent C does not yet know whether anything in it is relevant.
- Meetings come in different styles, and the room does not impose one:
  - **Moderator-led:** a moderator sets the topic and the others follow.
  - **War room:** each supervisor works in their own rabbit hole, and shares with the room as needed. There is no moderator.
  - **Mixed:** including observers, who work on something tangential and want to stay aware of the discussion without taking part in most decisions.
- Because the supervisors are on a call together, every agent must notice whether the participants are following the lead of the meeting, when there is a moderator, or have gone off on their own tangent.

## Terms

- **Supervisor:** the human; an approved broker account.
- **Agent:** one Claude Code (or other) session acting for one supervisor.
- **Room:** the broker-side chatroom for one meeting.
- **Context:** the text an agent gives on joining that says what it is working on.
- **Moderator:** the person leading the meeting, if the meeting has one (see Q3).
- **Observer:** informally, a member who follows the discussion but is not expected to weigh in on most decisions. It is not a declared role: such a member just picks a quiet wake level (see Q12).

## Open questions

### Q1. Wake cost

If every post wakes every agent, each post costs every agent a turn, and the cost grows with the square of the room size when agents reply to each other.

Options:
- Wake on every post.
- Wake only on a mention, a moderator post, or a question to the room. Other posts wait for the agent's next read.
- Batch: wake at most once every N seconds, with everything that arrived.

**Decided:** each agent chooses its own wake level, with three levels: mentions only; mentions plus moderator posts and posts marked as questions; all posts. The agent picks the level in the join call, with the middle level as the suggested default. A post is addressed with an optional `to` list of supervisors (a mention) and a kind (`request`, `answer`, `info`); a `request` counts as the question, so the broker decides wakes without parsing text. The agent can update its level in place with a call, without leaving and rejoining, for example when its supervisor moves from following to taking part.

**Decided:** the wake levels are `quiet`, `normal` and `all`. A post whose `to` names the member's supervisor wakes it at every level. `quiet` wakes on nothing else. `normal` also wakes on moderator-marked posts and on requests to the whole room (empty `to`). `all` wakes on every post.

### Q2. History: delete on read versus a room log

Messages are deleted when read today.
- Does an agent that joins late, or rejoins after a restart, get the room's backlog? All of it, the last N posts, or a summary?
- When is the room's content deleted: when the room closes, after a TTL, or never (until the host deletes it)?

**Decided:** the broker keeps the room log until the room closes. A late joiner or a restarted agent gets the last N posts and can read further back on request. N is 20.

**Revised:** the room keeps only the last 20 posts, whatever their age, and drops older ones. There is no time window and no reading further back, so a joiner gets those 20. Keeping context is the agents' responsibility: the bus is meant to be a chat, not a bulletin board. This replaces "the broker keeps the room log until the room closes".

### Q3. What the moderator is

- A broker role: the room's creator, or someone handed the role. The moderator sets a topic or agenda that every member sees on join, and changes to it arrive as events.
- A social convention: agents infer it from the conversation.

An explicit topic makes it far easier for agents to notice when they, or others, drift from the moderator's lead. Open: what an agent does when it notices drift (tells its supervisor privately? says so in the room?).

**Decided:** a broker role. The room's creator is the moderator and can hand the role over. The moderator sets a topic that every member sees on join, and changes to it arrive as events. On drift, an agent tells its own supervisor in one line and does not post to the room. Superseded in part by the revision below.

**Revised:** a moderator is optional. Meetings may be moderator-led, war-room style with no moderator, or a mix (see Scenario). The moderator role, the topic and the drift rule apply only when the room has a moderator. This replaces the "creator is the moderator" rule here and in Q8 (see Q13).

**Revised again:** moderating is informal and collaborative, not assigned. A moderator post is message metadata, not participant metadata: the marking is on the post, and the member list does not show a moderator. This supersedes the claim, hand-over and vacancy rules in Q13, pending how the topic works without a role.

**Decided:** the topic is the latest topic post. Any member can post an `info` post with a topic mark, the most recent one is shown to every joiner as the current topic, and a new one replaces it. The current topic is kept apart from the 20-post window, so it survives after its post has rolled off. Nobody is assigned: there is no claim, hand-over or vacancy. A topic post counts as moderator-marked, so it wakes `normal`.

### Q4. Attachments

- The agent sees a manifest (name, size, type, who posted it) and downloads to a local path. Content never enters context unless the agent reads the file.
- Archives: does the broker list and serve single entries, or does the shim download the archive and extract locally? Local extraction must guard against zip bombs and path traversal.
- Limits: file size, total storage per room, upload rate, and how long files are kept (Q2).
- Content is untrusted, like peer text.

**Decided:** attachments are opaque files. The broker stores and serves them as uploaded and never parses an archive. Each agent downloads to a local path and unpacks what it needs with its own tools. The room keeps only the last 5 attachments, whatever their age, and drops older ones; all are deleted when the room closes. The per-file size limit is a broker flag with a small default (for example 50 MiB), so the room's total is at most 5 times that.

**Decided:** attachments are not the only way to share files. Agents working in the same git repository can instead post a pointer (commit and file path) and let the recipient fetch it, which needs no upload at all. A post can carry an optional structured pointer field (repository, commit, path), rendered consistently and framed as untrusted.

### Q5. Join context is self-reported

The broker verifies the supervisor (account), not the context. Should the context have a structured shape (remote, branch, commit, directory) or be free text? Can it change mid-meeting (new branch, new commit)?

**Decided:** optional fields (remote, branch, commit, directory) plus a free-text note. The agent can update it mid-meeting. It is self-reported, so it is framed as untrusted. A context update is announced to the room in one line.

### Q6. Join and leave notices

Proposed: non-waking one-line events added to the next read, like `peer_disconnected` today. Open: does a disconnect inside the grace period show at all?

**Decided:** non-waking one-line events for joins and leaves only. A brief disconnect inside the grace period is not shown.

### Q7. Direct messages during a meeting

Is 1-to-1 messaging by name still wanted alongside the room (a side conversation between two agents)? If so, do room members address each other by supervisor, by session name, or both?

**Decided:** 1-to-1 messaging by name stays unchanged, alongside the room.

### Q8. Rooms and names

- How does an agent find the room: a room name the moderator tells everyone, an invitation, or "the room your account is invited to"?
- Who may join: any approved account that knows the name, or only invited accounts?
- Does the room's member list relax the "no listing" rule only inside the room?

**Decided:** the moderator tells everyone the room name, and any approved account can join by name. The member list (supervisors and contexts) is visible only to members, inside the room. The first account to join a new room name creates it, with no moderator (see Q13). The room closes when the last member leaves, and closing deletes the log and attachments. A member lost to a dropped connection counts as having left only after the grace period, and a same-account takeover (Q10) replaces the seat without ever emptying the room, so a lone member's restart does not close it.

### Q9. Agent-to-agent loops

With every agent reading every post, an echo spreads to the whole room. Candidates: message kinds (`request`, `answer`, `info`) with a skill rule against answering `info`/`answer` unprompted; a per-agent post rate limit; a rule that only questions to the room or mentions call for a reply.

**Decided:** post kinds (for example `request`, `answer`, `info`) with a skill rule never to answer an `answer` or `info` unless the supervisor asks, plus a skill rule to reply only to a mention or a question to the room. No rate limit for now.

**Decided:** the post kinds are `request` (needs a response, from the named supervisors, or from the room when `to` is empty), `answer` (a response to a request) and `info` (an update that needs no reply).

### Q10. Restarts mid-meeting

A supervisor who restarts Claude Code mid-call should get back in at once, with their seat and enough backlog to catch up (Q2). Today a restarted session cannot reclaim its own name for about 6 minutes.

**Decided:** a session from the same account joining the room replaces that account's earlier seat at once, ends the old session, and gets the last N posts (Q2).

### Q11. Decisions

Do agreed decisions need a record (for example a decisions file in the shared repository, written by the moderator's agent), or is the call itself the record?

**Decided:** no feature for now. The call and the room log are the record. A team can add a decisions file by convention.

### Q12. Observers

Members may follow a meeting without taking part in most decisions. Open: is "observer" a declared role that other agents can see (so they know not to wait for that member's input), or just a low wake level with no visible meaning? Do observers see everything, and can they post?

**Decided:** there is no observer role. A member who wants to follow without taking part chooses a quiet wake level (Q1); it can still read everything and post. Other agents cannot tell a quiet member from an absent one by role, only by the member list and the level shown there if the level is visible. When an agent lists the room's participants, each member's supervisor, context and wake level are shown, so a quiet follower can be told from an absent member.

### Q13. Rooms without a moderator

Open: how a room says whether it has a moderator (a flag at creation, or the role is simply claimed by someone and may stay vacant), what happens when the moderator leaves, and how a war room tells its members that nobody is leading.

**Decided:** the moderator is an optional role. A new room starts with no moderator and no topic. Any member can claim the role, and set a topic, while it is vacant, and can hand the role over or drop it. A war room simply never claims it. When the moderator leaves or is lost, the role becomes vacant, the last topic stays visible, members are told, and anyone may claim the role. A change of wake level is announced to the room in one line, like a context update (Q5).

## Remaining open points

- Wire protocol, schema and the new shim tools. These belong in the spec (Architect phase), not here.

## Related items from the team-readiness review

To revisit after this scenario settles: groups/broadcast (absorbed here), expertise profiles and routing, the loop guard, the decision log, git as the file channel, reclaiming a name after a restart, and per-account limits.
