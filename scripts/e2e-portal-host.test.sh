#!/usr/bin/env bash
# Tests scripts/e2e-portal-host.sh: what it starts and with which settings. The
# script runs from a copy in a temporary tree. The server, the frontend script
# and npx are stand-ins that log what they get; curl and lsof are stubs.
#
#   scripts/e2e-portal-host.test.sh
set -uo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
# shellcheck source=scripts/lib/test-check.sh
. "$root/scripts/lib/test-check.sh"
T="$(mktemp -d "${TMPDIR:-/tmp}/e2e-portal-host-test.XXXXXX")"
trap 'rm -rf "$T"' EXIT
repo="$T/repo"
mkdir -p "$repo/scripts/lib" "$repo/bin" "$repo/e2e" "$T/bin"
cp "$root/scripts/e2e-portal-host.sh" "$repo/scripts/"
cp "$root/scripts/lib/stack.sh" "$root/scripts/lib/stack-slots.sh" "$repo/scripts/lib/"

# The server and npx are not bash, so they are sh stand-ins. The frontend
# script is bash, as the real one: a bash script reads BASH_ENV when it starts.
printf '#!/bin/sh\necho "PORT=$PORT PORTAL_HOST=$PORTAL_HOST BASE_URL=$BASE_URL" > "%s/server.log"\ntouch "%s/up"\nexec sleep 30\n' "$T" "$T" > "$repo/bin/server"
printf '#!/usr/bin/env bash\necho "$* BACKEND_PORT=$BACKEND_PORT" > "%s/frontend.log"\nexec sleep 30\n' "$T" > "$repo/scripts/e2e-frontend.sh"
printf '#!/bin/sh\necho "$* E2E_PORTAL_HOST=$E2E_PORTAL_HOST APP_URL=$APP_URL API_BASE=$API_BASE PW_SHARD=${PW_SHARD:-unset}" > "%s/npx.log"\nexit "${NPX_RC:-0}"\n' "$T" > "$T/bin/npx"
# curl answers once both stand-ins run: before that the ports are free.
printf '#!/bin/sh\n[ -e "%s/up" ] && [ -s "%s/frontend.log" ]\n' "$T" "$T" > "$T/bin/curl"
printf '#!/bin/sh\nexit 0\n' > "$T/bin/lsof"
chmod +x "$repo/bin/server" "$repo/scripts/e2e-frontend.sh" "$T/bin"/*
export PATH="$T/bin:$PATH"

# After a failed check: what the script printed and what the stand-ins logged.
on_fail() { sed 's/^/    /' "$T/out" "$T"/*.log 2> /dev/null | tail -20; }

echo "a run inside a CI step, whose BASH_ENV names the one-host stack's ports"
printf 'export PORT=9001 BACKEND_PORT=9001 FRONTEND_PORT=9000 PW_SHARD=1/1\n' > "$T/bash-env"
BASH_ENV="$T/bash-env" "$repo/scripts/e2e-portal-host.sh" 9016 > "$T/out" 2>&1
check "a passing spec: the script ends with 0" is "$?" 0
check "the server: the next port, the Portal's host, the frontend's address" is "$(cat "$T/server.log" 2> /dev/null)" "PORT=9017 PORTAL_HOST=portal.localhost BASE_URL=http://localhost:9016"
check "the frontend: its port, and the second server behind it" is "$(cat "$T/frontend.log" 2> /dev/null)" "serve 9016 BACKEND_PORT=9017"
check "the spec: both addresses, two hosts expected, no shard" is "$(cat "$T/npx.log" 2> /dev/null)" "playwright test tests/portal-host.spec.ts --output=test-results/portal-host E2E_PORTAL_HOST=portal.localhost APP_URL=http://localhost:9016 API_BASE=http://localhost:9017 PW_SHARD=unset"

echo "a failing spec fails the script"
rm -f "$T/up" "$T"/*.log
NPX_RC=3 BASH_ENV="$T/bash-env" "$repo/scripts/e2e-portal-host.sh" 9016 > "$T/out" 2>&1
check "the script ends with the spec's exit status" is "$?" 3

finish
