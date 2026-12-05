# Tasks: Onboarding (P3 + P4)

> Phase 2 output: the implementation checklist.
> Each step is atomic: one file, or one file plus its own test file.
> Dependencies and parallelisation opportunities are documented in Architect.md.

### Layer: Protocol and identity

- [ ] **Step 1: Protocol account constants and types.** Edit `internal/protocol/accounts.go`:
  - `PendingLimit = 20`, `PendingExpiry = 24 * time.Hour`;
  - new `InviteLimit = 20`, `InviteExpiry = 24 * time.Hour`;
  - `RegisterRequest.Invite string \`json:"invite,omitempty"\``;
  - `type InviteRequest = AdminNameRequest` (the broker reads it with `decodeName`, step 9), `InviteResponse{Name, Code, ExpiresAt int64}`;
  - `InviteInfo{Name, CreatedAt, ExpiresAt}`;
  - `ListAccountsResponse.Invites []InviteInfo` (always non-nil from the broker) and `.InviteLimit int`;
  - `RejectResponse{Name, Status}`;
  - `CodeInviteLimit = "invite_limit"`, `InviteCancelled = "invite_cancelled"`.

  Add a test in `internal/protocol/protocol_test.go` that the JSON round trip of `RegisterRequest` omits an empty `invite`.

  Validation: `go test ./internal/protocol`.
- [ ] **Step 2: Feature name.** Edit `internal/protocol/features.go`: `FeatureInvites = "invites"`, `Features = []string{FeatureRooms, FeatureInvites}`. Update `features_test.go`. Other exact-list expectations outside `internal/protocol` (critic round 2 found them; the grep `FeatureRooms}` matches none of them) belong to later steps:
  - `internal/broker/server_negotiate_test.go` around lines 39 and 89 (`len(r.Features) != 1`): step 11;
  - `internal/enroll/enroll_test.go` around line 393 (`"features:   names, rooms"`): step 18;
  - `internal/e2e/negotiate_test.go` around line 42 (`"client_features=[rooms]"`, the shim declares `protocol.Features`): step 24.

  Re-grep with `grep -rn 'rooms\]\|names, rooms\|len(.*Features) != 1' internal cmd` before closing those steps.

  Validation: `go test ./internal/protocol`.
- [ ] **Step 3: Fingerprint validation.** Add `ValidFingerprint(s string) bool` to `internal/identity/identity.go`: the `FingerprintPrefix` plus `base64.RawStdEncoding.Strict()` that decodes to exactly 32 bytes (strict, so a non-canonical last character is "malformed", not a confusing "mismatch"). Test it in `identity_test.go`:
  - it accepts a real `FingerprintSPKI` output;
  - it rejects a missing prefix, padding, a wrong length, a non-base64 character, a lowercase prefix and a non-canonical last character.

  Validation: `go test ./internal/identity`.

### Layer: Broker store

- [ ] **Step 4: Migration 5.** In `internal/broker/store.go`:
  - add `schemaV5`, which creates the `invites` table exactly as in Architect.md;
  - restructure `migrate`: return early only at `v >= 5`, run `schemaV4` only when `v < 4`, run `schemaV5` when `v < 5`, then set `user_version = 5`.

  In `store_test.go`:
  - a fresh DB ends at version 5 with the `invites` table;
  - a DB created at version 4 (build one with the v4 schema) migrates to 5 and keeps its data;
  - reopening a v5 DB is a no-op.

  Update the existing assertions that expect `user_version` 4 after a migration or a fresh open: `store_test.go` (around lines 121, 578, 749, 792) and `rooms_test.go` (around line 702). The "after a failed migration, want 1/2" assertions stay as they are.

  Validation: `go test -race -run 'Migrat|Store' ./internal/broker`.
- [ ] **Step 5: Invite store methods.** Create `internal/broker/invites.go`:
  - `(s *Store) CreateInvite(ctx, name) (resp protocol.InviteResponse, replaced bool, err error)` (`replaced` is true when an unexpired invite for that name key was overwritten, for the audit line):
    - an invalid name → `ErrBadRequest`-style 400;
    - run `tx.expirePending()` first in the same transaction (as `Register`, `Approve`, `Reject` and `ListAccounts` do), so a pending request past its 24 h that the sweeper hasn't reached yet doesn't block the invite as "name in use" (critic round 3);
    - an existing account row with that name key, in any status in `accounts` → `errWrongState("an account named X exists")`;
    - count the unexpired invites other than this name key; at or above `InviteLimit` → a new 409 `invite_limit` error, declared next to `ErrAccountLimit`;
    - otherwise upsert (`INSERT … ON CONFLICT(name_key) DO UPDATE`) with a `secret.NewToken()` code, store `secret.Hash`, and return the code once.
  - `(tx *Tx) inviteFor(key string) (name string, codeHash []byte, ok bool, err error)`: unexpired only (`expires_at > tx.now`). `name` is the stored name, which `Reject` returns as canonical (step 7).
  - `(tx *Tx) deleteInvite(key)`.
  - `(tx *Tx) expireInvites()` and `(s *Store) ExpireInvites(ctx)`: delete rows with `expires_at <= now`.
  - `(tx *Tx) listInvites() ([]protocol.InviteInfo, error)`: unexpired, by name.

  Validation: `go build ./internal/broker`.
- [ ] **Step 6: Register rules.** In `internal/broker/accounts.go`, `Store.Register` gains an `invite string` parameter. Update its caller in `server_accounts.go` in this step with `req.Invite`, and every test caller with `""`. The test callers are in several packages, not only `internal/broker` (critic round 2): `internal/broker/{accounts,claim,control,server,sweeper}_test.go`, `internal/shim/{admin,session,wake}_test.go`, `internal/client/client_test.go` (`tb.store.Register`) and `internal/e2e/e2e_test.go` (`h.store.Register`). Re-grep `grep -rn 'store\.Register(\|s\.Register(' --include=*_test.go internal`.
  - After the "name taken" check:
    - if `tx.inviteFor(key)` finds an invite and `invite == ""` → `refuse("name reserved by an invite")`;
    - if `invite != ""` and (there is no invite, or `!bytes.Equal(secret.Hash(invite), hash)`) → `refuse("bad invite")`.
    - A claim (`claimMode != ""`) goes through the same reservation check. For a claim, clear `invite` to `""` **before** these two checks, so a claim on a reserved name is always refused as reserved, even when it also carries that name's code. (Otherwise a claim with a matching code would pass the reservation check, create the hostmaster and leave the invite behind, so an account and an invite would exist for one name.)
  - **Invite branch** (a valid invite, not a claim):
    - delete the invite;
    - count active vs `maxAccounts`;
    - below the cap: insert as `active` with `decided_at = now`;
    - otherwise insert as `pending` and call `notifyAdmins`.

    The pending limit is not checked in this branch. Log `registration via invite`, with the account and the status.
  - **Non-invite branch:** keep the pending-limit check and delete the active-cap check (the old "6. active cap" block). Renumber the comments.
  - **Log after commit.** Today the non-claim path always logs `registration pending` after the transaction. Make it log the real outcome: `registration via invite` (with `account` and `status`) for the invite branch, `registration pending` otherwise. Never log the code.
  - **Refusal message.** `ErrRegistrationRefused`'s message (top of `accounts.go`) says "the broker may be full", which is no longer a reason. Change it to wording that names no specific cause as fact, matching the client text of step 17, e.g. "registration refused: the name may be taken or reserved, or the broker may not accept registrations right now; try another name or ask the hostmaster".
  - Update the doc comment of `Register` (pending, active via invite, hostmaster via claim).

  Validation: `go vet ./...` (it compiles the test files of every package, which `go build` does not).
- [ ] **Step 7: Reject and list.** In `internal/broker/accounts.go`:
  - `Store.Reject` returns `(canonical, status string, err error)`. When `tx.accountByName` returns `ErrNoSuchAccount` and `tx.inviteFor(key)` finds an invite, delete it and return status `InviteCancelled`, with the invite's stored name as canonical. Otherwise return `AccountRejected` as today.
  - `ListAccounts` fills `Invites` (non-nil) and `InviteLimit`.
  - Update the callers in `server_accounts.go` (`adminReject`) and the test callers in `internal/broker/accounts_test.go` (about six `e.s.Reject` calls) minimally, so the build passes; step 9 finalises the response.

  Validation: `go vet ./...`.
- [ ] **Step 8: Sweeper.** In `internal/broker/sweeper.go`, call `sw.store.ExpireInvites(ctx)` after `ExpirePending`, independently, appending its own error to `errs`. A failure of one doesn't skip the other.

  Validation: `go build ./internal/broker`.

### Layer: Broker server

- [ ] **Step 9: Admin auth and handlers.** In `internal/broker/server_accounts.go`:
  - **`adminAuthAny(h adminHandler)`:**
    - if there is no bearer → `ErrUnauthorized`;
    - if `SessionByToken` succeeds → behave as `adminAuth` does today (touch the tracker, `SessionIdentity`, hostmaster check);
    - if it fails with exactly `ErrUnauthorized` (`SessionByToken` already returns `ErrSessionReplaced` for a replaced token, which is written as today) → `AccountByCredential`. A credential that is found but not `active` → that status's error (`statusErr`, as `/v1/account` maps it). Active but not the hostmaster → `ErrForbidden`. Otherwise call `h(w, r, 0, name)`.
    - if `AccountByCredential` returns `ErrBadCredential` (neither lookup matched) → write `ErrUnauthorized`, today's answer on these routes, not `ErrBadCredential` ("unknown credential"), so a shim whose session ended sees exactly the same 401 as before.
    - Any other error → `writeErr`.
  - **`adminInvite`:**
    - read and validate the name with the existing `decodeName` (400 `bad_request`), then `store.CreateInvite`. `decodeName` reads the body itself (as `AdminNameRequest`, the same `{name}` shape), so do **not** decode `InviteRequest` first: a second decode of the consumed body fails with 400 "malformed JSON body" (critic round 3). `protocol.InviteRequest` is an alias of `AdminNameRequest` (step 1);
    - `audit("invite", name, actor)`, or `audit("invite_replace", name, actor)` when `replaced`;
    - 200 with `InviteResponse`.
  - **`adminReject`:** 200 `RejectResponse`, audited `reject` or `invite_cancel`.
  - **`adminSubscribe`:** stays on the session-only `adminAuth`.

  Validation: `go build ./internal/broker`.
- [ ] **Step 10: Routes.** In `internal/broker/server.go`:
  - add `POST /v1/admin/invite` → `adminAuthAny(adminInvite)`;
  - switch list, approve, reject, remove and max-accounts to `adminAuthAny`.

  Validation: `go build ./...`.
- [ ] **Step 11: Broker tests.** Update and add tests in `internal/broker/accounts_test.go`, `invites_test.go` (new), `sweeper_test.go`, `server_accounts_test.go`, `server_negotiate_test.go` (the feature lists):
  - **Rewrite, don't delete,** the tests that assert a refusal at the active cap: `TestCapAtRegistrationAndApproval` (both register-at-cap asserts), `TestDefaultCapIsFive` (the 6th registration now queues; approving it fails with `account_limit`), and the "Active cap" half of `TestIdenticalRefusalsAndLoggedReasons` (it must now assert queuing).
  - **Uniform refusal:** extend `TestIdenticalRefusalsAndLoggedReasons` with the new reasons ("name reserved by an invite", "bad invite": wrong code, another name's code, expired, used) and assert every refusal has the same status, code and message, and that no code appears in the log.
  - **Register:**
    - at the cap → pending, and the event goes to a subscribed session;
    - pending at 20 → refused;
    - a pending request expires at 24h and not at 23h59m.
  - **Invites:**
    - create (code returned, only a hash stored: `SELECT code_hash` ≠ code);
    - replace (the old code is refused, the new one works);
    - for an existing account → `wrong_state`;
    - an invalid name → 400;
    - the 21st outstanding invite → `invite_limit`, while replacing at 20 is allowed;
    - expired ones are ignored and swept.
  - **Register with an invite:**
    - below the cap → active, the invite is gone, no `registration_pending` event is sent, and the log says `registration via invite`;
    - at the cap → pending plus an event, ignoring the pending limit;
    - a wrong code, another name's code, expired or used → `registration_refused` and the invite is intact;
    - no code for a reserved name → refused;
    - a claim on a reserved name → refused, also when the claim carries that name's code (the invite stays intact).
  - **Reject:** cancels the invite (`invite_cancelled`); `no_such_account` when neither exists.
  - **List:** includes invites and never a code (marshal the response and assert the code string is absent).
  - **`adminAuthAny`:**
    - a hostmaster credential works on all five routes plus invite;
    - a non-hostmaster credential → 403;
    - a pending hostmaster-less credential → its status error;
    - an unknown bearer → 401;
    - a replaced session token → `session_replaced`;
    - a credential on `/v1/admin/subscribe` → 401;
    - a credential call creates no session row and no tracker entry.
  - **Audit log lines** for invite, invite_replace, invite_cancel and reject, with no code in the log.

  Validation: `go test -race -cover ./internal/broker`. Coverage of `invites.go` must be at least 80%.

### Layer: Client

- [ ] **Step 12: Client methods.** Edit `internal/client/accounts.go`:
  - `Register(ctx, name, claimCode, invite string)`;
  - `CreateInvite(ctx, bearer, name) (protocol.InviteResponse, error)`;
  - `Reject(ctx, bearer, name) (protocol.RejectResponse, error)`.

  Rename the `token` parameter to `bearer` in the admin methods, with a doc comment that it is a hostmaster session token or credential. (`client.send` with a nil `out` already accepts a 200 with a body; see Architect.md, *Old clients*.)

  **New client, old broker (critic round 2).** An old broker answers `/v1/admin/reject` with 204 and no body. `client.send` (`internal/client/client.go:165-174`) lets an empty 204 through but then runs `json.Unmarshal` on the empty body whenever `out != nil`, which fails with "bad response". A new shim's `admin_reject` against an old broker would then report a failure after the broker rejected the account. Fix it in `internal/client/client.go`: `send` skips decoding when the status is 204. `Reject` fills in `Name = name` and `Status = protocol.AccountRejected` when the decoded `Status` is empty (a 204 from an old broker).

  Update the existing callers only as far as the build needs: pass `""` and ignore the new return. They are `internal/shim/admin.go` (`Reject`), `internal/enroll/enroll.go` (`Register`), and the test callers `internal/client/{accounts,tls}_test.go`, `internal/shim/admin_test.go` (`anon.Register`) and `internal/e2e/e2e_test.go` (`h.client("").Register`, five calls).

  Validation: `go vet ./...`.
- [ ] **Step 13: Client tests.** In `internal/client/client_test.go`:
  - `Register` sends `invite` only when non-empty;
  - `CreateInvite` decodes the response;
  - `Reject` decodes `{name, status}`;
  - an `invite_limit` error surfaces as `*APIError` with that code;
  - `Reject` against a server that answers 204 with no body (an old broker) succeeds with `{name, rejected}`; any other 2xx with an empty body is still an error.

  Validation: `go test -race ./internal/client`.

### Layer: Shim

- [ ] **Step 14: Admin tool texts.** In `internal/shim/admin.go`:
  - **`admin_list_accounts`:** after the accounts, list the outstanding invites ("invite for NAME, expires <RFC3339>"), with every name escaped as account names are today. Add "X of InviteLimit invites outstanding" when the broker sent `invite_limit > 0`.
  - **Pending wording.** Accounts made by an invite at the cap count as pending but are outside the pending limit, so `pending` can exceed `pending_limit` (up to 40). Today's "%d of %d pending requests allowed" would then read "22 of 20 allowed". Reword it so it stays true, e.g. "%d pending requests (new registrations without an invite are refused once %d are pending)".
  - **`admin_reject`:** for `invite_cancelled`, say "cancelled the invite for NAME".
  - **Descriptions:**
    - pending limit 20, expiry 24h;
    - a request may arrive while the broker is full, and approving then fails with `account_limit` until the cap is raised;
    - `admin_reject` also cancels an outstanding invite.

  Validation: `go build ./internal/shim`.
- [ ] **Step 15: Shim tests.** Update the admin tests (`internal/shim/*admin*_test.go`, or wherever `admin_list_accounts` is tested): the list shows invites and no code, the reject text for a cancelled invite, the exact feature lists if asserted, and the list text with `pending` above `pending_limit` (no "22 of 20").

  Validation: `go test -race ./internal/shim`.

### Layer: Enroll (CLI flows)

- [ ] **Step 16: `--fingerprint` in enroll.** In `internal/enroll/enroll.go`:
  - **`pinFlow(ctx, f, expect string)`:** when `expect != ""`:
    - it must be `identity.ValidFingerprint`, otherwise an error before any probe;
    - if `f.Fingerprint != ""` and differs from `expect` → an error that shows both, says the existing pin disagrees, and points to `agent-bus unpin --broker URL` only if the broker's key is known to have changed (Analyst edge case), with no change;
    - otherwise probe; on a mismatch → an error that shows both values, saves nothing, and says the broker may be impersonated or the invite outdated, ask the hostmaster;
    - on a match → set it without the prompt and print "Fingerprint matches the invite."
  - **`Pin(ctx, url, expect)`:** apply the same checks. An already-pinned file whose pin equals `expect` → "already pinned".
  - **TOFU prompt:** add the line "Or ask the hostmaster for an invite command: it carries the fingerprint and checks it for you." for `register` and `pin` only, not for `claim`: the person claiming is the hostmaster (pass the command name, or a flag, to `pinFlow`; critic round 3).
  - Update the `Pin` caller in `cmd/agent-bus/main.go` with `""` so the build passes (step 22 wires the flag), and the `Pin` callers in `enroll_test.go` the same way.

  Validation: `go vet ./...`.
- [ ] **Step 17: Register with invite and new texts.** In `internal/enroll/enroll.go`:
  - `Register(ctx, url, name, expect, invite)`. `Claim` passes `""` for both.
  - Validate `expect` before any network call (it is already covered by `pinFlow` ordering; make sure it comes before `CheckWritable` or right after it, with no network call before it).
  - Pass `invite` to `client.Register`.
  - **Refusal text:** "refused: the name may be taken or reserved, the invite may be wrong, used or expired, or the broker may not accept registrations right now; try another name or ask the hostmaster".
  - **Success:** a non-hostmaster `active` → "Registered NAME on URL; the account is active. Restart …". The `pending` text is unchanged.
  - Update the `Register` caller in `cmd/agent-bus/main.go` and the callers in `enroll_test.go` with `""` so the build passes.

  Validation: `go vet ./...`.
- [ ] **Step 18: Enroll tests.** In `internal/enroll/enroll_test.go`:
  - **Fingerprint:**
    - a match pins with no prompt;
    - a mismatch → an error, the file is unchanged, and no register request reaches the server;
    - malformed → an error, no probe call;
    - already pinned and different → an error;
    - already pinned and equal → proceeds.
  - **`pin --fingerprint`:** matching, mismatching, and already pinned and equal.
  - **Invite and refusal texts:** an invite code reaches the server, the active text, the new refusal text.
  - **TOFU prompt** includes the invite line for `register` and `pin`, and not for `claim`.
  - **Rewrite** any test that asserted "broker may be full" (around line 197).
  - **Status features:** the `status` test around line 393 expects `"features:   names, rooms"`; it becomes `names, rooms, invites`.

  Validation: `go test -race ./internal/enroll`.
- [ ] **Step 19: Admin flows.** Create `internal/enroll/admin.go`. Also update the package doc comment at the top of `enroll.go` ("pin, unpin, register and claim, plus the read-only status") to name `admin` and `invite`.
  - **Shared `adminClient(ctx, url)`**, in this order:
    1. `requireTTY("admin")`;
    2. `brokerfile.Load`: missing → "not set up" (the `Status` wording); no pin or no credential → the matching sentence;
    3. `newClient` with the pin and credential;
    4. `AccountStatus`:
       - a 401 → the same sentence as `Status`;
       - status not active → the status sentence;
       - not the hostmaster → "the account X is not the hostmaster of URL";
       - `invites` missing from `Features` (when `BrokerVersion` is empty or the list lacks it) → "the broker at URL is too old for `agent-bus admin`: upgrade the broker first".
  - **Flows:**
    - **`AdminList`:** print the accounts (name, status, hostmaster, created, the expiry for pending ones), then the invites (name, expiry), then "active A of MAX, pending P (limit PL without an invite), invites I of IL". P can exceed PL (see step 14).
    - **`AdminApprove(name)`:**
      - success → "Approved NAME.";
      - `account_limit` → "the broker is at its limit of MAX active accounts: raise it with `agent-bus admin max N --broker URL`, then approve again" (MAX from a list call or omitted);
      - `wrong_state` / `no_such_account` → the broker's message, prefixed with a short sentence.
    - **`AdminReject(name)`:** `confirm("Reject the request (or cancel the invite) for NAME?")`, then call; print "Rejected NAME." or "Cancelled the invite for NAME."
    - **`AdminRemove(name)`:** `confirm("Remove the account NAME and end its sessions? This cannot be undone.")`, then "Removed NAME."
    - **`AdminMax(n)`:** "The limit is now N active accounts (A active)."
    - **`AdminInvite(name)`:**
      1. validate the name locally;
      2. call `CreateInvite`;
      3. print the note (send privately; works once, until <expires_at RFC3339 local time>; grants an account without approval, or a pending request if the broker is full);
      4. then print the single command line: `agent-bus register --broker URL --fingerprint <pin> --name NAME --invite CODE`.

      `invite_limit` → "20 invites are outstanding: cancel one with `agent-bus admin reject NAME --broker URL` or wait for one to expire." `wrong_state` → "the name NAME is already used by an account (active or pending); pick another name." `bad_request` cannot normally happen after local validation; show the broker's message.

  Validation: `go build ./internal/enroll`.
- [ ] **Step 20: Plain invite.** Create `internal/enroll/invite.go`: `Env.Invite(url, name string)`. It needs no TTY and makes no network call.
  - Normalise the URL, then load the broker file. Missing, or with no pin → "URL is not pinned here: run `agent-bus pin --broker URL` first".
  - A non-empty name that fails `ValidName` → an error.
  - Print a short note ("send this to the new user; their request then waits for the hostmaster's approval"; any pinned user may run `invite`, so the note must not assume the caller is the hostmaster), then the line `agent-bus register --broker URL --fingerprint <pin> --name <NAME or literal NAME>`.

  Validation: `go build ./internal/enroll`.
- [ ] **Step 21: Admin and invite tests.** Create `internal/enroll/admin_test.go` and `invite_test.go`, against a real broker (`broker.NewServer` on a `testutil` TLS listener, as `enroll_test.go` or the e2e tests do).
  - **`adminClient` refusals:** no TTY (and no request reaches the server), no file, no pin, no credential, not the hostmaster, pending, old broker (a test server whose `/v1/account` omits `invites`).
  - **Each flow's success output.**
  - **Approve:** `account_limit` gives the max hint.
  - **Reject and remove:** a declined `yes` changes nothing.
  - **Invite:**
    - its output parses into a command whose `--fingerprint` equals the pin and whose `--invite` registers successfully;
    - `invite_limit` text.
  - **Plain `Invite`:** with and without a name, unpinned, an invalid name; output contains no credential.

  Validation: `go test -race -cover ./internal/enroll`, with `admin.go` and `invite.go` at least 80%.

### Layer: Command line

- [ ] **Step 22: Dispatch.** In `cmd/agent-bus/main.go`:
  - **`admin`:** add `case "admin"` → `runAdmin(ctx, args[1:], …)`:
    - first arg: the action (`list|approve|reject|remove|max|invite`);
    - flags: `--broker` (env `AGENT_BUS_URL`);
    - positional NAME for approve, reject, remove and invite, and N for max (an integer);
    - **flags before or after the positional.** Go's `flag` stops at the first non-flag argument, so `admin approve bob --broker URL` would leave `--broker URL` unparsed. Every hint this spec prints puts the flag after the positional (`agent-bus admin max N --broker URL`, `admin reject NAME --broker URL`). Parse flags, take the one positional, then parse the remaining arguments again with the same `FlagSet`; anything left over is a usage error;
    - usage errors → exit 2.
  - **`invite`:** add `case "invite"` with `--broker` and `--name` (optional).
  - **`register`:** add `--fingerprint` and `--invite`. **`pin`:** add `--fingerprint`. **`claim`:** neither.
  - **Usage text:** list `admin` and `invite` as human-only.

  Validation: `go build ./... && GOOS=windows go vet ./...`.
- [ ] **Step 23: CLI tests.** In `cmd/agent-bus/main_test.go`:
  - `admin` with no action, an unknown action, a missing NAME, a non-integer N, an extra positional → exit 2 with usage;
  - `admin approve bob --broker URL` and `admin approve --broker URL bob` both reach the flow (through a non-TTY stdin: the human-only error, exit 1, and not "no broker URL");
  - `invite` without `--broker` → exit 2;
  - `register --fingerprint` is passed through (via a non-TTY stdin: the human-only error, exit 1, proves the dispatch);
  - the usage text lists `admin` and `invite`.

  Validation: `go test -race ./cmd/agent-bus`.

### Layer: End to end

- [ ] **Step 24: Onboarding e2e.** Create `internal/e2e/onboarding_test.go`. Run a real broker, a claimed hostmaster (broker file), and a hostmaster shim session that holds a name and is subscribed.
  1. **Invite below the cap.** `AdminInvite` through `enroll.Env` with a fake TTY → parse the code → `Register` with `--fingerprint` and `--invite` for a second config dir → `active`. That account can open a session and send to the hostmaster's name.
  2. **Invite at the cap.** Fill to the cap → an invite plus register → `pending`. The hostmaster shim gets `registration_pending`, then `AdminMax`, then `AdminApprove` → active.
  3. **Plain registration at the cap** → pending, with the event.
  4. **The hostmaster session is untouched.** After all CLI calls, the shim still holds its name, is subscribed, and the broker's session count for the hostmaster is unchanged.

  Also update `internal/e2e/negotiate_test.go` around line 42: the shim now declares `client_features=[rooms invites]` (see step 2).

  Validation: `go test -race ./internal/e2e`.

### Layer: Docs

- [ ] **Step 25: README.**
  - **Commands table and "Accounts"** (around lines 14, 97–105):
    - `admin` and `invite` as human-only commands;
    - the `--fingerprint` and `--invite` flags;
    - a pending request expires after 24 hours, at most 20 can be pending;
    - a registration at the account limit waits as pending;
    - invites: bound to a name, single-use, 24 h, and they skip approval unless the broker is full.
  - **Uniform refusal** (line 104): it covers a taken or reserved name, an invalid name, too many pending requests, a wrong or used invite, a wrong claim code. It no longer covers "a full broker".
  - **"Security model":**
    - registration answers (line 321): drop "a full broker" from the list of refusals; the pending cap of 20, invites capped at 20; invite codes, like credentials and claim codes, carry at least 100 bits of entropy;
    - TOFU (line 322): `--fingerprint` gives an exact-match check when the hostmaster sends the command;
    - human-only setup (line 323): add `admin`;
    - a new bullet **Invites**: the code is a bearer secret for one name, stored only as a hash, single-use, expires in 24 h, stays in the user's shell history until used and is visible in the process list (`ps`) to other local users while `register` runs, is printed once to the hostmaster's terminal, and can't exceed the account limit;
    - **"Hostmaster"** bullet (line ~319): it says "Admin routes require a hostmaster session"; it becomes a hostmaster session or the hostmaster credential (no session, used by `agent-bus admin`), with `subscribe` session-only;
    - **"Audit trail"** bullet: add invite, invite replace, invite cancel and registration via invite (never the code).
  - **"The agent workflow"** (line ~177): "the agent must not run `pin`, `unpin`, `register` or `claim` itself" gains `admin` and `invite`.
  - **"The hostmaster"** paragraph (line ~203): a request can arrive while the broker is full (approving then fails with `account_limit` until the limit is raised); `admin_list_accounts` also shows outstanding invites (never a code); `admin_reject` also cancels an invite; the human can do the same from a terminal with `agent-bus admin …` and create invites with `agent-bus admin invite NAME`, which the agent never runs.
  - **"Versions and capabilities"** (line ~175): "Today the only named feature is `rooms`" becomes `rooms` and `invites` (what `invites` covers: credential admin, invites, the new register rules; the admin CLI refuses a broker without it).

  Validation: `grep -n "full broker\|at most 5 can be pending\|capped at 5\|2 hours\|only named feature is\|require a hostmaster session" README.md` returns nothing. (A bare "at most 5" also matches the unrelated attachment limit on line ~48.)
- [ ] **Step 26: User skill.** In `skills/agent-bus/SKILL.md`:
  - **"Accounts":** add `admin` and `invite` to the commands the agent never runs. An agent shown an invite command must not run it; the human runs it in a terminal. Both places list those commands today: the "Setup is human-only" bullet (line ~43) and the never-do list (line ~75).
  - Drop or adjust any "the broker may be full" sentence.

  Validation: `grep -n "admin\|invite\|full" skills/agent-bus/SKILL.md` matches the new text.
- [ ] **Step 27: Hostmaster skill.** In `skills/agent-bus-hostmaster/SKILL.md`:
  - limits 20 pending and 24 h expiry;
  - requests can arrive while the broker is full, and approving then fails with `account_limit` until the cap is raised (`admin_set_max_accounts`, only on the human's instruction);
  - invites appear in `admin_list_accounts`, and `admin_reject` cancels one (also in the tool table, line ~16: "Rejects ONE pending request, or cancels ONE outstanding invite");
  - the human can do all of this in a terminal with `agent-bus admin …` and create invites with `agent-bus admin invite NAME`. The agent never runs these and never asks for an invite code. Add `admin` and `invite` to rule 5's list of commands the agent never runs (line ~29);
  - "Unattended hostmasters" (line ~45): "it expires after 2 hours" becomes 24 hours;
  - "Versions and upgrades" (line ~55): `agent-bus admin` refuses a broker without the `invites` feature ("upgrade the broker first"), another reason to upgrade the broker first.

  Validation: `grep -n "2 hours\|at most 5" skills/agent-bus-hostmaster/SKILL.md` returns nothing.
- [ ] **Step 28: CLAUDE.md.**
  - **Commands:** a line for `agent-bus admin …` and `invite` (human-only).
  - **Architecture, broker:**
    - the `invites` table (migration 5) and `invites.go`; the hash list ("Stores only SHA-256 hashes of session tokens and account credentials") gains invite codes, and the sweeper list gains invite expiry;
    - `adminAuthAny` (session or hostmaster credential; `subscribe` is session-only);
    - registration past the cap queues;
    - the `invites` feature name.
  - **Architecture, identity/enroll:** `admin.go`, `invite.go`, `--fingerprint`.
  - **Check list:** add "invite limits and expiry in `internal/protocol/accounts.go` vs both skills and the README".

  Validation: `grep -n "invite" CLAUDE.md`.

### Layer: Verification

- [ ] **Step 29: Full verification.** Run:
  - `gofmt -l .` (empty);
  - `go vet ./...`;
  - `GOOS=windows go vet ./...`;
  - `just test`;
  - `go test -race ./internal/e2e`.

  Then re-read both `SKILL.md` files and the README sections named in `CLAUDE.md` against the final code: tool texts, limits, codes and human-only commands. Record the coverage of `internal/broker`, `internal/enroll` and `internal/client` in status.json `notes`.

  Validation: every command exits 0.
