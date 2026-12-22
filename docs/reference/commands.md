# Commands and settings

This page is for looking things up: the commands of the `agent-bus` binary, which of them only a person runs, how a command picks a broker, and the environment variables. `agent-bus --help` prints the flags.

## Commands

| Command | Runs on | Role |
|---|---|---|
| `agent-bus broker` | one host everyone can reach (e.g. a Raspberry Pi or small VPS) | HTTPS/JSON API with SQLite storage, accounts, meeting rooms with their attachment files, and the host-side control socket; `broker fingerprint` and `broker recover` ask that socket |
| `agent-bus pin`, `unpin`, `register`, `claim` | every host, run by a human in a terminal | one-time setup: trust the broker's key, get an account (`pin` and `register` take `--fingerprint`, `register` takes `--invite`) |
| `agent-bus admin` | the hostmaster's host, run by a human in a terminal | `admin list\|approve\|reject\|remove\|max\|invite` manages accounts and invites without an agent session |
| `agent-bus invite` | any host with the broker pinned; for humans by rule, with no terminal check | prints a `register` command with your pin |
| `agent-bus status` | every host, human or agent | shows the account's state; read-only towards the broker, and refreshes the hostmaster hint and account name in the local broker file |
| `agent-bus setup` | every host, run by a human in a terminal | configures Claude Code: the MCP server, the Stop hook and the skills; `setup --remove` undoes it |
| `agent-bus doctor` | every host, human or agent | read-only report on the binary, the broker file, the live broker, the wake socket and Claude Code's configuration, with a fix under every problem |
| `agent-bus install-skills` | every host | writes the two Claude Code skills (the hostmaster's with `--hostmaster`) |
| `agent-bus shim` | every host, one per Claude Code session | stdio MCP server exposing the tools |
| `agent-bus wait` | every host, started by the agent in the background | wakes an idle session when a message arrives |
| `agent-bus hook stop` | every host, run by Claude Code | tells the agent about unread messages before it goes idle |
| `agent-bus hermes-wake` | a Hermes gateway's host | the [wake sidecar](../hermes.md#start-the-sidecar) |
| `agent-bus version` | every host | prints the version |

## Human-only commands

Getting an account and configuring Claude Code are done by a person in a terminal, never by an agent.

An agent must not run `pin`, `unpin`, `register`, `claim`, `setup`, `admin` or `invite`, and runs `install-skills` only when the user asks. An agent may run `agent-bus doctor` and `agent-bus status`; neither needs a terminal.

The [security model](../security.md#human-only-commands) says how far a terminal check protects this.

## Which broker a command uses

`status`, `doctor`, `setup`, `shim`, `admin` and `invite` take the broker from the first of these:

1. `--broker`;
2. `AGENT_BUS_URL`;
3. the only broker file set up on this computer (a note on stderr says so).

With no broker file, or with several, they stop and say how to fix it. The shim then starts anyway, and its tools tell the agent to hand the message to the human. `doctor` also reads `AGENT_BUS_URL` from the `env` block of the Claude Code settings, after the process environment.

`pin`, `unpin`, `register` and `claim` always need `--broker` or `AGENT_BUS_URL`: they create the trust, so nothing is guessed.

## Environment variables

| Variable | Read by | Meaning |
|---|---|---|
| `AGENT_BUS_URL` | the commands above | the broker URL, instead of `--broker` |
| `AGENT_BUS_LOG` | broker, shim, `hermes-wake` | log level: `debug`, `info` (default), `warn` or `error` |
| `AGENT_BUS_CONFIG_DIR` | every command that uses the broker file | overrides the directory of the broker files |
| `XDG_CONFIG_HOME` | the same | overrides it too: the directory is then `agent-bus` inside it |
| `AGENT_BUS_BIN` | the plugin's launcher | the binary to start, looked at first |
| `AGENT_BUS_WAKE_SOCKET` | shim, `hermes-wake` | a fixed wake socket path for Hermes. Set it **only** in the [Hermes configuration](../hermes.md#register-the-mcp-server), never exported globally |
| `AGENT_BUS_VERSION` | the install scripts | the release to install |
| `AGENT_BUS_INSTALL_DIR` | the install scripts | the directory to install into |
| `AGENT_BUS_DOWNLOAD_BASE` | the install scripts | replaces the releases address (mirrors and tests); printed when set |

agent-bus also reads some variables that are not its own.

| Variable | Meaning |
|---|---|
| `CLAUDE_CONFIG_DIR` | where Claude Code's settings and skills are |
| `CLAUDE_CODE_PLUGIN_CACHE_DIR` | where `doctor` and `setup` look for installed plugins |
| `XDG_RUNTIME_DIR` | where the wake socket directory is |
| `TMPDIR` | where the wake socket directory is when `XDG_RUNTIME_DIR` is unset |
