# Team-readiness review follow-ups: decisions

Status: draft. The review (`specs/archive/2026-11-30-team-readiness/Review.md`, in the PR) proposed 14 items, W1 to W5 and P1 to P9. This file records what we decided for each, in light of the meeting-room design in `Scenario.md`.

## Closed without work

| Item | Decision | Reason |
|---|---|---|
| W1 expertise profiles and routing | Drop | The room's member list shows each supervisor and context. A team file such as `TEAM.md` can remain a habit outside the bus. |
| W3 decision log | Drop | `Scenario.md` Q11: no feature. A team can add a decisions file by convention. |
| W4 git as the file channel | Covered | Structured git pointers and attachments (`Scenario.md` Q4). |
| P5 groups or broadcast | Absorbed | The meeting room is the group feature. |
| P6 offline delivery | Drop | The room keeps only the last 20 posts, so it is a chat and nothing is queued. |
| P7 Windows on a real machine | In the PR | Already requested in the PR review. |
| P1 survive laptop sleep | Deferred | The same-account seat takeover covers the main pain. Revisit if sleeping laptops hurt in practice. |

## To do

| Item | Decision |
|---|---|
| W2 approval rule and loop guard | The loop guard is the post kinds plus the reply rule (`Scenario.md` Q9). Add a skill rule: on a `request`, the agent shows it to its supervisor and replies with that decision, naming who approved it. If the supervisor already said the answer on the call, the agent may reply with that. Skill text only. |
| W5 pre-meeting checklist | A short README section: same version everywhere, accounts `active`, one broker URL, the broker host stays up. Docs only; `doctor` (P9) can later replace it. |
| P2 reclaim a name | A session of the same account takes over its own 1-to-1 name at once, and the old session's unread messages move to it. Consistent with the room seat takeover (`Scenario.md` Q10). |
| P3 onboarding | Registration queues even when the account cap is reached, so the hostmaster sees it. The pending limit rises to about 20. Add a TTY-gated `agent-bus admin list\|approve\|reject NAME` that approves without an agent session. The documented "a full broker gives the same refused answer" changes. |
| P4 fingerprint check | `agent-bus invite --broker URL` prints, for the hostmaster, a register command carrying `--fingerprint SHA256:...`. `register --fingerprint` pins only on an exact match and refuses on a mismatch. |
| P8 robustness (part) | Take two groups: duplicate-send protection (a client message id with a unique constraint) and limits plus a read deadline (caps on sessions per account and concurrent syncs, a send rate limit, a body read deadline that does not cut long-polls). Not taken for now: restore epoch, serialised writers, backup command, health endpoint. |
| P9 setup tooling | Take all four parts: releases and an install script; embedded skills with `install-skills` and a TTY-gated `setup` command; `doctor` and a default broker; and a Claude Code plugin. The plugin was first described as an alternative to `setup`. Decide in the spec whether both ship or one wraps the other. |

## Notes

- Items marked "To do" are not in the PR, and each changes behaviour, so each needs a spec. Several (P2, P8's limits and duplicate sends) interact with the room design, so they belong in the meeting-room spec or right after it.
- Behaviour changes must also update both `SKILL.md` files and the README in the same commit (see `CLAUDE.md`).
