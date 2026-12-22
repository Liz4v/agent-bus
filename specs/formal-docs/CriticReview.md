# Critic Review: Formal docs

> Phase 3 — Plan stress-test, in rounds. Newest round first.

## Round 1 — 2026-12-22

**Summary:** The plan is sound: the heading contract, the Inventory and the single swap commit fit the Analyst, and every Inventory destination names an existing heading. All pointer anchors in the plan resolve against the contract. The main weaknesses were at the edges the old README did not have: installing the broker from a release (a start-up race in the quickstart, a security sentence that becomes false, no upgrade path) and the `CLAUDE.md` coverage, which would have shrunk. Checked against the code and by running it: `install.sh`, the systemd unit, the control socket, the confirmations behind C1, the migrations of v0.1.0, v0.2.0 and now, the launcher order, the `justfile` and the GitHub releases. Data integrity, schema and API: none (documentation only). Scope: the link test (D9) is the one addition, already with the user, and was reviewed as planned.

### Blockers (applied)
| ID | Lens | Finding | Where fixed |
|----|------|---------|-------------|
| B1 | Correctness | The broker quickstart ran `sudo agent-bus broker fingerprint` straight after `systemctl enable --now`. The unit has no readiness signal, so the command returns before the broker has created `control.sock`. Reproduced: `fingerprint` right after the start fails with "cannot reach the broker's control socket"; a second later it works. A pasted block would fail at its first check. | Architect.md "The README" (two blocks and a note); tasks.md Steps 10 and 26 |
| B2 | Security / Cross-file consistency | D4 runs `install.sh` with `sudo` into `/usr/local/bin`, while L418, kept word for word by D7, says the install scripts "put the binary into a user directory and need no root". The security model would contradict the README's own quickstart. | Inventory.md C8; Architect.md D4; tasks.md Steps 10 and 14 |

### Warnings
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| W1 | Rules / Security | The old README tells an agent never to run the account and setup steps (L98). The new README showed `claim`, `register` and `setup` without that warning, and it is the file an agent reads when asked to set agent-bus up. | Architect.md "The README"; tasks.md Step 21 (S1) |
| W2 | Completeness | A broker installed from a release had no documented upgrade or rollback: only `just deploy`, which needs a checkout and supports only `arm64` and `armv7`. v0.1.0 has no GitHub release, so `--version v0.1.0` cannot work. | Architect.md D6; Inventory.md A9; tasks.md Step 12 |
| W3 | Completeness | The `CLAUDE.md` table lost coverage the Analyst requires. "The hostmaster" and the versions paragraph are inside "The agent workflow" today, and Windows is inside "Connect a Claude Code session"; none was in the new pointers. The limits restated in `teamwork.md` had no entry either. | Architect.md "Files to Modify", `CLAUDE.md` table |
| W4 | Parallelisation | Step 18 (reading the guide through) was listed among the parallel steps "that each write one new file". It edits several pages and needs them finished. | Architect.md "Dependencies", "Parallelisation"; tasks.md Step 18 |
| W5 | Completeness | Rows without a step at one of their destinations: W14 (the human-only command list) for `commands.md`, S1 and S2 for `README.md`. | tasks.md Steps 15 and 21 |
| W6 | Testing | `docs_check.py` can pass wrongly. Before the swap it counts the old README as a new document, so nothing is missing. It counts words per source line, so hard-wrapped paragraphs are not seen, and it skips tables. | Architect.md "Writing rules", "Checks"; tasks.md Step 25 |
| W7 | Cross-file consistency | The fallback if the user declines the link test left `CONTRIBUTING.md`, the `CLAUDE.md` bullet and the package comment claiming a test that would not exist. | Architect.md "Risks" |
| W8 | Correctness | L31 says other targets use a plain `go build`; the `justfile` has recipes for all seven builds. B1 would have carried the stale statement over. | Inventory.md C7; tasks.md Step 10 |

### Notes
| ID | Lens | Finding | Where fixed / why skipped |
|----|------|---------|---------------------------|
| N1 | Correctness | After `install.sh`, `agent-bus` may not be on the `PATH` (usual on macOS), so the next quickstart command fails unless the printed line is applied. | Architect.md, both quickstarts |
| N2 | Testing | A page linking to a new README heading would break the link test until the swap. | Architect.md "Writing rules" |
| N3 | Testing | The link test skipped code fences but not inline code. | Architect.md D9; tasks.md Step 20 |
| N4 | Verification | `git diff 1f361bb --stat` omits untracked files. | Architect.md "Checks" |
| N5 | Project rules | `CLAUDE.md` wants `GOOS=windows go vet ./...` clean; step 20 adds a Go file. | tasks.md Step 27 |
| N6 | Rollback | The revert order was not stated. | Architect.md "Risks" |
| N7 | Completeness | `AGENT_BUS_DOWNLOAD_BASE` was missing from the variable list. | Inventory.md A10; tasks.md Step 15 |

### Decisions (for the user)
None new. The link test (D9) was already put to the user after Phase 2; the plan works either way (W7).

### Overrides earlier rounds
- none

### Residual risks (couldn't be verified offline)
- The complete broker quickstart needs root and systemd and includes human-only commands, so step 26 tries only parts of it. A person should run it once on a fresh host.
- The start-up race was reproduced with a directly started broker, not under systemd. The unit is `Type=simple`, so the same order applies.
- GitHub's anchors are checked by a reimplemented rule. Click a few links with a comma, a colon and an apostrophe after the push.
- The meaning of the split security sentences can only be judged once they are written (step 14, Phase 5).

### Verdict
Blockers fixed, verify next round
