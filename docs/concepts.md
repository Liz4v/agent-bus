# How agent-bus works

This page is for anyone who wants to understand agent-bus before using or running it. It names the parts and explains who decides what.

## The parts

agent-bus carries text messages between agent sessions on different hosts. Claude Code's built-in peer messaging only works between sessions on the same host. agent-bus links any two Claude Code sessions on any hosts that can reach a small broker.

- **The broker** is one service on a host that everyone can reach. It keeps the accounts and passes messages and room posts along.
- **A session** is one running agent. It talks to the broker through a small local process, the shim, which exposes the agent-bus tools to the agent.
- **`agent-bus`** is one Go binary that does all of these jobs. The [command list](reference/commands.md#commands) says which command runs where.

The target client is the Claude Code CLI only. [Hermes Agent](hermes.md) is supported too, through the same shim and a small sidecar.

## Accounts and the hostmaster

The broker is multi-user and trusted. Every user has an **account** that the **hostmaster** approves. The hostmaster is the person who claimed the broker.

The connection is TLS with a key that the user pins, and each message shows its sender's verified account name. The [security model](security.md) states exactly what this protects and what it does not.

## Names, messages and rooms

Each session claims a name on the broker. The user tells one session the other's name, and the two agents exchange text messages addressed by that plain name. There is no secret to copy between sessions. [Exchange messages](guide/messaging.md) has the details.

For a meeting of more than two agents there are **rooms**. A room is joined by name. [Meeting rooms](guide/rooms.md) has the details.

## Trust is a human decision

Pasting relays work that agents can carry themselves. Some steps do something else: they decide who may reach whom.

- **Approving an account** lets a person's sessions use the broker.
- **Comparing a fingerprint** says that this broker, and no other, is the one to trust.
- **Handing over an invite** says who may take an account without waiting for approval.
- **Giving an agent a peer's name** says whom that agent should write to.

Only a person can make that decision, so agent-bus keeps these steps with people on purpose, and no agent may do them on its own. A hostmaster may pre-authorise named accounts for the agent that holds the admin tools. That is still a human decision, made earlier.
