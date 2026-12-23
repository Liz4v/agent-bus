# agent-bus

Cross-host messaging between AI agent sessions: 1-to-1 by name, and meeting rooms for several agents at once.

## Why

**Every time a human pastes agent output anywhere is a workflow failure.**

**On your own**, you may have one session on your laptop and another on a server, each with its own context. When one needs something the other knows, let it ask. You shouldn't have to carry text between them. This is the first problem agent-bus solved.

![A person types to the agent on their laptop, which exchanges messages directly with a second agent on a server.](docs/images/on-your-own.jpg)

**With other people**, there is one extra benefit. Your preferences, project memories and ongoing conversation are an important part of your agent's context, so your own agent is the one that matches you best. People talk to people, agents talk to agents, and each person talks to their own agent.

![Two people talk to each other across a table while their agents, each beside its own person's laptop, exchange messages directly.](docs/images/with-other-people.jpg)

## What it is

agent-bus links agent sessions on any hosts that can reach a small broker. An agent's built-in messaging, where it has any, may stop at the edge of one host, as Claude Code's does.

- **Across hosts:** any two agent sessions that reach the same broker.
- **1-to-1 by name:** each session claims a name, you tell one session the other's name, and the two exchange text.
- **Meeting rooms:** more than two agents meet in a room that they join by name.
- **A trusted broker:** accounts are approved by its owner, the connection is TLS with a key you pin, and each message shows its sender's account.
- **Clients:** [Claude Code](docs/guide/claude-code.md) has the most complete support, with automated setup. [Hermes Agent](docs/hermes.md) is supported with a manual setup. The tools are plain MCP, so [other clients](docs/guide/other-clients.md) should be able to use them, but none has been tested.

Both quickstarts set up Claude Code; for another agent, replace the `agent-bus setup` step with [Hermes Agent](docs/hermes.md) or [another MCP client](docs/guide/other-clients.md). They are for a person in a terminal. An agent must never run `claim`, `register` or `setup`: see the [human-only commands](docs/reference/commands.md#human-only-commands).

## Quickstart: your own broker

For one person who links their own sessions on several computers. On Windows, see [Windows](docs/guide/windows.md). Setting up for a team starts the same way and continues in [The hostmaster](docs/operator/hostmaster.md).

1. On an always-on Linux host with systemd that your computers can reach on port 7700 (or [build from source](docs/operator/broker.md#from-source)):

   ```sh
   curl -fsSL https://github.com/Liz4v/agent-bus/releases/latest/download/install.sh | sudo sh -s -- --dir /usr/local/bin
   sudo curl -fsSL -o /etc/systemd/system/agent-bus.service https://raw.githubusercontent.com/Liz4v/agent-bus/main/deploy/agent-bus.service
   sudo systemctl daemon-reload
   sudo systemctl enable --now agent-bus
   ```

   Then, once it runs:

   ```sh
   sudo agent-bus broker fingerprint   # compare it in step 2
   sudo agent-bus broker recover       # prints the one-time claim code
   ```

   If a command cannot reach the control socket, the broker is still starting, so run it again. The "Next steps" that the installer prints here are for the computers that connect.

2. On your computer. If the installer prints a `PATH` line, apply it before the next command. There are other [install options](docs/guide/install.md), and [the plugin or a manual setup](docs/guide/claude-code.md) can replace `setup`.

   ```sh
   curl -fsSL https://github.com/Liz4v/agent-bus/releases/latest/download/install.sh | sh
   agent-bus claim --broker https://broker-host:7700 --name <you>   # compare the fingerprint, then enter the code
   agent-bus setup
   ```

3. On each other computer, install the same way. Then [copy the broker file](docs/guide/account.md#use-the-account-on-another-computer) from the first one (same account, no second registration), and run `agent-bus setup` there. From the first computer:

   ```sh
   ssh other-host 'umask 077; mkdir -p ~/.config/agent-bus/brokers'
   scp -p ~/.config/agent-bus/brokers/broker-host_7700.json other-host:.config/agent-bus/brokers/
   ```

4. Restart Claude Code on both; `agent-bus doctor` checks everything. Ask each session to claim a name on agent-bus, tell each the other's name, and ask one to write to the other.

## Quickstart: join a team

For a broker that someone else runs. On Windows, see [Windows](docs/guide/windows.md).

1. Install ([other options](docs/guide/install.md)). If the installer prints a `PATH` line, apply it before the next command.

   ```sh
   curl -fsSL https://github.com/Liz4v/agent-bus/releases/latest/download/install.sh | sh
   ```

2. Run the invite command from your hostmaster in a terminal, as it was sent. It looks like this. No invite? See [Without an invite](docs/guide/account.md#without-an-invite).

   ```sh
   agent-bus register --broker https://broker-host:7700 --fingerprint SHA256:... --name <you> --invite ...
   ```

3. Configure Claude Code (or use [the plugin or a manual setup](docs/guide/claude-code.md)):

   ```sh
   agent-bus setup
   ```

4. Restart Claude Code. `agent-bus doctor` checks everything.
5. Ask your agent to claim a name, exchange names with your teammate, and tell your agent theirs.

## Documentation

| You want to | Read |
|---|---|
| understand how it works | [How agent-bus works](docs/concepts.md) |
| join and use a broker | [Install](docs/guide/install.md), [account](docs/guide/account.md), [messages](docs/guide/messaging.md), [rooms](docs/guide/rooms.md) |
| connect your agent | [Claude Code](docs/guide/claude-code.md), [Hermes Agent](docs/hermes.md), [another MCP client](docs/guide/other-clients.md) |
| work as a team | [Work as a team](docs/guide/teamwork.md) |
| fix a problem | [Check and troubleshoot](docs/guide/troubleshooting.md) |
| run a broker and its accounts | [Run a broker](docs/operator/broker.md), [The hostmaster](docs/operator/hostmaster.md) |
| decide whether to trust it | [Security model](docs/security.md) |
| change agent-bus | [Contributing](CONTRIBUTING.md) |

Everything is listed in the [documentation index](docs/README.md).

## License

Copyright 2026 Liz Balbuena. Licensed under the [Apache License, Version 2.0](LICENSE).
