# Tasks: Capability negotiation

> Phase 2 output — implementation checklist.
> Each step is atomic: one file created, one migration, one component.
> Dependencies and parallelisation opportunities are documented in Architect.md.
> Design references (C1–C12) point to Architect.md.
> Never run `just release` against this repository: the release tool is only exercised by its own tests (Risk 9).

### Layer: Protocol
- [x] Step 1: Create `internal/protocol/features.go` (C1, C2):
  - `FeatureRooms`, `Features`, `BrokerRequires`, `ClientRequires` (both empty);
  - `MaxVersionLen`, `MaxFeatures`, the feature pattern;
  - `ValidVersion`, `ValidFeatures`, `SameBuild`, `Missing`.

  Done: `go build ./...`.
- [x] Step 2: Create `internal/protocol/features_test.go`:
  - `SameBuild`: equal release strings true; `dev`/`dev`, `""`/`""`, `x.dirty`/`x.dirty`, `abc-dirty`/`abc-dirty` and different strings false;
  - `ValidVersion`: empty, 64 bytes, a space, a control byte, 65 bytes;
  - `ValidFeatures`: count and pattern limits;
  - `Missing`: order and duplicates.

  Done: `go test -race ./internal/protocol`.
- [x] Step 3: Modify `internal/protocol/protocol.go` and `accounts.go` with the wire fields of the API Contract: `CreateSessionRequest.Version`, `CreateSessionResponse.BrokerVersion/Features`, `FeaturesRequest`, `FeaturesResponse`, `SyncResponse.BrokerVersion`, `ErrorDetail.Missing`, `AccountResponse.BrokerVersion/Features`. Done: `go build ./...` and `go test ./internal/protocol`.

### Layer: Broker
- [x] Step 4: Create `internal/broker/server_negotiate.go` and move `createSession` there from `server.go` (C3, C6):
  - decode the body (an empty body, `io.EOF`, reads as `{}`);
  - validate the version, then resolve the credential, then the C6 check (C3 order: `missing` never reaches an unauthenticated caller);
  - answer with `broker_version` and `features` whenever `!SameBuild` (a request with no version included, critic R3);
  - apply the C6 refusal;
  - log `session opened`;
  - add the `features` handler (C4): validate, run the required check, `DeleteSelf` + `tracker.Forget` + 426 with `missing` (written with `ErrorBody` directly, since `writeErr` drops `missing`), log `features declared`, answer with the full list.

  Done: `go build ./...`.
- [x] Step 5: Modify `internal/broker/server.go`:
  - `Config.Version` and `Config.RequiredFeatures`;
  - the `Server` build fields and `SetBuild`. `NewServer` defaults to version `dev`, `protocol.Features` and `protocol.BrokerRequires`, and an empty version given to `SetBuild`/`Run` becomes `dev`. A new broker never answers an empty `broker_version` (C5);
  - register `POST /v1/sessions/self/features` with `s.auth`;
  - the `sync` handler sets `BrokerVersion`;
  - `Run` calls `SetBuild`;
  - `SetBuild` is safe while requests run (mutex or `atomic.Pointer`, critic R3), so a test may change the build of a live test broker under `-race`.

  Done: `go build ./... && go test -race ./internal/broker` (existing tests green).
- [x] Step 6: Modify `internal/broker/server_accounts.go`: the `account` answer carries `BrokerVersion` and `Features` **only when the account is `active`** (C5). Done: `go test -race ./internal/broker`.
- [x] Step 7: Create `internal/broker/server_negotiate_test.go`, covering:
  - an open with `{}`, an empty body and no version (`broker_version` and the full `features` list, critic R3; no second step needed);
  - a same-build open (no `features`);
  - a mismatch, `dev`/`dev` and a dirty/dirty open (`features` present);
  - a bad version at open (400, no session row);
  - a declaration answered with the full list, and an unknown feature ignored;
  - malformed features (400);
  - a required feature missing (426, `missing` set, session gone, its name released);
  - C6 with a non-empty `RequiredFeatures`;
  - sync and account carry `broker_version`, and a `NewServer` with no `SetBuild` answers `dev`;
  - account for a `pending` account carries neither `broker_version` nor `features`;
  - after a 426 refusal the tracker has forgotten the session (`Get` is zero after the request returns);
  - `/v1/register` and an unknown route carry nothing about versions;
  - log capture shows `client_version` and `client_features` and never the token.

  Done: `go test -race ./internal/broker`.

### Layer: Client
- [x] Step 8: Create `internal/client/negotiate.go` (C8):
  - `OpenSession(ctx) (protocol.CreateSessionResponse, error)`, which sends `Config.Version`;
  - `DeclareFeatures(ctx, token, req)`;
  - `MissingFeatureError` (`Error`, and `Is` never matching `ErrUnauthorized`; `Status == 0` means a local refusal, C7);
  - the `DeclareTag` constant that `DeclareFeatures` passes as its feature tag (never in `protocol.Features`, C8);
  - `(*Client).Version()`;
  - `checkBuild(version, features) error` for response bounds.

  *(critic R4)* The feature-tag parameter of `do`/`send` arrives in step 9. Until then `OpenSession` and `DeclareFeatures` call today's `do`; step 9 adds their tags (`""` and `DeclareTag`).

  Done: `go build ./...`.
- [x] Step 9: Modify `internal/client/client.go`:
  - `Config.Version`;
  - `do`/`send` take a feature tag, and a code-less 404/405 becomes `MissingFeatureError`;
  - `APIError.Missing`, parsed from `ErrorDetail.Missing` and dropped when it fails `ValidFeatures`;
  - `CreateSession` wraps `OpenSession`;
  - `Sync` and `AccountStatus` check bounds through `checkBuild`.

  Then modify `internal/client/accounts.go` so its `do` calls pass `""` *(critic R4: it calls `do` seven times and would not compile otherwise)*, and `internal/client/rooms.go` so every room method passes `protocol.FeatureRooms`, including `FetchAttachment`, whose own error path (it calls `apiError` outside `send`) maps a code-less 404/405 the same way. Done: `go build ./... && go test -race ./internal/client` (existing tests green; adjust only the `http_404` assertions in `client_test.go` and `rooms_test.go`, and the direct `c.do` call in `client_test.go`'s `TestUnknownRouteAndRemovedRouteCodes`).
- [x] Step 10: Create `internal/client/negotiate_test.go`, covering:
  - `OpenSession` against a real broker (`testutil`), same build and mismatched;
  - `DeclareFeatures` 200 and 426 (`APIError.Code == upgrade_required`, `Missing` readable);
  - a stub server answering plain 404/405 on a room route (`MissingFeatureError{Feature: "rooms"}`), on `FetchAttachment`, and on a baseline route (`Feature: ""`);
  - a 426 with a malformed `missing` list (dropped, code kept);
  - an oversized `broker_version` or bad `features` in an open, sync or account answer (`bad response`).

  Done: `go test -race ./internal/client`.

### Layer: Shim
- [x] Step 11: Create `internal/shim/negotiate.go` (C7):
  - the broker view struct;
  - `UpgradeError{Side, ClientVersion, BrokerVersion, Missing}`, with texts for both sides, for example: client "This agent-bus (version "Y") is too old for the broker at URL (version "X"), which requires: …. Tell the user: a person must upgrade agent-bus on this host and restart the session." and broker "The broker at URL (version "X") lacks …, which this agent-bus (version "Y") requires. Tell the user: the hostmaster must upgrade the broker.";
  - `negotiateLocked`;
  - `NoteBrokerVersion(token, v)`, and `NoteSyncFailure(token)` (D2: sets stale and forces the next gate to declare); both ignore a token that is not the current one (critic R3);
  - when `tok` is no longer current, `RequireFeature` sends nothing and returns an error matching `client.ErrUnauthorized` (critic R3);
  - the two drops in `RequireFeature` (step-2 426, client-required feature missing) use `DropWithNotice` with a notice that says only that the broker session ended and the name and seat were released, never a plain `Drop` (critic R3);
  - versions in every text are rendered with `%q` (critic R3);
  - on any other re-declaration failure (transport, 5xx, 503, 400) `RequireFeature` returns the error unchanged, keeps the view's flags so the next gate declares again, and drops nothing (critic R4);
  - `RequireFeature`, which never calls `drop`/`DropWithNotice`/`DropAfter401` while holding `s.reg` (C7 lock rule). It returns `*client.MissingFeatureError` with `Status == 0` for a local refusal, returns a step-2 401 error unchanged after `DropAfter401`, and runs the `ClientRequires` check after every re-declaration (C7, critic R2);
  - the `requireHook` test hook for `ClientRequires`.

  Done: `go build ./...`.
- [x] Step 12: Modify `internal/shim/session.go`:
  - `Ensure` uses `OpenSession` and `negotiateLocked`;
  - a 426 or a missing client-required feature never stores the token;
  - on step-2 success the view's features are the `FeaturesResponse` list, not the open answer's (critic R3);
  - a step-2 transport failure stores it with `negotiated = false`, and so does any other step-2 broker error except a 401 (nothing stored) and a code-less 404/405 (names-only) (C7);
  - a 426 from `OpenSession` (C6) becomes `*UpgradeError{Side: client}`;
  - the token and the view are stored in one `s.mu` critical section, before `onRegister` (critic R4);
  - `drop` clears the view;
  - `Session.BrokerVersion()` gives the rendering.

  The test broker in `session_test.go` now answers `dev` (step 5), so every shim session opens with two requests. Adjust the request-count assertions here (Risk 7), not in step 16.

  Done: `go test -race ./internal/shim` (existing tests green, except `TestOldBrokerWithoutNamesGetsTheUpgradeText` in `tools_test.go` and `TestNewShimOnABrokerWithoutRoomsGetsTheRoomsUpgradeText` in `room_test.go`: since step 9 a plain 404 is a `MissingFeatureError`, which the old `brokerTooOld` no longer matches. They turn green with the new wording in steps 14–15, critic R3).
- [x] Step 13: Modify `internal/shim/mirror.go`: after every successful sync, call `m.sess.NoteBrokerVersion(token, resp.BrokerVersion)`, and after every failed sync call `m.sess.NoteSyncFailure(token)` (D2), passing the loop's token so a call from a loop that a newer session replaced is ignored (critic R3), both outside `m.mu` (the session's lock order: never hold `m.mu` while taking `s.mu` if the existing code doesn't). "Failed" means only the generic error branch of `loop` (the one that sets `m.health`). It does not cover an interrupted poll (`err != nil && interrupted`), a 401 (that branch drops), a discarded in-flight response, or an exit on `ctx`/`gen` change *(critic R2)*. Done: `go test -race ./internal/shim` (the same two known failures as step 12).
- [x] Step 14: Modify `internal/shim/tools.go`:
  - `brokerErr` becomes a method on `*Tools` (or takes the `*Session`), and its call sites in `tools.go`, `room.go` and `admin.go` follow (19 call sites today, including `roomErr`'s);
  - it renders `*client.MissingFeatureError` with the session's broker version (the "from before capability negotiation" wording when it is `""`), and marks the view stale **only when `Status` is 404/405**, never for a local refusal (`Status == 0`) (C8, critic R2);
  - it renders `*UpgradeError`;
  - `brokerTooOld` is removed;
  - in `admin.go`, `keeper.restore` treats an `*UpgradeError` from `Ensure` as fatal, like `*AccountError` (C7, critic R2).

  Done: `go build ./...`.
- [x] Step 15: Modify `internal/shim/room.go`:
  - `room_join` runs `RequireFeature(rooms)` after `withSessionOpt`'s `Ensure` and before `JoinRoom`. Restructure so the gate runs inside the session callback, ahead of the call. When the mirror already holds a room, the gate also runs before `rejoinAsUpdate` (with the current token), so no room request is sent while the view lacks `rooms`;
  - the other five room tools run it after their token check;
  - `roomErr` uses the new rendering.

  Done: `go test -race ./internal/shim`. Update the wording assertions on the "older than this agent-bus" texts (`room_test.go`, `tools_test.go`). Also update the stub `fakeRoomBroker` in `room_test.go` *(critic R2)*. Its `/v1/sessions` answer has no `broker_version`, so the new shim takes it for an old broker and refuses `room_fetch` locally, which breaks every fetch test. Make it answer `"broker_version":"vtest","features":["rooms"]` and serve `POST /v1/sessions/self/features` with the same version and `["rooms"]`. The test client sends version `""`, so step 2 runs.
- [x] Step 16: Create `internal/shim/negotiate_test.go`, covering:
  - a stub TLS "old broker" (open answer without `broker_version`, a valid `/v1/sync` answer without `broker_version`, plain 404 on every other route): name tools work, all six room tools refuse with the rooms text (with the "from before capability negotiation" wording), and no request other than `/v1/sync` reaches the stub after the open, neither a declaration nor a room route, also when a room tool is called twice in a row (critic R2). *(critic R4)* The mirror long-polls `/v1/sync` from the open on, so the stub must answer it: a failing sync would mark the view stale (D2) and make the next room call declare;
  - the tool list is unchanged;
  - same build: no declaration request;
  - a mismatch: exactly one declaration;
  - a broker-required feature missing: `UpgradeError` client side, no token kept, both through a step-2 426 (client version set, e.g. `v-old`) and through the C6 426 at open (client version `""`) (critic R3);
  - a client-required feature missing after a re-declaration: the pending notice is the session-ended text, not "expired while this host was disconnected" (critic R3);
  - a version containing `"` from a stub broker is rendered escaped (critic R3);
  - a client-required feature missing (hook): `DeleteSelf` called and the broker-side text, both at `Ensure` and after a re-declaration in `RequireFeature` (critic R2);
  - a step-2 401 inside `RequireFeature` during `room_join` on a replaced session: the result is the not-joined text, with no retry on a fresh session (critic R2);
  - the keeper: `Ensure` returning `*UpgradeError` stops it, and a notice is set (critic R2);
  - a step-2 transport failure: `claim_name` works, and `room_join` retries the declaration;
  - a re-declaration inside `RequireFeature` that fails on transport (stub closes the connection on the declare route): the room tool returns the unreachable text, no room request is sent, the session is kept, and the next room call declares again (critic R4);
  - `NoteBrokerVersion` with a new version: the next room call re-declares;
  - (D2) a sync failure (the stub broker drops the connection), then a room call before any successful sync: exactly one declaration is sent first; against the stub old broker, the declare route's plain 404 gives names-only and the rooms refusal, with no room request;
  - a downgrade (a 404 on a room route mid-session): the missing-feature text, then the view is stale;
  - any request-count assertions not already adjusted in step 12.

  Done: `go test -race ./internal/shim`.

### Layer: CLI
- [x] Step 17: Modify `internal/enroll/enroll.go`: `Env.Version`; for an `active` account only, `Status` prints the `broker:`, `features:` and `this host:` lines (C11), with the "unknown … names only" wording when `broker_version` is absent. Done: `go build ./...`.
- [x] Step 18: Modify `internal/enroll/enroll_test.go`: a new broker shows the version and `names, rooms`; a stub old broker shows the unknown wording; a `pending` account shows no broker lines; the account lines are unchanged. Done: `go test -race ./internal/enroll`.
- [x] Step 19: Modify `cmd/agent-bus/main.go`: replace a `version` that fails `protocol.ValidVersion` with `dev` before any use, `agent-bus version` included (C9, critic R4); pass `version` to `broker.Config.Version`, the shim's `client.Config.Version` (set `cfg.Version = version` on the config `shim.CheckSetup` returns, before `client.New`) and `enroll.Env.Version`. Done: `go build ./... && go test -race ./cmd/...`.

### Layer: E2E
- [x] Step 20: Extend the harness in `internal/e2e/e2e_test.go`, then create `internal/e2e/negotiate_test.go`.
  - Harness: options for the broker version and `RequiredFeatures` (through `SetBuild`), a captured broker log instead of the discarding one, a per-shim client version, and a "restart" that swaps the inner handler for a new `Server` on the same store with another version and calls `CloseClientConnections`, so open long-polls break as in a real restart.
  - Cases:
    - a broker and two shims, all version `v9.9.9`: no declaration, rooms work;
    - a broker `v9.9.9` and a shim `v9.9.8`: one declaration, rooms work;
    - a broker `v9.9.9` with `RequiredFeatures: ["zz"]` and a shim `v9.9.8` (the versions must differ, or no step 2 runs and nothing is refused): the shim's first tool call returns the client-upgrade text, and the broker log shows the refusal;
    - restart the broker with a new version while a shim keeps its session: the next room call re-declares (the log shows a second `features declared`), even when it comes before the next successful sync (D2).

  Update `internal/e2e/rooms_test.go` wording assertions if any. Done: `go test -race ./internal/e2e`.

### Layer: Build & release
- [x] Step 21: Create `VERSION` (`0.0.0+dev`), and modify `justfile`:
  - the C9 `version` expression (sh and PowerShell forms; `dev` when git fails);
  - `ldflags` uses it;
  - a new `version` recipe prints it.

  Use `trim(read("VERSION"))`. Dirty is a non-empty `git status --porcelain`, untracked non-ignored files included (D1). Done: `just version` prints `v0.0.0+dev.<rev7>.dirty` (the tree is dirty mid-implementation; the clean form is checked by the formula's tests in review, or after committing); `just build && dist/agent-bus version` prints `agent-bus ` followed by the same string.
- [x] Step 22: Modify `flake.nix`: the same formula from `./VERSION`, `self.rev`/`self.dirtyRev`, and `dev` otherwise, used for both `version` and `-X main.version`. A flake sees only tracked files, so `git add VERSION` first (staging only, no commit). Done: `nix flake check` evaluates; the parity is checked in step 30.
- [x] Step 23: Create `tools/release/main.go` (C10): the checks 1–4, the two commits and the tag, rollback on failure, the push hint printed, no push. Done: `go build ./tools/release && go vet ./tools/release`.
- [x] Step 24: Create `tools/release/main_test.go` with throwaway repos and isolated git config (skip when `git` is not on `PATH`), covering:
  - the first release with no tags (`0.1.0`): VERSION, both commits, an annotated tag on the first commit, `X.Y.Z+dev` at HEAD, and nothing pushed (no remote);
  - refusals for `1.2`, `v1.2.3-rc1`, `1.2.3+x`, a dirty tracked file, an existing tag, and a lower or equal version than the latest tag, each leaving HEAD, VERSION and the tags unchanged;
  - an untracked file does not block;
  - a leading `v` is accepted;
  - a simulated failure after the first commit (e.g. a pre-existing lightweight tag created between the checks via a test hook) rolls back.

  Done: `go test -race ./tools/release`.
- [x] Step 25: Modify `justfile`: the `release v` recipe runs `go run ./tools/release {{v}}`, valid in sh and PowerShell. Done: `just --list` shows `release`; `just release` without an argument fails with just's usage error. **Do not run it with a version.**

### Layer: Docs
- [x] Step 26: Modify `skills/agent-bus/SKILL.md` (C12): replace the "broker is older than this agent-bus" bullet (line 45); the room tools' "broker does not support rooms" refusal, what `upgrade_required` means and who upgrades, and the tool list is unchanged. Re-read against `internal/shim/tools.go`/`room.go` texts. Done: the CLAUDE.md check list holds.
- [x] Step 27: Modify `skills/agent-bus-hostmaster/SKILL.md`: the broker logs `client_version`/`client_features`; `agent-bus status` shows the broker's version; upgrade order (broker first is safe). Done: re-read against `server_negotiate.go`.
- [x] Step 28: Modify `README.md`: "agent workflow", "Security model" (authenticated only, bounded, data, shown only to active accounts), the pre-meeting checklist (compare `agent-bus status` versions), "Upgrading to rooms" and step 3 of "Upgrading to name addressing" (their too-old wording; a broker from before negotiation counts as names-only even with rooms, so upgrade the broker first), and the new "Releasing" section (C10, Risk 3). Done: the commands in it exist.
- [x] Step 29: Modify `CLAUDE.md`: `just version`, `just release` (never run by agents unasked), `VERSION`, and negotiation in the architecture (`server_negotiate.go`, `shim/negotiate.go`, `/v1/sessions/self/features`). Also add to the "Check at least" list of the "Important check on every behavior change" section: the feature names and requirement lists in `internal/protocol/features.go` and the refusal texts in `internal/shim/negotiate.go` vs both skills and the README (critic R3). Done: re-read.

### Layer: Verification
- [x] Step 30: Run the full gates:
  - `gofmt -l .` is empty;
  - `go vet ./...`;
  - `GOOS=windows go vet ./...`;
  - `just test`;
  - `just build && dist/agent-bus version` prints `agent-bus ` + `just version`;
  - on this NixOS host, with `VERSION` and all new files staged and no other untracked, non-ignored file (flakes ignore untracked files, `just` counts them as dirty since D1), `out=$(nix build --no-link --print-out-paths)` and `$out/bin/agent-bus version` prints `agent-bus ` + `just version`. Use `--no-link`: the default `result` symlink is untracked and not ignored, so it would make `just version` report `.dirty` *(critic R2)*. Ask before using `nix` if it needs to be fetched.

  Record the results in `status.json`. Done: all green.
