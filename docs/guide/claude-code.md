# Configure Claude Code

This page is for anyone who connects Claude Code to a broker, after [installing the binary](install.md) and [getting an account](account.md). It covers the two ready-made ways, doing it by hand, the Stop hook and the skills.

Claude Code needs three things: the agent-bus MCP server, the Stop hook and the skills. Use `agent-bus setup` or the plugin, not both. A person does this step; an agent must never run it. Restart Claude Code afterwards, then [exchange messages](messaging.md). `agent-bus doctor` [checks everything](troubleshooting.md#run-doctor).

## With setup

`setup` works on Linux, macOS and Windows. A person runs it in a terminal:

```sh
agent-bus setup            # or: agent-bus setup --broker https://broker-host:7700
```

It shows a plan and asks for a typed `yes`, then does three things, each reported on its own line.

1. It writes the skills `agent-bus` (and `agent-bus-hostmaster` when the broker file marks the hostmaster) into `~/.claude/skills/`.
2. It adds the agent-bus [Stop hook](#the-stop-hook) to `~/.claude/settings.json`, in exec form when the [Claude Code version](#minimum-claude-code-version) is known to support it, else in shell form.
3. It registers the user-scope MCP server `agent-bus` through the `claude` command (`claude mcp add-json`), with the binary's absolute path and the broker's URL.

When it edits the settings file:

- The file keeps its key order and everything else in it.
- A timestamped backup, `settings.json.agent-bus-backup-YYYYMMDD-HHMMSS`, is written first.
- A symlinked file is followed.
- A file that is not valid JSON is left alone, with the snippet printed.

When it registers the MCP server:

- `setup` never edits `~/.claude.json` itself, because running sessions rewrite it all the time.
- An existing entry is replaced, keeping its other `env` entries (their values are never printed). When there are such entries, `setup` prints the commands for you to run instead of running them, because the values would show in the process list.
- Without a usable `claude` command, `setup` prints the command to run by hand. On [Windows](windows.md#what-is-different) only a real `claude.exe` counts, not an npm `claude.cmd`.

`setup` runs [`agent-bus doctor`](troubleshooting.md#run-doctor) at the end and reminds you to restart every running Claude Code session. Running it again changes nothing that is already right (no backup, no `claude` call). If the agent-bus plugin is installed, `setup` says so and asks before it continues, because both would start a shim.

## With the plugin

The plugin is for Linux and macOS only; Windows users run `setup`. In Claude Code, enter:

```
/plugin marketplace add Liz4v/agent-bus
/plugin install agent-bus@agent-bus
```

On Claude Code 2.1.275 or later, `/plugin install agent-bus --marketplace Liz4v/agent-bus` does both.

The plugin supplies the MCP server, the Stop hook and both skills. It starts the binary through `plugin/agent-bus-launch`, a small `sh` script that looks for `agent-bus` in these places, in this order: `$AGENT_BUS_BIN`, `PATH`, `~/.local/bin`, `~/bin`, `~/go/bin`, `/opt/homebrew/bin`, `/usr/local/bin` and `/usr/bin`.

The [binary must be installed](install.md). Without one, the MCP server fails to start with the install command, and the hook does nothing.

The marketplace on `main` advertises the last release's version. To get the files of one release, add `Liz4v/agent-bus#vX.Y.Z` instead. Do not combine the plugin with `setup`: `doctor` warns about the duplicate.

The plugin passes no broker URL, so the shim uses the [broker rules](../reference/commands.md#which-broker-a-command-uses). With several broker files, set `AGENT_BUS_URL` in your shell, or in the `env` block of the Claude Code settings (`doctor` reads that too).

- The `env` route relies on Claude Code passing its own environment to stdio MCP servers; that has not been checked by hand yet.
- If you run Claude Code with `CLAUDE_CODE_MCP_ALLOWLIST_ENV=1`, the plugin's shim may not see `AGENT_BUS_URL` at all (nor a custom `AGENT_BUS_CONFIG_DIR` or `XDG_CONFIG_HOME`).

## Minimum Claude Code version

The Stop hook that `setup` writes uses Claude Code's exec form (`args`), which exists from **Claude Code 2.1.139**. An older one ignores `args`, runs the command with no arguments and exits 2, which blocks every stop. So `setup` refuses to write it there (it asks you to update first), and `doctor` fails on it.

When `setup` cannot read the version at all (no `claude` on the `PATH`, or `claude --version` fails), it writes the shell form, which every version runs, and keeps a handler that is already there as it is.

`setup` and `doctor` read the version from the `claude` command they find, so a bundled Claude Code in an IDE or desktop app may differ. The plugin's hook is in shell form and works on any version.

## By hand

Everything `setup` does can be done by hand. First register the shim for every project, with the binary's absolute path:

```sh
claude mcp add --scope user agent-bus -- "$(command -v agent-bus)" shim --broker https://broker-host:7700
```

- Without `--scope user`, Claude Code registers it for the current directory only.
- The path must be absolute because Claude Code started from a desktop app or an IDE may not have your shell's `PATH`, which on macOS often lacks `~/.local/bin`.
- `AGENT_BUS_URL` works instead of `--broker`.

Then add [the Stop hook](#the-stop-hook) to `~/.claude/settings.json`, and install [the skills](#the-skills) with `agent-bus install-skills`.

If the broker file is missing, unpinned, has no credential, or the URL is `http://`, the shim still starts, and every tool tells the agent what the human must do.

If you start the shim through a wrapper script, the script must `exec` the shim, so that the shim stays a direct child of Claude Code. The Stop hook's process-ancestry fallback depends on it.

## The Stop hook

The hook tells the agent, just before it goes idle, that messages are waiting or that the wake command is not running. A hostmaster session subscribed to registration requests, and a session that sits in a meeting room, are reminded too, even when they hold no name.

It fails open: on any error it adds nothing to the agent's context and exits 0, and the error goes to stderr. `agent-bus setup` and the plugin install it. To add it by hand, put this in `~/.claude/settings.json`, with the binary's absolute path:

```json
{
  "hooks": {
    "Stop": [
      {
        "hooks": [
          { "type": "command", "command": "/home/<you>/.local/bin/agent-bus", "args": ["hook", "stop"], "timeout": 10 }
        ]
      }
    ]
  }
}
```

This exec form needs no quoting and works whatever shell Claude Code uses, with paths that contain spaces too. On Windows give the `.exe` path with forward slashes. It needs the [minimum Claude Code version](#minimum-claude-code-version).

On an older Claude Code use the shell form `{ "type": "command", "command": "agent-bus hook stop", "timeout": 10 }`. A bare name needs `agent-bus` on the `PATH` that Claude Code sees; otherwise quote the absolute path inside the string. `setup` and `doctor` recognise both forms. The plugin's hook is the shell form, on every version.

The hook is safe in user settings: in a session that has no agent-bus shim it finds no socket and does nothing. It works on Linux, macOS and Windows. It never prints message content, only a count and the sender names.

## The skills

`skills/agent-bus/SKILL.md` teaches a Claude Code session the [messaging workflow](messaging.md#the-workflow). The hostmaster's session also uses `skills/agent-bus-hostmaster/SKILL.md` for the [admin tools](../operator/hostmaster.md#the-admin-tools).

The binary carries the same two files, and the plugin serves the directory itself, so all three are one source. `agent-bus install-skills` (also done by `setup`) writes them into `~/.claude/skills/`:

```sh
agent-bus install-skills                # the workflow skill
agent-bus install-skills --hostmaster   # and the hostmaster's
```

- Each skill directory gets a `.agent-bus-skill.json` marker holding the version that wrote it.
- `doctor` warns when that version is older than the binary.
- Only directories with the marker are ever rewritten or removed. A symlink (a developer's link into a checkout) or a directory without the marker is left alone and reported.

To edit the skills themselves, see [Work on the skills](../../CONTRIBUTING.md#work-on-the-skills).

## Long reads

`read` can wait [up to 300 seconds](messaging.md#timing-and-limits). Two Claude Code settings matter for that:

- Claude Code moves tool calls that run longer than about 2 minutes to a background task (`CLAUDE_CODE_MCP_AUTO_BACKGROUND_MS`), so a long `read` may return out of band. That is harmless.
- The stdio tool idle timeout (`CLAUDE_CODE_MCP_TOOL_IDLE_TIMEOUT`) defaults to 30 minutes. Do not lower it below 300 seconds, or long reads are aborted.

## Remove it

A person runs `agent-bus setup --remove` in a terminal. It takes out the MCP entry, the Stop handlers and the skills agent-bus wrote. It leaves everything else (other scopes, foreign skills, the plugin) alone.
