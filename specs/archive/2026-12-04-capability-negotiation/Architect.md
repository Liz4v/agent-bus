# Architect: Capability negotiation

> Phase 2 — Design decisions. Approved before coding begins.
> Implementation checklist is in tasks.md.

## Input and scope

- **Input.** The approved input is `specs/archive/2026-12-04-capability-negotiation/Analyst.md` and `Delta.md`, including the semver round of 2026-12-03. Where this file and `Analyst.md` disagree, `Analyst.md` wins, except at C6 and C10's second commit. The user confirmed both on 2026-12-03.
- **Scope classification: Large.** The change touches the wire protocol, the broker, the client, the shim, `status`, the build (`justfile`, `flake.nix`), a new release tool and the docs. Phase 3 needs at least 2 critic rounds.
- **Branch:** `meeting-room` (PR #2), per the Analyst.

## Approach

The design adds no new mechanism beside the existing ones. It extends three authenticated calls the broker already serves and adds one more:

1. **Session open** (`POST /v1/sessions`, account credential). Today the client sends `{}` and the broker never reads the body. The body now carries the client's build `version`. The answer carries the broker's `broker_version`, plus its `features` when the two builds are not the same build. A broker from before this change ignores the body, which is exactly what makes it backward compatible. An old shim sends `{}`, which reads as "no version", so it counts as names-only.
2. **Feature declaration** (`POST /v1/sessions/self/features`, session token). This is new, and it is the second step. The client sends its version and features. The broker answers with its own, or refuses with `426 upgrade_required`, deleting the session in the same transaction.
3. **Sync** (`POST /v1/sync`). Every answer now carries `broker_version`. The shim's mirror already long-polls about every 20 s and right after every reconnect, so a broker restarted under a different build is seen within one sync. No new polling is added.
4. **Account** (`GET /v1/account`, account credential). The answer now carries `broker_version` and `features`, so `agent-bus status` can show them without a new call.

Nothing about versions reaches an unauthenticated caller. `/v1/register` and the plain-text 404 are unchanged, and the broker sets no version header.

On the shim side, the `Session` that already owns the token also owns the negotiated broker view (version and feature set). Room tools check the `rooms` feature before they touch a room route. A code-less 404/405 from a route tagged with a feature becomes a typed "missing feature" error, and it marks the view stale.

The build version comes from a checked-in `VERSION` file plus the commit hash, computed the same way by `just` and by Nix (C9). A small Go tool, run by `just release`, cuts releases (C10).

### Design decisions

**C1 — Feature vocabulary (`internal/protocol/features.go`).**
- The baseline is implicit and has no name. "Names-only" means the 1-to-1 name tools, accounts and the admin tools: everything a broker that accepts an account credential already serves. It is what "no declaration" means on both sides.
- Named features today: `FeatureRooms = "rooms"`. `protocol.Features` is what this build supports, and it is the same list on both sides, because one binary is both broker and shim.
- Requirements today: the broker requires nothing and the shim requires nothing (`protocol.BrokerRequires` and `protocol.ClientRequires` are empty). Tests inject non-empty lists through `broker.Config.RequiredFeatures` and a shim test hook.
- Bounds: `MaxVersionLen = 64`, `MaxFeatures = 32`. A feature name matches `^[a-z][a-z0-9_-]{0,31}$`. A version is either empty or 1–64 bytes in the printable ASCII range `0x21–0x7e`. `ValidVersion`, `ValidFeatures` and `Missing(have, required) []string` live in this file.
- A received feature name that is well-formed but unknown is kept in the set and never acted on, so it is effectively ignored. A malformed name, or more than `MaxFeatures` of them, makes the whole message malformed.

**C2 — Same build (`protocol.SameBuild(a, b string) bool`).** It is true only if `a == b`, `a != ""`, `a != "dev"` and `a` does not end in `dirty`. The suffix check covers this design's `.dirty` and the `-dirty` of `git describe` builds from before the change. No version is ever parsed or ordered. On the same build each side takes the other's features to be its own `protocol.Features`, and no features cross the wire.

**C3 — Session open (`POST /v1/sessions`).**
- Request `CreateSessionRequest{Version string "version,omitempty"}`. The broker decodes it with the usual `MaxBodyBytes` limit, and an empty body reads as `{}`. Today's `s.decode` answers `malformed JSON body` on an empty body (`io.EOF`), so the handler must treat `io.EOF` as `{}`. A version that fails `ValidVersion` gets `400 bad_request`, and no session is created.
- Order in the handler *(critic R1)*: decode and validate the body, then resolve the credential (`SessionAccount`), then the C6 check, then `CreateSession`. The C6 refusal and its `missing` list therefore reach only a caller holding a valid credential of an active account, never an unauthenticated one.
- Response `CreateSessionResponse{SessionToken, Account, BrokerVersion string "broker_version,omitempty", Features []string "features,omitempty"}`. `Features` is set whenever `!SameBuild(client, broker)`, which includes a request with no version: the Analyst says the broker includes its features when "either is `dev` or empty" *(critic R3: an earlier draft set it only when a version was sent)*. An old shim ignores the unknown field, and a client with no version is still served as names-only and expected to send no second step. It is the broker's `protocol.Features`. *(critic R4)* The client never infers "same build" from whether `features` is present (with `omitempty`, Go drops an empty slice, nil or not): it runs its own `SameBuild(client, broker_version)` (C7).
- The broker logs `session opened` with `account` and `client_version`. The version is logged as a slog string attribute, quoted by the handler, and `"none"` stands for an empty one. It never logs the token or the credential, as today.

**C4 — Feature declaration (`POST /v1/sessions/self/features`).**
- It is session-authenticated through the existing `s.auth`. Request `FeaturesRequest{Version, Features}`. A request that fails `ValidVersion` or `ValidFeatures` gets `400 bad_request`.
- If `Missing(req.Features, required)` is not empty, the broker deletes the session through `Store.DeleteSelf` (the same path as `DELETE /v1/sessions/self`, so it releases any name and seat) and then calls `s.tracker.Forget(session)`, as the `deleteSelf` handler does. `Store.DeleteSelf` does not forget liveness by itself, and `Forget` is what keeps `auth`'s deferred `Touch` from re-adding the id *(critic R1)*. It then answers `426 upgrade_required` (written with `protocol.ErrorBody` directly, or through an `Error` that carries `Missing`: today's `writeErr` writes only code and message) with the message "this agent-bus (version "X") lacks features the broker requires: …; upgrade agent-bus on this host and restart the session". The answer also carries the new optional `ErrorDetail.Missing []string "missing,omitempty"`. Deleting the session before the refusal is what keeps a refused session from lingering (Analyst edge case).
- Otherwise it answers `200 FeaturesResponse{BrokerVersion, Features}`. Here `Features` is always the broker's full list, whatever the versions, because the call is also how a stale shim re-learns the broker (C7).
- The broker logs `features declared` with `client_version` and `client_features`, so the hostmaster can see which client builds are still in use.
- The broker does not store the declaration. Declaring informs and never gates any later request (Analyst rule), so there is nothing to keep.

**C5 — Sync and account carry the broker version.** `SyncResponse.BrokerVersion string "broker_version,omitempty"` is set by the `sync` handler, not the store. *(critic R3)* The build fields (version, features, requirements) are read by every handler, so `SetBuild` stores them behind a mutex or an `atomic.Pointer`: tests may change them while a shim's long-poll is in flight, and `-race` must stay clean. `AccountResponse` gains `BrokerVersion string "broker_version,omitempty"` and `Features []string "features,omitempty"`. Both routes are authenticated.
- *(critic R1)* `GET /v1/account` answers any account the credential names, including `pending`, `rejected`, `expired` and `removed` ones (`AccountByCredential`). The Analyst excludes "version information reachable before an account is approved", so the two fields are set **only when the account's status is `active`**. For any other status they are absent.
- *(critic R1)* **A broker built from this change never answers an empty version.** `NewServer` starts with version `dev`, features `protocol.Features` and requirements `protocol.BrokerRequires`. `SetBuild` (and `Run`) replace an empty `Config.Version` with `dev`. Without this, every test broker built with `NewServer` (`internal/shim/session_test.go`, `internal/e2e/e2e_test.go`, `internal/client/client_test.go`, `internal/enroll/enroll_test.go`) would answer no `broker_version`, every new shim would take it for a broker from before this change, and every existing room test would fail. An absent `broker_version` thus keeps meaning exactly "a broker from before this change".

**C6 — A client with no version, when the broker requires features.** The Analyst says a client with no version is accepted as names-only. With today's empty `BrokerRequires` that holds literally. When the broker does require a feature, such a client can never declare it and would never be refused. The design refuses it at session open, with `426 upgrade_required` and `Missing` set to everything required, and no session is created. Today this path never runs, because the list is empty. *(User confirmed 2026-12-03.)*

**C7 — The shim's broker view (`internal/shim/negotiate.go`, used by `Session`).**
- `Session` gains a `broker` struct guarded by `s.mu`. It holds `version`, `features` (a set), `negotiated` (step 2 done, or not needed) and `stale`.
- **Lock rule** *(critic R1)*: `drop`, `DropWithNotice` and `DropAfter401` take `s.reg`, and `sync.Mutex` is not re-entrant. So no code path that holds `s.reg` (inside `Ensure` or `RequireFeature`) may call them. `RequireFeature` records the outcome under the mutex, releases it, and only then drops (a 401 through `DropAfter401`, a 426 through `DropWithNotice`). Inside `Ensure` nothing needs dropping, because the token is stored only after step 2 succeeds.
- The client exposes its build version (`(*client.Client).Version()`), which the `UpgradeError` texts use.
- `Ensure` opens the session with `client.OpenSession`, which sends the build version from `client.Config.Version`:
  - an empty `broker_version` (an old broker) gives names-only, `negotiated = true`, and no step 2;
  - `SameBuild` gives the shim's own `protocol.Features`, `negotiated = true`, and no step 2;
  - otherwise the features come from the answer, and step 2 (`client.DeclareFeatures`) runs at once, still under the registration mutex:
    - *(critic R3)* on success the view's features are the `FeaturesResponse` list, which supersedes the open answer's (C4 always returns the full list);
    - a 426 is an `*UpgradeError{Side: client}`. Ensure returns it, and the token is never stored, because the broker already deleted the session;
    - a transport failure stores the token anyway with `negotiated = false`. The name tools work, since the baseline needs no declaration, and the next feature check retries step 2;
    - *(critic R2)* the other step-2 outcomes: a 401 means the session is already gone, so Ensure returns the error and stores nothing; a code-less 404/405 from the declare route gives names-only with version `""` (as in `RequireFeature`); any other broker error (a 5xx, a 503 `unavailable`, a 400) is handled like a transport failure (token stored, `negotiated = false`);
  - *(critic R2)* a 426 `upgrade_required` from `OpenSession` itself (C6; only a client sending no version can meet it, so not the production shim) also becomes `*UpgradeError{Side: client}`, with `Missing` from the error. The existing 401/403 account mappings stay;
  - after either step, `Missing(features, ClientRequires)` is checked. If something is missing, the shim calls `DeleteSelf` (best effort) and Ensure returns `*UpgradeError{Side: broker}`.
  - *(critic R4)* the token and the broker view are stored in the same `s.mu` critical section, before `onRegister` starts the mirror, so the mirror's first `NoteBrokerVersion` never compares against an empty view.
- `Session.NoteBrokerVersion(v)` is called by the mirror after every successful sync. It sets `stale` when `v` differs from the negotiated version, including a change to or from `""`. It only sets a flag: it never calls `Ensure` or `Drop`. *(critic R3)* It and `NoteSyncFailure` take the loop's token and do nothing unless it is still the current token, because the mirror calls them outside `m.mu`, after a newer session may have replaced the loop's.
- *(D2, user 2026-12-03)* `Session.NoteSyncFailure()` is called by the mirror after every failed sync (a transport error or a broken long-poll; every broker restart causes one). It sets `stale` and a `mustDeclare` flag. Like `NoteBrokerVersion`, it only sets flags. This is how the shim notices a restart before its next feature-dependent call, as the Analyst requires.
- `Session.RequireFeature(ctx, tok, name) error` is the gate. Under the registration mutex, it re-checks that `tok` is still current. If it is not (another call dropped or replaced the session meanwhile), it sends nothing and returns an error matching `client.ErrUnauthorized`, so the callers take their existing "session gone" paths: `withSessionOpt` retries `room_join` on a fresh session, and `roomFail` answers not-in-room; their `DropAfter401` is a no-op for a token that is no longer current *(critic R3)*. If the view is stale or not negotiated, it runs step 2 again. *(D2)* A stale view always declares again: the shortcut "an empty version from the last sync gives names-only without a call" applies only when the stale flag came from `NoteBrokerVersion("")` with no sync failure since. A code-less 404/405 from `POST /v1/sessions/self/features` (`MissingFeatureError` with the declare route's tag) means a broker from before this change: the view becomes names-only with version `""`, and no error reaches the agent from the declaration itself. After any re-declaration it runs the same `Missing(features, ClientRequires)` check as `Ensure` *(critic R2)*: if something is missing, it releases the mutex, calls `DeleteSelf` (best effort), drops the session through `DropWithNotice`, and returns `*UpgradeError{Side: broker}`. Then it returns nil or a `*client.MissingFeatureError{Broker: URL, Feature: name}` with `Status == 0`, meaning "refused locally, no request sent" *(critic R2: one type, the client's; the shim renders the broker version from its view, C8)*. In step 2, a 401 goes through `DropAfter401` as today, and `RequireFeature` then returns that same error unchanged *(critic R2)*, so `errors.Is(err, client.ErrUnauthorized)` and the `session_replaced` code still reach the caller. `withSessionOpt`'s retry rule and `roomFail`'s replaced/not-in-room texts then apply as today. Their second `DropAfter401` is a no-op, because the drop is compare-and-clear. A 426 drops the session through `DropWithNotice` and returns `*UpgradeError{Side: client}`. *(critic R4)* Any other outcome of the re-declaration (a transport failure, a 5xx or 503 `unavailable`, a 400) returns that error unchanged, sends no feature request, leaves the view as it was (`stale`/`mustDeclare`/`negotiated` untouched, so the next gate declares again) and drops nothing; the tool renders it through `brokerErr` like any failed broker call. *(critic R3)* In both drops the notice says only that the broker session ended and the name and seat (if any) were released; the upgrade text is in the returned error, so the tool result does not repeat it. A plain `Drop` would give `dropNotice`'s "expired while this host was disconnected", which is wrong here.
- A dropped session clears the broker view. The next `Ensure` negotiates afresh.
- *(critic R2)* The admin keeper (`admin.go`, `keeper.restore`) treats an `*UpgradeError` from `Ensure` as fatal, like an `*AccountError`. Otherwise it would retry every ≤ 60 s, opening and deleting a broker session each time.

**C8 — "No such route" becomes "missing feature" (`internal/client`).**
- The client's `do`/`send` take the request's feature. Room methods pass `FeatureRooms`, and baseline methods pass `""`. `DeclareFeatures` passes the client-side constant `client.DeclareTag` (for example `"negotiation"`), which is never a member of `protocol.Features` and is never sent on the wire. `RequireFeature` recognises the declare route's 404/405 by it *(critic R2)*. A response of 404 or 405 with no JSON error code gives `*client.MissingFeatureError{Broker, Feature, Status}`. For `""`, the shim words it as "this broker is older than this agent-bus and lacks the name routes".
- *(critic R1)* `FetchAttachment` builds its own request and calls `apiError` directly, outside `send`. It maps the same way, with `FeatureRooms`.
- *(critic R1)* `APIError` gains `Missing []string`, filled from `ErrorDetail.Missing`. A `missing` list that fails `ValidFeatures` is dropped from the error (the code stays `upgrade_required`). It is rendered to the agent, so it is bounded data.
- `MissingFeatureError.Is(target)` does not match `ErrUnauthorized`, so no drop path runs.
- In the shim, `brokerErr`/`roomErr` render it with the broker's version from the session view. Today both are free functions with no session, and they are called from 19 sites in `tools.go`, `room.go` and `admin.go`. They become methods on `*Tools` (or take the `*Session`), and every call site is updated *(critic R1)*. Versions are rendered with Go's `%q` (`strconv.Quote`), here and in C7 and C11, so a `"` inside a received version cannot end the quoted text *(critic R3)*. For example: "The broker at URL (version "X") does not support rooms: ask the hostmaster to upgrade agent-bus. Tell the user. Messaging by name still works." When the view's version is `""`, the text says `(a broker from before capability negotiation)` in place of `(version "X")` *(critic R2)*. Rendering also marks the view stale, so the next gate re-negotiates, **but only for a `MissingFeatureError` that came from a broker answer (`Status` 404/405)**. A local refusal (`Status == 0`, from `RequireFeature`) never marks the view stale. Otherwise every room call on an old broker would send a declaration first, against the Analyst's "refuse the call without reaching the broker" *(critic R2)*. `brokerTooOld` and the `http_404`/`http_405` string checks go away.
- The client checks the bounds of anything it receives: a `broker_version` that fails `ValidVersion`, or `features` that fail `ValidFeatures`, in an open, features, sync or account answer, is a `bad response` error, the same as malformed JSON.

**C9 — Build version (`VERSION`, `justfile`, `flake.nix`).**
- The new repo-root file `VERSION` holds one line, either `X.Y.Z` (a release) or `X.Y.Z+dev` (development after X.Y.Z). Its starting content is `0.0.0+dev`.
- The reported version, computed the same way by both build paths from VERSION, the full HEAD rev cut to 7 hex digits, and a dirty flag (for `just`: any change to a tracked file or any untracked, non-ignored file; for Nix: any change to a tracked file, since a flake never sees untracked files; D1):

  | VERSION | clean | dirty |
  |---|---|---|
  | `0.1.0` | `v0.1.0` | `v0.1.0+<rev7>.dirty` |
  | `0.1.0+dev` | `v0.1.0+dev.<rev7>` | `v0.1.0+dev.<rev7>.dirty` |
  | no git information | `dev` | `dev` |

- `just`: `trim(read("VERSION"))` (`trim` also strips the `\r` of a CRLF checkout on Windows; `read` needs just ≥ 1.39, and `mise.toml` pins 1.59). The rev comes from `git rev-parse HEAD` (OS-specific backticks as today, with `dev` when git fails) and is cut with `replace_regex`. Dirty is a non-empty `git status --porcelain` (untracked, non-ignored files count, because `go build` compiles an untracked `.go` file; D1). The new recipe `just version` prints the string, and `ldflags` uses it.
- Nix: a flake sees only files tracked by git, so `VERSION` must be `git add`ed before any `nix` evaluation, or `readFile` fails *(critic R1)*. `lib.trim (builtins.readFile ./VERSION)`, with `self.rev` (clean) or `self.dirtyRev` (dirty, minus the `-dirty` suffix) cut with `builtins.substring 0 7`. It reports `dev` when neither exists. The flake's `version` attribute and `-X main.version` use the same string.
- A plain `go build` or `go install` keeps `var version = "dev"` in `main.go`.
- `agent-bus version` prints the same `version` that `client.Config.Version` and `broker.Config.Version` receive (`main.go` passes one variable to all three).
- *(critic R4)* `main.go` replaces a stamped `version` that fails `protocol.ValidVersion` (only possible with hand-written `-ldflags`) with `dev` before any use, printing included. Otherwise every session open of such a build would get `400 bad_request`, and a broker built that way would make every client reject its answers as `bad response`.
- *(D1, user 2026-12-03)* `just` counts untracked, non-ignored files as dirty; Nix is unchanged (a flake never sees untracked files, so its build cannot include them). On a truly clean tree both report the same string. The cost is that a dev build in a tree with stray files reports `.dirty`, which only adds a feature exchange. The release tool's check 2 still ignores untracked files (C10).

**C10 — Release tool (`tools/release`, `just release VERSION`).**
- It is a Go `package main` under `tools/release`, not shipped and not cross-built. The recipe line is `go run ./tools/release {{v}}`, valid in `sh` and PowerShell. It shells out to `git` with `exec.Command` and no shell.
- The checks run in order, and nothing is written before all of them pass:
  1. the argument matches `^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`, so `1.2`, `v1.2.3-rc1` and `1.2.3+x` are refused;
  2. the working tree has no tracked changes (`git status --porcelain --untracked-files=no` is empty);
  3. the tag `vX.Y.Z` does not exist;
  4. the version is greater than every existing tag that matches the strict `vX.Y.Z` form, compared numerically per field, and anything is accepted when no such tag exists.
- Writes:
  - (a) write `X.Y.Z\n` to `VERSION`, commit it as `release: vX.Y.Z`, and create the annotated tag `vX.Y.Z` (message `agent-bus vX.Y.Z`) on that commit;
  - (b) write `X.Y.Z+dev\n`, commit it as `chore: open X.Y.Z+dev`. This second commit is what keeps every later commit reporting a non-release version (C9). The Analyst says "in a commit"; this adds one more commit after the tagged one. *(User confirmed 2026-12-03.)*
- On a failure after the checks, the tool deletes the tag if it made one and runs `git reset --hard <start HEAD>`. This is safe because check 2 proved there was no tracked change to lose, and untracked files are untouched. It then exits non-zero with the failed step.
- It never pushes. On success it prints the push command for the human: `git push origin <branch> vX.Y.Z`, or `git push origin vX.Y.Z` with a note that the commits are on no branch when HEAD is detached *(critic R3)*.
- The tests skip (`t.Skip`) when no `git` is on `PATH`. They run against throwaway repos in `t.TempDir()`, with `GIT_CONFIG_GLOBAL` and `GIT_CONFIG_SYSTEM` pointed at an empty file and author and committer set through the environment, so neither the user's signing setup nor their hooks interfere.

**C11 — `agent-bus status`.** After the account lines, and **only for an `active` account** (C5; for other statuses the broker sends neither field, and the lines are omitted), it prints:
- `  broker:     version "X"`, or `unknown (a broker from before capability negotiation)` when the field is absent;
- `  features:   names, rooms`, where `names` stands for the implicit baseline, or `names only` for an old broker;
- `  this host:  agent-bus "Y"`, the local build version, which serves the README's "same version" pre-meeting check.

`enroll.Env` gains `Version`, set in `main.go`.

**C12 — Docs (same commit as the code, per CLAUDE.md).**
- `skills/agent-bus/SKILL.md`: replace the "A tool saying the broker is older than this agent-bus" bullet (line 45). The room tools refuse with "broker does not support rooms", meaning tell the user and keep using names. It also covers what `upgrade_required` means and which side must be upgraded.
- The hostmaster skill: the broker logs the client versions, and how to read them before upgrading.
- README:
  - "agent workflow";
  - "Security model": versions and features only on authenticated routes, bounded, handled as data;
  - the pre-meeting checklist: compare the versions in `agent-bus status`;
  - *(critic R1)* "Upgrading to rooms" (it says a new shim on an older broker reports that the broker lacks rooms, and that old shims "have no room tools") and step 3 of "Upgrading to name addressing" (the too-old messages). Reword them for negotiation: a broker from before this change counts as names-only even when it was built with rooms, so upgrade the broker first;
  - a new "Releasing" section: `just release X.Y.Z`, the two commits, push by hand, and that a branch from a release tag must first set `VERSION` to `X.Y.Z+dev`.
- `CLAUDE.md`: `just version`, `just release`, and negotiation in the Architecture section.

## API Contract

| Method | Route | Request body | Response | Auth required |
|--------|-------|-------------|----------|---------------|
| POST | `/v1/sessions` | `{"version"?: string}`; an empty body counts as `{}` | `201 {"session_token","account","broker_version"?,"features"?: [..]}`. `features` is present when the two are not the same build, which is always the case when no version was sent (critic R3). Errors: `400 bad_request` (bad version); `426 upgrade_required` + `missing` (no version while the broker requires features, C6); the existing account errors | account credential |
| POST | `/v1/sessions/self/features` | `{"version": string, "features": [string]}` | `200 {"broker_version","features": [..]}`. Errors: `400 bad_request`; `426 upgrade_required` + `missing`, after which the session is gone; `401` | session token |
| POST | `/v1/sync` | unchanged | adds `"broker_version"?` | session token |
| GET | `/v1/account` | none | adds `"broker_version"?`, `"features"?: [..]`, both only for an `active` account (C5) | account credential |
| any | unknown route | — | unchanged: Go's plain-text 404/405. The client maps it to `MissingFeatureError` | — |

Error body: `{"error":{"code","message","missing"?: [string]}}`. `missing` is set only with `upgrade_required` from negotiation.

## Rollback *(critic R2)*

The wire change is additive, so binaries can be reverted in any order:
- An old broker ignores the open body and answers no `broker_version`. New shims then count it as names-only, and the room tools refuse until the broker is upgraded again.
- An old shim on a new broker sends no version and is served names-only, as today.
- `VERSION`, the `justfile` formula, `flake.nix` and `tools/release` revert together in one commit. A tag already cut by `just release` stays and is harmless. Delete it by hand only if it was never pushed.

## Data Model Changes

No schema changes and no migration. The broker keeps no record of a client's version or features: they are logged, not stored (C4).

## Files to Create

| File | Purpose |
|------|---------|
| `VERSION` | the current version record (`0.0.0+dev`) |
| `internal/protocol/features.go` | feature names, bounds, `SameBuild`, `ValidVersion`, `ValidFeatures`, `Missing` (C1, C2) |
| `internal/protocol/features_test.go` | table tests for the above |
| `internal/broker/server_negotiate.go` | `createSession` (moved out of `server.go` and extended) and the `features` handler (C3, C4, C6) |
| `internal/broker/server_negotiate_test.go` | broker tests for open, declare, refusal, logging, sync and account fields |
| `internal/client/negotiate.go` | `OpenSession`, `DeclareFeatures`, `MissingFeatureError`, response bound checks (C8) |
| `internal/client/negotiate_test.go` | client tests |
| `internal/shim/negotiate.go` | broker view, `RequireFeature`, `NoteBrokerVersion`, `UpgradeError` and its texts (C7) |
| `internal/shim/negotiate_test.go` | shim tests, including a stub "old broker" |
| `internal/e2e/negotiate_test.go` | real broker + shims: same build, mismatch, refusal, broker restart with a new version |
| `tools/release/main.go` | the release tool (C10) |
| `tools/release/main_test.go` | its tests against throwaway repos |

## Files to Modify

| File | Change |
|------|--------|
| `internal/protocol/protocol.go` | the new request/response fields, `FeaturesRequest`/`FeaturesResponse`, `SyncResponse.BrokerVersion`, `ErrorDetail.Missing` |
| `internal/protocol/accounts.go` | `AccountResponse.BrokerVersion`, `Features` |
| `internal/broker/server.go` | `Config.Version`, `Config.RequiredFeatures`; the `Server` build fields and `SetBuild`; the new route; the sync handler sets `BrokerVersion`; `createSession` removed (moved); `Run` plumbs the build fields |
| `internal/broker/server_accounts.go` | the `account` answer carries the version and features |
| `internal/client/client.go` | `Config.Version`; `do`/`send` take a feature tag and map a code-less 404/405; `CreateSession` becomes a wrapper over `OpenSession`; the sync and account bound checks |
| `internal/client/rooms.go` | the room methods pass `FeatureRooms` |
| `internal/client/accounts.go` | *(critic R4)* its `do` calls (`Register`, `AccountStatus`, the admin methods) pass the baseline tag `""` |
| `internal/shim/session.go` | `Ensure` negotiates; a drop clears the view |
| `internal/shim/mirror.go` | calls `sess.NoteBrokerVersion` after each successful sync and `sess.NoteSyncFailure` after each failed one (D2) |
| `internal/shim/tools.go` | `brokerErr` renders `MissingFeatureError` and `UpgradeError`; `brokerTooOld` removed; `CheckSetup` unchanged (main.go sets `Version` on the `client.Config` it returns) |
| `internal/shim/admin.go` | its `brokerErr` call sites follow the method change (C8) |
| `internal/shim/room.go` | the `rooms` gate in all six room tools; `roomErr` uses the new rendering |
| `internal/enroll/enroll.go` | `Env.Version`; `Status` prints the broker version, features and the local version |
| `cmd/agent-bus/main.go` | one `version` passed to `broker.Config`, `client.Config` (shim: set `cfg.Version = version` on the config `shim.CheckSetup` returns, before `client.New`) and `enroll.Env` |
| `internal/e2e/e2e_test.go` | the harness gains a broker version, `RequiredFeatures`, a captured broker log, a per-shim client version, and a "restart" that swaps the inner handler for a new `Server` on the same store and drops the open connections (step 20) |
| `justfile` | the VERSION-based `version`, the `version` and `release` recipes |
| `flake.nix` | the same version formula |
| existing tests that match the old "older than this agent-bus" texts (`internal/shim/*_test.go`, `internal/e2e/rooms_test.go`) | updated to the new wording |
| `skills/agent-bus/SKILL.md`, `skills/agent-bus-hostmaster/SKILL.md`, `README.md`, `CLAUDE.md` | C12 |

## Dependencies Between Steps

- The protocol (steps 1–3) comes before everything that compiles against it.
- Broker steps 4–7 depend on the protocol. Step 4 creates `server_negotiate.go` and removes `createSession` from `server.go`, and step 5 then wires `server.go`.
- Client steps 8–10 depend on the protocol. They are independent of the broker at compile time, but their tests use a real broker through `testutil`, so step 10 comes after step 5.
- Shim steps 11–16 depend on the client (`OpenSession`, `DeclareFeatures`, `MissingFeatureError`).
- CLI steps 17–19 depend on the client (account fields) and on the broker `Config` (main.go).
- E2E step 20 depends on the broker, shim and CLI steps.
- Build and release steps 21–25 are independent of the Go code, except that step 21's `just version` output is what main.go's `-X main.version` receives.
- Docs steps 26–29 come after the behaviour they describe (shim texts, status output, release flow).
- Step 30 (verification) is last.

## Parallelisation Opportunities

- The build/release track (21–25) is fully independent of the Go protocol/broker/client/shim track (1–20) and can run in parallel. It only shares `justfile` within itself: steps 21 and 25 both edit `justfile`, so they run in order *(critic R3: an earlier draft said 21 and 23)*.
- Within the Go track, broker 4–7 and client 8–9 are parallel after step 3. File locks: `server.go` (steps 4, 5) and `client.go` (steps 8, 9) are each edited in order.
- The four doc files (26–29) are independent of each other.
- `internal/shim/tools.go` and `room.go` (steps 14, 15) are separate files but share the rendering helpers. Run them in order.

## Risks & Open Questions

1. **C6 deviates from the Analyst's literal wording** (refuse a client with no version only when the broker requires features). Today the outcome is the same. *Decided: the user confirmed it.*
2. **C10's second commit** (`X.Y.Z+dev`) goes beyond "in a commit". Without it, every commit after a release reports the release version, which breaks C2's guarantee. *Decided: the user confirmed it.*
3. **Hotfix branches from a release tag** keep `VERSION = X.Y.Z` until someone bumps it, so such builds report `vX.Y.Z` and falsely match the release. The fix is documented in README "Releasing", but nothing enforces it (Nix can't see tags, so no build-time check is possible). *Decided: documenting it is enough, and there is no CI check.*
4. **Stale detection.** *Decided (D2, user 2026-12-03, critic R1):* a failed sync also marks the view stale, and the next feature gate always declares again (C7). This closes the window between a broker restart and the next successful sync. The cost is one extra request after a network blip, and only for feature-dependent calls. C8 still covers a downgrade met mid-call.
5. **Step 2 failing on transport** leaves `negotiated = false` with a live token (C7). The names keep working. The first room call retries the declaration. Check that no path treats a never-declared session as "rooms missing" without retrying.
6. **426** is used without an `Upgrade` header. Go's client accepts it, and the code (`upgrade_required`) is what callers switch on. The existing removed-channel answers stay `410`.
7. **`dev` vs `dev`** in tests always mismatches, so every test session makes two calls to open. That is intended (C2), but it changes the request counts some existing broker or shim tests may assert. Check them in step 16.
8. **The Nix/just parity of C9** can only be shown on a host with Nix. This host is NixOS, so step 30 compares `nix build` with `just version`. Per the user's CLAUDE.md, `nix` needs explicit authorization if it is not already available.
9. **Cutting `v0.1.0`** is a human act after this lands. The release tool's tests never touch the real repo, and nobody runs `just release` against this repo during implementation or evaluation.

## Architect Checklist

- [x] Approach fits existing project patterns (authenticated JSON routes, `s.auth`, `Store.DeleteSelf`, the mirror's sync loop, `Session` owning the token state, the `justfile` sh/PowerShell rule)
- [x] API contract defined before any code
- [x] Schema changes identified (none)
- [x] Auth and ownership checks included in plan (versions only on authenticated routes; declaration is session-scoped; refusal deletes only the caller's own session)
- [x] No step requires modifying multiple unrelated files
- [x] Parallelisation opportunities and file locks declared
- [x] Notification/event needs considered for mutations affecting live state (a refusal deletes through `DeleteSelf`, which already tells partners and room members; no new event kinds)
