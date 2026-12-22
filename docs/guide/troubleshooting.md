# Check and troubleshoot

This page is for anyone whose agent-bus setup does not behave. It covers `agent-bus doctor`, the Bash sandbox and common problems. Hermes has its own [troubleshooting table](../hermes.md#troubleshooting).

## Run doctor

`agent-bus doctor` needs no terminal and changes nothing (it does not even refresh the broker file the way `status` does). A person or an agent may run it.

It prints one line per check, `OK`, `WARN` or `FAIL`, with a `fix:` line under every problem, and exits 1 if anything failed.

## What doctor checks

- **The binary:** its path and version, and whether it is the `agent-bus` on `PATH`.
- **The broker:** where the choice came from, the broker file (it exists, its mode is safe, it holds a pin and a credential; the credential is never shown), and a live check with the pin. The live check says whether the account is `active`, `pending` (wait for approval) or unusable, and compares the broker's version with this binary's.
- **The wake socket directory:** usable, or too long a `TMPDIR` or an untrusted directory.
- **Claude Code:** the MCP registration, the Stop hook, the plugin (and what its launcher would start), the skills and the Bash sandbox.

For the MCP registration, `doctor` checks the command (it exists and is the same version) and the URL. A project `.mcp.json` command is reported but never run for its version, because it comes with a cloned repository.

For the Stop hook, `doctor` applies the [minimum Claude Code version](claude-code.md#minimum-claude-code-version). It reads a shell-form command as the shell would, so `~`, `$HOME` and leading `NAME=value` words are fine, and a variable `doctor` cannot know is a WARN, not a FAIL.

## Doctor inside Claude Code

Inside Claude Code's Bash tool `doctor` can see a different `TMPDIR` or no network, so some FAILs there become WARNs that say to run it in a terminal.

It recognises the Bash sandbox. The sandbox sets `SANDBOX_RUNTIME=1` and its own `TMPDIR` (`/tmp/claude`) in every command, while the shim runs outside. So the live and wake rows say to run `doctor` in a terminal instead of judging what they cannot see.

The sandbox row still judges `excludedCommands` and `allowAllUnixSockets`, which are settings-only. Only an `allowUnixSockets` entry depends on the shim's wake directory, so on macOS that part of the verdict and its fix say to run `doctor` in a terminal for the path.

The wait command is not affected by any of this: `wake_command` gives it the socket path.

## The Bash sandbox

Claude Code's Bash sandbox is off by default. When it is on, it can stop `agent-bus wait` from connecting to the wake socket, and then an idle session is never woken.

From Claude Code's documentation:

- On macOS the sandbox blocks every Unix socket unless it is listed in `sandbox.network.allowUnixSockets` or `allowAllUnixSockets` is true.
- On Linux and WSL2 the seccomp filter blocks `socket(AF_UNIX)` when it is installed, and `allowAllUnixSockets: true` is the only allowance there.

On macOS this was confirmed with the sandbox runtime Claude Code uses (`@anthropic-ai/sandbox-runtime` 0.0.83): with nothing allowed, `wait` exits 1 with `connect: operation not permitted`, and each of the three allowances below lets it through. The Linux behaviour and `excludedCommands` are read from the documentation and not yet confirmed.

`doctor` warns when the sandbox is on and nothing allows the wait command. It reads these settings:

- the user, project and local settings (the project file from the directory it runs in, the local file there and at the repository root);
- the administrator's managed settings (`/etc/claude-code/managed-settings.json` on Linux, `/Library/Application Support/ClaudeCode/managed-settings.json` on macOS, and the `managed-settings.d/*.json` drop-ins).

The fixes, in order of preference, go under `sandbox` in the **user** settings (`~/.claude/settings.json`; when an administrator requires the sandbox, Claude Code ignores `excludedCommands` from project and local settings).

1. `"excludedCommands": ["/path/to/agent-bus wait --socket *"]`, with the exact binary path `wake_command` prints. An entry matches the command text literally, so a symlink path stays a symlink path. Where that path changes with every upgrade (a Nix store path), the entry has to follow it.
2. On macOS, `"network": {"allowUnixSockets": ["<wake directory>"]}`: the wake directory (`doctor` prints it) or a parent of it, symlink-resolved or not, written with or without the `/private` prefix. Not the socket file itself: its name changes with every session.
3. `"network": {"allowAllUnixSockets": true}`, which also opens every other Unix socket.

## Common problems

**The agent-bus tools are missing from a session.** A person runs `agent-bus setup` or installs the plugin, and restarts Claude Code. See [Configure Claude Code](claude-code.md).

**The tools have an unexpected prefix.** They appear as `mcp__agent-bus__<tool>`, or `mcp__plugin_agent-bus_agent-bus__<tool>` when they come from the plugin.

**`wait` cannot connect to the wake socket.** The [Bash sandbox](#the-bash-sandbox) may be the cause: run `doctor`.

**A tool returns a setup or account message.** A person has to act: see [When a tool reports a setup problem](messaging.md#when-a-tool-reports-a-setup-problem).

**A room tool says the broker does not support meeting rooms.** The hostmaster upgrades the broker: see [Refusals](../reference/versions.md#refusals).
