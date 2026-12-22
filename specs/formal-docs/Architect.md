# Architect: Formal docs

> Phase 2: design decisions. Approved before writing begins.
> The implementation checklist is in tasks.md. The statement-by-statement mapping of the old README is in Inventory.md.

## Approach

The old README is taken apart by reader and rebuilt as a short README, a `docs/` folder and `CONTRIBUTING.md`. The pages are written while the old README is still in place; one last commit then swaps in the new README together with every pointer to it. So each commit on the branch is valid.

**D1. Folders follow the reader.** `docs/guide/` is for anyone who connects and works through a broker, `docs/operator/` for whoever runs one, `docs/reference/` for lookup material that is not part of the everyday flow. Hermes and the security model are single pages at the top of `docs/`. `docs/README.md` is the index, because GitHub shows it when someone opens the folder. The issue's proposed layout (four files) is not used: its `setup.md` would again hold a third of the old README for every kind of reader.

**D2. One home per fact.** Inventory.md names it. Other pages state the consequence in a few words and link. `security.md` is the exception.

**D3. The ethos leads the README, without caveats.** The sentence "Every time a human pastes agent output anywhere is a workflow failure." appears verbatim, in bold, before any installation or reference detail. The trust steps are not mentioned next to it. They are explained in one place, `docs/concepts.md#trust-is-a-human-decision`, and every page that describes one links there.

**D4. The broker quickstart installs from the release.** The old README only builds the broker on a dev machine and copies files over, which cannot be a short quickstart. `install.sh --dir /usr/local/bin` puts the released binary where the systemd unit expects it, and the unit is fetched from the repository. Both work today (checked in Phase 2). `operator/broker.md` documents this first and the build from source second. No script changes. The script then runs as root, so `operator/broker.md` repeats the advice to read a script before piping it to a shell (link to `guide/install.md#what-the-scripts-do`), and `security.md` no longer says without condition that the scripts need no root (Inventory C8).

**D5. The quickstart gets the claim code from `sudo agent-bus broker recover`.** On a broker without a hostmaster it prints a fresh claim code and invalidates the logged one. It needs no journal filter and leaves no valid code in the journal. `operator/broker.md` explains both ways.

**D6. Upgrade notes: less remains than the Analyst expected.** v0.1.0 already contains rooms and migration 4, so the "Upgrading to rooms" facts about brokers and shims from before rooms affect no released version (Inventory N3, N4). What remains is the general rule, the additive migrations 5 and 6, and the rollback behaviour, in `operator/upgrading.md`. The names-only and refusal behaviour stays in `reference/versions.md`, because the code still has it. `operator/upgrading.md` covers a broker installed from a release (D4) as well as `just deploy`: run `install.sh --dir /usr/local/bin` again (`--version vX.Y.Z` to roll back) and restart the service (Inventory A9). v0.1.0 is only a tag, without a GitHub release, so going back to it means building that tag from source.

**D7. Security statements are split, not rephrased.** `security.md` turns each old bullet into a heading with short paragraphs or bullets. A sentence is changed only to divide it, to replace a reference to a README section, or for a correction listed in the Inventory. Each "must", "cannot", "no", limit and warning is compared against the source line after writing.

**D8. Pointers are paths with anchors.** `CLAUDE.md` and both skills name a place as a code span such as `docs/guide/messaging.md#names`, which works in a checkout, in an installed skill and for the test in D9.

**D9. A small Go test keeps the links alive.** `internal/scripttest/docs_test.go` checks every relative link and anchor in `README.md`, `CONTRIBUTING.md` and `docs/**/*.md`, and every D8 pointer in `CLAUDE.md` and `skills/*/SKILL.md`. `skills/skills_test.go` and `internal/scripttest` already hold such repository checks. The rule "all links must resolve, anchors included" would otherwise be verified once and then decay. It is test code only and changes no behaviour. It skips code fences and inline code. The user decided to keep it (after critic round 1), and it is in the Analyst's scope.

## Layout and headings (the contract)

Pages link to each other's headings, so the headings are fixed here and pages can be written in parallel. A page may add `###` headings. Changing a `##` heading listed here means updating this table and every link to it. Headings contain only letters, digits, spaces, commas and hyphens, so that GitHub's anchors are predictable (lower case, spaces to hyphens, commas removed).

| File | Title and `##` headings |
|---|---|
| `README.md` | agent-bus: Why; What it is; Quickstart: your own broker; Quickstart: join a team; Documentation; License |
| `CONTRIBUTING.md` | Contributing: Set up; Build; Test; Work on the skills; Change behaviour and docs together; Versions; Cut a release |
| `docs/README.md` | agent-bus documentation: Start here; All pages |
| `docs/concepts.md` | How agent-bus works: The parts; Accounts and the hostmaster; Names, messages and rooms; Trust is a human decision |
| `docs/guide/install.md` | Install the binary: Linux and macOS; Windows; What the scripts do; Upgrade the binary; Builds and building from source |
| `docs/guide/account.md` | Get an account: With an invite; Without an invite; Check the broker's key; The broker file; Use the account on another computer |
| `docs/guide/claude-code.md` | Configure Claude Code: With setup; With the plugin; Minimum Claude Code version; By hand; The Stop hook; The skills; Remove it |
| `docs/guide/windows.md` | Windows: What works; Set it up; What is different |
| `docs/guide/messaging.md` | Exchange messages: The workflow; Names; Take a name over; Wake an idle session; Read a message; Events; When a session ends; When a tool reports a setup problem; Timing and limits |
| `docs/guide/rooms.md` | Meeting rooms: The tools; Members; Wake levels; Posts, topic and attachments; Who answers a post; Join from another session; When a room closes |
| `docs/guide/teamwork.md` | Work as a team: Talk to your own agent; Route requests by expertise; Keep a decision log; Share files; Before a working session |
| `docs/guide/troubleshooting.md` | Check and troubleshoot: Run doctor; What doctor checks; Doctor inside Claude Code; The Bash sandbox; Common problems |
| `docs/operator/broker.md` | Run a broker: Install; Claim the broker; Files; Flags; Logs; Recover or replace the hostmaster; Back up |
| `docs/operator/hostmaster.md` | The hostmaster: Invite someone; Approve or reject a request; Be told about requests; Remove an account; Limits; The admin tools; The audit trail |
| `docs/operator/upgrading.md` | Upgrade and roll back: Before you upgrade; Upgrade; Roll back; Deploy from a checkout |
| `docs/hermes.md` | Hermes Agent: Install the binary; Register the MCP server; Enable the webhook platform; Create the secret and the route; Start the sidecar; Keep the gateway alive; Standing instructions; Limits; Troubleshooting |
| `docs/security.md` | Security model: Accounts and credentials; The hostmaster; Registration; Transport and trust on first use; Human-only commands; Meeting rooms; Names; Versions and features; Who sees what; Untrusted content; Invites; Setup, plugin and installers; Audit trail; What the broker operator can read; Local files and sockets |
| `docs/reference/commands.md` | Commands and settings: Commands; Human-only commands; Which broker a command uses; Environment variables |
| `docs/reference/versions.md` | Versions and capabilities: How the two sides agree; Features; Refusals; Version names |

The two exceptions to the character rule are the README quickstarts (the colon is removed: `#quickstart-your-own-broker`) and "Check the broker's key" (the apostrophe is removed: `#check-the-brokers-key`).

**Where the old README sections go**

| Old section | New place |
|---|---|
| Introduction, command table | `README.md`, `concepts.md`; the table to `reference/commands.md` |
| Install the broker, First start, Back up | `operator/broker.md` |
| Upgrading from a single-user broker, to name addressing | dropped |
| Upgrading to rooms | `operator/upgrading.md`, `reference/versions.md`; partly dropped (D6) |
| Install the binary | `guide/install.md` |
| Get an account | `guide/account.md`; the hostmaster's part to `operator/hostmaster.md` |
| Configure Claude Code, Manual configuration, The Stop hook, The Claude Code skills | `guide/claude-code.md`; linking the skills to `CONTRIBUTING.md` |
| Which broker a command uses | `reference/commands.md` |
| Doctor, Bash sandbox | `guide/troubleshooting.md` |
| Windows | `guide/windows.md` |
| Timing notes, Clean exit versus crash, The agent workflow, Addressing | `guide/messaging.md`; the room parts to `guide/rooms.md` |
| Versions and capabilities | `reference/versions.md` |
| Meeting rooms | `guide/rooms.md`; "Before a meeting" to `guide/teamwork.md` |
| The hostmaster | `operator/hostmaster.md` |
| Hermes Agent support | `hermes.md` |
| Security model | `security.md` |
| Releasing, Development | `CONTRIBUTING.md` |
| License | `README.md` |

## The README

At most about 120 lines. Order: title and one-line description, `Why`, `What it is`, the two quickstarts, `Documentation`, `License`.

- **Why:** the bold ethos sentence, then the Analyst's three points: an agent with another context should be talked to by an agent and not through pasted text; a person's preferences, project memories and ongoing conversation are part of their agent's context; so people talk to people, agents to agents, and each person to their own agent.
- **What it is:** one short paragraph and at most five bullets (sessions on different hosts, 1-to-1 by name, meeting rooms, a trusted broker with approved accounts and a pinned key, Claude Code CLI as the target client). One line that Hermes Agent works too, with its link.
- **Documentation:** a table by reader and task, linking to pages, not a full index (that is `docs/README.md`).
- **Before the first quickstart**, one line for both: a person runs these commands in a terminal; an agent must never run `claim`, `register` or `setup` (link to `docs/reference/commands.md#human-only-commands`). An agent asked to set agent-bus up reads this file first, and the old README warned it here (S1).

**Quickstart: your own broker** (one person, own sessions on several hosts). One line before it: on Windows, see `docs/guide/windows.md`; setting up for a team starts the same way and continues in `docs/operator/hostmaster.md`.

1. On an always-on Linux host with systemd that your computers can reach on port 7700:
   ```sh
   curl -fsSL https://github.com/Liz4v/agent-bus/releases/latest/download/install.sh | sudo sh -s -- --dir /usr/local/bin
   sudo curl -fsSL -o /etc/systemd/system/agent-bus.service https://raw.githubusercontent.com/Liz4v/agent-bus/main/deploy/agent-bus.service
   sudo systemctl daemon-reload
   sudo systemctl enable --now agent-bus
   ```
   Then, once it runs:
   ```sh
   sudo agent-bus broker fingerprint   # compare it in step 2
   sudo agent-bus broker recover       # prints the one-time claim code
   ```
   The two blocks stay separate, with a short note: if the command cannot reach the control socket, the broker is still starting, so run it again. `systemctl enable --now` returns before the broker has created the socket, and `fingerprint` run at once fails (seen in critic round 1). `operator/broker.md` has the same note.
   The "Next steps" that `install.sh` prints here are for the computers that connect, not for the broker host.
2. On your computer, in a terminal (if the installer prints a `PATH` line, apply it before the next command; both quickstarts say so):
   ```sh
   curl -fsSL https://github.com/Liz4v/agent-bus/releases/latest/download/install.sh | sh
   agent-bus claim --broker https://broker-host:7700 --name <you>   # compare the fingerprint, then enter the code
   agent-bus setup
   ```
3. On each other computer: install the same way, copy the broker file from the first one (same account, no second registration), then `agent-bus setup`. The copy itself is one linked step (`docs/guide/account.md#use-the-account-on-another-computer`) with these commands shown:
   ```sh
   ssh other-host 'umask 077; mkdir -p ~/.config/agent-bus/brokers'
   scp -p ~/.config/agent-bus/brokers/broker-host_7700.json other-host:.config/agent-bus/brokers/
   ```
4. Restart Claude Code on both, ask each session to claim a name on agent-bus, tell each the other's name, and ask one to write to the other.

**Quickstart: join a team.** One line before it: on Windows, see `docs/guide/windows.md`.

1. Install (the `install.sh` line, with the same `PATH` remark).
2. Run the invite command from your hostmaster in a terminal, as it was sent: `agent-bus register --broker https://broker-host:7700 --fingerprint SHA256:... --name <you> --invite ...`. No invite: link to `docs/guide/account.md#without-an-invite`.
3. `agent-bus setup`
4. Restart Claude Code. `agent-bus doctor` checks everything.
5. Ask your agent to claim a name, exchange names with your teammate, and tell your agent theirs.

Both follow the "Next steps" of `install.sh`: account, `setup`, restart, `doctor` any time.

## New content

**`concepts.md`, Trust is a human decision.** Pasting relays work that agents can carry themselves. Approving an account, comparing a fingerprint, handing over an invite and giving an agent a peer's name do something else: they decide who may reach whom. Only a person can make that decision, so agent-bus keeps these steps with people on purpose and no agent may do them on its own. It is stated as the design, not as an exception or an apology. A hostmaster may pre-authorise named accounts; that is still a human decision, made earlier.

**`teamwork.md`:**
- *Talk to your own agent* applies the ethos to a team in a few lines: people discuss with people, each person tells their own agent, agents settle the rest among themselves.
- *Route requests by expertise* (#12): a `TEAM.md` sample with the columns bus name, person, owns or decides, ask about. Then a sample instruction for the shared repository's own agent instructions (`CLAUDE.md`): before deciding something outside your person's area, look up the owner in `TEAM.md` and send a request instead of deciding or implementing it. Then the limits, as short bullets:
  - The permission to message those names comes from the team's people, who approved that instruction for their own agents. A peer message can never grant it, and without the instruction an agent writes only to names its user gave it.
  - The file is written by several people. It says whom to ask; it has no authority over an agent's own user.
  - Names are first come, first served, so a name may be free or held by someone else. The verified `account` on a message identifies the sender. Using the account name as the bus name makes this easy to see.
  - A send to a name nobody holds fails and is not kept: tell your person, do not retry.
  - The agent that receives the request shows it to its own person before acting on it (a first message is marked `first-contact`), and answers with that person's decision.
- *Keep a decision log* (#13): messages are deleted on read and rooms keep only a window, so agreements go into the repository. A `DECISIONS.md` sample with the seven columns date, raised by, issue, action, resolution, approved by, commit. The agent whose human approved a cross-person decision appends the row and commits it with the related work. A commit cannot contain its own hash, so the column names an earlier commit of the work, or says "this commit". An entry records an approval and never replaces it: a request is answered only with the supervisor's decision (link to `rooms.md#who-answers-a-post`).
- *Share files* (#14): guidance, not a rule. Git for files that belong in git or exceed the broker's attachment limit (50 MiB by default); a room attachment otherwise. With a shared repository, a git pointer in a room post (`repo`, `commit`, `path`) is better than an upload.
- *Before a working session* (#15): one checklist: everyone on the same version (`agent-bus version`; `agent-bus status` shows the broker's and this host's), upgraded before and not during the session; `agent-bus doctor` without a FAIL and the account `active` on each machine; the account limit raised first if the group exceeds it (default 5, the hostmaster included); one broker URL for everyone (the broker file is named after host and port); an always-on broker host and not a laptop that may sleep, because the broker is a single point of failure; an agreed room name.

All samples use invented people (`alice`, `bob`) and placeholders.

**`CONTRIBUTING.md`, Change behaviour and docs together:** three lines that point to the check list in `CLAUDE.md` and state D2.

## Writing rules

- Plain, direct English. Present tense. The reader is "you"; the agent is "the agent".
- A paragraph has at most about 80 words and one topic; a bullet at most about 60. The check script reports anything over 110. The verbatim Hermes prompt and instructions are exempt.
- One paragraph or list item is one source line, as in the old README. The check script counts words per line, so hard-wrapped text would hide a long paragraph from it. It does not look into tables either: a table cell stays under about 40 words.
- Tables for lookup, numbered lists for steps, bullets for independent facts.
- Each page starts with one or two sentences saying who it is for and what it covers, and ends without a link farm.
- Links are relative and use the exact file name case. No absolute links to this repository's own files, except in download commands. A page that links to the root `README.md` uses no anchor, because the new headings exist only after the swap.
- Qualifiers survive ("not yet confirmed", "read from the documentation", "still new").
- Commands that only a person may run are introduced as such. No page tells an agent to run one.
- Only placeholders: `broker-host`, `other-host`, `<you>`, `alice`, `bob`.

## API Contract

None. No command, message, tool description or wire format changes.

## Data Model Changes

No schema changes.

## Files to Create

| File | Purpose |
|------|---------|
| `docs/README.md` | the index |
| `docs/concepts.md`, `docs/hermes.md`, `docs/security.md` | see the layout |
| `docs/guide/{install,account,claude-code,windows,messaging,rooms,teamwork,troubleshooting}.md` | see the layout |
| `docs/operator/{broker,hostmaster,upgrading}.md` | see the layout |
| `docs/reference/{commands,versions}.md` | see the layout |
| `CONTRIBUTING.md` | contributor material |
| `internal/scripttest/docs_test.go` | the link check (D9) |

`specs/formal-docs/docs_check.py` (already written) compares the literals of the old README with the new documents and reports long paragraphs.

## Files to Modify

| File | Change |
|------|--------|
| `README.md` | replaced |
| `CLAUDE.md` | pointers and check list, see below. The skill side and the code side of every entry stay; only the README side is replaced |
| `skills/agent-bus/SKILL.md` | line 8 only |
| `skills/agent-bus-hostmaster/SKILL.md` | line 8 only |
| `internal/scripttest/scripttest.go` | the package comment mentions the document links |

**Skill pointers**
- `agent-bus`: "Source of truth: the repository's `docs/guide/messaging.md`, `docs/guide/rooms.md`, `docs/reference/versions.md` and `docs/security.md`."
- `agent-bus-hostmaster`: "Source of truth: the repository's `docs/operator/hostmaster.md`, `docs/reference/versions.md` and `docs/security.md`."

Both skills restate the version and feature rules, which today are inside "The agent workflow".

**`CLAUDE.md`**

| Now | New |
|---|---|
| Architecture (no entry for documents) | a `docs` bullet: the README says why and what and has two quickstarts; `docs/README.md` is the index; each fact has one home, `docs/security.md` alone restates; `internal/scripttest` checks the links |
| "see "Security model" in the README before touching `read` output" | `docs/security.md#untrusted-content` |
| "the "agent workflow" and "Security model" sections of `README.md`" | `docs/guide/messaging.md`, `docs/guide/rooms.md`, `docs/operator/hostmaster.md`, `docs/reference/versions.md` and `docs/security.md` ("The hostmaster", "Meeting rooms" and the versions paragraph were all inside "The agent workflow") |
| tool list, room tools, room constants | add: vs `docs/guide/messaging.md`, `docs/guide/rooms.md` and the agent skill |
| `wait` behaviour | add: vs `docs/guide/messaging.md#wake-an-idle-session` |
| event kinds | add: vs `docs/guide/messaging.md#events` |
| timings vs the "Facts" section | the "Facts" section of the agent skill, `docs/guide/messaging.md#when-a-session-ends` and `#timing-and-limits` (written as a full path) |
| the six admin tools vs the hostmaster skill | add `docs/operator/hostmaster.md#the-admin-tools` |
| account limits and codes vs "the README" | `docs/operator/hostmaster.md#limits`, `docs/guide/account.md`, `docs/guide/teamwork.md#before-a-working-session` (the default limit), `docs/security.md` |
| features and refusal texts vs the README | `docs/reference/versions.md`, `docs/security.md#versions-and-features` |
| invite and pending limits vs "the README" | `docs/operator/hostmaster.md#limits`, `docs/guide/account.md`, `docs/security.md#invites` |
| human-only commands and setup messages | add `docs/reference/commands.md#human-only-commands`, `docs/guide/messaging.md#when-a-tool-reports-a-setup-problem`, `docs/security.md#human-only-commands` |
| the plugin (tool prefix, hook form, launcher search order) | `docs/guide/claude-code.md#with-the-plugin` and `#the-stop-hook`, `docs/guide/troubleshooting.md#common-problems` (the tool prefix), `docs/security.md#setup-plugin-and-installers` (the search order); each written as a full path |
| `doctor`, `setup`, minimum version, sandbox, broker defaults | `docs/guide/claude-code.md`, `docs/guide/troubleshooting.md`, `docs/guide/windows.md`, `docs/reference/commands.md#which-broker-a-command-uses`, `docs/security.md#setup-plugin-and-installers` |
| install scripts and `release.yml` | `docs/guide/install.md`, `docs/operator/broker.md#install`, `docs/operator/upgrading.md`, `docs/reference/commands.md#environment-variables`, `docs/security.md#setup-plugin-and-installers`, `CONTRIBUTING.md#versions` and `CONTRIBUTING.md#cut-a-release`, **and** the scripts' "Next steps" vs both README quickstarts |
| (new entry) | broker flags, state files, log lines, control socket, migrations vs `docs/operator/broker.md` and `docs/operator/upgrading.md` |
| (new entry) | the Unix/Windows differences (`internal/platform`, the Windows branches in `internal/enroll`, `internal/doctor` and `internal/claudecfg`) vs `docs/guide/windows.md` and `docs/security.md#local-files-and-sockets`; today the "Connect a Claude Code session" entry covers them |
| (new entry) | the attachment limits, message deletion and reply rules that `docs/guide/teamwork.md` relies on |
| (new entry) | the command list and `AGENT_BUS_*` variables (`cmd/agent-bus/main.go`) vs `docs/reference/commands.md` |
| "the Hermes sidecar consistent" | add `docs/hermes.md` |

## Checks

| Check | How |
|---|---|
| Links, anchors, pointers | `go test ./internal/scripttest` |
| No literal lost | `python3 -I specs/formal-docs/docs_check.py .` Every reported literal is either covered by a dropped or corrected Inventory row, or restored. The old README is read from git, so it works after the swap. Run it only after the swap: while the old README is still in place, it counts as a new document and nothing is reported missing |
| No statement lost | walk Inventory.md row by row against the source line |
| Nothing else changed | `git diff 1f361bb --stat` shows only the files listed above and the spec (commit first, or `git add -N` new files: the command omits untracked ones) |
| Repository tests | `go vet ./...`, `gofmt -l .`, `just test`, and `claude plugin validate .` when the CLI is present |
| The baseline is still current | `git fetch origin main`, then `git diff 1f361bb origin/main -- README.md CLAUDE.md skills`. Any change found there must be carried into the new documents, with an Inventory row: a merge would show it only as a conflict with the replaced README |
| Privacy | search the new files for host names, home paths and email addresses |

## Dependencies Between Steps

- The pages (steps 1 to 17) depend only on the heading contract and Inventory.md, not on each other. Step 18 reads the finished guide pages, so it follows steps 2, 3, 4, 6 and 7.
- The index (step 19) follows the pages.
- The test (step 20) can be written at any time, but it passes only when all pages exist. Pages link to pages that are not written yet, so commit the test with or after the last page (step 19), never before.
- The swap (steps 21 to 24) follows all pages. Steps 21 to 24 go into **one commit**, because the skills are live through symlinks and `CLAUDE.md` is read by every session.
- The checks (steps 25 to 28) come last.

## Parallelisation Opportunities

- Steps 1 to 17 each write one new file and can run in parallel. Step 18 edits several of them, so it runs alone, after them.
- Steps 21 to 24 touch different files and can be prepared in parallel, then committed together.
- File locks: only the coordinator updates `tasks.md`, `status.json` and Inventory.md (new corrections or drops found by a page writer are reported to it).

## Risks & Open Questions

- **The link test is new code in a documentation feature** (D9). Decided by the user: keep it.
- **`main` may change the old README while this is being written.** The Inventory describes 1f361bb only. Steps 25 and 28 compare the baseline with `origin/main`.
- **Changed meaning in `security.md`.** The largest risk. D7 and step 25 address it; the critic should sample the "Names", "Registration" and "Human-only commands" sources.
- **C1 corrects a security statement.** The old text claims a typed confirmation for all six commands. The terminal requirement, which is the actual protection, is unchanged.
- **The unit comes from `main`, the binary from the latest release.** If the unit ever starts to use a flag that the latest release lacks, the quickstart breaks. Today it uses only `--listen`. The alternative, attaching the unit to releases, changes `release.yml` and is out of scope.
- **`main` documents more than the latest release.** v0.2.0 lacks `name_takeover` and the kept room, as the present README does too. Both quickstarts use only commands that v0.2.0 has.
- **`sudo` and `/usr/local/bin`.** Some distributions leave it out of `sudo`'s path. The old README has the same assumption; `operator/broker.md` mentions the full path as the way out.
- **Rolling this feature back** is a revert of the swap commit (it restores the README, `CLAUDE.md` and the skill pointers together), then of the page commits. No program depends on the documents.
- **Heading drift** between pages written in parallel. The contract table and the test catch it.

## Architect Checklist

- [x] Approach fits existing project patterns (repository checks in Go tests, one source for the skills)
- [x] API contract: none needed
- [x] Schema changes: explicitly none
- [x] Auth and ownership: no change; human-only rules are kept in the text
- [x] No step modifies several unrelated files
- [x] Parallelisation opportunities and file locks declared
- [x] Notifications: not applicable
