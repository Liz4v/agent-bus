# Analyst: Capability negotiation

> Phase 1 — Problem definition. Approved before architecture begins.

## Goal / Outcome

**Scope classification:** Large. It touches the wire protocol, the broker, the typed client, the shim's tools, the CLI's `status`, the build (`justfile`, `flake.nix`), both skills, the README and `CLAUDE.md`. There is no new domain or architectural pattern. Phase 3 is `sdd-critic` with at least 2 rounds.

Today a client and the broker never tell each other what they are. Opening a session sends an empty body and gets back only a token and an account name. The only version signal is the fixed `/v1` path prefix and the 410 `upgrade_required` on the removed channel routes. So when the two sides differ, the agent gets a vague failure. A new shim calling the meeting-room routes on a broker without rooms gets Go's plain-text 404, not "upgrade the broker". Neither the hostmaster nor the user can tell which version is on the other side.

The change lets each side learn the other's build version and, when the versions differ, its features. A missing feature is then reported in plain words naming the side that needs upgrading, and the broker can refuse a client that is too old. It serves the agents (clear errors), the supervisors running `agent-bus status`, and the hostmaster deciding when old clients can be dropped.

The build version itself is weak today. The repo has no tags, so `just build` reports a bare commit hash, a Nix build reports the same hash from another source, and a plain `go build` reports `dev`. Two dirty builds of one commit both report `<hash>-dirty` even when their code differs, which would make negotiation skip the feature exchange wrongly. The change also brings formal SemVer release versions (`v0.x.y`), so the version people compare before a meeting and the one negotiation exchanges is a release name, the same from every build path.

## Scope

**Included:**
- A client declaring its build version when it opens a session, and the broker answering with its own.
- A second step, only when the versions differ, in which the two sides exchange named features.
- A broker refusing a client that lacks a feature it requires, and a client refusing a broker that lacks one it requires, both with `upgrade_required` and a message naming who must upgrade.
- The shim's tools for a feature the broker lacks (today: the six `room_*` tools) stay listed, and calling one gives a clear refusal.
- Clients that declare nothing (every shim deployed today) are accepted as names-only.
- `agent-bus status` shows the broker's build version and features through the authenticated call it already makes.
- A route the broker does not know, met mid-session, reported as a missing feature instead of a raw 404.
- Formal release versions: SemVer 2.0 tags `vMAJOR.MINOR.PATCH`, pre-1.0 for now, the first being `v0.1.0` on the release that ships rooms and negotiation.
- A checked-in record of the current version, which every build path (`just`, the Nix flake) uses, so a release commit reports the same version whichever way it was built.
- A `just` recipe a human runs to cut a release: it validates the version and the tree, and creates an annotated tag locally.
- Updates to both skills, the README and `CLAUDE.md` for every behaviour change, per the `CLAUDE.md` check, plus a short "Releasing" note in the README.

**Excluded (non-goals):**
- Any unauthenticated "hello" endpoint, or version information reachable before an account is approved (`pin`, `register`, `claim` don't change).
- Hiding unsupported tools from the MCP tool list, or any MCP `tools/list_changed` notification.
- Opening the broker session eagerly at shim start. The session still opens on the first tool call that needs it.
- A single integer protocol version, or any ordering or comparison of build versions. Versions are only checked for equality.
- Moving off `/v1` or changing any existing route's shape beyond what negotiation needs.
- Negotiation between the shim and `wait`, the Stop hook or the Hermes sidecar (they talk to the shim's local socket, not to the broker).
- Removing any existing feature or making any feature required today. The mechanism to require one exists, but the names-only baseline is the only thing a client must support for now.
- Hostmaster tools to list connected client versions.
- Pushing tags, a CI release workflow, GitHub Releases or published binaries. The recipe stops at a local tag.
- A changelog, or any compatibility promise attached to MAJOR/MINOR/PATCH. The scheme names releases. Negotiation still never orders versions.
- Retro-tagging past commits.

## Behaviour

**Opening a session**
- When a client opens a session, it must state its build version.
- When the broker accepts a session, it must answer with its own build version.
- When the two build versions are equal and neither is `dev` or empty, both sides must take their features as identical, and no feature exchange happens.
- When the build versions differ, or either is `dev` or empty, the broker must include its features in the answer, and the client must send its own features in a second step before it relies on any feature beyond the names-only baseline.
- When a client states no version (any client from before this change), the broker must accept it as a names-only client, expect no second step, and keep serving it the 1-to-1 name features exactly as today.
- When a broker answers with no version (any broker from before this change), the client must take it as names-only.

**Refusing**
- When, in the second step, the client lacks a feature the broker requires, the broker must refuse the session with `upgrade_required` and a message saying the client must be upgraded, with both build versions.
- When the broker lacks a feature the client requires, the client must stop using the session and report `upgrade_required` with a message saying the broker must be upgraded (by the hostmaster), with both build versions.
- No feature is required by either side at the time of this change other than the names-only baseline, so no client or broker in use today is refused.

**Using a feature the other side lacks**
- When an agent calls a shim tool whose feature the broker lacks, the shim must refuse the call without reaching the broker and say which feature is missing, that the broker must be upgraded, and the broker's build version.
- The shim's tool list must stay the same whatever the broker supports.
- When the broker answers a request with a "no such route" response that carries no broker error code, the client must report it as the broker missing that request's feature, not as a bare HTTP 404.
- When the broker sees a request for a feature the client did not declare in the second step, it must serve it anyway if it supports it (declaration informs, it does not gate, except for refusal in the second step).

**Visibility**
- When `agent-bus status` reaches the broker, it must show the broker's build version, and the broker's features.
- When a negotiation happens, the broker must log the client's build version and, when exchanged, its features, so the hostmaster can tell which client versions are still in use.

**Build versions**
- When a binary is built from a release commit with a clean tree, by `just` or by the Nix flake, it must report exactly that release's version (`v0.1.0`), and both build paths must report the same string.
- When a binary is built from any other commit, it must report a version that differs from every release's and from other commits' versions, and that shows it is not a release.
- When a binary is built from a tree with uncommitted changes, its version must be marked dirty.
- When a binary is built without the build paths' version stamping (a plain `go build` or `go install`), it must report `dev`.
- `agent-bus version` must print the same string the binary sends in negotiation.

**Cutting a release**
- When a human runs the release recipe with a version, the recipe must refuse unless that version is valid SemVer `MAJOR.MINOR.PATCH` with no pre-release or build suffix, no tag of that name exists, the version is greater than the latest existing release tag, and the working tree is clean.
- When the checks pass, the recipe must make the recorded version equal the new version in a commit and create an annotated `v`-prefixed tag on that commit. It must not push.
- When the recipe fails at any check, it must leave the tree, the recorded version and the tags unchanged.

**Broker changes while a session is open**
- When the broker restarts with a different build version while a shim keeps its session, the shim must notice the change before its next tool call that depends on a feature, and negotiate again.

## Rules & Constraints

- Negotiation happens only on authenticated routes: the session-open call (account credential) and the second step (session token). Nothing about versions or features is served to unauthenticated callers.
- Build versions are compared only for equality. `dev`, the empty string and any version marked dirty never count as equal to anything, including themselves.
- A version is a tag name and nothing more. Negotiation never parses it as SemVer or orders it. Only the release recipe interprets the SemVer form.
- The release recipe follows the `justfile` convention: every line valid in both `sh` and Windows PowerShell.
- Features are named and independent: one missing feature must never disable another.
- The names-only baseline is what "no declaration" means on either side, and it must match exactly what today's 1-to-1 name tools need.
- A declaration is informational for serving requests. The only enforcement points are the refusals above.
- Version strings and feature names coming from the other side are data. They are shown in messages and logs as quoted text and never interpreted beyond equality and set membership. Their lengths and counts are bounded.
- The session token still never reaches the agent, and the refusals don't leak the account credential.
- The `/v1/channels*` and `/v1/leave` 410 answers stay as they are.
- Both skills, the README ("agent workflow", "Security model", the pre-meeting checklist) and `CLAUDE.md` describe the new behaviour in the same commit.

## Edge Cases

| Scenario | Expected behaviour |
|----------|--------------------|
| New shim, broker from before this change (meeting-room build) | The broker states no version, so the shim takes it as names-only. The room tools refuse with "this broker does not support rooms: ask the hostmaster to upgrade agent-bus". Name tools work. |
| Shim from before this change, new broker | The shim states no version and is accepted as names-only. Its tools work as today. |
| Both sides on the same release version | No feature exchange. Everything the build supports is available. |
| Both sides report `dev` (local builds, tests) | Counted as a mismatch, so features are exchanged. |
| Both sides built dirty from the same commit (`…-dirty`) | Counted as a mismatch, like `dev`, so features are exchanged even though the strings are equal. |
| The same release commit built by `just` on one side and by Nix on the other | Both report the release version, so they match and nothing is exchanged. |
| A commit after a release, built by `just` and by Nix | Both report the same non-release version, so they match. |
| A commit after a release on one side, the release on the other | The versions differ, so features are exchanged. |
| A broker built from before this change (bare hash) talking to a shim built after it | The versions differ, so features are exchanged. Nothing breaks. |
| Release recipe run on a dirty tree, with an existing tag, a lower version, or `1.2` / `v1.2.3-rc1` | Refused with a message naming the failed check. Nothing changes. |
| Release recipe run where no tags exist yet | Any valid version is accepted, the first one being `0.1.0`. |
| The second step never comes (client crashed between the calls) | The session behaves like any other session: the sweeper's normal grace and reaping apply. Until the client declares, the broker serves it by what it supports (declaration does not gate). |
| A client declares a feature name the broker doesn't know | It is ignored. It is not an error. |
| Broker upgraded while a shim session is open | The shim notices the new version and negotiates again before a feature-dependent call. Newly gained features become usable. |
| Broker downgraded while a shim session is open (a route vanished) | The "no such route" answer is reported as a missing feature naming the broker. Then the shim negotiates again. |
| The broker refuses the client in the second step | The client reports `upgrade_required` naming itself as the side to upgrade. The session opened in the first step does not linger as a held seat or name. |
| `agent-bus status` on a broker from before this change | It shows the version as unknown (a broker from before capability negotiation) and the features as names-only, and still reports the account status as today. |
| An oversized version string or feature list from either side | Rejected as a malformed request or response, as any other over-limit field is. |
| Hermes sidecar, `wait`, Stop hook | Unchanged. They talk to the shim, which hides negotiation from them. |

## Open Questions

| Question | Answer |
|----------|--------|
| Which way does negotiation go? | Both sides declare. Either side can refuse the other with `upgrade_required`. |
| What happens to tools for a feature the broker lacks? | They stay listed, and a call is refused with a clear message. No hiding, no `tools/list_changed`. |
| Where is it exchanged? | On authenticated routes only. No public hello. |
| How are deployed shims that declare nothing treated? | Accepted as names-only. |
| What does a declaration carry? | The build version first. Features are exchanged only when the versions differ. |
| Flow on a mismatch | A second step: the broker returns its features in the session-open answer, and the client sends its own in a second call. |
| How is a `dev` build treated? | `dev` (and empty) never matches, so its features are always exchanged. |
| Does `agent-bus status` show the broker's version and features? | Yes, through the authenticated account call it already makes. |
| Which branch? | `meeting-room` (PR #2), so rooms ship with a clear "broker too old" message. |
| Do we have formal semver? | No (2026-12-03): no tags, versions are `git describe` hashes or `dev`. It is now in scope. |
| How are dirty builds treated? | Like `dev`: a dirty version never matches, itself included. |
| Version scheme and start? | SemVer 2.0 tags `v0.x.y`, first `v0.1.0` on the release that ships rooms and negotiation. |
| How is a release tagged? | Manually, through a `just` recipe that validates and creates an annotated tag locally. No push, no CI release. |
| What does a Nix build report, since flakes can't see tags? | The version comes from a checked-in record that both `just` and Nix read, so a release commit reports the same string from either. |

## Git Baseline

Recorded at the start of Phase 1. Do not update later.

- **Branch:** meeting-room
- **HEAD:** ce1f0ca590f170fc0ebb3be2a95ba4336ac6f946
- **Upstream:** origin/meeting-room
- **Sync state:** in sync
- **Working tree:** clean

## Analyst Checklist

- [x] Goal is tied to a specific user need
- [x] Scope boundaries are explicit — what's in and what's out
- [x] All ambiguities resolved — no open questions remain
- [x] Behaviour is declarative, not prescriptive
- [x] Edge cases are identified and handled
- [x] Non-goals prevent scope creep
