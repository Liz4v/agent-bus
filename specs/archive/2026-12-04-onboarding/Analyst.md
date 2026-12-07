# Analyst: Onboarding (P3 + P4)

> Phase 1: problem definition. Approved before architecture begins.

## Goal / Outcome

**Scope classification:** Large. The change spans the broker (register rules, limits), the client CLI (a new `admin` command group, `invite`, and `--fingerprint` on `register` and `pin`), and the docs and skills. It adds no new architectural pattern.

Source: items P3 and P4 of the team-readiness review (`specs/archive/2026-11-30-team-readiness/Review.md`). Their decisions are in `specs/archive/2026-12-03-meeting-room/ReviewFollowUps.md`.

Getting a team onto a broker before a working session is the main obstacle today:

- **Full broker.** The hostmaster isn't told when someone tries to join a full broker. The person gets an opaque "refused", and nothing reaches the hostmaster.
- **Pending limit.** At most 5 requests can wait at once, so a team larger than 5 can't register in one go.
- **Approval.** Approval needs the hostmaster's agent session, and a request expires after 2 hours.
- **Fingerprint check.** A new user can't check the broker's key fingerprint, because `sudo agent-bus broker fingerprint` runs only on the broker host. In practice they type `yes` without checking, and trust on first use loses its value.

Outcomes:

- **Registration always reaches the hostmaster.** A request is queued and the hostmaster is told, even when the broker is full.
- **Approval from a terminal.** The hostmaster can manage accounts from a terminal without an agent session.
- **Real fingerprint check.** The hostmaster can send a new user a ready-made command that carries the expected fingerprint. The user's pin then depends on an exact match instead of a visual comparison.

## Scope

**Included:**

- **Registration past the cap.** A registration request is no longer refused because the active-account cap is reached. It is queued as pending, and the hostmaster is notified as usual.
- **Pending limit.** The limit rises from 5 to 20.
- **Pending expiry.** Requests now expire after 24 hours instead of 2.
- **Admin CLI.** A human-only, terminal-gated `agent-bus admin` command group, run with the hostmaster's broker file. It has six actions:
  - `list`: accounts, pending requests, limits;
  - `approve NAME`;
  - `reject NAME`;
  - `remove NAME`;
  - `max N`: set the active-account cap.
  - `invite NAME`: create a pre-approved invite (see below).

  These five are the same operations as the agent tools `admin_list_accounts`, `admin_approve`, `admin_reject`, `admin_remove` and `admin_set_max_accounts`.
- **`invite`.** `agent-bus invite --broker URL [--name NAME]` prints a one-line command for the hostmaster to send to a new user: `agent-bus register --broker URL --fingerprint SHA256:… --name NAME`. The fingerprint comes from the caller's own broker file pin. Any user with a pin may run `invite`. It creates nothing on the broker, so the request it leads to still needs approval.
- **Pre-approved invites** (added at the user's request during Phase 1):
  - `agent-bus admin invite NAME` creates, on the broker, a single-use invite bound to that account name. It expires after 24 hours.
  - It prints the full command for the new user, `agent-bus register --broker URL --fingerprint SHA256:… --name NAME --invite CODE`.
  - A registration that presents a valid invite for its name comes out **active** with no approval step. If the active cap is full at that moment, it is queued as pending instead.
  - `admin list` shows outstanding invites, without codes. `admin reject NAME` cancels an unused invite.
- **`--fingerprint`.** `register --fingerprint SHA256:…` and `pin --fingerprint SHA256:…` trust the broker only when its key matches the given fingerprint exactly. On a mismatch they refuse.
- **Docs and skills.** The README, both `SKILL.md` files, the admin tool texts and the CLI usage and refusal texts are updated to match, per `CLAUDE.md`. That includes the "a full broker gives the same refused answer" statement, the limits, the expiry and the first-contact advice.

**Excluded (non-goals):**

- **No admin `subscribe` in the CLI.** Subscribing is about waking an agent and has no meaning for a terminal.
- **No settable pending limit.** It stays a constant.
- **No rate limit on registration.** That belongs to P8.
- **No `--fingerprint` on `claim`.** The hostmaster can run `broker fingerprint` on the broker host.
- **No agent tool for invites.** An invite code is a secret that grants an account, so creating one is human-only (`admin invite`). There is no `admin_invite` MCP tool, and no route lets an agent see a code.
- **Invites are narrow.** They have no multi-use form, no unbound (any-name) form, and they don't reserve a slot against the cap.
- **`invite` doesn't send anything.** It sends no email or message and doesn't deliver the command; the hostmaster sends it themselves.
- **No setup, `doctor`, install script or plugin.** Those are P9.
- **No other admin or registration changes.** No change to account removal semantics, hostmaster claim and recovery, or the active-account cap's default (5) and ceiling (1000).

## Behaviour

### Registration (broker)

- **Full broker.** When a well-formed registration arrives for a free name, the pending count is below the pending limit, and the active-account cap is already reached, the broker must queue it as pending, as it would below the cap. Subscribed hostmaster sessions must receive the usual `registration_pending` event.
- **Pending limit.** When the pending count has reached the pending limit (20), the broker must refuse with the same uniform `registration_refused` answer as today.
- **Expiry.** When a pending request is older than 24 hours, the broker must expire it, as it does today at 2 hours.
- **Approval past the cap.** When the hostmaster approves while the active count is at the cap, approval must still fail with `account_limit`. Today's rule is unchanged.
- **Uniform refusals.** The register refusal must still not reveal why it refused: name taken, invalid name, too many pending, or a wrong claim code. "Broker full" stops being a reason because it no longer refuses.

### Admin CLI (client)

- **Who may run it.** When a person runs `agent-bus admin <action> --broker URL`, the command needs an interactive terminal, as `register` does. It must use the stored pin and credential from that broker's file. It must refuse with a clear message in these cases:
  - the broker file is missing;
  - it is unpinned or holds no credential;
  - the broker says the account is not the hostmaster.
- **Pin failures.** When the broker's key does not match the stored pin, an admin command fails with the pin error plus the advice to run `agent-bus unpin --broker URL` only if the key is known to have changed.
- **`list`.** It must show the following, readable in a terminal:
  - every account with its status, the hostmaster flag and creation time;
  - an expiry time for each pending request;
  - the active count and cap;
  - the pending count and limit.
- **`approve NAME`.** It approves the pending account and reports the result. Each broker refusal must be explained in a sentence a human can act on:
  - `account_limit` must say to raise the cap with `agent-bus admin max N`;
  - `no_such_account` and `wrong_state` get their own sentences.
- **`reject NAME` and `remove NAME`.** Each must ask the human to type `yes` before acting, and change nothing on any other answer. They report the result.
- **`max N`.** It sets the active-account cap within today's bounds and reports the new cap and the active count. Lowering the cap removes no one.
- **No effect on the agent session.** The admin CLI must not change any name, room seat, unread message or admin subscription held by the hostmaster's agent sessions. Any trace it leaves on the broker must be short-lived and invisible to other users.
- **Audit.** Every admin action from the CLI must be logged by the broker, as agent-tool admin actions are.

### Invite (client)

- **Output.** When a person runs `agent-bus invite --broker URL [--name NAME]` and the broker file for URL holds a pin, the command must print a single command line for the new user: `agent-bus register --broker URL --fingerprint <pin> --name <NAME>`. The name is a placeholder when `--name` is not given. It may add a short note around that line, saying to send it to the new user and to approve the request afterwards.
- **No pin.** When there is no broker file or no pin for URL, `invite` must refuse and say to pin first (`agent-bus pin --broker URL`).
- **No terminal or network needed.** `invite` needs no terminal and contacts no broker. It prints nothing secret: no credential and no claim code.
- **Invalid name.** When `--name` is given and is not a valid account name, `invite` must refuse.

### Pre-approved invites

- **Creating an invite.** When the hostmaster runs `agent-bus admin invite NAME` (terminal-gated, hostmaster credential, like the other `admin` actions), the broker must:
  - create an invite bound to NAME, single-use, expiring after 24 hours;
  - return a code with at least 100 bits of entropy. The code is shown once; the broker keeps only its hash.

  The CLI must print the complete register command, with `--broker`, `--fingerprint` (from the hostmaster's pin), `--name NAME` and `--invite CODE`. It must also print a short note:
  - send the command privately;
  - it works once, until the expiry time;
  - it grants an account without further approval.
- **Refused invites.** The broker must refuse to create an invite when NAME is invalid, is held by an existing account (any live status), or the number of outstanding invites has reached the pending limit (20). Each refusal is explained to the hostmaster in plain words.
- **New invite for the same name.** When the hostmaster invites a NAME that already has an outstanding invite, the new invite must replace the old one, and the old code stops working.
- **Name reserved.** While an invite for NAME is outstanding, a registration for NAME without its code must be refused with the uniform `registration_refused`, as if the name were taken.
- **Using the invite.** When a registration for NAME presents the matching unexpired code, the broker must consume the invite. If the active count is below the cap, it creates the account as **active**. If the cap is reached, it creates the account as **pending** and notifies subscribed hostmaster sessions with `registration_pending`. Either way the user gets a credential and the client says which state it is in.
- **Wrong, expired or used code.** When the code is wrong, expired, already used, or bound to another name, the broker must refuse with the uniform `registration_refused` and consume nothing. It logs the real reason at INFO, never the code.
- **Cancelling an invite.** When the hostmaster runs `admin reject NAME` and NAME has an outstanding unused invite (and no account), the invite must be cancelled. Typed `yes` confirmation applies as for any reject.
- **Expiry.** The broker must forget expired invites, at least as the sweeper does for pending requests. An expired invite never makes an account.
- **Listing.** `admin list` (and the agent tool `admin_list_accounts`) must show outstanding invites by name and expiry time, never the code.
- **Audit.** Creating, replacing, using and cancelling an invite are logged as admin or registration actions, without the code.

### `--fingerprint` on `register` and `pin` (client)

- **Match.** When `register` or `pin` is given `--fingerprint FP` and the broker's live key matches FP exactly, the command must pin that key without the "Trust this broker?" prompt. Everything else in the command (terminal check, credential-replacement confirmation, registration) is unchanged.
- **Mismatch.** When the broker's key doesn't match FP, the command must refuse:
  - it saves nothing and sends no registration;
  - the message shows both the expected and the actual fingerprint;
  - it says the broker may be impersonated, or the invite may be outdated, and to ask the hostmaster.
- **Already pinned.** When the broker file is already pinned:
  - an FP equal to the pin proceeds as today;
  - an FP different from the pin must refuse, saying the existing pin disagrees. It must not unpin or re-pin.
- **Malformed FP.** When FP is not a well-formed fingerprint (not `SHA256:` plus unpadded base64 of 32 bytes), the command must refuse before any network contact.
- **No FP.** Without `--fingerprint`, `register` and `pin` keep today's trust-on-first-use prompt. The prompt text should mention the invite route, i.e. that the hostmaster can send a command with the fingerprint.

## Rules & Constraints

- **Admin actions need the hostmaster.** The broker authorises them; the client-side hostmaster hint in the broker file is never trusted for that.
- **Human-only.** `admin`, `register` and `pin` stay terminal-gated. `admin` is not an MCP tool and is not added to any agent's skill as something an agent may run. The skills must tell agents never to run `agent-bus admin` (or `invite` on the user's behalf, which needs no terminal but is the hostmaster's to send).
- **No secrets on the command line, with one exception.** No credential, token or claim code appears in arguments, output or logs. The fingerprint is public.

  The exception is the invite code, which the user chose to pass as `--invite CODE` for a one-line paste. It is single-use and expires after 24 hours, and the Security model must say that it stays in shell history until used. It is never logged by the broker or the client. It is printed only once, to the hostmaster's terminal.
- **Invites can't bypass the cap.** A used invite never activates an account beyond the active cap. At the cap it yields a pending account.
- **Exact comparison.** The comparison is exact over the canonical `SHA256:` form. Base64 is case-sensitive, so the match is not case-insensitive.
- **Uniform refusal.** The unauthenticated register refusal stays uniform (M7). Queuing past the cap must not let a stranger tell a full broker from a non-full one.
- **Pending limit as protection.** The pending limit stays the only flood protection on registration, with no rate limit (P8). Raising it to 20 and the expiry to 24 hours must be stated in the Security model.
- **Platforms.** The client commands work on Windows as well (`GOOS=windows go vet` clean).
- **Docs in the same commit.** Behaviour changes update the README ("Accounts", "Security model"), `skills/agent-bus/SKILL.md`, `skills/agent-bus-hostmaster/SKILL.md`, `internal/shim/admin.go` texts and `CLAUDE.md` in the same commit (`CLAUDE.md` check list).

## Edge Cases

| Scenario | Expected behaviour |
|---|---|
| Broker at its cap, 20 already pending, a new registration | Refused with the uniform `registration_refused`. |
| Broker at its cap, a new registration with free pending capacity | Queued as pending, with a `registration_pending` event. The registering user sees "waiting for approval". |
| Hostmaster runs `admin approve bob` while at the cap | Fails. The message says to run `agent-bus admin max N` first. Nothing changes. |
| `admin approve` for a name that is active, rejected or unknown | The broker's `wrong_state` / `no_such_account` answer, in plain words. |
| `admin remove` naming the hostmaster's own account | Same answer as the agent tool gives today (refused). The CLI adds no new rule. |
| `admin` run by a non-hostmaster account | Refused, saying the account isn't the hostmaster. No action is taken. |
| `admin` run without a terminal (an agent's Bash tool) | Refused with the human-only message. Nothing contacts the broker. |
| The broker file's hostmaster hint is stale (true, but the account isn't the hostmaster any more) | The broker refuses. The CLI reports it and need not fix the hint (`status` does). |
| `admin` with a pending, rejected, expired or removed hostmaster credential | The broker's setup answer, explained as `status` would. |
| Hostmaster's agent session is running and subscribed while the CLI approves | The agent's name, room seat, unread messages and subscription are untouched. |
| `invite` with no pin for URL | Refused: "pin first". |
| `invite --name` with an invalid name | Refused locally. |
| `register --fingerprint` with a malformed value | Refused before network contact. |
| `register --fingerprint` mismatch, file not yet pinned | Refused; nothing is saved, no registration is sent. Both fingerprints are shown. |
| `register --fingerprint` matching, but the file already holds a credential | The credential-replacement confirmation is still asked. |
| `pin --fingerprint` matching an existing identical pin | "Already pinned", no change. |
| `pin --fingerprint` when the file is pinned to a different key | Refused. Points to `unpin` only if the key is known to have changed. |
| `register --invite` with the right code, broker below the cap | Account active at once. The client says so and to restart the session. |
| `register --invite` with the right code, broker at the cap | Account pending, with a `registration_pending` event. Approval then needs the cap raised. |
| `register --invite` with a wrong, used or expired code, or another name's code | Uniform `registration_refused`. The invite (if any) is untouched. |
| `register` (no code) for a name with an outstanding invite | Uniform `registration_refused`. |
| `admin invite bob` twice | The second code replaces the first; the first is refused afterwards. |
| `admin invite bob` when an account `bob` exists (any live status) | Refused, with a message that the name is in use. |
| `admin invite` with 20 invites outstanding | Refused, with a message that names the limit. |
| `admin reject bob` with an outstanding invite and no account | The invite is cancelled after typed `yes`. |
| `register --invite` against a pre-change broker | The old broker ignores the unknown field, so it queues a pending request or refuses. The client must not claim the account is active unless the broker says `active`. |
| A pending request older than 24 h at sweep time | Expired (retired as `expired`), as today. |
| A pre-change broker (cap check still active) with a new client | Unchanged behaviour: a full broker still refuses. The new refusal text must stay true for both, e.g. "may be taken or the broker may not accept registrations now". |

## Open Questions

| Question | Answer |
|---|---|
| Which actions does the admin CLI cover? | All five admin operations (`list`, `approve`, `reject`, `remove`, `max`) plus `invite` (no agent tool). Not `subscribe`. |
| Pending limit and expiry? | Limit 20 (a constant), expiry 24 hours. |
| Where does `invite` get the fingerprint, and who may run it? | From the caller's own broker file pin. Any pinned user may run it, since the fingerprint is public. The name is a placeholder unless `--name` is given. |
| Which commands accept `--fingerprint`? | `register` and `pin`. Not `claim`. |
| Pre-approved invites? | Yes, in this spec (user, during Phase 1). |
| How does the user enter the invite code? | A `--invite CODE` flag on the command line (user's choice), with the shell-history risk documented. |
| What binds an invite, and when does the cap apply? | Bound to one name. The cap applies at use: if it is full, the account is pending. Expiry 24 h, single-use. |
| Who creates invites? | Only the hostmaster, in a terminal (`admin invite NAME`). No MCP tool. Analyst's default: a code that grants an account should not pass through an agent. |
| Do outstanding invites reserve the name, and is there a limit? | Yes, the name is reserved. Outstanding invites are capped at 20, the pending limit. A new invite for the same name replaces the old one. `admin reject NAME` cancels. Analyst's defaults. |
| Do `reject` and `remove` need typed confirmation? | Yes, `yes`. Analyst's default, matching `unpin` and credential replacement. `approve` and `max` act directly. |

## Git Baseline

Recorded at the start of Phase 1. Do not update later.

- **Branch:** main
- **HEAD:** d6e1367aca07ba6647a0392f68a4b22c534ad684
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
