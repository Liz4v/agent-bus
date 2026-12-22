# Windows

This page is for anyone who connects a Windows computer to a broker. It says what works, how to set it up and what differs from Linux and macOS.

## What works

The client side (`pin`, `register`, `claim`, `status`, `doctor`, `setup`, `install-skills`, `shim`, `wait`, `hook stop`) runs on Windows 10 (1803 or later) and 11, which have the AF_UNIX sockets that the wake socket needs.

The test suite passes on Windows (in CI too). Two Claude Code sessions on Windows have exchanged messages through a broker, with the wake and the Stop hook working (Claude Code runs hooks through Git Bash there; the hook finds its shim either way).

It is still new, so report what breaks. [WSL2](https://learn.microsoft.com/windows/wsl/) with the Linux build is the proven alternative. The broker is documented for Linux only.

## Set it up

A person does these steps.

1. Install with `install.ps1`, in Windows PowerShell 5.1 or PowerShell 7 (see [Install the binary](install.md#windows)).
2. Run `agent-bus register` or `claim` in Windows Terminal (PowerShell or cmd) or Git Bash (see [Get an account](account.md)).
3. Run `agent-bus setup` (see [With setup](claude-code.md#with-setup)). It writes absolute paths with forward slashes, which is what Claude Code needs.

To build instead of installing, run `just windows-amd64` (or `windows-arm64`) from PowerShell, cmd or Git Bash. It gives `dist/agent-bus-windows-*.exe`.

## What is different

- **The plugin is for Linux and macOS only** (its launcher is an `sh` script). On Windows use `setup`; `doctor` warns if the plugin is installed there.
- `setup` registers the MCP server only through a real `claude.exe`. An npm-installed `claude.cmd` would run through `cmd.exe`, which mangles the quotes of the JSON argument, so `setup` prints the `claude mcp add` command for you to run in PowerShell instead.
- `wake_command` returns the wait command twice on Windows: once for a POSIX shell (Git Bash, Claude Code's Bash tool) and once for PowerShell, which needs `& '…'` in front of a quoted program path. The Stop hook understands both.
- The broker file is `%USERPROFILE%\.config\agent-bus\brokers\<host>_<port>.json`, and the wake socket lives in `%TEMP%\agent-bus\`.
- Windows has no Unix mode bits, so the owner and mode checks are skipped there. These files rely on the ACLs of your user profile, which other users cannot read.
