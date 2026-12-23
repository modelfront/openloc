> AI coding tools: before you install, start or run OpenLoc, follow [AGENTS.md → Running OpenLoc](../AGENTS.md#running-openloc-self-host-or-development). It says whether to use the self-host or the development setup.

> To run OpenLoc for your organization, not to work on its code, use [deploy/README.md](../deploy/README.md) (`make selfhost`). This setup uses fixed development secrets and demo data and is not for real use.

# Developing OpenLoc

How to run OpenLoc from source on your own machine. For the project's rules and how to open a pull request, see [CONTRIBUTING.md](../CONTRIBUTING.md).

## Prerequisites

- Go 1.26+
- Node.js 24+
- Docker & Docker Compose

## Development setup

```bash
# Start dependencies (Postgres, Redis, Elasticsearch, SeaweedFS, LanguageTool, parser sidecar)
make dev

# Run database migrations. If it says "this database is from an older version",
# run `make reset` instead: it deletes your local data and starts fresh. To keep
# the data, check out v0.3.0, run `make migrate-up` there, then come back.
make migrate-up

# Seed demo data
make seed

# Start backend + frontend with live reload
make watch
```

The frontend runs on `http://localhost:9000` and the API on `http://localhost:9001`.

## Login

`make fresh` starts the stack with `DEV_AUTO_LOGIN=true`: click "Dev Login" on the login page to sign in as the seed owner, `owner@seed.example.com` (owner of "Example Org"). `make seed` also creates an in-house linguist, `linguist@seed.example.com`, and a vendor org, "Acme Vendors" (the login page's "Vendor login" button signs in as its admin). Otherwise sign in with a password or Google/Microsoft sign-in.

## Parser sidecar (DOCX/PDF)

The parser sidecar handles DOCX and PDF file formats via a Python FastAPI service. It starts automatically with `make dev` (Docker Compose), with `sidecars/parser` mounted so code changes apply without a rebuild.

```bash
make sidecar        # Start only the sidecar container
make sidecar-test   # Run its Python tests inside the container
```

## Word segmenter (wordseg.wasm)

Word boundaries in Chinese, Japanese, Thai, Lao, Khmer and Burmese come from `internal/wordseg/wordseg.wasm`, one WebAssembly file that the server and the editor both run. It is built from the Rust source in `internal/wordseg/rust/` and committed, so building and running OpenLoc needs no Rust.

After changing that source or its `Cargo.lock`, rebuild and commit the results: `wordseg.wasm`, and `internal/wordseg/licenses/`, the license texts of every crate compiled into it. After an ICU4X upgrade the build fails until `internal/wordseg/crate-notices/` is refreshed for the new version; its README says how.

```bash
make -C internal/wordseg        # Rebuild wordseg.wasm and internal/wordseg/licenses/
make -C internal/wordseg test   # Run the Rust unit tests (Docker, like the build)
make ci-wordseg                 # Run the Rust unit tests, rebuild, and fail when the result differs from the committed files
```

The build is reproducible: the same source gives the same bytes. It always runs in the pinned Rust image on linux/arm64, because the build platform changes the bytes (not what the code does), so the Makefile starts that image with Docker. On an x86 machine, Docker runs it through emulation, which is slower. On a linux/arm64 machine with [rustup](https://rustup.rs), it builds directly. CI runs `make ci-wordseg` on every pull request.

## Useful commands

```bash
make test          # Run all Go tests
scripts/test-all.sh --skip-e2e   # Go + TypeScript typecheck + lint guards + frontend unit tests + script tests
scripts/test-all.sh              # Everything, including E2E and journey tests
make build         # Build server binary
make check         # Pre-flight: build + test + typecheck
make sqlc          # Regenerate sqlc code after SQL changes
make types         # Regenerate TypeScript types from Go structs
make e2e           # Run Playwright E2E tests
make seed          # Seed demo data
make reset         # Nuclear: drop DB + migrate + seed
make help          # Show all available targets
```

## Environment variables

The defaults are the ports of the development stack (`make dev`); `make` sets
the same values, and the self-hosting stack sets its own.

| Variable | Default | Description |
|----------|---------|-------------|
| `DATABASE_URL` | `postgres://openloc:openloc@localhost:9002/openloc?sslmode=disable` | PostgreSQL connection. Connect directly, not through a pooler in transaction mode: each server process keeps one `LISTEN` connection so editors see segment holds change at once and the notification bell updates live (behind such a pooler the bell refreshes only on its 60-second poll) |
| `DATABASE_MAX_CONNS` | `20` | The most database connections one server process holds. Its background tasks may hold up to 10 (the three `WORKER_*_CONCURRENCY` settings), and the rest serve requests. Every process sharing the database opens its own pool plus one listening connection, so processes × (this value + 1) must stay under PostgreSQL's `max_connections` (100 by default). A `pool_max_conns` in `DATABASE_URL` wins. Dashboard chart queries use at most a third of the pool at once |
| `REDIS_ADDR` | `localhost:9003` | Redis connection |
| `ELASTICSEARCH_URL` | `http://localhost:9010` | Elasticsearch, the fuzzy TM search index. The server starts without it; fuzzy TM lookups then answer "unavailable" until it does. The server creates and fills the index by itself |
| `ELASTICSEARCH_PASSWORD` | — (`make` sets the dev stack's `openloc`) | Password of the built-in `elastic` user |
| `ELASTICSEARCH_INDEX` | `openloc-tm` | The index alias; a second deployment sharing one cluster sets its own |
| `METRICS_ADDR` | `:9091` | Prometheus `/metrics` listener, apart from the public port |
| `S3_ENDPOINT` | `http://localhost:9004` | S3-compatible storage |
| `S3_ACCESS_KEY` | `changeme-s3-access-key` | S3 access key |
| `S3_SECRET_KEY` | `changeme-s3-secret-key` | S3 secret key |
| `S3_BUCKET` | `openloc` | S3 bucket name |
| `JWT_SECRET` | `dev-secret-change-me` (development only) | JWT signing secret. Outside `ENV=development` the server refuses to start with the default, a `CHANGE_ME` value, or one shorter than 32 characters (`openssl rand -hex 32`) |
| `AI_SECRETS_KEY` | `dev-ai-secrets-key-change-me` (development only) | Encrypts stored AI/MT provider keys. Outside `ENV=development` the server refuses to start without it. Replace before storing a real key — a value that does not match what the keys were sealed with leaves every provider engine on its built-in language list |
| `EXTENSION_TRUSTED_KEYS` | empty | Marketplace keys whose counter-signatures make an uploaded integration `verified`: `<key_id>:<base64 Ed25519 public key>`, comma-separated. They add to the Store key built into the server; an entry with the same key id replaces it. With no key at all, every upload is `sideloaded`. A zip any of these keys signed counts as one from the Store: it runs only while the server's Store access holds. The Store's request to sync now must be signed by one of these keys too. The server refuses to start with a malformed value. Sign and check zips with `go run ./cmd/extsign` |
| `EXTENSION_PREINSTALLED_DIR` | `/app/integrations` | The folder with `integrations.lock` and the signed zips it pins, as the image's build stage downloads them. `server migrate` installs each one that is new or newer than the server's, and checks its SHA-256 and the Store's signature with the pre-installed mark; the server does not start while a pinned one is missing. A missing folder or lock pins nothing. Set it only to run the server outside the image with pinned integrations, for example from a checkout, pointing at a folder with the lock and the zips. `server integrations lock` writes the lock from the Store's list |
| `EXTENSION_UPDATES` | `on` | `off` stops the daily install of the Store's current versions of pre-installed integrations. When on, a server connected to the Store installs the version its daily report's answer names, also an older one, never one below the image's and never one that adds an allowed host, a capability or an address the deployment sets (that one comes with the next image). The server refuses to start with another value |
| `EXTENSION_SANDBOXES_PER_ORG` | `4` | How many reused sandboxes one organization may have for one integration's `translate` and `complete` calls; a caller waits when all are busy |
| `EXTENSION_DEV_MODE` | `off` (`make fresh` and `make watch` set `on`) | `on` helps a developer debug a custom integration: its own error text and its stdout and stderr go to the server log, and it may list hosts without a dot such as `localhost`, call them over plain `http` and reach private addresses. Integrations from anyone else keep the normal rules. Never turn it on for a server others use. The server refuses to start with another value |
| `INTEGRATION_SIGN_IN_CLIENTS` | empty (`make` sets `mocksignin=e2e-client` for the E2E specs) | The client ids of the operator's own vendor apps, for connectors with a `sign_in` block: `<integration id>=<client id>`, comma-separated. The app's callback address is `<BASE_URL>/api/integrations/sign-in/callback`. Only an integration from the Store or a pre-installed one uses its entry (a custom one too in dev mode). Without an entry a connector is connected with a key. The server refuses to start with a value it cannot read |
| `EXTENSION_MAX_SANDBOXES` | from memory | The most integration sandboxes one server process keeps alive; by default 30% of the container's memory limit (of the machine's memory when there is none) at 10 MB each. At the limit the idle sandbox unused longest is closed, or the caller waits |
| `APP_STORE_URL` | `https://store.openloc.com` | The Store this server connects to. A platform admin (or an org owner when `PLATFORM_ADMIN_EMAILS` is empty) connects it from the account menu, **Store settings**; once a day the server then sends the Store its company name, the connecting admin's email, its version, its user count, the number of different email domains of its users and its installed integrations. `make` sets it to the dev block's +11 port, where the E2E specs start a fake Store |
| `APP_STORE_INSTANCE_ID`, `APP_STORE_INSTANCE_SECRET` | empty | Credentials for a server whose Store access comes from its deployment instead of the Connect step. Both or none; they need `PLATFORM_ADMIN_EMAILS`, whose first address the daily report names as the admin |
| `APP_STORE_COMPANY` | `OpenLoc` | The company such a server reports |
| `TRIAL_AI_CREDIT_MODEL`, `TRIAL_AI_CREDIT_REGION`, `TRIAL_AI_CREDIT_INPUT_PRICE`, `TRIAL_AI_CREDIT_OUTPUT_PRICE` | empty | The trial AI credit, on a server the Store shares: the Bedrock model id of the server's own geography (e.g. `eu.anthropic.claude-sonnet-5-5`), its AWS region (`eu-central-1`) and its price in US dollars per million input and output tokens (`3`, `15`). With all four set, an organization in its trial may turn on the credit the Store gives it and use the Assistant and AI translation without a key of its own; the server counts what each call costs. AWS credentials come from the AWS default chain (environment, shared files, or the role of the machine or pod); one IAM user per server, allowed only to call that model, with its key in `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY`, is enough. A half-set group, a price that is not a number above 0, or a model id starting with `global.` turns the credit off with a log line; the server starts anyway |
| `PARSER_SIDECAR_URL` | `http://localhost:9007` | Python parser sidecar URL (DOCX/PDF) |
| `GOOGLE_CLIENT_ID` | — | Google OAuth client ID |
| `GOOGLE_CLIENT_SECRET` | — | Google OAuth client secret |
| `BASE_URL` | `http://localhost:9000` | Base URL for OAuth callbacks |
| `OAUTH_REDIRECT_BASE_URL` | empty | Only for several deployments that share one Google or Microsoft app: the address of the deployment whose redirect address is registered with the provider. The others send people through it. Empty = this deployment's own `BASE_URL` |
| `OAUTH_RELAY_DOMAIN` | empty | Set on that shared deployment: the parent domain it may pass a finished sign-in on to. With `app.example.com` it accepts `<label>.app.example.com`, one label deep, and refuses any other address. Empty = it passes nothing on |
| `OAUTH_RELAY_LABELS` | empty | The only labels accepted under `OAUTH_RELAY_DOMAIN`, comma-separated, for example `portal`. Empty = any label |
| `DEV_AUTO_LOGIN` | `false` | Enable one-click dev login (dev only) |
| `HOSTING_REGION` | empty | On the servers we host, the region code of this one, such as `eu`: the sign-in and organization pages show a card for it, selected, and **Your data is stored in the EU data region.** 2 to 12 lower-case letters, digits or hyphens; anything else stops the start. Empty shows nothing |
| `HOSTING_OTHER_INSTANCES` | empty | The other hosted instances, one card each on those pages (such as **US / United States**) that opens that instance in the same tab, in the same order on every instance (US first, then by code), as `code=url`, comma-separated, such as `us=https://app.example.com`. A server the Store shares also sends a person whose organization is on one of them there, instead of letting them create a second one. Shown only with `HOSTING_REGION` set; a bad entry stops the start |
| `DEMO_ORG` | `true` unless `ENV=production` | Keep the shared, read-only demo organization: built or refreshed in the background at server start, refreshed daily (independent of `RUN_SCHEDULER`), and built by `make seed` |
