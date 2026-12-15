#!/usr/bin/env bash
# How the Playwright suites' stacks serve the frontend. One place for the
# throwaway stacks (scripts/lib/stack.sh), `make ci-e2e` / `make ci-journeys`
# (scripts/ci-playwright.sh) and CircleCI's boot-e2e-stack.
#
#   scripts/e2e-frontend.sh build          # vite build into web/dist
#   scripts/e2e-frontend.sh serve <port>   # serve on <port> (runs in the foreground)
#
# E2E_FRONTEND picks the mode:
#   build (default)  `serve` runs `vite preview` on the files `build` made. A
#                    test opens the app about twice in a fresh browser context,
#                    and a bundled app loads several times faster than the dev
#                    server's thousands of unbundled modules.
#   dev              `build` does nothing and `serve` runs the Vite dev server,
#                    for a spec that needs dev-only behaviour.
# Both keep the dev server's /api, /health, /oauth, /.well-known and /mcp
# proxy to the backend on BACKEND_PORT (web/vite.config.ts; `vite preview`
# reuses server.proxy).
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/../web"

mode="${E2E_FRONTEND:-build}"
case "$mode" in
  build|dev) ;;
  *) echo "e2e-frontend: E2E_FRONTEND must be build or dev, not '$mode'" >&2; exit 2 ;;
esac

case "${1:-}" in
  build)
    [ "$mode" = build ] || exit 0
    start=$SECONDS
    # No source maps: nothing reads them in a test run, and they double the build.
    npx vite build --sourcemap false --logLevel warn
    echo "e2e-frontend: built web/dist in $((SECONDS - start))s"
    ;;
  serve)
    port="${2:?usage: scripts/e2e-frontend.sh serve <port>}"
    if [ "$mode" = build ]; then
      [ -f dist/index.html ] || { echo "e2e-frontend: web/dist is missing; run scripts/e2e-frontend.sh build first" >&2; exit 1; }
      exec npx vite preview --port "$port" --strictPort
    fi
    FRONTEND_PORT="$port" exec npx vite
    ;;
  *) echo "usage: scripts/e2e-frontend.sh build | serve <port>" >&2; exit 2 ;;
esac
