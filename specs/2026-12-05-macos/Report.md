# macOS test report

> Plan: `TestPlan.md`. Branch `macos` on `setup-tooling` (9928f35).
> Updated as each section finishes. Status: ✅ pass, ❌ fail (finding), ⏭ skipped, ⏳ not run yet.

## Environment

| Item | Value |
|------|-------|
| Runs | checks: every run on `macos` (all green); sessions: fork runs 47611629543, 47612686322 |
| Runner | macOS 26.7.2 (25G332), Apple M1 (Virtual), arm64; GitHub `macos-latest` |
| `TMPDIR` | `/var/folders/q2/.../T/` (49 chars) |
| Volume | APFS, case-insensitive |
| Gatekeeper | `spctl --status`: assessments enabled |
| Rosetta | present |

## Results

| Section | Status | Notes |
|---------|--------|-------|
| M1 Build and toolchain | ✅ ⚠️ | gofmt, vet (+windows), `just test -race` pass; arm64 Mach-O, `adhoc,linker-signed`; version `v0.1.0+dev.<rev7>` = `just version`; `just` cross recipes work; darwin-amd64 runs under Rosetta. M1.6: finding F1 |
| M2 Broker | ✅ | starts, key and control.sock 0600; `fingerprint` with and without sudo; 104-byte control path refused with a clear message (99 works); `kill -9` + restart replaces the stale socket, same fingerprint; `recover` prints a code |
| M3 Enrollment | ⏳ | |
| M4 Shim | ⏳ | |
| M5 wake/wait | ⏳ | |
| M6 Stop hook | ⏳ | |
| M7 Rooms | ⏳ | |
| M8 Hermes | ⏳ | |
| M9 install.sh | ⏳ | |
| M10 setup/doctor | ⏳ | |
| M11 Plugin | ⏳ | |
| M12 Sandbox | ⏳ | |
| M13 Real Claude Code | ⏳ | optional |
| M14 Docs | ⏳ | |

## Findings

### F1 (docs) A browser-downloaded binary is rejected by Gatekeeper

`spctl -a -vv -t exec` on a copy with `com.apple.quarantine` set as a browser
sets it: `rejected`. Over SSH (no GUI session) the binary still ran, so the
runner cannot show the Terminal dialog, but on a desktop Mac a release binary
downloaded with a browser (instead of `install.sh`, whose `curl` sets no
quarantine) is expected to be blocked. The README should say: use
`install.sh`, or run `xattr -d com.apple.quarantine <path>` on a binary
downloaded with a browser.

## Harness notes (not product findings)

- tmate from Homebrew (2.4.0, libssh 0.12) hangs before `tmate-ready` on the
  runner, and Homebrew disables tmate on 2026-12-11: replaced by Tailscale.
- `tailscale/github-action` on macOS sets every network service's DNS to
  `100.100.100.100` whatever `--accept-dns` says; with userspace networking
  (or a resolver that does not answer) the runner loses GitHub a few minutes
  later. `session.sh` restores the DHCP DNS.
- The action always passes `--accept-routes`; passing it again in `args`
  fails `tailscale up`.
