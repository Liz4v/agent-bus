#!/usr/bin/env bash
# Open an SSH session on a GitHub-hosted macOS runner for the manual test plan
# (specs/archive/2026-12-05-macos/TestPlan.md) and keep the job alive while someone is
# connected. The runner has joined a tailnet already (tailscale/github-action);
# this script runs a private sshd on the tailnet address.
#
#   session.sh start   start sshd, write the address to $SESSION_FILE
#   session.sh watch   block until the session should end, then stop sshd
#
# sshd runs as the runner user (no root, no change to the system's sshd), on
# port $SSH_PORT (default 2222), and accepts only the keys in authorized_keys
# next to this script, with no passwords. The session file carries the
# tailnet address and sshd's host key fingerprint, so the client can check it.
#
# The session ends when `touch /tmp/done` is run on the runner, after
# IDLE_MINUTES with no SSH connection, or at the job's timeout.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
idle_limit=$(( ${IDLE_MINUTES:-30} * 60 ))
session_file=${SESSION_FILE:-$RUNNER_TEMP/ssh-session.txt}
port=${SSH_PORT:-2222}
dir=$HOME/.agent-bus-sshd
log() { echo "$(date -u +%H:%M:%S) $*"; }

# connections counts established TCP connections to the sshd port.
connections() { netstat -anp tcp | awk -v p=".$port" '$6 == "ESTABLISHED" && substr($4, length($4) - length(p) + 1) == p' | wc -l | tr -d ' '; }

start() {
  local ip
  # The action forces --accept-routes; the tailnet's subnet routes have no
  # business on this runner.
  sudo tailscale set --accept-routes=false --accept-dns=false || true
  # On macOS the action points every network service's DNS at 100.100.100.100
  # (MagicDNS), whatever --accept-dns says. With userspace networking nothing
  # answers there, and the runner loses GitHub once its DNS cache expires.
  # Give the services their DHCP DNS back.
  local svc
  networksetup -listallnetworkservices | tail -n +2 | sed 's/^\*//' | while IFS= read -r svc; do
    sudo networksetup -setdnsservers "$svc" empty || true
    sudo networksetup -setsearchdomains "$svc" empty || true
  done
  sudo dscacheutil -flushcache; sudo killall -HUP mDNSResponder || true
  log "DNS: $(scutil --dns | awk '/nameserver/{print $3}' | sort -u | tr '\n' ' ')"
  ip=$(tailscale ip -4 | head -1)
  [ -n "$ip" ] || { log "no tailnet address"; exit 1; }
  mkdir -p "$dir"
  chmod 700 "$dir"
  install -m 600 "$here/authorized_keys" "$dir/authorized_keys"
  [ -f "$dir/host_ed25519" ] || ssh-keygen -q -t ed25519 -N '' -f "$dir/host_ed25519"
  cat >"$dir/sshd_config" <<EOF
ListenAddress 0.0.0.0
Port $port
HostKey $dir/host_ed25519
PidFile $dir/sshd.pid
AuthorizedKeysFile $dir/authorized_keys
PasswordAuthentication no
KbdInteractiveAuthentication no
PubkeyAuthentication yes
UsePAM no
StrictModes no
AllowUsers $(id -un)
PermitUserEnvironment no
ClientAliveInterval 30
Subsystem sftp /usr/libexec/sftp-server
EOF
  # The job's environment (mise's Go, GITHUB_WORKSPACE, ...) for SSH commands:
  # zsh reads ~/.zshenv and bash reads ~/.bashrc for non-interactive commands.
  {
    for v in PATH GOROOT GOBIN GOPATH GITHUB_WORKSPACE RUNNER_TEMP TMPDIR MISE_TRUSTED_CONFIG_PATHS; do
      [ -n "${!v:-}" ] && printf 'export %s=%q\n' "$v" "${!v}"
    done
    printf 'cd %q 2>/dev/null || true\n' "$GITHUB_WORKSPACE"
  } >"$HOME/.agent-bus-ci.env"
  for rc in .zshenv .bashrc; do
    grep -qs agent-bus-ci.env "$HOME/$rc" || echo '[ -f ~/.agent-bus-ci.env ] && . ~/.agent-bus-ci.env' >>"$HOME/$rc"
  done
  log "starting sshd on $ip:$port"
  /usr/sbin/sshd -f "$dir/sshd_config" -E "$dir/sshd.log"
  sleep 1
  [ -s "$dir/sshd.pid" ] && kill -0 "$(cat "$dir/sshd.pid")" || { cat "$dir/sshd.log"; exit 1; }
  {
    echo "ssh -p $port $(id -un)@$ip"
    echo "host: $(tailscale status --self --json | python3 -c 'import json,sys; print(json.load(sys.stdin)["Self"]["DNSName"])')"
    echo "hostkey: $(ssh-keygen -lf "$dir/host_ed25519.pub")"
    echo "runner: $(sw_vers -productName) $(sw_vers -productVersion) ($(uname -m)), $RUNNER_NAME"
    echo "workspace: $GITHUB_WORKSPACE"
  } >"$session_file"
  cat "$session_file"
  echo "end the session with: touch /tmp/done"
}

watch() {
  local last now n printed
  last=$(date +%s)
  printed=$last
  while sleep 15; do
    if [ -e /tmp/done ]; then log "/tmp/done found, ending"; break; fi
    now=$(date +%s)
    n=$(connections)
    if [ "$n" -gt 0 ]; then last=$now; fi
    if [ $(( now - last )) -ge "$idle_limit" ]; then
      log "no SSH connection for $(( (now - last) / 60 )) minutes, ending"
      break
    fi
    if [ $(( now - printed )) -ge 60 ]; then
      log "net: gw=$(route -n get default 2>/dev/null | awk '/gateway/{print $2}') ts=$(tailscale status --self 2>&1 | head -1 | awk '{print $1, $NF}') github=$(curl -s -o /dev/null -m 5 -w '%{http_code}' https://api.github.com || echo fail)"
      log "connections=$n $(head -1 "$session_file")"
      printed=$now
    fi
  done
  [ -s "$dir/sshd.pid" ] && kill "$(cat "$dir/sshd.pid")" 2>/dev/null || true
}

case "${1:-}" in
  start) start ;;
  watch) watch ;;
  *) echo "usage: $0 start|watch" >&2; exit 2 ;;
esac
