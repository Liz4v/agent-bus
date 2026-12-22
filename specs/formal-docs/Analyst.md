# Analyst: Formal docs

> Phase 1: problem definition. Approved before architecture begins.

Source: [issue #30](https://github.com/Liz4v/agent-bus/issues/30), as amended by the user's request and answers below. Where they differ, the user's words win over the issue.

## Goal / Outcome

**Scope classification:** Large. No program behaviour changes, but every section of a 10,600-word README is rewritten or moved, new guide content is added, and `CLAUDE.md` and both published skills depend on the result. Phase 3 runs at least 2 critic rounds.

The README serves four readers at once (someone deciding whether to use agent-bus, a team member connecting, the hostmaster, a contributor), plus Hermes users. None of them finds their part quickly, and nothing says why the project exists.

After this change, the README says **why** agent-bus exists and **what** it is, and gets a reader started quickly. Everything else is formal documentation in a structured, cohesive `docs/` folder, except contributor material, which goes in a root `CONTRIBUTING.md`.

### The ethos

This is the central message of the project, and the README must lead with it:

> **Every time a human pastes agent output anywhere is a workflow failure.**

The reasoning the README must convey:

- Pasting agent output into another agent's prompt, which has a different context, is a workflow failure because agents should talk directly to each other.
- A specific person's preferences, project memories and ongoing conversation are an important part of an agent's context.
- So when several people work together: their own conversation stays human-to-human, agent-led workflows happen agent-to-agent, and each person talks to their own agent, the one whose context best matches them.

## Scope

**Included:**
- A new README: why, what, two short quickstarts, a way into the docs, license.
- A structured `docs/` folder that holds all other current README content, restructured and rewritten for cohesion.
- A root `CONTRIBUTING.md` for contributor material: development, releasing, and linking the skills for editing.
- New team-guide content that covers issues #12, #13, #14 and #15.
- An explanation of how deliberate human trust steps relate to the ethos.
- Trimming the upgrade notes to what still applies to released versions.
- Updating every live reference to README sections: `CLAUDE.md` and both `skills/*/SKILL.md`.
- A small permanent Go test (`internal/scripttest/docs_test.go`) that fails CI when a link or anchor between the documents, or a documentation pointer in `CLAUDE.md` or a skill, breaks. (User, after Phase 2)

**Excluded (non-goals):**
- Any change to program behaviour, commands, messages, tool descriptions, the install scripts or the wire protocol.
- Changing what the skills teach. Only their pointers to the documentation change.
- Removing or automating the human trust steps.
- A documentation website, generator or theme. The docs are Markdown read on GitHub or in a checkout.
- Adopting `TEAM.md` or `DECISIONS.md` in this repository. The guide describes conventions for teams that use agent-bus.
- Editing `specs/archive/`. Its references to README sections are historical.
- Documenting unreleased or planned features (issues #8 to #11 and others).

## Behaviour

**README**
- When a newcomer opens the README, it must state the ethos and its reasoning before any installation or reference detail.
- When a reader wants to know what agent-bus is, the README must explain it briefly: sessions on different hosts, 1-to-1 messages by name, meeting rooms, and a trusted broker with approved accounts.
- When a reader wants to try it, the README must offer two quickstarts, each actually short and quick, with only the commands and actions needed:
  - **Lone broker:** one person who runs their own broker to link their own sessions across hosts, from nothing to two sessions that can exchange messages.
  - **Joining a team:** a person who joins a broker that someone else runs, from the hostmaster's invite to a session that can exchange messages.
- When a quickstart step has alternatives, options, platform exceptions or a longer explanation, the README must link to the docs instead of including them.
- When a reader needs anything else, the README must lead them to the right part of the docs by reader or task.
- The README must state the license.
- The README must not hold any other content, including reference tables, upgrade notes and stub headings for moved sections.

**Docs folder**
- When a reader arrives with a role (team member, hostmaster or broker operator, Hermes user, contributor), they must be able to find their material without reading another role's. The contributor's is in `CONTRIBUTING.md`.
- When a reader opens `docs/` directly, it must be clear what is there and where to start.
- When a fact is needed in several places, it must be explained fully in one place and linked from the others. The security model is the exception: it may restate rules so that it stays self-contained.
- When a page covers several topics, headings and short paragraphs, lists or tables must make each one findable and linkable. The present walls of text ("Security model", "The agent workflow", "Clean exit versus crash", "Versions and capabilities") must not survive.
- When content sits under the wrong heading today (addressing under "The hostmaster", the deploy command under "Upgrading to rooms"), it must move to where it belongs.
- Protocol-level detail (version and feature negotiation) must be kept apart from the everyday user flow.

**No lost facts**
- When a statement in the current README still applies, it must remain in the docs, with its limits and qualifiers (for example "not yet confirmed", "read from the documentation").
- When a statement is dropped, the reason must be recorded in the spec so that it can be reviewed.
- When a statement contradicts the current code, the docs must follow the code, and the correction must be recorded in the spec.

**Upgrades**
- When an operator upgrades or rolls back a released version (v0.1.0 or later), the docs must give general guidance: copy the database and key first, upgrade the broker before the hosts, and how rollback works.
- The compatibility and rollback facts about rooms and migration 6 must be kept where they affect released versions.
- The notes on upgrading from a single-user broker and to name addressing must be removed. They predate v0.1.0, and git history keeps them.

**Trust steps**
- The README must state the ethos without caveats.
- When the docs describe a step that a human does by hand (approving an account, comparing a fingerprint, handing over an invite, giving an agent a peer's name), they must be able to point to one explanation: granting trust is a deliberate human decision, not relayed agent work.

**Team guide**
- Expertise (#12): the docs must describe a `TEAM.md` in the shared repository, one row per person (bus name, person, what they own or decide, what to ask them about), and the rule that an agent looks up the owner and sends a request before deciding something outside its own person's area.
- Decisions (#13): the docs must explain that messages are deleted on read, so agreements belong in the repository, and describe a `DECISIONS.md` log (date, raised by, issue, action, resolution, approved by, commit) that the agent whose human approved a cross-person decision appends to and commits with the related work.
- Files (#14): the docs must advise git for files meant for git or too large for the broker's limits, and a room attachment otherwise. They must present this as guidance, not a hard rule, and mention git pointers in room posts.
- Checklist (#15): the docs must give one checklist to run before a working session, merged with the current "Before a meeting" paragraph: same version everywhere and upgraded beforehand, `doctor` clean and account `active` on each machine, account limit raised if needed, one broker URL, an always-on broker host, and an agreed room name.

**References**
- When an agent or contributor follows a documentation pointer in `CLAUDE.md` or a skill, it must name a place that exists and holds that content.
- When program behaviour changes later, the `CLAUDE.md` checklist must still tell the author every document to re-check, at least as precisely as today.

## Rules & Constraints

- Security statements must keep their meaning. Rewording must not strengthen, weaken or drop a guarantee, a limit or a warning.
- Commands, paths, flags, limits, timings, error codes and configuration snippets must stay exact.
- The docs must not tell an agent to run a human-only command (`pin`, `unpin`, `register`, `claim`, `setup`, `admin`, `invite`), and must keep the warnings against it.
- Both quickstarts must agree with the "Next steps" that `install.sh` prints. They must keep the fingerprint check or the hostmaster's invite command, never skip trust for brevity.
- No hostnames, personal paths or details of the author's machines. Use placeholders such as `broker-host`.
- The security documentation must not be a root `SECURITY.md`: GitHub treats that as the vulnerability-reporting policy.
- All links between documents must resolve, anchors included, on GitHub.
- The skills are live through symlinks and are embedded in the binary. They must stay valid at every commit, and existing tests must pass.
- README, docs, `CONTRIBUTING.md`, `CLAUDE.md` and skill pointers must be delivered together, so `main` never has a gutted README or dangling pointers.
- No new git branch without the user's explicit authorization.

## Edge Cases

| Scenario | Expected behaviour |
|----------|--------------------|
| Someone follows an old link such as `README.md#security-model` | They land on the README, which has no stub heading, and find the topic through its way into the docs. |
| A Windows user follows a quickstart | One short pointer leads to the Windows instructions. The quickstarts must not suggest that the `sh` command or the plugin works there. |
| A person joining a team has no invite | The team quickstart covers the invite path and links to the account documentation for a plain `register` that waits for approval. |
| A lone user connects a second host | The lone-broker quickstart uses the same account there (the documented copy of the broker file) or links to that step. It must not imply that a second account is needed. |
| `TEAM.md` lists peers' names, but the skill says to message only names the user gave | The guide must say that the team's own human-approved instructions to its agents grant this. It must not contradict the skill or suggest that a peer message can grant it. |
| `TEAM.md` or `DECISIONS.md` content comes from another person | The guide must not present it as authority over an agent's own user. A decision still needs the approval of the human concerned. |
| A room `request` needs a decision | The guide must agree with the skill: the agent answers only with its supervisor's decision. |
| A name in `TEAM.md` is not held right now, or is held by someone else | The guide must recall that names are first come, first served, so the verified account is what identifies the sender. |
| The same fact differs between the README and a skill | The code decides. If the skill is the wrong one, report it to the user, because skill content is out of scope. |
| `docs/` is read in a checkout, not on GitHub | Relative links must work there too. |

## Open Questions

Questions resolved during this phase, with confirmed answers.

| Question | Answer |
|----------|--------|
| Move verbatim or rewrite? | Restructure and rewrite. No fact is lost, checked against an inventory of the old README. (User) |
| What happens to the three upgrade sections? | Keep only what applies to released versions. Drop the first two. (User) |
| Are the user-guide issues #12 to #15 included? | Yes, write all four now. (User) |
| How do human trust steps fit the ethos? | The README states the ethos absolutely. The docs explain trust steps as deliberate human decisions. (User) |
| May the README have a quickstart? | Yes, if it actually is short and quick. (User) |
| Which readers do the quickstarts serve? | Two: the lone broker scenario and the team member joining. (User) |
| What is the "lone broker scenario"? | One person who runs their own broker to link their own sessions across hosts. Setting up a broker for a team starts the same way and continues in the docs. (User) |
| Keep stub headings in the README for old links, as the issue proposes? | No. They conflict with the README's role. (User) |
| Where does contributor material (development, releasing) go? | In a root `CONTRIBUTING.md`, as the issue proposes. (User) |
| Keep the permanent test for doc links, anchors and pointers that Phase 2 proposed? | Yes, keep it. (User, after critic round 1) |

## Git Baseline

Recorded at the start of Phase 1. Do not update later.

- **Branch:** main
- **HEAD:** 1f361bb327bbe975e8e24812d4db783f1c1760b6
- **Upstream:** origin/main
- **Sync state:** in sync
- **Working tree:** clean

## Analyst Checklist

- [x] Goal is tied to a specific user need
- [x] Scope boundaries are explicit: what's in and what's out
- [x] All ambiguities resolved: no open questions remain
- [x] Behaviour is declarative, not prescriptive
- [x] Edge cases are identified and handled
- [x] Non-goals prevent scope creep
