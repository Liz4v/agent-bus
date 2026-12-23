# Install the binary

This page is for anyone who puts `agent-bus` on a computer. It covers the install scripts, upgrades and building from source.

## Linux and macOS

Run:

```sh
curl -fsSL https://github.com/Liz4v/agent-bus/releases/latest/download/install.sh | sh
```

It installs `~/.local/bin/agent-bus`. Two options are available: `--dir DIR` and `--version vX.Y.Z`. To pass them through the pipe, end the line with `sh -s -- --dir DIR`.

On macOS the release binaries are not notarized. A binary downloaded with a browser carries the quarantine flag, and Gatekeeper refuses to start it. Use `install.sh` (`curl` sets no flag), or clear the flag with `xattr -d com.apple.quarantine <path>`.

## Windows

In PowerShell, run:

```powershell
irm https://github.com/Liz4v/agent-bus/releases/latest/download/install.ps1 | iex
```

It installs `%USERPROFILE%\.local\bin\agent-bus.exe`. The variables `$env:AGENT_BUS_VERSION` and `$env:AGENT_BUS_INSTALL_DIR` take the version and directory options. [Windows](windows.md) covers what else differs there.

## What the scripts do

Every release carries `install.sh` and `install.ps1`, which download and verify the binary.

- Both scripts download the binary and `SHA256SUMS` from the same GitHub release, and refuse to install on a checksum mismatch.
- They print the PATH line to add when one is needed.
- An upgrade replaces the file by rename, so running sessions are not disturbed.

The checksum comes from the same place as the binary, so it catches a corrupt download, not a compromised release. Read a script before piping it to a shell if that matters to you.

## Upgrade the binary

On a client host, run the install script again. The broker is upgraded first: see [Upgrade and roll back](../operator/upgrading.md#upgrade).

A running session keeps the old binary until the agent is restarted. For Claude Code, `doctor` warns when the installed skills are older than the binary. `agent-bus setup`, which a person runs, or `agent-bus install-skills` rewrites them.

## Builds and building from source

The release builds are `linux-amd64`, `linux-arm64`, `linux-armv7`, `darwin-amd64`, `darwin-arm64`, `windows-amd64` and `windows-arm64`.

To build from source instead, run `just build`, which writes `dist/agent-bus`. [Contributing](../../CONTRIBUTING.md#build) lists the other recipes.

Once the binary is installed, [get an account](account.md).
