# agent-bus build, test and deploy recipes.
#
# The recipes run in sh on Linux and macOS and in Windows PowerShell on
# Windows, so every line must work in both: no `VAR=x cmd`, no `mkdir -p`
# (`go build -o` creates dist/ itself). Environment variables are set with
# [env(...)] per recipe and never exported: the race detector used by
# `just test` needs cgo, so CGO_ENABLED=0 stays on the build recipes.

set windows-shell := ["powershell.exe", "-NoLogo", "-NoProfile", "-Command"]

broker_host := env("BROKER_HOST", "")
broker_arch := env("BROKER_ARCH", "arm64")
version := if os() == "windows" { `git describe --tags --always --dirty 2>$null; if (-not $?) { 'dev' }` } else { `git describe --tags --always --dirty 2>/dev/null || echo dev` }
ldflags := "-s -w -X main.version=" + version
exe := if os() == "windows" { ".exe" } else { "" }

# -race needs cgo, which Go turns off when it finds no C compiler (as on a
# Windows machine without gcc); the tests then run without it.
race := if `go env CGO_ENABLED` == "1" { "-race" } else { "" }

test:
    {{ if race == "" { "echo 'cgo is off (no C compiler?): running the tests without -race'" } else { "" } }}
    go test {{race}} -cover ./...

[env("CGO_ENABLED", "0")]
build:
    go build -ldflags '{{ldflags}}' -o dist/agent-bus{{exe}} ./cmd/agent-bus

[env("CGO_ENABLED", "0")]
[env("GOOS", "linux")]
[env("GOARCH", "arm64")]
linux-arm64:
    go build -ldflags '{{ldflags}}' -o dist/agent-bus-linux-arm64 ./cmd/agent-bus

[env("CGO_ENABLED", "0")]
[env("GOOS", "linux")]
[env("GOARCH", "arm")]
[env("GOARM", "7")]
linux-armv7:
    go build -ldflags '{{ldflags}}' -o dist/agent-bus-linux-armv7 ./cmd/agent-bus

[env("CGO_ENABLED", "0")]
[env("GOOS", "windows")]
[env("GOARCH", "amd64")]
windows-amd64:
    go build -ldflags '{{ldflags}}' -o dist/agent-bus-windows-amd64.exe ./cmd/agent-bus

[env("CGO_ENABLED", "0")]
[env("GOOS", "windows")]
[env("GOARCH", "arm64")]
windows-arm64:
    go build -ldflags '{{ldflags}}' -o dist/agent-bus-windows-arm64.exe ./cmd/agent-bus

# Upload to a temporary name next to the installed binary, then rename it over
# the installed path. Writing over the running binary fails with ETXTBSY on
# every deploy after the first; rename replaces the directory entry and leaves
# the running process alone. The ssh user must be able to write to
# /usr/local/bin for the upload (the rename and restart use sudo).
deploy: _check-deploy
    just linux-{{broker_arch}}
    scp dist/agent-bus-linux-{{broker_arch}} {{broker_host}}:/usr/local/bin/agent-bus.new
    ssh {{broker_host}} 'sudo mv /usr/local/bin/agent-bus.new /usr/local/bin/agent-bus && sudo systemctl restart agent-bus'

[private]
_check-deploy:
    {{ assert(broker_host != "", "set BROKER_HOST=user@host") }}
    {{ assert(broker_arch =~ "^(arm64|armv7)$", "BROKER_ARCH must be arm64 or armv7") }}
