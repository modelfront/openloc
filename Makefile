.PHONY: e2e-portal-host dev dev-down dev-restart dev-logs seed-spellcheck seed-task-matrix seed-task-statuses seed-task-parts seed-filtered-view seed-ai-steps seed-analysis seed-multi-file seed-all seed-docs docs-screenshots journeys-parallel ports-free \
       run watch test test-short test-integration ci-go ci-types check-sqlc ci-web ci-web-build ci-images ci-lint ci-wordseg ci-e2e ci-journeys check-go-short check-tsc check-licenses scan-secrets scan-vulns lint fmt vet \
       migrate-up migrate-down migrate-status migrate-create integrations-dev \
       sqlc types frontend build clean check e2e reset reset-storage seed \
       sidecar sidecar-test selfhost help

# --- Config (dev instance) ---
# Dev "instance" config. Each checkout runs in a 20-wide port block in the
# 9000s (BASE(N)=9000+(N-1)*20) so it never touches the common dev ports that
# clash with other apps. The instance-1 defaults below let a checkout with no
# instance.conf run as the original. An optional, git-ignored instance.conf
# (`KEY = value` lines for the ports below and COMPOSE_PROJECT_NAME) overrides
# these through the `-include`, so multiple checkouts run side-by-side. `export` pushes them into every recipe shell
# (air, go run, seed, docker compose) so the backend + Compose target this
# instance's infra instead of the code defaults.
FRONTEND_PORT        ?= 9000
BACKEND_PORT         ?= 9001
POSTGRES_PORT        ?= 9002
REDIS_PORT           ?= 9003
# S3-compatible storage (SeaweedFS): API and file browser.
S3_PORT              ?= 9004
S3_UI_PORT           ?= 9005
PARSER_PORT          ?= 9007
LANGUAGETOOL_PORT    ?= 9008
ELASTICSEARCH_PORT   ?= 9010
COMPOSE_PROJECT_NAME ?= openloc

DATABASE_URL       ?= postgres://openloc:openloc@localhost:$(POSTGRES_PORT)/openloc?sslmode=disable
PORT               ?= $(BACKEND_PORT)
REDIS_ADDR         ?= localhost:$(REDIS_PORT)
S3_ENDPOINT        ?= http://localhost:$(S3_PORT)
PARSER_SIDECAR_URL ?= http://localhost:$(PARSER_PORT)
SPELLCHECK_LT_URL  ?= http://localhost:$(LANGUAGETOOL_PORT)/v2/check
ELASTICSEARCH_URL  ?= http://localhost:$(ELASTICSEARCH_PORT)
# The dev compose file's `elastic` password: a public dev default, like postgres'.
ELASTICSEARCH_PASSWORD ?= openloc
# The TM search alias. Dev instances share one Elasticsearch, so each one's
# instance.conf names its own.
ELASTICSEARCH_INDEX ?= openloc-tm
BASE_URL           ?= http://localhost:$(FRONTEND_PORT)
APP_URL            ?= http://localhost:$(FRONTEND_PORT)
API_BASE           ?= http://localhost:$(BACKEND_PORT)
# The seed's platform admin (internal/seedid OperatorEmail): reads reported issues.
PLATFORM_ADMIN_EMAILS ?= ops@operators.example.com
# Docker services `make dev` and `make fresh` start, comma-separated; empty
# starts all. An instance.conf can leave out services it shares with other checkouts.
DEV_SERVICES       ?=

-include instance.conf

# The Prometheus /metrics listener: the block's +9 port, on localhost only, so
# side-by-side checkouts and the server's :9091 default never clash.
METRICS_PORT ?= $(shell expr $(FRONTEND_PORT) + 9)
METRICS_ADDR ?= localhost:$(METRICS_PORT)

# The Store this server talks to: the block's +11 port, where the E2E
# specs start a fake store (e2e/tests/app-store.spec.ts) and a local store
# service can listen. Set APP_STORE_URL to use another store.
APP_STORE_PORT ?= $(shell expr $(FRONTEND_PORT) + 11)
APP_STORE_URL  ?= http://localhost:$(APP_STORE_PORT)

# The pre-installed integrations a dev server installs at `make migrate-up`:
# the locked ones, Store-signed from the Store (or, with INTEGRATIONS_SRC set
# to a folder of their sources, built from it), and the mock MT
# integration, signed with a development Store key that lives in the user
# cache folder (scripts/integrations-dev.sh). Production never reads this folder: its image
# has its own, from integrations.lock. EXTENSION_TRUSTED_KEYS trusts the key; a
# value of your own replaces it, so add the development key to it. Recursive,
# so a recipe reads the file after `integrations-dev` wrote it.
INTEGRATIONS_DEV_DIR       ?= $(CURDIR)/.integrations-dev
EXTENSION_PREINSTALLED_DIR ?= $(INTEGRATIONS_DEV_DIR)
ifeq ($(EXTENSION_TRUSTED_KEYS),)
EXTENSION_TRUSTED_KEYS = $(shell cat "$(INTEGRATIONS_DEV_DIR)/trusted-keys" 2>/dev/null)
endif

# The issue tracker this server reports to: the block's +14 port, where the
# E2E specs start a fake tracker (e2e/tests/app-store.spec.ts). Point it at
# a local tracker (make dev in its repository: http://localhost:7400) to try
# the real one; it answers only with the Store's instance key.
TRACKER_PORT ?= $(shell expr $(FRONTEND_PORT) + 14)
TRACKER_URL  ?= http://localhost:$(TRACKER_PORT)
# Platform admins get the support team's view of Reported issues at
# /platform/issues, as on a server the tracker names; the E2E fake tracker
# gives it to the emails a spec names.
TRACKER_TEAM_VIEW ?= true
# The Portal's own host: `make fresh PORTAL_HOST=portal.localhost` serves it at
# http://portal.localhost:$(FRONTEND_PORT). Empty = the Portal is on BASE_URL.
PORTAL_HOST ?=

comma            := ,
DEV_SERVICE_ARGS  = $(subst $(comma), ,$(DEV_SERVICES))
# `server migrate` creates the storage bucket, and a SeaweedFS container that
# has only started refuses the connection: wait for its health check (30 tries
# 2 s apart).
WAIT_STORAGE      = docker compose up -d --wait --wait-timeout 120 seaweedfs

BIN          := bin/server
FRONTEND_URL := http://localhost:$(FRONTEND_PORT)

# --- Go-installed dev tools ---
# `go install` puts these in GOPATH/bin, which is NOT on PATH on every dev box
# (it isn't in the default macOS /etc/paths). When it's absent, `goose`/`air`
# fail with "command not found" — even right after `go install` succeeds. Prefer
# PATH, fall back to GOPATH/bin, so both setups work. Call these via the vars.
GO_BIN := $(shell go env GOPATH 2>/dev/null)/bin
GOOSE  ?= $(shell command -v goose 2>/dev/null || echo $(GO_BIN)/goose)
AIR    ?= $(shell command -v air   2>/dev/null || echo $(GO_BIN)/air)

export INSTANCE COMPOSE_PROJECT_NAME
export FRONTEND_PORT BACKEND_PORT POSTGRES_PORT REDIS_PORT S3_PORT S3_UI_PORT PARSER_PORT LANGUAGETOOL_PORT ELASTICSEARCH_PORT
export DATABASE_URL PORT REDIS_ADDR S3_ENDPOINT PARSER_SIDECAR_URL SPELLCHECK_LT_URL ELASTICSEARCH_URL ELASTICSEARCH_PASSWORD ELASTICSEARCH_INDEX BASE_URL APP_URL API_BASE METRICS_ADDR
export PORTAL_HOST PLATFORM_ADMIN_EMAILS APP_STORE_URL TRACKER_URL TRACKER_TEAM_VIEW
export EXTENSION_PREINSTALLED_DIR EXTENSION_TRUSTED_KEYS
# The client id the browser test signs in with (e2e/tests/connector-sign-in.spec.ts).
INTEGRATION_SIGN_IN_CLIENTS ?= mocksignin=e2e-client
export INTEGRATION_SIGN_IN_CLIENTS

# Local Go builds use -trimpath, as local scripts/test-all.sh runs do: Go's
# build cache then keys a package by its import path, not its folder, so all
# worktrees share one copy instead of each adding its own. CI keeps the default.
ifndef CI
ifeq ($(filter -trimpath,$(GOFLAGS)),)
GOFLAGS += -trimpath
endif
export GOFLAGS
endif

# Cross-platform browser open
OPEN_CMD := $(shell command -v xdg-open 2>/dev/null || command -v open 2>/dev/null || echo "")

# --- Self-host ---

selfhost: ## Run OpenLoc for real use (deploy/): published images on a release tag, built from this checkout otherwise; see deploy/README.md
	@deploy/selfhost.sh

# --- Dev environment ---

dev: ## Start dev dependencies (postgres, redis, seaweedfs, …)
	docker compose up -d $(DEV_SERVICE_ARGS)
	@echo "Waiting for postgres..."
	@until docker compose exec -T postgres pg_isready -U openloc > /dev/null 2>&1; do sleep 0.5; done
	@echo "Waiting for SeaweedFS..."
	@$(WAIT_STORAGE)
	@echo "Dependencies ready. Run 'make migrate-up' then 'make watch'."

dev-down: ## Stop dev dependencies
	docker compose down

dev-restart: ## Restart dev dependencies
	docker compose restart

dev-logs: ## Tail dev dependency logs
	docker compose logs -f

# --- App ---

run: ## Run the server (no reload)
	go run ./cmd/server

watch: integrations-dev ## Migrate and install the pre-installed integrations, then run backend + frontend with live reload
	@if [ ! -x "$(AIR)" ] && ! command -v air > /dev/null 2>&1; then \
		echo "Installing air..."; \
		go install github.com/air-verse/air@latest; \
	fi
	@# Bare `air` here failed with "command not found" right after the install
	@# above, because GOPATH/bin isn't on PATH on this box.
	@[ -x "$(AIR)" ] || { echo "air still not found at $(AIR) — check 'go env GOPATH'"; exit 1; }
	@# npm writes node_modules/.package-lock.json only after a complete install:
	@# missing means never or not finished, older than package-lock.json means a
	@# pull changed the dependencies since.
	@[ web/node_modules/.package-lock.json -nt web/package-lock.json ] || { echo "Installing frontend dependencies..."; cd web && npm ci --no-audit --no-fund; }
	@# Dev sign-in warning. Only `fresh` sets DEV_AUTO_LOGIN, and there
	@# are no Google/Microsoft creds in dev — so under `watch` the login page
	@# renders NO buttons, just "Contact your administrator for access.". That
	@# looks exactly like an auth bug, so say it out loud instead of dead-ending.
	@if [ "$$DEV_AUTO_LOGIN" != "true" ]; then \
		echo ""; \
		echo "\033[33m⚠  DEV_AUTO_LOGIN is not set — dev sign-in is DISABLED.\033[0m"; \
		echo "\033[33m   The login page will show no buttons, only \"Contact your administrator\".\033[0m"; \
		echo "\033[33m   To sign in: use 'make fresh', or 'export DEV_AUTO_LOGIN=true' first.\033[0m"; \
		echo ""; \
	fi
	@# Kill orphan Vite/Air/esbuild processes from previous runs to avoid stale servers
	@$(MAKE) -s kill >/dev/null
	@scripts/go-cache-trim.sh || true
	@$(MAKE) -s migrate-up
	@sleep 0.5
	@# A local dev server is a developer's own: dev mode lets a custom
	@# integration call a vendor on this machine and logs its output.
	@trap 'kill 0' EXIT; \
	EXTENSION_DEV_MODE=on $(AIR) & \
	cd web && npm run dev & \
	sleep 2 && [ -n "$(OPEN_CMD)" ] && $(OPEN_CMD) $(FRONTEND_URL) & \
	wait

build: ## Build server binary
	go build -o $(BIN) ./cmd/server

clean: ## Remove build artifacts
	rm -f server seed
	rm -rf tmp/

# --- Test & lint ---

# Package parallelism for the integration suites: each package starts its own
# Postgres testcontainer, so size this to DOCKER's capacity (`docker info
# --format '{{.NCPU}}'`), not the host's — Go's GOMAXPROCS default oversubscribes
# the VM and wedges the daemon. scripts/test-all.sh keeps a matching default and
# omits the cap on CI, where the daemon is native.
GO_TEST_P ?= 4

test: ## Run all tests including integration (requires Docker) — quiet; only failures expand
	go test ./... -count=1 -p $(GO_TEST_P)

test-short: ## Run unit tests only (skip integration) — quiet
	go test ./... -short -count=1

test-integration: ## Run only integration tests (requires Docker) — quiet
	go test ./... -count=1 -p $(GO_TEST_P) -run Integration

test-ci: ## Same as test but verbose (every test name + log). For local debugging.
	go test ./... -v -count=1 -p $(GO_TEST_P)

test-ci-short: ## Same as test-short but verbose. Local debugging — see test-ci.
	go test ./... -v -short -count=1

# CI runs these targets. Run them locally to get the same checks.
ci-go: ## CI: build, vet and test the Go code, integration tests included (needs Docker)
	go build ./...
	go vet ./...
	go test ./... -count=1

ci-web: ## CI: install, typecheck and unit-test the frontend (Node 24)
	cd web && npm ci --no-audit --no-fund && npx tsc -b && npm test

# The production image's frontend build (`npm run build`: tsc, then vite with
# source maps) runs under a fixed Node heap, the ARG WEB_BUILD_HEAP_MB in
# dockerfiles/openloc.dockerfile, and fails above it with "JavaScript heap out
# of memory". ci-web-build runs the same two steps under that heap less
# WEB_BUILD_HEAP_MARGIN_MB, so a pull request that outgrows it fails in CI
# before an image build does. The margin covers CI machines whose CPU differs
# from the image build's: V8 gives up sooner where garbage collection takes
# most of the time. The heap value is checked first, because Node ignores a
# malformed --max-old-space-size and runs with its default heap.
IMAGE_WEB_HEAP_MB = $(shell sed -n 's/^ARG WEB_BUILD_HEAP_MB=//p' dockerfiles/openloc.dockerfile)
WEB_BUILD_HEAP_MARGIN_MB = 50
WEB_BUILD_HEAP_MB ?= $(shell expr $(IMAGE_WEB_HEAP_MB) - $(WEB_BUILD_HEAP_MARGIN_MB) 2>/dev/null)

ci-web-build: ## CI: the production frontend build (tsc, then vite with source maps) under the image build's Node heap less WEB_BUILD_HEAP_MARGIN_MB (Node 24; after npm ci in web/)
	@case "$(IMAGE_WEB_HEAP_MB):$(WEB_BUILD_HEAP_MB)" in :*|*:|*[!0-9:]*) \
	  echo "ci-web-build: needs one ARG WEB_BUILD_HEAP_MB=<MB> in dockerfiles/openloc.dockerfile and a whole number of MB (got '$(IMAGE_WEB_HEAP_MB)', '$(WEB_BUILD_HEAP_MB)')"; exit 1 ;; esac
	@out=$$(mktemp -d) && \
	if (cd web && export NODE_OPTIONS=--max-old-space-size=$(WEB_BUILD_HEAP_MB) && npx tsc -b --force && \
	    env -u HONEYBADGER_API_KEY -u VERSION npx vite build --outDir "$$out" --emptyOutDir); then \
	  rm -rf "$$out"; echo "ci-web-build: the build fits in $(WEB_BUILD_HEAP_MB) MB of Node heap"; \
	else rm -rf "$$out"; echo "ci-web-build: the build failed. If the log says \"JavaScript heap out of memory\", it needs more than $(WEB_BUILD_HEAP_MB) MB of Node heap, too close to the $(IMAGE_WEB_HEAP_MB) MB the production image build has (ARG WEB_BUILD_HEAP_MB in dockerfiles/openloc.dockerfile)"; exit 1; fi

# The platforms images.yml publishes, so a merge proves a release can build.
IMAGE_PLATFORMS ?= linux/amd64,linux/arm64

ci-images: ## CI: build both production images for every published platform, without pushing them (buildx; IMAGE_PLATFORMS=linux/amd64 for one)
	docker buildx build --platform $(IMAGE_PLATFORMS) -f dockerfiles/openloc.dockerfile .
	docker buildx build --platform $(IMAGE_PLATFORMS) -f dockerfiles/openloc-docparser.dockerfile .

ci-types: ## CI: the TypeScript types tygo generates match the committed web/src/types
	@tmp=$$(mktemp -d) && cp -R web/src/types "$$tmp/types" && $(TYGO) generate && \
	if diff -ru "$$tmp/types" web/src/types; then rm -rf "$$tmp"; \
	else rm -rf "$$tmp"; echo "web/src/types is stale: run 'make types' and commit the result"; exit 1; fi

ci-wordseg: ## CI: run the Rust unit tests, then rebuild internal/wordseg/wordseg.wasm and its licenses/ with the pinned Rust on linux/arm64 and fail when they differ from the files in the tree (Docker, or a linux/arm64 machine with rustup)
	$(MAKE) -C internal/wordseg test
	@tmp=$$(mktemp -d) && cp -R internal/wordseg/wordseg.wasm internal/wordseg/licenses "$$tmp/" && \
	$(MAKE) -C internal/wordseg -B && \
	if cmp -s "$$tmp/wordseg.wasm" internal/wordseg/wordseg.wasm && diff -r "$$tmp/licenses" internal/wordseg/licenses; then \
	  rm -rf "$$tmp"; echo "ci-wordseg: the rebuild matches the files in the tree"; \
	else rm -rf "$$tmp"; echo "ci-wordseg: a rebuild changes wordseg.wasm or licenses/: run 'make -C internal/wordseg' and commit the result"; exit 1; fi

check-sqlc: ## The committed output of make sqlc (sqlcgen, mock querier stubs) matches the queries (needs the sqlc version it was generated with; tested by scripts/check-sqlc.test.sh)
	scripts/check-sqlc.sh

ci-lint: ## CI: frontend eslint with zero problems and the production-only import check (Node 24)
	cd web && npm ci --no-audit --no-fund
	bash scripts/lint-guards.sh

# Quick checks without the database tests. CI runs the full ci-go and ci-web
# instead.
check-go-short: ## Build, vet and run the Go tests without the database ones (-short, no Docker)
	go build ./...
	go vet ./...
	go test ./... -short -count=1

check-tsc: ## Install and type-check the frontend (Node 24)
	cd web && npm ci --no-audit --no-fund && npx tsc -b

check-licenses: ## Build both images and fail when a package they ship has a license outside the allowlist (copyleft other than MPL-2.0, or unknown), unless dependency-license-exceptions.toml accepts it (Docker); its own test runs first
	scripts/check-licenses-test.sh
	scripts/check-licenses.sh

# Scanners to run locally. CI does not run them.
# They run from pinned images, so neither needs a local install. Run them on a
# clean checkout: node_modules folders would be scanned too.
GITLEAKS_IMAGE ?= ghcr.io/gitleaks/gitleaks:v8.30.1@sha256:c00b6bd0aeb3071cbcb79009cb16a60dd9e0a7c60e2be9ab65d25e6bc8abbb7f
OSV_IMAGE      ?= ghcr.io/google/osv-scanner:v2.6.0@sha256:afd838850ac1a0fcc15ff4a041dc9ba11123c3f0d2666217a5f0fcf9222b55fa

scan-secrets: ## Scan the tree for secrets with gitleaks (Docker); a test fixture carries a `gitleaks:allow` comment
	docker run --rm -v "$(CURDIR):/repo:ro" -w /repo $(GITLEAKS_IMAGE) dir --no-banner --redact --exit-code 1 .

scan-vulns: ## Known vulnerabilities in Go, npm and Python dependencies with osv-scanner (Docker); accepted ones are in osv-scanner.toml
	@# No call analysis: it builds the Go call graph, which the image has no Go
	@# toolchain for and which runs out of memory in a small Docker VM.
	docker run --rm -v "$(CURDIR):/src:ro" $(OSV_IMAGE) scan source --no-call-analysis=all --config=/src/osv-scanner.toml -r /src

ci-e2e: ## CI: boot the dev stack and run the Playwright e2e suite (Docker, Go, Node 24); PW_SHARD=1/2 runs one shard
	bash scripts/ci-playwright.sh e2e

ci-journeys: ## CI: boot the dev stack and run the Playwright journey suite (Docker, Go, Node 24); PW_SHARD=1/3 runs one shard
	bash scripts/ci-playwright.sh journeys

lint: ## Run golangci-lint
	golangci-lint run ./...

fmt: ## Format code
	gofmt -w .
	goimports -local openloc -w .

vet: ## Run go vet
	go vet ./...

# --- Database ---

integrations-dev: ## Build the folder of pre-installed integrations a dev server installs (INTEGRATIONS_DEV_DIR) and print the key that trusts them; INTEGRATIONS_DEV_FORCE=1 rebuilds
	@keys=$$(scripts/integrations-dev.sh "$(INTEGRATIONS_DEV_DIR)") && echo "EXTENSION_TRUSTED_KEYS=$$keys"

migrate-up: integrations-dev ## Run all pending migrations (out of order too) and install the pre-installed integrations: `server migrate`, as a deploy
	go run ./cmd/server migrate

migrate-down: ## Roll back last migration
	$(GOOSE) -dir internal/database/migrations postgres "$(DATABASE_URL)" down

migrate-status: ## Show migration status
	$(GOOSE) -dir internal/database/migrations postgres "$(DATABASE_URL)" status

migrate-create: ## Create a new migration (usage: make migrate-create NAME=add_users)
	$(GOOSE) -dir internal/database/migrations create $(NAME) sql

# --- Seed & Reset ---

seed: ## Seed demo data (tenant + admin user)
	go run ./cmd/seed

seed-spellcheck: ## Create the "Spellcheck QA" project for manual spell check testing
	go run ./cmd/seed-spellcheck

seed-task-matrix: ## Create the "Task Matrix Showcase" project: every Tasks/Files state
	go run ./cmd/seed-task-matrix

seed-task-statuses: ## Create the "All task statuses" project: 2 files × 5 languages, one task state per job, editable (run by `make reset`)
	go run ./cmd/seed-task-statuses

seed-task-parts: ## Create the "Split task" project: one 40-segment file whose Translation task is split between two linguists (run by `make reset`)
	go run ./cmd/seed-task-parts

seed-filtered-view: ## Create the "Views" project (three files joined in a view) and "Views: many TM matches" (six files to try the dialog on; run by `make reset`)
	go run ./cmd/seed-filtered-view

seed-ai-steps: ## Create the "AI step states" project: Hybrid → AI workflow, an AI run failed and one running in each step (run by `make reset`)
	go run ./cmd/seed-ai-steps

seed-analysis: ## Create the "Analysis export demo" project: 5 files × 5 languages and one completed analysis with realistic numbers (run by `make reset`)
	go run ./cmd/seed-analysis

seed-multi-file: ## Create the "App strings (many small files)" project: 40 short screens × 2 languages for the multi-file editor (run by `make reset`)
	go run ./cmd/seed-multi-file

seed-all: ## Seed the full demo set `make reset` loads (seed, task statuses, AI steps, analysis, many small files, split task)
	@$(MAKE) seed
	@$(MAKE) seed-task-statuses
	@$(MAKE) seed-ai-steps
	@$(MAKE) seed-analysis
	@$(MAKE) seed-multi-file
	@$(MAKE) seed-task-parts
	@$(MAKE) seed-filtered-view

# `make reset` refuses to drop a database something is still connected to (a
# dev server, a psql session) and says so; FORCE=1 ends those sessions and drops
# anyway. The server reconnects by itself.
RESET_FORCE_SQL := $(if $(FORCE),WITH (FORCE),)

reset: reset-storage ## Drop + recreate DB, wipe the storage bucket, run migrations, seed. Refuses while a server is connected; FORCE=1 drops anyway
	@echo "==> Dropping and recreating database..."
	@docker compose exec -T postgres psql -U openloc -d postgres -v ON_ERROR_STOP=1 \
	  -c "DROP DATABASE IF EXISTS openloc $(RESET_FORCE_SQL);" -c "CREATE DATABASE openloc OWNER openloc;" \
	  || { echo "✗ reset stopped: something is still connected to the database (a dev server?). Stop it, or run: make reset FORCE=1" >&2; exit 1; }
	@echo "==> Running migrations..."
	@$(MAKE) migrate-up
	@echo "==> Seeding data..."
	@$(MAKE) seed-all
	@echo "==> Reset complete ✓"

reset-storage: ## Wipe the dev storage bucket. Pairs with `reset` to keep DB + storage consistent.
	@# Deletes the bucket with everything in it and creates it again empty, so
	@# stored files match the freshly seeded database. Two weed shell calls:
	@# weed shell exits 1 when any command fails, and deleting a bucket that
	@# doesn't exist yet (fresh stack) must not stop the create. The create's
	@# status is the target's, so a down container still fails loudly.
	@echo "==> Wiping storage bucket 'openloc'..."
	@docker compose exec -T seaweedfs sh -c 'printf "s3.bucket.delete -name openloc\n" | weed shell -master=localhost:9333 >/dev/null 2>&1; printf "s3.bucket.create -name openloc\n" | weed shell -master=localhost:9333 >/dev/null 2>&1'
	@echo "==> Storage wiped ✓"

# --- Codegen ---

sqlc: ## Generate sqlc code + regenerate mock querier stubs (pipeline + worker)
	sqlc generate
	cd internal/pipeline && go run gen_mock_querier.go
	cd internal/worker && go run gen_mock_querier.go

# Pinned: a tygo release can change its output, and ci-types compares it with
# the committed files.
TYGO := go run github.com/gzuidhof/tygo@v0.2.21

types: ## Generate TypeScript types from Go structs (tygo)
	$(TYGO) generate
	@echo "✓ Generated web/src/types/generated.ts"
	@# Built-in palettes: Go is the source of truth, and the
	@# frontend needs them as a bundled constant because palettes resolve before
	@# first paint. tygo emits types, not values, so this is a separate step.
	cd internal/appearance && go run gen_ts_palettes.go

# --- Pre-flight check ---

check: ## Run all pre-flight checks (build, test, typecheck, sqlc)
	@echo "==> Go build..."
	@go build ./...
	@echo "==> Go tests (short)..."
	@go test -short -count=1 ./...
	@echo "==> Frontend build (tsc + vite — matches Docker)..."
	@cd web && npm run build
	@echo "==> All checks passed ✓"

# --- E2E tests ---

e2e: ## Run Playwright E2E tests (requires running backend + frontend); GATE_E2E_TESTS narrows to file:line locations or spec files
	cd e2e && npx playwright test $$GATE_E2E_TESTS

# A second server and frontend on the block's +16 and +17 ports. Outside CI the
# frontend is the Vite dev server, so no build is needed.
e2e-portal-host: ## Run the two-host spec against the running stack's data (scripts/e2e-portal-host.sh)
	go build -o $(BIN) ./cmd/server
	E2E_FRONTEND=$${E2E_FRONTEND:-$(if $(CI),build,dev)} scripts/e2e-portal-host.sh $$(( $(FRONTEND_PORT) + 16 ))

e2e-headed: ## Run E2E tests with visible browser
	cd e2e && npx playwright test --headed

e2e-ui: ## Open Playwright UI mode
	cd e2e && npx playwright test --ui

journeys: ## Run journey tests headless (results written to e2e/journey-results.json); GATE_JOURNEYS_TESTS narrows them
	cd e2e && npx playwright test --config=playwright.journeys.config.ts $$GATE_JOURNEYS_TESTS

journeys-parallel: ## Run journeys as N isolated sharded stacks (default 3, ~2x faster); ARGS=--on-dev puts shard 1 on the dev instance
	bash scripts/journeys-parallel.sh $(SHARDS) $(ARGS)

journeys-headed: ## Run journey tests with visible browser
	cd e2e && npx playwright test --config=playwright.journeys.config.ts --headed

seed-docs: ## Add the realistic dataset the help-page screenshots are taken from (on top of make seed; no-op if present)
	go run ./cmd/seed-docs

docs-screenshots: seed-docs ## Re-shoot the help-page screenshots (fresh DB first: make kill && make reset && make fresh)
	cd e2e && npx playwright test --config=playwright.docs.config.ts

# --- Parser sidecar (Python) ---

sidecar: ## Start parser sidecar in Docker (dev mode, live reload)
	docker compose up -d parser-sidecar

sidecar-test: ## Run parser sidecar Python tests (inside Docker)
	docker compose exec parser-sidecar python -m pytest tests/ -v

# Runs uv from an untagged build of the sidecar dev image, so it never
# replaces the image a running compose stack uses.
sidecar-lock: ## Update the parser sidecar's uv.lock from pyproject.toml (UPGRADE=1 bumps every pin)
	docker run --rm -v "$(CURDIR)/sidecars/parser:/app" -w /app \
		$$(docker build -q -f dockerfiles/openloc-docparser.dev.dockerfile .) \
		uv lock $(if $(UPGRADE),--upgrade)

# --- Frontend ---

frontend: ## Start frontend dev server (no backend)
	@$(MAKE) -s kill >/dev/null
	@sleep 0.5
	cd web && npm run dev

kill: ## Kill THIS checkout's dev processes and free its backend/frontend ports (leaves other checkouts alone)
	@# Other checkouts may run side-by-side on their own port blocks. The
	@# vite/esbuild pkills are anchored to $(CURDIR)/web so they only match processes
	@# launched from THIS checkout, not from a worktree nested under it — a bare
	@# `pkill -x air` / `pkill -f vite` would also kill the other instance's
	@# servers. air/npm listeners are freed by the port-based kills below.
	@-pkill -9 -f "$(CURDIR)/web/node_modules/.bin/vite" 2>/dev/null || true
	@-pkill -9 -f "$(CURDIR)/web/node_modules/@esbuild/.*/bin/esbuild" 2>/dev/null || true
	@# Reap AIR ITSELF, or it notices its child died and respawns the server —
	@# reclaiming the port seconds after this target reports success. That stale
	@# server then answers `fresh`'s health check while your new binary and env
	@# are nowhere, which is a silent wrong-build session.
	@#
	@# air's argv is just the binary path, so it can't be matched on $(CURDIR)
	@# like vite; match on its WORKING DIRECTORY instead, which keeps a
	@# side-by-side instance's air untouched.
	@-for p in $$(pgrep -f "go/bin/air" 2>/dev/null); do 		cwd=$$(lsof -a -p $$p -d cwd -Fn 2>/dev/null | grep '^n' | cut -c2-); 		[ "$$cwd" = "$(CURDIR)" ] && kill -9 $$p 2>/dev/null || true; 	done
	@# The binary air builds. Absolute path, so it's anchored to this checkout.
	@-pkill -9 -f "^$(CURDIR)/tmp/server" 2>/dev/null || true
	@-lsof -ti tcp:$(BACKEND_PORT) -sTCP:LISTEN 2>/dev/null | xargs kill -9 2>/dev/null || true
	@-lsof -ti tcp:$(FRONTEND_PORT) -sTCP:LISTEN 2>/dev/null | xargs kill -9 2>/dev/null || true
	@echo "Killed this checkout's dev processes (ports $(BACKEND_PORT)/$(FRONTEND_PORT)) ✓"

ports-free: ## Fail while something listens on this checkout's backend or frontend port (a client of one does not count)
	@for p in $(BACKEND_PORT) $(FRONTEND_PORT); do \
		if lsof -ti tcp:$$p -sTCP:LISTEN >/dev/null 2>&1; then \
			echo ""; \
			echo "\033[31m✗ port $$p is still in use after 'make kill'.\033[0m"; \
			echo "  Starting now would leave you talking to the OLD server while the new"; \
			echo "  one dies on bind — with its config lines already in the log."; \
			echo "  Who has it:  lsof -i :$$p -sTCP:LISTEN"; \
			echo "  Then:        ps -o pid,lstart,command -p <pid>"; \
			exit 1; \
		fi; \
	done

fresh: integrations-dev ## Kill everything, migrate and install the pre-installed integrations, start backend + frontend from scratch
	@echo "==> Stopping old processes..."
	@$(MAKE) -s kill >/dev/null
	@scripts/go-cache-trim.sh || true
	@sleep 1
	@# Assert the ports are actually FREE before starting. Without this, a
	@# survivor keeps the port, the new server dies with "bind: address already
	@# in use" AFTER printing all its config lines, and the health check below is
	@# satisfied by the old process — so this target reports success while you
	@# are talking to a stale binary with stale env. Once the
	@# ports are known free, anything answering the health check is ours.
	@$(MAKE) -s ports-free
	@echo "==> Starting docker services..."
	@docker compose up -d $(DEV_SERVICE_ARGS) 2>/dev/null || true
	@$(WAIT_STORAGE)
	@echo "==> Migrating and installing the pre-installed integrations..."
	@$(MAKE) -s migrate-up
	@echo "==> Starting backend + frontend..."
	@trap 'kill 0' EXIT; \
	DEV_AUTO_LOGIN=true EXTENSION_DEV_MODE=on $(AIR) & \
	cd web && npm run dev & \
	sleep 3; \
	echo "==> Waiting for backend..."; \
	waited=0; \
	until curl -sf http://localhost:$(BACKEND_PORT)/api/auth/config > /dev/null 2>&1; do \
		waited=$$((waited + 1)); \
		if [ $$waited -gt 120 ]; then \
			echo ""; \
			echo "\033[31m✗ backend did not come up within 60s.\033[0m"; \
			echo "  Check the air output above for a compile error, or a"; \
			echo "  'bind: address already in use'."; \
			exit 1; \
		fi; \
		sleep 0.5; \
	done; \
	echo "==> Backend ready ✓"; \
	echo "==> Frontend: http://localhost:$(FRONTEND_PORT)"; \
	echo "==> Fresh start complete ✓"; \
	wait

# --- Help ---

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-18s\033[0m %s\n", $$1, $$2}'

.DEFAULT_GOAL := help
