# Versions and capabilities

This page is for anyone who runs a broker and hosts on different versions, or changes the protocol. It says how the two sides agree on what they can do. None of it needs attention in everyday use.

## How the two sides agree

A shim states its build version when it opens a session, and the broker answers with its own. When the two are the same release (neither is `dev`, empty or dirty), nothing more happens.

Otherwise the broker's answer lists its features, and the shim sends its own in a second authenticated call (`POST /v1/sessions/self/features`) before it relies on a feature beyond the names-only baseline. The baseline is accounts, the name tools and the admin tools. A side that declares nothing, such as any shim or broker from before capability negotiation, counts as names-only.

The shim negotiates again when:

- a sync shows a different broker version;
- a sync failed (every broker restart causes this);
- a route turns out to be missing.

The broker logs each client's version and declared features. `agent-bus status` shows the broker's version and features, and this host's version.

The [security model](../security.md#versions-and-features) says who can see versions and how they are checked.

## Features

| Feature | Covers |
|---|---|
| `rooms` | [meeting rooms](../guide/rooms.md) |
| `invites` | the hostmaster credential on the admin routes, invites and the new registration rules; `agent-bus admin` refuses a broker without it |
| `name_takeover` | only the explicit `takeover` field of `claim_name` |

Today neither side requires anything, so no client or broker in use is refused.

## Refusals

The mechanism can require a feature later. Then the refusing side answers `upgrade_required`, naming who must upgrade: the human on a client host, or the hostmaster for the broker.

The tool list never changes. Instead the shim refuses some calls itself, without sending a request:

- a room tool on a broker without rooms;
- a `claim_name` with `takeover` on a broker without `name_takeover`.

A plain `claim_name` is never gated, and the automatic takeover of a disconnected session needs nothing from the client.

A new shim on a broker from before capability negotiation counts that broker as names-only, even if it was built with rooms. Its room tools refuse with "does not support meeting rooms: ask the hostmaster to upgrade agent-bus", and the name tools still work. To fix it, [upgrade the broker](../operator/upgrading.md#upgrade).

## Version names

A version is just a name: a release tag such as `v0.1.0`, or a non-release form such as `v0.1.0+dev.abc1234`, marked `.dirty` for a tree with changes. Versions are compared only for equality, never ordered.

[Contributing](../../CONTRIBUTING.md#versions) says how a build gets its version.
