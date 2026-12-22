# Contributing

This page is for people who change agent-bus. It covers the tools, building, testing, the skills and releases.

## Set up

Tool versions (Go, just) are pinned in `mise.toml`; run `mise install`.

## Build

```sh
just build     # dist/agent-bus (dist/agent-bus.exe on Windows)
just version   # the version a build is stamped with
```

The recipes run in `sh` on Linux and macOS and in Windows PowerShell on Windows, so Git Bash is not needed.

`just linux-amd64`, `linux-arm64`, `linux-armv7`, `darwin-amd64`, `darwin-arm64`, `windows-amd64` and `windows-arm64` cross-build into `dist/`.

## Test

```sh
just test      # go test -race -cover ./...; without a C compiler (cgo off) it says so and drops -race
```

CI (`.github/workflows/test.yml`) runs the tests on Linux, macOS and Windows.

`go test ./...` also checks the plugin, the scripts and the documents:

- `skills/skills_test.go` keeps `.claude-plugin/marketplace.json` in the shape Claude Code needs (one entry, the launcher paths, the hook's shell form, no extra component at the repository root, the version rule against `VERSION`), and the embedded skills equal to the files on disk.
- `internal/scripttest` runs the plugin launcher and `install.sh` (against a local HTTP server, with fake `uname`, `getconf` and `sysctl`) and, on Windows, `install.ps1`.
- `internal/scripttest` also checks the links between the documents, and the documentation pointers in `CLAUDE.md` and the skills.

With the `claude` command at hand, `claude plugin validate .` should pass.

## Work on the skills

To work on the skills, link them yourself so edits in the repository take effect:

```sh
ln -s "$PWD/skills/agent-bus" ~/.claude/skills/agent-bus
ln -s "$PWD/skills/agent-bus-hostmaster" ~/.claude/skills/agent-bus-hostmaster   # hostmaster only
```

`install-skills` and `setup` leave a symlink alone and report it.

## Change behaviour and docs together

A change of behaviour updates the documentation and the skills in the same commit. The check list in [`CLAUDE.md`](CLAUDE.md) says which pages to re-check against which code.

Each fact has one home in [`docs/`](docs/README.md), and other pages link to it. Only the [security model](docs/security.md) restates facts, so that it stays self-contained.

## Versions

Versions are SemVer tags `vMAJOR.MINOR.PATCH` (pre-1.0 for now). The repo-root `VERSION` file holds the current version: `X.Y.Z` on a release commit and `X.Y.Z+dev` after it.

`just version` prints what a build reports and `just build` stamps it, and the Nix flake computes the same string from `VERSION` and the commit. So:

- a release commit reports `vX.Y.Z` from either;
- any other clean commit reports `vX.Y.Z+dev.<rev7>`;
- a tree with changes (for `just`, untracked files too) adds `.dirty`;
- a plain `go build` reports `dev`.

## Cut a release

A human cuts a release on a clean tree:

```sh
just release 0.1.0
```

It refuses unless the version is `MAJOR.MINOR.PATCH` with no suffix, no tracked file has changes, the tag does not exist and the version is greater than every existing release tag.

It then makes two commits: `release: v0.1.0` (VERSION is `0.1.0`), carrying the annotated tag, and `chore: open 0.1.0+dev`. A failure after the checks puts the repository back as it was.

The release commit also writes `X.Y.Z` into the plugin's `"version"` in `.claude-plugin/marketplace.json`. The `+dev` commit leaves it, so `main` keeps advertising the last release. The release refuses unless that file has exactly one such version.

It never pushes: it prints the command, for example `git push origin main v0.1.0`. **Pushing the tag publishes the release.** `.github/workflows/release.yml` then:

1. checks that the tag matches `VERSION`;
2. runs the tests;
3. builds the seven binaries and writes `SHA256SUMS`;
4. creates the GitHub release as a draft, with the seven binaries, `install.sh`, `install.ps1` and `SHA256SUMS`;
5. publishes the draft only when every step has passed.

A failed run leaves a draft that the next run deletes, so re-running a failed run is safe. A release that was published cannot be re-run (delete it by hand first).

A branch started from a release tag keeps `VERSION` at `X.Y.Z` until you set it to `X.Y.Z+dev`, so do that first, or its builds will report the release version and falsely match it. Nix cannot see tags, and `VERSION` must be tracked by git for a flake build.
