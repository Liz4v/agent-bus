# Delta: Formal docs

> Specification delta: what changes relative to the current system.
> Documentation only. No program behaviour changes.

## ADDED

- The project's ethos and its reasoning, leading the README.
- Two short quickstarts in the README: a lone broker for one person's own sessions, and joining a team's broker.
- A root `CONTRIBUTING.md`.
- A structured `docs/` folder with a clear starting point and a path for each kind of reader.
- An explanation of why human trust steps are deliberate decisions and not relayed agent work.
- Team guide: the `TEAM.md` convention (#12), the `DECISIONS.md` log (#13), and git versus room attachments (#14).
- General guidance for upgrading and rolling back released versions.
- A Go test that checks the links, anchors and documentation pointers (test code only).

## MODIFIED

- **README role:** the whole manual, about 450 lines → why, what, two short quickstarts, a way into the docs, and the license.
- **Installation, accounts, Claude Code configuration, doctor, sandbox, Windows, Stop hook, skills, timing and session lifecycle:** README sections → `docs/`, rewritten for cohesion.
- **Broker installation and operation, and the hostmaster's work:** README sections split around the user flow → `docs/`, together for the operator.
- **Agent workflow, addressing and meeting rooms:** README sections, with addressing under "The hostmaster" → `docs/`, each under its own topic.
- **Versions and capabilities:** one paragraph inside the agent workflow → `docs/`, apart from the everyday flow.
- **Security model:** dense bullets in the README → `docs/`, under findable headings, still self-contained and with the same meaning.
- **Hermes Agent support:** README section → `docs/`.
- **Development, releasing, and linking the skills for editing:** README sections → `CONTRIBUTING.md`.
- **"Before a meeting":** one paragraph → a full checklist before a working session (#15).
- **"Upgrading to rooms":** a version-specific section that also holds the deploy command → only the facts that affect released versions, with the deploy command under broker operation.
- **`CLAUDE.md`:** pointers and checklist entries that name README sections → the new locations, with the same coverage.
- **`skills/agent-bus/SKILL.md` and `skills/agent-bus-hostmaster/SKILL.md`:** "Source of truth: the repository `README.md`" → the new locations. Nothing else in them changes.

## REMOVED

- "Upgrading from a single-user broker" and "Upgrading to name addressing". Both predate v0.1.0, and git history keeps them.
- Repeated explanations of the same fact, such as the Claude Code 2.1.139 rule, outside the self-contained security model.
- README section anchors (for example `README.md#security-model`). No stub headings replace them.
