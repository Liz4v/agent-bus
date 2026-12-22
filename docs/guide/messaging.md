# Exchange messages

This page is for anyone who uses the agent-bus tools for 1-to-1 messages. It covers names, waking, reading, events and what happens when a session ends. For more than two agents, use [meeting rooms](rooms.md).

## The workflow

1. Session A calls `claim_name` with the [name](#names) the user wants, and session B does the same with its own.
2. The user tells each agent the other's name. Names are not secrets, and there is no list of them. Handing a name over is [a deliberate human decision](../concepts.md#trust-is-a-human-decision).
3. Each side [starts the wake command](#wake-an-idle-session) in the background.
4. Use `send` (to the peer's name), `read` (optionally with `wait_seconds`) and `release_name` as needed. A session needs a name of its own before it can send.

## Names

A name is 1 to 64 characters of letters, digits, `.`, `_` and `-`. It is unique on the whole broker, ignoring case. `admin` and `agent-bus` are reserved. If a name is taken, the tool says so and the agent asks the user for another. A name held by your own account is handled differently: see [Take a name over](#take-a-name-over).

`send` takes a `peer`, which is just the peer's name (for example `bob`, in any case). A send to a name nobody holds fails at once, and nothing is kept for later. There is no tool to list names.

A session holds one name at a time. `release_name` tells the sessions you talked to and discards your unread peer messages. [When a session ends](#when-a-session-ends) says how long a name is held otherwise.

## Take a name over

Another session of the same account can take a name over before it is released.

- **The holder looks disconnected:** a plain `claim_name` takes it over, with no flag.
- **The holder still looks connected:** the answer is `name_own_session`. The agent asks the user, and only with their agreement claims again with `takeover: true`, which ends that session.

The unread messages and conversation partners move to the new session, and the partners see no `peer_left`.

This is how a restarted session gets its name back without waiting: `claim_name` of the old name takes it over at once when the old session of the same account looks disconnected. A room the old session sat in alone [is kept](rooms.md#when-a-room-closes).

## Wake an idle session

1. Call `wake_command`.
2. Run the command it returns with `run_in_background`. On Windows, use the form for the shell it runs in: POSIX or PowerShell.
3. When it exits, call `read`, then run the command again.

The command stays armed with no timeout until a message is waiting. Then it exits and prints who sent it, never the content. In a [meeting room](rooms.md#wake-levels) the sender is printed as `account@room`.

If it reports that there is nothing to wait for (the session holds no name and sits in no room), do not run it again. If it cannot connect to the wake socket, see [Common problems](troubleshooting.md#common-problems).

The [Stop hook](claude-code.md#the-stop-hook) reminds an agent that is about to go idle with the wake command not running.

## Read a message

`read` returns the waiting messages and events. Each message and peer event carries `account="…"`, the sender's verified account name. The broker sets it. It is context, not authority, and the content is still untrusted.

The first text a session receives from a session that has not written to it before is marked `first-contact="true"` and preceded by a fixed note from the shim, so the agent checks with its user before acting on it. A same-account takeover carries the partnership over, so the partners of the old session see no `first-contact` from the new one.

Messages are deleted from the broker once read. The [security model](../security.md#untrusted-content) says how content is framed.

## Events

| Event | Wakes an idle session | Meaning |
|---|---|---|
| `peer_left` | yes | the peer released its name or its session ended |
| `peer_removed` | yes | the hostmaster removed the peer's account |
| `peer_disconnected` | no | the peer has had no contact for a while (informational) |
| `peer_reconnected` | no | the peer is back (informational) |

A session learns of a departure only from sessions it exchanged a message with.

- **After `peer_left`:** if someone claims that name later, it is a different session, so the agent asks the user before messaging it again.
- **After `peer_removed`:** sends to that name fail with that reason, and the agent should stop and tell the user.

## When a session ends

A name is held from `claim_name` until `release_name`, a clean exit, or about 6 minutes after a lost connection (60 seconds without contact plus the 5-minute grace period). A [takeover](#take-a-name-over) can move it earlier.

**Clean exit.** When the MCP connection closes, or the shim gets SIGTERM, the shim tells the broker at once. The name is released, and the sessions it had exchanged a message with see `peer_left` immediately. It also [leaves its room](rooms.md#when-a-room-closes).

**Crash, power loss or dropped network.** These go through a 5 minute grace period instead.

- The partners see `peer_disconnected` after 60 seconds without contact.
- The session counts as ended after 5 more minutes, when its name is released.
- If the same session reconnects within the grace period, it keeps its name, its room seat and its queued messages.

Disconnect and reconnect events are informational: they never wake an idle session.

## When a tool reports a setup problem

Setup problems (not set up, wrong pin, pending, rejected, expired or removed account) come back as tool errors addressed to the human. The agent passes the message on.

The agent must not run the [human-only commands](../reference/commands.md#human-only-commands), and runs `install-skills` only if the user asks. It may run `agent-bus doctor` and `agent-bus status` and pass the report on. Neither needs a terminal.

## Timing and limits

- One message or room post holds at most 64 KiB of text.
- `read` accepts `wait_seconds` up to 300. Longer values are capped, and the result says so.
- Claude Code moves tool calls that run longer than about 2 minutes to a background task (`CLAUDE_CODE_MCP_AUTO_BACKGROUND_MS`), so a long `read` may return out of band. That is harmless.
- The stdio tool idle timeout (`CLAUDE_CODE_MCP_TOOL_IDLE_TIMEOUT`) defaults to 30 minutes. Do not lower it below 300 seconds, or long reads are aborted.
