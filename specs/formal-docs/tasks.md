# Tasks: Formal docs

> Phase 2 output: the implementation checklist.
> Each step is atomic: one file per step, except the checks.
> Headings, content and writing rules are in Architect.md, the facts per page in Inventory.md. Open the baseline README (`git show 1f361bb:README.md`) while writing.

**Done, for every page step:** the `##` headings match the contract; every Inventory row whose destination is this page is covered with its limits and qualifiers; corrections `Cn` are applied; no paragraph breaks the writing rules.

### Layer: Pages
- [x] Step 1: `docs/concepts.md` (rows I1, I3, I5; the trust section from "New content"; "Names, messages and rooms" is a short overview that links to `guide/messaging.md` and `guide/rooms.md`). Done also: each of the four trust steps is named, and `#trust-is-a-human-decision` exists.
- [x] Step 2: `docs/guide/install.md` (I6, S2 to S7, A11).
- [x] Step 3: `docs/guide/account.md` (S8 user part, S9, S10, S12 to S17, the `ssh` and `scp` copy commands). Done also: the claim and invite steps link to `docs/operator/`, trust steps link to the trust section.
- [x] Step 4: `docs/guide/claude-code.md` (S18 to S25, H1 to H6, C4, C5). Done also: the 2.1.139 rule is explained only under "Minimum Claude Code version".
- [x] Step 5: `docs/guide/windows.md` (S33 to S36).
- [x] Step 6: `docs/guide/messaging.md` (S37 to S39, S41, W1 to W5, W11 to W14, M7 to M10, A5).
- [x] Step 7: `docs/guide/rooms.md` (I2, S38 room part, S40, S42, R1 to R7, A7).
- [x] Step 8: `docs/guide/teamwork.md` (R8 and "New content"). Done also: issues #12 to #15 are each answered, every "limits" bullet is present, and nothing contradicts `skills/agent-bus/SKILL.md`.
- [x] Step 9: `docs/guide/troubleshooting.md` (S27 to S32, W15).
- [x] Step 10: `docs/operator/broker.md` (B1 to B6, B8 to B11, S11, A1, C7). Done also: installing from the release comes first, from source second; the page says that the control socket needs a moment after the first start, and repeats the advice to read a script before piping it to a root shell.
- [x] Step 11: `docs/operator/hostmaster.md` (S8 hostmaster part, S12 numbers, S14, M1 to M6, A4). Done also: the page says which commands an agent never runs.
- [x] Step 12: `docs/operator/upgrading.md` (B16, B17, B19 to B22, A2, A3, A9). Done also: nothing in it concerns versions before v0.1.0; a broker installed from a release can be upgraded and rolled back without a checkout.
- [x] Step 13: `docs/hermes.md` (E1 to E10). Done also: the webhook prompt and both standing instructions equal the baseline text (compare with `diff`).
- [x] Step 14: `docs/security.md` (X1 to X15, C1, C6, C8), following D7. Done also: every sentence of L405 to L420 has been compared with its new version.
- [x] Step 15: `docs/reference/commands.md` (I4, B7, S1, S26, W14 (the list), C2, C3, A10, A12; the variables `AGENT_BUS_URL`, `AGENT_BUS_LOG`, `AGENT_BUS_CONFIG_DIR`, `XDG_CONFIG_HOME`, `AGENT_BUS_BIN`, `AGENT_BUS_WAKE_SOCKET`, `AGENT_BUS_VERSION`, `AGENT_BUS_INSTALL_DIR`, `AGENT_BUS_DOWNLOAD_BASE`). Done also: `AGENT_BUS_WAKE_SOCKET` carries the warning to set it only in the Hermes configuration and never export it globally (E3); the command list agrees with `agent-bus --help`, including `version` and `hermes-wake`.
- [x] Step 16: `docs/reference/versions.md` (B15, W6 to W10).
- [x] Step 17: `CONTRIBUTING.md` (H7, K1 to K6, A6, the "Change behaviour and docs together" lines).
- [x] Step 18 (after steps 2, 3, 4, 6 and 7): `docs/guide/` read through in order (install, account, claude-code, messaging, rooms) as a new team member: fix gaps, repeated explanations and dead ends. Done: no operator or contributor page is needed to get to the first message.
- [x] Step 19: `docs/README.md`: "Start here" by reader (team member, broker owner or hostmaster, Hermes user, contributor; S1) and "All pages" with one line each. Done: every file under `docs/` is listed.

### Layer: Tests
- [x] Step 20: `internal/scripttest/docs_test.go` and the package comment in `internal/scripttest/scripttest.go` (D9):
  - for `README.md`, `CONTRIBUTING.md` and `docs/**/*.md`, resolve every relative Markdown link outside code fences to an existing file (exact name case) and, with `#anchor`, to a heading by GitHub's rule (lower case; drop everything except letters, digits, spaces, hyphens and underscores; spaces to hyphens; `-1`, `-2` for repeats);
  - for `CLAUDE.md` and `skills/*/SKILL.md`, do the same for code spans of the form `docs/....md`, `CONTRIBUTING.md` or `README.md`, with an optional anchor;
  - tolerate CRLF checkouts, and skip external links and inline code (but see the pointers above);
  - ignore fenced blocks for headings as well as links, also when the fence is indented (the README quickstarts have fences inside numbered lists, and a `# comment` in a shell block is not a heading);
  - skip code spans with a wildcard (`docs/**/*.md`), and fail if `CLAUDE.md` or a skill yields no pointer at all, so that the check cannot pass by finding nothing;
  - unit-test the anchor function with a colon, an apostrophe, a comma and a repeated heading, and check that a broken link, a broken anchor and an anchor that matches only a comment in a fenced block are all reported.
  Done: `go test ./internal/scripttest` passes, and breaking one anchor by hand makes it fail. Commit it with or after step 19.

### Layer: The swap (one commit)
- [x] Step 21: `README.md`: replace it as designed in "The README" (I1, I3, I5, S1, S2, K7, A1, A8). Done: the ethos sentence is verbatim and comes first, the line that an agent never runs the human-only commands stands before the quickstarts, no reference table or stub heading remains, about 120 lines at most.
- [ ] Step 22: `CLAUDE.md`: apply the table in "Files to Modify". Done: `grep -n README CLAUDE.md` shows only intended mentions, and every check names a page or heading.
- [x] Step 23: `skills/agent-bus/SKILL.md`: the pointer on line 8 only.
- [x] Step 24: `skills/agent-bus-hostmaster/SKILL.md`: the pointer on line 8 only.

### Layer: Checks
- [x] Step 25 (after the swap): Run `python3 -I specs/formal-docs/docs_check.py .` and settle every reported literal and long paragraph. Then walk Inventory.md row by row. Compare the baseline with `origin/main` (Architect "Checks") and carry over what changed there. Done: each literal is present or belongs to an `Nn` or `Cn` row, and new corrections or drops are recorded.
- [x] Step 26: Try the quickstart commands that need no human-only command or root: `install.sh --dir <scratch dir>`, the download of the unit file, and `broker`, `broker fingerprint` and `broker recover` against a broker on a scratch database and control socket. Start the broker and call `broker fingerprint` at once, to see that the note about the control socket fits. Compare both quickstarts with the "Next steps" of `install.sh`. Done: each command behaves as the README says. Never run `claim`, `register`, `setup` or `admin`.
- [x] Step 27: Run `go vet ./...`, `GOOS=windows go vet ./...`, `gofmt -l .`, `just test`, and `claude plugin validate .` if the CLI is present, in parallel where possible. Done: all pass.
- [x] Step 28: Compare `git diff 1f361bb --stat` with "Files to Create" and "Files to Modify", and search the new files for host names, home paths and email addresses. Repeat the `origin/main` comparison of step 25. Done: no other file changed, only placeholders found, nothing new on `main` is missing.
