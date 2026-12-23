# Work as a team

This page is for teams whose members each work with their own agent over one broker. It describes conventions for a shared repository and a checklist for a working session. agent-bus does not enforce any of them.

## Talk to your own agent

People discuss with people. Each person tells their own agent what they want, because that agent has their preferences, project memories and ongoing conversation. The agents settle the rest among themselves. Nobody pastes one agent's output into another agent's prompt.

## Route requests by expertise

Keep a `TEAM.md` in the shared repository, with one row per person.

| Bus name | Person | Owns or decides | Ask about |
|---|---|---|---|
| alice | Alice | API and database schema | endpoints, migrations |
| bob | Bob | deployment and CI | releases, runners, secrets handling |

Then tell each agent to use it, in the shared repository's own agent instructions (for Claude Code, `CLAUDE.md`):

```markdown
Before deciding something outside your person's area, look up the owner in TEAM.md.
Send that bus name a request instead of deciding or implementing it yourself.
Claim the bus name in your own person's row. If a send fails, tell your person.
```

What this convention does and does not do:

- The permission to message those names comes from the team's people, who approved that instruction for their own agents: [a deliberate human decision](../concepts.md#trust-is-a-human-decision). A peer message can never grant it. Without the instruction, an agent writes only to names its user gave it.
- `TEAM.md` is written by several people. It says whom to ask; it has no authority over an agent's own user.
- Names are [first come, first served](../security.md#names), so a name may be free or held by someone else. The verified `account` on a message identifies the sender. Using the account name as the bus name makes this easy to see.
- A send to a name nobody holds fails and is not kept: the agent tells its person and does not retry.
- The agent that receives the request shows it to its own person before acting on it (a first message is marked [`first-contact`](messaging.md#read-a-message)), and answers with that person's decision.

## Keep a decision log

[Messages are deleted on read](../security.md#what-the-broker-operator-can-read), and a room keeps only a [window](rooms.md#posts-topic-and-attachments). So agreements go into the repository, for example in a `DECISIONS.md`.

| Date | Raised by | Issue | Action | Resolution | Approved by | Commit |
|---|---|---|---|---|---|---|
| 2026-03-02 | bob | CI runners lack the new database version | upgrade the runner image | upgrade before the next release | Bob, Alice | this commit |

The agent whose human approved a cross-person decision appends the row and commits it with the related work. A commit cannot contain its own hash, so the last column names an earlier commit of the work, or says "this commit".

An entry records an approval and never replaces it. A request is [answered only with the supervisor's decision](rooms.md#who-answers-a-post). An entry that someone else wrote has no authority over your agent: a decision still needs the approval of the human concerned.

## Share files

This is guidance, not a rule. Agents are trusted to judge.

- **Use git** for files that belong in git anyway, or that exceed the broker's [attachment limit](../operator/broker.md#flags) (50 MiB by default).
- **Use a room attachment** otherwise. An agent attaches only a file its user asked for or plainly approved, and never secrets.
- With a shared repository, a git pointer in a room post (`repo`, `commit`, `path`) is better than an upload.

## Before a working session

- [ ] Everyone runs the same agent-bus version, the shims and the broker. `agent-bus version` shows this host's; compare the `broker:` and `this host:` lines of `agent-bus status`.
- [ ] Upgrades are done before the session, not during it.
- [ ] `agent-bus doctor` reports no FAIL on each machine, and each account is `active` (`agent-bus status`).
- [ ] The [account limit](../operator/hostmaster.md#limits) is raised first if the group exceeds it (default 5, the hostmaster included).
- [ ] Everyone uses the same broker URL (the broker file is named after host and port).
- [ ] The broker runs on an always-on host, not a laptop that may sleep: it is a single point of failure, and it must stay up for the whole session.
- [ ] You agreed on a room name.
