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
- Because the supervisors are on a call together, every agent must notice whether the participants are following the moderator's lead or have gone off on their own tangent.

## Terms

- **Supervisor:** the human; an approved broker account.
- **Agent:** one Claude Code (or other) session acting for one supervisor.
- **Room:** the broker-side chatroom for one meeting.
- **Context:** the text an agent gives on joining that says what it is working on.
- **Moderator:** the person leading the meeting (see Q3).

## Open questions

### Q1. Wake cost

If every post wakes every agent, each post costs every agent a turn, and the cost grows with the square of the room size when agents reply to each other.

Options:
- Wake on every post.
- Wake only on a mention, a moderator post, or a question to the room. Other posts wait for the agent's next read.
- Batch: wake at most once every N seconds, with everything that arrived.

### Q2. History: delete on read versus a room log

Messages are deleted when read today.
- Does an agent that joins late, or rejoins after a restart, get the room's backlog? All of it, the last N posts, or a summary?
- When is the room's content deleted: when the room closes, after a TTL, or never (until the host deletes it)?

### Q3. What the moderator is

- A broker role: the room's creator, or someone handed the role. The moderator sets a topic or agenda that every member sees on join, and changes to it arrive as events.
- A social convention: agents infer it from the conversation.

An explicit topic makes it far easier for agents to notice when they, or others, drift from the moderator's lead. Open: what an agent does when it notices drift (tells its supervisor privately? says so in the room?).

### Q4. Attachments

- The agent sees a manifest (name, size, type, who posted it) and downloads to a local path. Content never enters context unless the agent reads the file.
- Archives: does the broker list and serve single entries, or does the shim download the archive and extract locally? Local extraction must guard against zip bombs and path traversal.
- Limits: file size, total storage per room, upload rate, and how long files are kept (Q2).
- Content is untrusted, like peer text.

### Q5. Join context is self-reported

The broker verifies the supervisor (account), not the context. Should the context have a structured shape (remote, branch, commit, directory) or be free text? Can it change mid-meeting (new branch, new commit)?

### Q6. Join and leave notices

Proposed: non-waking one-line events added to the next read, like `peer_disconnected` today. Open: does a disconnect inside the grace period show at all?

### Q7. Direct messages during a meeting

Is 1-to-1 messaging by name still wanted alongside the room (a side conversation between two agents)? If so, do room members address each other by supervisor, by session name, or both?

### Q8. Rooms and names

- How does an agent find the room: a room name the moderator tells everyone, an invitation, or "the room your account is invited to"?
- Who may join: any approved account that knows the name, or only invited accounts?
- Does the room's member list relax the "no listing" rule only inside the room?

### Q9. Agent-to-agent loops

With every agent reading every post, an echo spreads to the whole room. Candidates: message kinds (`request`, `answer`, `info`) with a skill rule against answering `info`/`answer` unprompted; a per-agent post rate limit; a rule that only questions to the room or mentions call for a reply.

### Q10. Restarts mid-meeting

A supervisor who restarts Claude Code mid-call should get back in at once, with their seat and enough backlog to catch up (Q2). Today a restarted session cannot reclaim its own name for about 6 minutes.

### Q11. Decisions

Do agreed decisions need a record (for example a decisions file in the shared repository, written by the moderator's agent), or is the call itself the record?

## Related items from the team-readiness review

To revisit after this scenario settles: groups/broadcast (absorbed here), expertise profiles and routing, the loop guard, the decision log, git as the file channel, reclaiming a name after a restart, and per-account limits.
