#!/usr/bin/env bash
# Tests scripts/e2e-frontend.sh: which Vite command each mode runs. The script
# runs from a copy in a temporary tree, with a stand-in `npx` first on PATH
# that logs its arguments and FRONTEND_PORT instead of starting Vite.
#
#   scripts/e2e-frontend.test.sh
set -uo pipefail

repo="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
T="$(mktemp -d "${TMPDIR:-/tmp}/e2e-frontend-test.XXXXXX")"
trap 'rm -rf "$T"' EXIT
mkdir -p "$T/scripts" "$T/web" "$T/bin"
cp "$repo/scripts/e2e-frontend.sh" "$T/scripts/"
cat > "$T/bin/npx" << 'EOF'
#!/usr/bin/env bash
echo "$* FRONTEND_PORT=${FRONTEND_PORT:-}" >> "$NPX_LOG"
EOF
chmod +x "$T/bin/npx"
export PATH="$T/bin:$PATH" NPX_LOG="$T/npx.log"
unset E2E_FRONTEND FRONTEND_PORT

failures=0
check() {
  local name="$1"; shift
  if "$@"; then echo "  ok    $name"; else echo "  FAIL  $name"; failures=$((failures + 1)); fi
}

# run <E2E_FRONTEND or -> <args…>: runs the script, keeps its exit status in
# $rc and what npx was asked to run in $ran.
run() {
  local mode=$1; shift
  : > "$NPX_LOG"
  if [ "$mode" = - ]; then
    "$T/scripts/e2e-frontend.sh" "$@" > "$T/out" 2>&1
  else
    E2E_FRONTEND="$mode" "$T/scripts/e2e-frontend.sh" "$@" > "$T/out" 2>&1
  fi
  rc=$?
  ran="$(cat "$NPX_LOG")"
}
is() { [ "$1" = "$2" ]; }

run - build
check "the default builds without source maps" is "$ran" "vite build --sourcemap false --logLevel warn FRONTEND_PORT="
check "  and succeeds" is "$rc" 0

run - serve 4321
check "the default refuses to serve a missing build" is "$rc" 1
check "  and starts nothing" is "$ran" ""

touch "$T/web/index.html"; mkdir -p "$T/web/dist"; touch "$T/web/dist/index.html"
run - serve 4321
check "the default serves the build with vite preview on the port" is "$ran" "vite preview --port 4321 --strictPort FRONTEND_PORT="

run dev build
check "dev mode builds nothing" is "$ran" ""
check "  and succeeds" is "$rc" 0

run dev serve 4321
check "dev mode runs the Vite dev server on the port" is "$ran" "vite FRONTEND_PORT=4321"

run bogus build
check "an unknown mode is refused" is "$rc" 2
check "  before anything runs" is "$ran" ""

echo
if [ "$failures" -eq 0 ]; then echo "PASS"; else echo "FAIL ($failures)"; exit 1; fi
