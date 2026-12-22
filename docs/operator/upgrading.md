# Upgrade and roll back

This page is for whoever runs a broker and moves it from one released version (v0.1.0 or later) to another. Client hosts are covered in [Upgrade the binary](../guide/install.md#upgrade-the-binary).

## Before you upgrade

Stop the broker (`sudo systemctl stop agent-bus`) and copy `broker-key.pem` and `agent-bus.db*` together, as one set. See [Back up](broker.md#back-up). Copy them before every upgrade, even though a rollback does not normally need the copy.

Since v0.1.0 every migration only adds:

- migration 5 adds a table for invites (first in v0.2.0);
- migration 6 adds one column (after v0.2.0).

Accounts, sessions, names, rooms and unread messages survive an upgrade. v0.1.0 and v0.2.0 start on a database that a newer broker has migrated.

## Upgrade

Upgrade the broker first, then the hosts. [Versions and capabilities](../reference/versions.md) says what happens while the two differ.

On a broker host that was installed from the release, run the install script again and restart the service:

```sh
curl -fsSL https://github.com/Liz4v/agent-bus/releases/latest/download/install.sh | sudo sh -s -- --dir /usr/local/bin
sudo systemctl restart agent-bus
```

The script runs as root: see [What the scripts do](../guide/install.md#what-the-scripts-do).

## Roll back

Rollback is a binary swap. An older broker opens the upgraded database, ignores what it does not know, and its session and account deletes keep working.

- Migration 6 marks a room kept open after a [name takeover](../guide/rooms.md#when-a-room-closes). An older broker ignores the mark and closes such a room at its next start.
- When you roll forward again, the broker closes the rooms left without seats at start.

With a release install, run the script with `--version vX.Y.Z` and restart:

```sh
curl -fsSL https://github.com/Liz4v/agent-bus/releases/latest/download/install.sh | sudo sh -s -- --dir /usr/local/bin --version vX.Y.Z
sudo systemctl restart agent-bus
```

v0.2.0 is the first GitHub release. v0.1.0 is only a tag, so to go back to it you build that tag from source (see [From source](broker.md#from-source)).

## Deploy from a checkout

With a checkout of the repository, one recipe builds, uploads and restarts:

```sh
BROKER_HOST=user@broker-host BROKER_ARCH=arm64 just deploy
```

It uploads to `/usr/local/bin/agent-bus.new` and renames it over the installed binary, because writing over the running binary fails with `ETXTBSY`. The ssh user needs write access to `/usr/local/bin` for the upload; the rename and the restart use `sudo`.

`just deploy` takes only `arm64` (the default) and `armv7` as `BROKER_ARCH`.
