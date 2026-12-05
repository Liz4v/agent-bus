# Architect: Onboarding (P3 + P4)

> Phase 2: design decisions. Approved before coding begins.
> The implementation checklist is in tasks.md.

## Approach

There are four parts, and each one extends an existing path instead of adding a new pattern.

1. **Registration rules, in the broker.** `Store.Register` (`internal/broker/accounts.go`) loses its active-cap check (step 6 of the current sequence). It gains two things:
   - an invite branch;
   - a reservation check: a name with an outstanding invite is treated like a taken name.

   `PendingLimit` becomes 20 and `PendingExpiry` 24h (`internal/protocol/accounts.go`). The refusal stays the uniform `registration_refused`; only the logged reason distinguishes the cases.

2. **Invites as a broker resource.** They live in a new `invites` table, added by migration 5.
   - **Create.** `POST /v1/admin/invite` creates an invite, or replaces the one for that name, and returns the code once. The broker keeps only `secret.Hash(code)`, as for credentials.
   - **Use.** A registration that carries `invite` consumes the invite in the same transaction that inserts the account. The account is `active` if the active count is below the cap, otherwise `pending` with `notifyAdmins`.
   - **Limit.** An invite at the cap ignores the pending limit, because invites have their own limit (`InviteLimit = 20`).
   - **Cancel.** `Store.Reject` falls back to cancelling an invite when no account has that name.
   - **List.** `Store.ListAccounts` adds the outstanding invites.
   - **Expire.** The sweeper deletes expired invites next to `ExpirePending`. Expired rows are also ignored at use time, so a missed sweep never revives one.

3. **Credential-authenticated admin calls**, for the terminal CLI. The admin routes today need a session token (`adminAuth` → `s.auth` → `SessionByToken`). Opening a session from the CLI would show up in the tracker and the sweeper, and it would risk interfering with the hostmaster's agent, so the CLI doesn't open one. Instead, a new wrapper `adminAuthAny` accepts either form of bearer:
   - it first resolves the bearer as a session token;
   - when no session matches, it resolves the bearer as an account credential (`AccountByCredential`). That account must be `active` and the hostmaster, otherwise the answer is 403 `forbidden`, or the credential's own status error.

   The CLI leaves no session, no tracker entry and no subscription behind, which meets the Analyst rule "must not change any name, room seat, unread message or admin subscription".

   This grants no new privilege, because the credential can already open a hostmaster session. `adminAuthAny` guards list, approve, reject, remove, max-accounts and invite. `subscribe` keeps the session-only `adminAuth`, since a credential has no session to subscribe. The `actor` in the audit log is the account name either way.

   A session token is tried first, so a session token keeps exactly today's behaviour, including the `session_replaced` answer.

4. **Client commands** in `internal/enroll`, keeping the `Env` style with injected I/O:
   - **`admin.go`** (new) holds `Env.Admin*` flows. They share these steps:
     1. `requireTTY("admin")`;
     2. load the broker file (pinned, with a credential);
     3. build a pinned `client.Client` with the credential;
     4. call `AccountStatus`, which must return `active` and `hostmaster`, otherwise refuse with the status sentence, and must list the `invites` feature, otherwise refuse with "this broker is too old for `agent-bus admin`; upgrade the broker first";
     5. call the admin method, passing the credential as the bearer.

     `reject` and `remove` ask for `yes` first, through the existing `confirm`.
   - **`invite.go`** (new) holds `Env.Invite`. It reads the pin from the broker file, makes no network call and needs no TTY, and prints the line.
   - **`enroll.go`**: `Pin` and `register` gain an optional expected fingerprint. `register` gains an optional invite code. The refusal text and the TOFU prompt text change.
   - **`cmd/agent-bus/main.go`** dispatches `admin <action>` and `invite`, adds the `--fingerprint` and `--invite` flags, and updates the usage text.

   **Feature flag.** The new feature name `invites` (`protocol.FeatureInvites`, added to `protocol.Features`) is how the admin CLI tells a new broker from an old one: a credential bearer on an old broker's admin route gets 401. It covers credential admin, invites and the new register rules. No requirement list changes, so nothing is refused for lacking it.

   A shim never needs `invites`. `admin_list_accounts` just shows the invites when the broker sends them, and an old broker sends none.

## API Contract

| Method | Route | Request body | Response | Auth required |
|---|---|---|---|---|
| POST | `/v1/register` | `{name, claim_code?, invite?}` | 201 `{credential, name, status, hostmaster}` with status `active` (invite below the cap, or claim) or `pending`. Refusal: 403 `registration_refused` (uniform). | none |
| POST | `/v1/admin/invite` (new) | `{name}` | 200 `{name, code, expires_at}`. Errors: 400 `bad_request` (invalid name), 409 `wrong_state` ("an account named X exists"), 409 `invite_limit` (20 outstanding, not counting the one being replaced). | hostmaster session token **or** hostmaster credential |
| GET | `/v1/admin/accounts` | — | adds `invites: [{name, created_at, expires_at}]` and `invite_limit` to today's body; `pending_limit` is now 20 | session or credential |
| POST | `/v1/admin/approve` | unchanged | unchanged | session or credential |
| POST | `/v1/admin/reject` | `{name}` | **200** `{name, status}`, where status is `rejected` (a pending account) or `invite_cancelled` (an outstanding invite, no account). It was 204 with no body. Errors as today, plus `no_such_account` when neither exists. | session or credential |
| POST | `/v1/admin/remove` | unchanged | unchanged | session or credential |
| POST | `/v1/admin/max-accounts` | unchanged | unchanged | session or credential |
| POST | `/v1/admin/subscribe` | unchanged | unchanged | session only |
| GET | `/v1/account` | — | `features` now includes `invites` (active accounts only, as today) | credential |

There are new error codes and statuses in `internal/protocol/accounts.go`: `CodeInviteLimit = "invite_limit"` and `InviteCancelled = "invite_cancelled"`. `RejectResponse` reuses the `{name, status}` shape of `ApproveResponse`.

**Old clients.** Before this change, `client.Reject` passes `nil` for the output, so an old shim ignores the new 200 body. This is confirmed: `client.send` accepts any 2xx with a body and skips decoding when `out == nil` (`internal/client/client.go:165-174`). No fallback is needed.

**New clients on old brokers** (critic round 2). An old broker answers `/v1/admin/reject` with 204 and no body. `client.send` lets an empty 204 through but still decodes into a non-nil `out`, which fails on an empty body, so a new shim's `admin_reject` would report a failure after the reject happened. `client.send` therefore skips decoding on 204, and `Reject` fills in `{name, rejected}` when the broker sent no body (tasks.md step 12).

**Old brokers.** They don't reject unknown JSON fields (no `DisallowUnknownFields`), so on an old broker `invite` is ignored and the registration takes the old path. The client reports whatever `status` the broker returns.

## Data Model Changes

**Migration 5**, which only adds:

```sql
CREATE TABLE invites (
  name_key   TEXT PRIMARY KEY,      -- protocol.NameKey(name)
  name       TEXT NOT NULL,         -- as given by the hostmaster
  code_hash  BLOB NOT NULL,         -- secret.Hash(code)
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
);
```

**Migration code.** `Store.migrate` is restructured to run each step conditionally (`v < 4` → schemaV4, `v < 5` → schemaV5) and then to set `PRAGMA user_version = 5`. Today it returns early at `v >= 4`, which would skip migration 5.

Accounts, sessions and messages are untouched.

**Rollback.** An old binary on a v5 database sees `user_version = 5 ≥ 4` and returns early, so it runs and ignores the `invites` table. Outstanding invites then reserve nothing and their codes do nothing (the old broker ignores the `invite` field), and the old broker refuses registrations at the cap again. Rollback is safe. If the new binary comes back, a name registered during the rollback may have both an account and a leftover invite: `register` with the code gets "name taken" (the name check comes first), `admin reject` acts on the account, and the invite lapses at its expiry. Nothing breaks.

## Files to Create

| File | Purpose |
|---|---|
| `internal/enroll/admin.go` | `Env.AdminList/AdminApprove/AdminReject/AdminRemove/AdminMax/AdminInvite`, the TTY-gated hostmaster CLI flows |
| `internal/enroll/admin_test.go` | Tests for every admin flow and refusal path, against `testutil` TLS servers or a real broker |
| `internal/enroll/invite.go` | `Env.Invite`: a plain fingerprint invite line, offline |
| `internal/enroll/invite_test.go` | Tests for `Invite` |
| `internal/broker/invites.go` | Store methods: `CreateInvite`, `tx.inviteFor(nameKey)`, `tx.expireInvites`, `ExpireInvites`, `tx.cancelInvite` |
| `internal/broker/invites_test.go` | Store-level invite tests |
| `internal/e2e/onboarding_test.go` | End to end: admin CLI (credential) invite → register with invite → active; at the cap → pending and the event reaches a subscribed hostmaster shim; the hostmaster shim's name and subscription are unchanged by CLI calls |

## Files to Modify

| File | Change |
|---|---|
| `internal/protocol/accounts.go` | `PendingLimit = 20`, `PendingExpiry = 24h`, new `InviteLimit = 20` and `InviteExpiry = 24h`; `RegisterRequest.Invite`; `InviteRequest` (an alias of `AdminNameRequest`) and `InviteResponse`; `InviteInfo`; `ListAccountsResponse.Invites` and `InviteLimit`; `RejectResponse`; `CodeInviteLimit`; `InviteCancelled` |
| `internal/protocol/features.go` | `FeatureInvites = "invites"`; `Features = {rooms, invites}` |
| `internal/identity/identity.go` | `ValidFingerprint(s) bool`: the `SHA256:` prefix plus unpadded standard base64 that decodes to 32 bytes |
| `internal/broker/store.go` | `schemaV5` and the restructured `migrate` |
| `internal/broker/accounts.go` | `Register`: drop the cap check; add the reservation check and the invite branch (it takes an `invite` argument). `Reject`: cancel an invite when there is no account. `ListAccounts`: add invites. `AccountByCredential` is reused by `adminAuthAny` |
| `internal/broker/sweeper.go` | `Sweep` calls `store.ExpireInvites` next to `ExpirePending` |
| `internal/broker/server_accounts.go` | `adminAuthAny`; `adminInvite` handler; `register` passes `req.Invite`; `adminReject` returns `RejectResponse`; audit `invite`, `invite_replace`, `invite_cancel` |
| `internal/broker/server.go` | Route `POST /v1/admin/invite`; switch the five admin routes to `adminAuthAny` |
| `internal/client/accounts.go` | `Register(ctx, name, claimCode, invite)`; `CreateInvite`; `Reject` returns `RejectResponse` (a 204 from an old broker becomes `{name, rejected}`) |
| `internal/client/client.go` | `send` skips JSON decoding on a 204, so a method with a non-nil `out` accepts an old broker's empty 204 |
| `internal/shim/admin.go` | `admin_list_accounts` text lists the invites (name and expiry, never a code) and the invite limit; `admin_reject` text covers `invite_cancelled`; the description texts give limit 20 and expiry 24h; they mention that a request can arrive while the broker is full |
| `internal/enroll/enroll.go` | `Pin(ctx, url, expectFP)`; `Register(ctx, url, name, expectFP, invite)`; `pinFlow` with an exact-match branch; the refusal text; the TOFU prompt mentions the invite; the success text for an `active` non-hostmaster account |
| `cmd/agent-bus/main.go` | `admin` (actions `list`, `approve`, `reject`, `remove`, `max`, `invite`) and `invite` dispatch, with flags accepted before or after the positional NAME/N; `--fingerprint` (pin, register) and `--invite` (register); usage text |
| Tests: `internal/protocol/*_test.go`, `internal/identity/identity_test.go`, `internal/broker/{accounts,store,sweeper,server_accounts}_test.go`, `internal/client/client_test.go`, `internal/shim/admin` tests, `internal/enroll/enroll_test.go`, `cmd/agent-bus/main_test.go` | Cover the changes above; update hard-coded 5 or 2h expectations |
| `README.md` | "Accounts", the cap and pending text (lines ~97–105), "Security model": uniform refusal, the pending cap of 20 and expiry of 24h, TOFU with `--fingerprint`, invite codes (bearer, hash only, shell history, single-use, 24h), credential-authenticated admin, the `admin` CLI as human-only |
| `skills/agent-bus/SKILL.md` | "Accounts": never run `agent-bus admin` or `invite`; a refused `register` no longer implies a full broker |
| `skills/agent-bus-hostmaster/SKILL.md` | Limits 20 and 24h; requests may arrive while the broker is full (approve fails with `account_limit` until the cap is raised); invites appear in the list; `admin_reject` cancels an invite; the human can use `agent-bus admin …` and `admin invite` in a terminal, and the agent never runs them |
| `CLAUDE.md` | Commands (`agent-bus admin`, `invite`) and the architecture paragraph (`invites` table, `adminAuthAny`, the `invites` feature) |

## Dependencies Between Steps

- Protocol (steps 1–2) and identity (step 3) come first; everything else uses them.
- Migration 5 (step 4) comes before the invite store code (step 5).
- The store (steps 5–7) comes before the server (steps 9–10), which comes before the client (step 12).
- The client (step 12) comes before the shim (step 14) and enroll (steps 16–20).
- Enroll comes before `cmd` (step 22), which comes before e2e (step 24).
- The docs (steps 25–28) come after the behaviour is final. The final verification (step 29) comes last.

## Parallelisation Opportunities

- Steps 1–3 are independent files, so they can run in parallel. (Step 2 also touches `features_test.go`.)
- After step 12, the shim (steps 14–15) and enroll (steps 16–21) can run in parallel.
- The docs steps (25–28) are separate files and can run in parallel with each other.
- **File locks:**
  - `internal/broker/accounts.go`: steps 6 and 7.
  - `internal/broker/server_accounts.go`: steps 6 and 7 (caller updates), and 9.
  - `internal/broker/server.go`: step 10.
  - `internal/shim/admin.go`: step 12 (caller update) and step 14.
  - Signature changes reach test files in other packages (critic round 2): step 6 edits `internal/shim/{admin,session,wake}_test.go`, `internal/client/client_test.go` and `internal/e2e/e2e_test.go`; step 12 edits `internal/client/{accounts,tls}_test.go`, `internal/shim/admin_test.go` and `internal/e2e/e2e_test.go`; steps 16 and 17 edit `cmd/agent-bus/main.go` (caller update) and `internal/enroll/enroll_test.go`. Steps 15, 18, 22 and 24 come after them. These steps validate with `go vet ./...`, which compiles the tests.
  - `internal/client/client.go`: step 12.
  - `internal/enroll/enroll.go`: step 12 (caller update), then steps 16 and 17, then step 19 (the package doc comment). Do these in sequence.
  - `internal/enroll/enroll_test.go`: steps 16 and 17 (caller updates), then 18.
  - `cmd/agent-bus/main.go`: steps 16 and 17 (caller updates), then 22.

## Risks & Open Questions

- **Credential-auth fallback.** It runs a second hash lookup for any unknown bearer on the admin routes. It must not change the `session_replaced` answer for a replaced session token (`writeErr` checks `IsReplaced` first), and it must never answer differently for "unknown token" and "not hostmaster" in a way that leaks more than today's 401/403. A non-hostmaster credential gets 403 `forbidden`, as a non-hostmaster session does.
- **Timing side channel.** Invite codes are compared as SHA-256 hashes (step 6 compares the stored hash with `secret.Hash(invite)`), as credentials are; a timing difference on a hash comparison reveals nothing usable about the 256-bit code.
- **Reservation vs `claim`.** If the name in a claim has an outstanding invite, the claim is refused as taken, the same as a taken name. That is acceptable: the hostmaster issued the invite. Critic round 1 confirmed the check sits on the shared path (after "name taken", before the claim branch) and fixed one gap: a claim clears its `invite` before the check, so a claim carrying the matching code is refused too (tasks.md step 6).
- **Uniform refusal text.** The broker's own `ErrRegistrationRefused` message says "the broker may be full". Step 6 rewrites it to match the client text of step 17.
- **Invite codes in `ps`.** Besides shell history, `--invite CODE` is visible in the process list while `register` runs. Documented in the Security model (step 25), not mitigated, as for shell history.
- **Old shims and the 200 reject body:** resolved, see the API contract note.
- **`FeatureInvites`.** It changes `protocol.Features`, and therefore the declared features in negotiation tests and the `status` output. Tests that compare the feature lists exactly must be updated.
- **Hard-coded limits in tests.** Tests that assume a broker at its cap refuses registration (`accounts_test.go`, `server_accounts_test.go`, `enroll_test.go`) must be rewritten, not deleted: they now assert queuing.
- **Shell history.** The invite code stays in shell history until used (the user's choice). This is documented, not mitigated.
- **The CLI's view of hostmaster status** comes from `AccountStatus` (credential). The broker decides again on every admin call, so a stale check only costs a confusing message, never a privilege.

## Decisions (user, 2026-12-04)

- **Admin auth:** the CLI uses the hostmaster credential directly (`adminAuthAny`), with no CLI session.
- **Invite at the cap:** it gets a pending account outside the pending limit. Invites have their own limit of 20, so up to 40 requests can be pending.
- **Delivery:** the work goes on the feature branch `onboarding` and is opened as a PR for the user to merge.
- **Plan:** approved. Next: sdd-critic, at least 2 rounds.

## Architect Checklist

- [x] Approach fits existing project patterns (store transaction methods, `Env` flows, migrations, the features list)
- [x] API contract defined before any code
- [x] Schema changes identified (migration 5, additive)
- [x] Auth and ownership checks included (hostmaster via session or credential; invite bound to its name)
- [x] No step requires modifying multiple unrelated files
- [x] Parallelisation opportunities and file locks declared
- [x] Notification needs considered (`registration_pending` for a pending account that came from an invite at the cap and for registrations past the cap; none for an active invite use)
