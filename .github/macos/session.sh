#!/usr/bin/env bash
# Open a tmate session on a GitHub-hosted macOS runner for the manual test plan
# (specs/2026-12-05-macos/TestPlan.md) and keep the job alive while someone is
# connected.
#
#   session.sh start   open the session, write its address to $SESSION_FILE
#   session.sh watch   block until the session should end, then close it
#
# The tmate server is a daemon, so it outlives the `start` step; the runner
# only cleans up orphan processes at the end of the job.
#
# Only the keys in authorized_keys (next to this script) can connect, so the
# SSH address may appear in the public log. The address is also written to
# $SESSION_FILE, which the workflow uploads as an artifact between the two
# steps (job logs are not served until a job ends).
#
# The session ends when `touch /tmp/done` is run on the runner, when the tmate
# server goes away, after IDLE_MINUTES without a connected client, or at the
# job's timeout.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
idle_limit=$(( ${IDLE_MINUTES:-30} * 60 ))
session_file=${SESSION_FILE:-$RUNNER_TEMP/tmate-session.txt}
sock=/tmp/tmate.sock
tm() { tmate -S "$sock" "$@"; }

start() {
  command -v tmate >/dev/null || brew install tmate
  tmate -S "$sock" -a "$here/authorized_keys" new-session -d -s plan -c "$GITHUB_WORKSPACE"
  tm wait tmate-ready
  local ssh_cmd
  ssh_cmd=$(tm display -p '#{tmate_ssh}')
  {
    echo "$ssh_cmd"
    echo "runner: $(sw_vers -productName) $(sw_vers -productVersion) ($(uname -m)), $RUNNER_NAME"
    echo "workspace: $GITHUB_WORKSPACE"
  } >"$session_file"
  cat "$session_file"
  echo "end the session with: touch /tmp/done"
}

watch() {
  local ssh_cmd last printed now clients
  ssh_cmd=$(head -1 "$session_file")
  last=$(date +%s)
  printed=$last
  while sleep 15; do
    if [ -e /tmp/done ]; then echo "/tmp/done found, ending"; break; fi
    if ! tm has-session 2>/dev/null; then echo "tmate session gone, ending"; break; fi
    now=$(date +%s)
    clients=$(tm display -p '#{tmate_num_clients}' 2>/dev/null || echo 0)
    if [ "${clients:-0}" -gt 0 ]; then last=$now; fi
    if [ $(( now - last )) -ge "$idle_limit" ]; then
      echo "no client for $(( (now - last) / 60 )) minutes, ending"
      break
    fi
    if [ $(( now - printed )) -ge 300 ]; then
      echo "$(date -u +%H:%M:%S) clients=$clients $ssh_cmd"
      printed=$now
    fi
  done
  tm kill-server 2>/dev/null || true
}

case "${1:-}" in
  start) start ;;
  watch) watch ;;
  *) echo "usage: $0 start|watch" >&2; exit 2 ;;
esac
