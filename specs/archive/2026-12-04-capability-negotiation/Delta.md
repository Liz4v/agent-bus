# Delta: Capability negotiation

> Specification delta — what changes relative to the current system.
> Only exists when this feature modifies existing behaviour.

## ADDED

- A client states its build version when it opens a session, and the broker answers with its own.
- When the build versions differ (or either is `dev` or empty), the two sides exchange named features in a second, session-authenticated step.
- The broker refuses a client that lacks a required feature, and a client refuses a broker that lacks one, both with `upgrade_required` naming who must upgrade and both build versions.
- The shim refuses a tool call for a feature the broker lacks without reaching the broker, with a clear message.
- The shim notices a broker version change while its session stays open and negotiates again.
- The broker logs each client's build version (and features when exchanged).
- `agent-bus status` shows the broker's build version and features.
- SemVer release tags `v0.x.y`, starting at `v0.1.0`, and a `just` recipe that validates and creates them locally.
- A checked-in record of the current version, read by every build path.

## MODIFIED

- **Opening a session sends an empty body and returns a token and an account** → **it also carries the client's build version, and the answer carries the broker's build version, plus the broker's features on a mismatch.**
- **A broker answer with no broker error code (such as Go's plain-text 404 for an unknown route) is reported as `http_404` with the raw body** → **an unknown route is reported as the broker missing that request's feature, with the broker's version.**
- **The room tools on a broker without rooms fail with a vague 404** → **they refuse with "this broker does not support rooms: ask the hostmaster to upgrade agent-bus".**
- **`agent-bus status` reports the account status only** → **it also shows the broker's build version and features (or "unknown, names-only" for a broker from before this change).**
- **`upgrade_required` is used only by the removed channel routes (410)** → **it is also the refusal code for negotiation, on either side.**

- **`just build` reports `git describe --tags --always --dirty` (a bare hash, since no tag exists), and Nix reports `shortRev`/`dirtyShortRev`** → **both derive the version from the checked-in record: the release version on a clean release commit, a distinct non-release version elsewhere, marked dirty when the tree is dirty.**
- **`agent-bus version` prints a hash or `dev`** → **it prints the release version, or the non-release or dirty form.**

## REMOVED

- Nothing. Every deployed shim and broker keeps working: a side that declares nothing counts as names-only.
