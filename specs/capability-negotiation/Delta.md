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

## MODIFIED

- **Opening a session sends an empty body and returns a token and an account** → **it also carries the client's build version, and the answer carries the broker's build version, plus the broker's features on a mismatch.**
- **A broker answer with no broker error code (such as Go's plain-text 404 for an unknown route) is reported as `http_404` with the raw body** → **an unknown route is reported as the broker missing that request's feature, with the broker's version.**
- **The room tools on a broker without rooms fail with a vague 404** → **they refuse with "this broker does not support rooms: ask the hostmaster to upgrade agent-bus".**
- **`agent-bus status` reports the account status only** → **it also shows the broker's build version and features (or "unknown, names-only" for a broker from before this change).**
- **`upgrade_required` is used only by the removed channel routes (410)** → **it is also the refusal code for negotiation, on either side.**

## REMOVED

- Nothing. Every deployed shim and broker keeps working: a side that declares nothing counts as names-only.
