#!/usr/bin/env bash
# Runs the two-host browser spec, e2e/tests/portal-host.spec.ts: a second
# server and frontend on a stack that is already up, with the Portal on a host
# of its own. The other specs need one host, where customers use the app's
# address, so the stack's own server cannot serve both.
#
#   scripts/e2e-portal-host.sh <port>   # frontend on <port>, server on <port>+1
#
# The caller's environment carries the stack's settings (DATABASE_URL,
# REDIS_ADDR and so on); bin/server is built, and the frontend too unless
# E2E_FRONTEND=dev.
# scripts/test-all.sh runs it after the e2e suite: directly on a throwaway
# stack, else through `make e2e-portal-host`. E2E_PORTAL_HOST tells the spec
# that two hosts are expected, so a server with one host fails it.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

fe="${1:?usage: scripts/e2e-portal-host.sh <port>}"
be=$((fe + 1))
host=portal.localhost
logs=e2e/check-results
mkdir -p "$logs"

for port in "$fe" "$be"; do
  if curl -s -o /dev/null --max-time 2 "http://localhost:$port/"; then
    echo "e2e-portal-host: port $port is already in use" >&2
    exit 1
  fi
done

pids=()
# Vite serves from a child of npx, so what listens on our two ports is stopped
# as well as what was started here.
stop() {
  local pid
  for pid in ${pids[@]+"${pids[@]}"} $(lsof -t -iTCP:"$fe" -iTCP:"$be" -sTCP:LISTEN 2>/dev/null); do
    kill "$pid" 2>/dev/null || true
  done
  # The server ends its work first; the stack may be taken down after this.
  wait 2>/dev/null || true
}
trap stop EXIT
trap 'exit 130' INT TERM

PORT="$be" BASE_URL="http://localhost:$fe" PORTAL_HOST="$host" DEV_AUTO_LOGIN=true METRICS_ADDR=localhost:0 \
  ./bin/server < /dev/null > "$logs/portal-host.server.log" 2>&1 &
pids+=("$!")
# Without BASH_ENV: a CI step's file sets BACKEND_PORT in every bash script
# that starts, which would put the stack's own server behind this frontend.
env -u BASH_ENV BACKEND_PORT="$be" scripts/e2e-frontend.sh serve "$fe" < /dev/null > "$logs/portal-host.frontend.log" 2>&1 &
pids+=("$!")

# shellcheck source=scripts/lib/stack.sh
. scripts/lib/stack.sh
# answers <url> <name>: waits up to 60 s for it.
answers() {
  stack_wait_http "$1" 120 && return 0
  echo "e2e-portal-host: $2 did not answer at $1 (see $logs/portal-host.*.log)" >&2
  return 1
}
answers "http://localhost:$be/health/complete" "the server"
answers "http://localhost:$fe/" "the frontend"

# An output folder of its own: Playwright empties it at the start, and the e2e
# suite's traces are in test-results. No PW_SHARD: this is one file.
cd e2e
env -u PW_SHARD E2E_PORTAL_HOST="$host" APP_URL="http://localhost:$fe" API_BASE="http://localhost:$be" \
  npx playwright test tests/portal-host.spec.ts --output=test-results/portal-host
