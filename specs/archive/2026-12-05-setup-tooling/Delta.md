# Delta: Setup tooling (P9)

> Specification delta: what changes relative to the current system.

## ADDED

- **Releases.** CI publishes a GitHub release (seven binaries and a checksums file) when a `vX.Y.Z` tag is pushed.
- **Install scripts.** `install.sh` (Linux and macOS) and `install.ps1` (Windows) install a release binary per user, with a checksum check.
- **Embedded skills.** Both `SKILL.md` files are embedded in the binary.
- **`agent-bus install-skills [--hostmaster]`.** Writes the skills, stamped with the binary's version, and leaves symlinks and foreign directories alone.
- **`agent-bus setup`.** Human-only, needs a terminal. Configures:
  - the user-scope MCP server, with an absolute path and an explicit URL;
  - the Stop hook in the user settings, merged with a backup;
  - the skills.

  It then runs `doctor`.
- **`agent-bus setup --remove`.** Undoes exactly those entries.
- **`agent-bus doctor`.** Read-only, needs no terminal: a per-check OK/warning/failure report with fixes, and a nonzero exit on failure.
- **Plugin.** A Claude Code plugin and plugin marketplace in this repo: MCP server and Stop hook through a launcher (exec on POSIX), plus both skills, whose content a check keeps identical to the embedded copies. Linux and macOS only (POSIX launcher); Windows users use `setup`.
- **Sandbox.** Whether `wait` works under Claude Code's Bash sandbox is investigated and documented; a `doctor` check is added only if a blocking configuration exists.

## MODIFIED

- **Broker resolution** (`status`, `shim`, `admin`, `invite`, plus the new `doctor` and `setup`): **explicit `--broker` or `AGENT_BUS_URL` required; otherwise "no broker URL"** → **with neither, use the single broker file present. With none, refuse with how-to-start. With several, refuse listing them.** `pin`, `unpin`, `register` and `claim` are unchanged. `doctor` alone also reads `env.AGENT_BUS_URL` from the Claude Code settings, after the process environment and before the default (critic round 3).
- **Shim without a URL:** **every tool says "no broker URL"** → **it resolves the default broker. Only no file or several files give a setup message, naming the cause.**
- **README "Connect a Claude Code session", "The Stop hook" and "The Claude Code skills":** **build from source, then hand-run `claude mcp add`, hand-merge the hook and symlink the skills** → **install script, invite command, then `agent-bus setup` or the plugin. The manual steps stay as a documented fallback, and symlinks are still supported for developers.**
- **README "Releasing":** **`just release` makes local commits and a tag; nothing else happens** → **the same, and pushing the tag publishes the GitHub release through CI.**
- **Usage text:** **`status` shows `[--broker]` as optional but requires it** → **the text marks which commands default to the single broker file, and the behaviour matches.**
- **Skills:** **no mention of setup tooling** → **`agent-bus` SKILL.md says an agent may run `doctor` (and `status`) to diagnose and must never run `setup`. The setup message the shim relays points to `setup`/`doctor`.**
- **CI:** **test, vet, gofmt and cross-build on push and PR** → **plus a check that the plugin's skills match the embedded skills, plus the tag-triggered release workflow.**

## REMOVED

- **README.** The "keep the clone and symlink the skills" step is no longer the primary install path. It remains as the developer option.
