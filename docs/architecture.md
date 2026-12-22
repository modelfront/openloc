# OpenLoc Architecture

> Diagrams use [Mermaid](https://mermaid.js.org/). Install your IDE's Mermaid plugin to see rendered visuals.

## System Overview

```mermaid
graph TB
    subgraph Browser
        FE[React + Vite SPA]
    end

    subgraph "AI Clients"
        MCPClient["Claude Code / Desktop<br/>custom agents"]
    end

    subgraph "Go Backend"
        API[Chi Router<br/>REST API]
        Pipeline[Pipeline Service<br/>TM / MT / QE+APE]
        Worker[Asynq Worker<br/>Background Jobs]
    end

    subgraph "Sidecars"
        Parser[Python Parser Sidecar<br/>FastAPI :5200<br/>DOCX / PDF]
        LT[LanguageTool<br/>self-hosted :8010<br/>spell + grammar]
    end

    subgraph "Data Stores"
        PG[(PostgreSQL 17<br/>+ pg_trgm)]
        Redis[(Redis 7<br/>Job Queue)]
        Storage[(SeaweedFS / S3<br/>File Storage)]
        ES[(Elasticsearch 9<br/>fuzzy TM search index)]
    end

    subgraph "External Services"
        LLM[OpenAI / Claude / Azure<br/>LLM QE + APE]
        DeepL[DeepL<br/>MT Engine]
        GoogleMT[Google Translate<br/>MT Engine]
        Google[Google OAuth<br/>SSO Provider]
    end

    FE -->|REST + JWT| API
    MCPClient -->|"MCP over Streamable HTTP<br/>/mcp + PAT"| API
    FE -->|OAuth redirect| Google
    Google -->|callback| API
    API --> Pipeline
    API -->|enqueue| Redis
    Redis -->|dequeue| Worker
    Worker --> Pipeline
    Pipeline --> PG
    Pipeline -->|fuzzy TM candidates| ES
    Worker -->|outbox drain| ES
    Pipeline --> Storage
    Pipeline -->|HTTP multipart| Parser
    API -->|POST /v2/check| LT
    Pipeline --> LLM
    Pipeline --> DeepL
    Pipeline --> GoogleMT
    API --> PG
```

## Pipeline Flow

The core translation pipeline runs per file per target language (= one "job").

```mermaid
flowchart TD
    Upload["File Upload<br/>(parse → segments)"] --> TM

    subgraph "Stage 1: Translate"
        TM["TM Lookup<br/>(exact + fuzzy)"]
        MT["MT Fallback<br/>(DeepL / Google Translate)"]
        TM -->|no match| MT
        TM -->|exact match<br/>score = 1.0| Done1[origin: tm_exact]
        TM -->|fuzzy match<br/>score ≥ threshold| Done2[origin: tm_fuzzy]
        MT --> Done3[origin: mt]
    end

    subgraph "Stage 2: QE + APE step (Hybrid and AI workflow steps only)"
        QP["predict<br/>(in batches)"]
        QP -->|approved=true| Auto["Auto-Approved<br/>skip human review"]
        QP -->|approved=false<br/>postedit + ape_approved| APE_OK["APE Fixed<br/>skip human review"]
        QP -->|approved=false<br/>postedit + !ape_approved| APE_Review["APE Suggested<br/>human reviews"]
        QP -->|approved=false<br/>no postedit| Reject["Rejected<br/>human reviews"]
    end

    Done3 --> QP

    subgraph "Stage 3: Human Review"
        CAT["CAT Editor<br/>(segment-by-segment)"]
    end

    Done2 --> CAT
    APE_Review --> CAT
    Reject --> CAT

    subgraph "Stage 4: Completion"
        TMW["TM Write-Back<br/>(human-approved only)"]
    end

    CAT -->|approve / edit| TMW
```

## Entity Relationship Diagram

```mermaid
erDiagram
    tenants ||--o{ users : has
    tenants ||--o{ invites : has
    tenants ||--o{ projects : owns
    tenants ||--o{ mt_engines : configures
    tenants ||--o{ tm_collections : owns
    tenants ||--o{ templates : creates
    tenants ||--o{ tm_profiles : owns
    tenants ||--o{ cost_rates : configures

    tenants {
        bigint id PK
        text name
        text slug UK
        text domain
        jsonb analysis_bands "analysis bands and their weights"
    }

    users {
        bigint id PK
        bigint tenant_id FK
        text email
        text name
        text role "owner|admin|member"
    }

    invites {
        bigint id PK
        bigint tenant_id FK
        text email
        text role
        bigint invited_by FK
        text token UK
        timestamptz accepted_at
        timestamptz expires_at
    }

    projects ||--o{ files : contains
    projects }o--o| templates : "uses (optional)"
    projects }o--o| tm_profiles : "follows (live, via settings_profiles.tm_profile_id)"
    templates }o--o| tm_profiles : follows
    tm_profiles ||--|| settings_profiles : "owns (TM rows + match scoring)"

    files ||--o{ segments : "parsed into"
    files ||--o{ jobs : "generates (per target lang)"

    segments ||--o{ translations : "has (per target lang)"

    segments {
        bigint id PK
        bigint file_id FK
        text source_text
        text segment_key
        int position
        text context
        int word_count
    }

    templates ||--o{ template_tm_assignments : defines
    templates ||--o{ template_mt_assignments : defines

    template_tm_assignments }o--|| tm_collections : references
    template_mt_assignments }o--|| mt_engines : references

    tm_collections ||--o{ translation_memory : stores
    tm_collections ||--o{ tm_imports : tracks

    translations {
        bigint id PK
        bigint segment_id FK
        text target_language
        enum status "untranslated|mt_pending|predict_pending|auto_approved|needs_review|approved"
        enum origin "tm_exact|tm_fuzzy|mt|human|file_import"
        text mt_text
        text ape_text
        text human_text
        text active_text
        enum predict_outcome "approved|ape_approved|ape_needs_review|rejected"
        real tm_match_score
        bigint editing_time_ms "cumulative ms"
        int edit_distance "char-level Levenshtein"
        bigint edited_by FK "last editor"
    }

    cost_rates {
        bigint id PK
        bigint tenant_id FK
        text source_language
        text target_language
        numeric rate_per_word "NUMERIC 10 4"
        text currency "default USD"
    }

    jobs {
        bigint id PK
        bigint file_id FK
        text target_language
        text status "created|queued|in_progress|stopped|completed|failed"
        text current_step
        timestamptz stop_requested_at "pending user stop"
    }

    tm_imports {
        bigint id PK
        bigint tm_collection_id FK
        bigint tenant_id FK
        text filename
        text status "pending|processing|completed|failed"
        int entries_total
        int entries_imported
        jsonb breakdown "skipped units by reason"
        text error
    }
```

## Integrations and content connectors

An organization extends OpenLoc by uploading an integration: a zip of
`manifest.json` and a WASM module (contract in `pkg/extsdk`, host in
`internal/extension`). The module runs in a sandbox with no file or network
access; it reaches the outside only through the host function `http_request`,
limited to the manifest's `allowed_hosts`, and the host fills in the access
token (`{{secret.token}}`) and, for an integration that declares the optional
`license_key` setting, the license key (`{{secret.license_key}}`). Neither
enters the module.

A capability decides where the server calls an integration:

- `qe` / `ape`: an AI vendor (`ext:<id>`) whose `predict` scores and
  post-edits segments in an AI workflow step.
- `cms_connector`: a content connector. A connection (`internal/cms`) binds it
  to one place in a content system with a token and the manifest's `config`
  fields. A sync (`cms:sync`, on request or on the connection's interval)
  calls `list_items`, compares each item's version with the last one taken in,
  calls `fetch_item` for the new and changed ones and creates one project from
  the connection's template. A trigger on the job's status turns each
  completed job of a synced file into a pending delivery, which is sent back with
  `push_translations`, in chunks of at most 50 files per call; failed pushes
  are retried with a growing delay. A sweep every minute starts due syncs and
  deliveries.
- `mt_engine` / `ai_engine`: a machine translation engine (`translate`,
  `languages`) or a language model (`complete`, `models`). Every MT engine
  runs on an integration: `internal/mt` has one engine that calls it, and
  DeepL and Google Translate are pre-installed integrations
  under their provider ids. AI translation and review (`internal/ai`) run on
  the pre-installed AI integrations (OpenAI, Azure, Claude, Gemini,
  Langdock): the core keeps the prompts, batches, retries and the model list
  cache, and the integration turns one neutral request into the vendor's and
  lists the models with their settings. The Assistant keeps its own vendor
  code.

A pre-installed integration is installed once per server from the zips
`integrations.lock` pins (signed by the Store, checked again at `server
migrate`); an organization's own is `ext:<id>`. A `base_url` setting with
`"source": "deployment"` is an address the server's operator sets, for a
vendor the deployment runs next to the server: the host
also reaches it over http and on an internal address. Only a pre-installed
integration may declare it. The mock MT engine is the test integration
`internal/extension/testdata/mock`, installed outside production only.

To build an integration of your own, start from `examples/acme-qe`, a Go
module that builds with `pkg/extsdk/extension.mk` (a test keeps it equal to
the code in the guide); the test integrations
`mockqe`, `mockmt`, `mockai` and `mockcms` in `internal/extension/testdata`
show each capability. The API docs (`/api-docs/integrations/first-integration`)
cover the manifest, the functions, testing and publishing.

Every organization accepts the Store Terms once, with a tick whose label links
to the Store's Terms page: the person who makes it ticks on the setup page or
at sign-up, and an organization made with no one to tick (by `server
create-org`, for example) is held at its first owner's or admin's sign-in
until one ticks. The server keeps who accepted, when and the version it knew,
and no copy of the text. Until then the organization can use nothing, so it
saves no key and installs nothing. A server connected to the Store reads the
version of the Store Terms after each report; when the Store publishes a newer
version than the one an organization accepted, its owners and admins see a
banner with **Accept**, and nobody is held.

`translate` and `complete` are *exchanges*: the module exports
`<name>_request`, which returns the one vendor request, and
`<name>_response`, which reads the vendor's answer. The host sends the request
in between, with every check of `http_request`, so no sandbox is alive while
the vendor answers, and an exchange function cannot call `http_request`
itself. Exchanges run on reused sandboxes: a small set per organization and
integration (`EXTENSION_SANDBOXES_PER_ORG`, default 4), never shared between
organizations. A sandbox is closed after 60 s idle, after a failed call, when
its memory passes 16 MB, or when its integration is updated. Every other
function runs in a new sandbox closed at its end. All sandboxes of a process
count toward one limit (`EXTENSION_MAX_SANDBOXES`; by default 30% of the
memory limit at 10 MB each); the server exports how many are alive, the
limit, and the time callers waited for one. A module returns a structured
error with a kind (`auth`, `rate_limit`, `quota`, `blocked`, `provider`);
for a plain error the host takes the kind from the vendor's status.

```mermaid
graph LR
    CS[Content system] -->|list_items / fetch_item| Sync[cms:sync]
    Sync -->|project from template + file ingest| Proj[Project and jobs]
    Proj -->|job completed| Sweep[cms sweep]
    Sweep -->|push_translations| CS
```

**Pre-installed integrations.** The image holds a few integrations for every
organization, pinned in `integrations.lock` (id, version and the SHA-256 of
the signed zip; written by `server integrations lock` from the integrations
store's list). A Docker build stage downloads each zip and checks its SHA-256.
`server migrate` installs them once per server, in `server_extensions`, with
the zip in object storage: one that is new, or newer than the installed one,
after checking the store's signature and its pre-installed mark; the same or
a newer version is kept, and several pods may run it at once. The server does
not start while a pinned one is missing. Such an integration keeps its
provider id with no `ext:` prefix, and no organization may upload one with
its id. `server integrations check [--live]` counts, per provider, the
engines whose integration is missing, whose options its manifest rejects or
whose key cannot be read; with `--live` it prints one line per failed call
(organization id, engine id, function and the error's kind, never a key).

A connected server follows the Store's current version of each pre-installed
integration it has: the daily report's answer lists them, the server
downloads one without a key, checks its SHA-256 and the Store's signature
with the pre-installed mark, and installs it, also an older one, but never
below the image's version. A version that adds an allowed host, a
capability or an address the deployment sets waits for the next image. `EXTENSION_UPDATES=off` turns this off.

**Store integrations and Store access.** An integration whose zip carries the
Store's signature and no pre-installed mark (`extensions.store_signed`) runs
only while Store access holds: a trial or a license, until the last access
end the Store gave, by the server's own clock. Expired, revoked, unknown to
the Store, disconnected or never connected stop it; `Runtime.Invoke` and
`Runtime.Exchange` ask the gate (`internal/appstore/storegate.go`) and a job
fails at once with the reason. On a server shared by several organizations,
an organization's own trial or license decides. Pre-installed and custom
integrations always run.

**Test organizations.** Each organization (`tenants.kind = 'customer'`) has a
test organization for trying OpenLoc, made on first use from the
account menu (`POST /api/auth/orgs/{id}/test/select`) and linked by
`tenants.test_of`. Its people are its organization's, with the same roles: a
trigger on `memberships` copies every change, and the test organization
refuses changes of its people over REST and MCP. Its status, its read-only
state and its Store access are its organization's; it never signs up for a
trial. The account menu switches between it and its organization, the header
reads "<org> test" and a banner shows on every page. Its projects,
with their files, are deleted 60 days after their last change
(`internal/testorg`, a daily sweep); workflows, settings and integrations
stay. It is deleted with its organization. Its limits are the same on every
server and plan, per UTC month (`appstore.testLimits`, through the plan
limits): 100,000 processed words, of them 10,000 new human words, and 1 GB.
Past a word limit a new file is refused and bulk machine work waits for the
next month; its bulk machine words are also counted as they run, per day
(`plan_day_words`), and added for the days its daily usage rows do not hold
yet. Its usage rows are marked
`test`: the server's words and storage leave them out, and it counts toward
no plan but its own.

## Issue reports

Users report bugs and requests, ask questions and give feedback to an issue tracker, a separate service named by `TRACKER_URL`
(`internal/tracker`, contract in `pkg/trackerapi`). The server calls it with its Store instance key and
names the acting user in a header; a server without Store access has no tracker. The report form, and the
assistant's card for a question or feedback, post to `POST /api/issues`, which this server forwards; **Reported issues** (`/issues`) frames the tracker's own pages,
opened with a single-use pass from `POST /api/issues/embed-pass` and framed only by this server's origin. On a
server the tracker names for it (`TRACKER_TEAM_VIEW`), a platform admin gets the support team's view of every
organization's issues at `/platform/issues`, through `POST /api/platform/issues/embed-pass`. The
assistant's issue tools call the tracker the same way. A task every minute sends membership and organization
changes (written to an outbox by database triggers) and turns the tracker's events into the reporter's bell and
email.

```mermaid
graph LR
    Form[Report form] -->|POST /api/issues| Srv[OpenLoc server]
    Page["/issues"] -->|pass| Srv
    Srv -->|instance key + actor| Tracker[Issue tracker]
    Page -.iframe.-> Tracker
    Sync[tracker sync, every minute] -->|outbox| Tracker
    Tracker -->|events| Sync -->|bell + email| Users
```

## Fuzzy TM search

A fuzzy TM lookup has two stages. **Finding** candidates runs in
Elasticsearch (`internal/tmsearch`); **scoring** them (Levenshtein, penalties,
the threshold, TM priority) stays in Go (`internal/translationmemory`), as do
exact matches (a hash lookup in Postgres).

- **The index is a copy.** Postgres keeps every TM row. One index behind an
  alias holds, per entry, its tenant, TM, base language codes and the
  character trigrams of its source text (not the text itself). Statement
  triggers on `translation_memory` queue every change in `tm_index_outbox` in
  the same transaction; an asynq task drains the queue into the index within
  seconds, woken by a Postgres notice and by a one-minute sweep. A
  pre-translation first indexes what is queued for its own TMs, and the
  editor's TM panel the few changes queued for its TMs, so neither searches
  behind a write it should see.
- **A lookup** sends the segment's own trigrams, computed in Go as pg_trgm
  does, with a tenant, TM and language filter on every search; at least 30%
  of the trigrams must match. The 100 best ids come back, their rows are read
  from Postgres (tenant-scoped again), and the ones at least 30% trigram
  similar are rescored. The pipeline sends one `_msearch` per window of 200
  segments.
- **Freshness.** A pre-translation first indexes the changes queued for its
  TMs (up to 60 s); the editor's TM panel indexes up to one batch of them
  before a lookup and leaves a larger backlog (an import) to the drain.
- **No fallback.** When Elasticsearch is down or the index is being built,
  a pre-translation fails with "Translation memory search is unavailable" and
  is retried, the TM panel answers 503 and MCP tools an error. TM writes keep
  working: the queue holds them.
- **Rebuilds.** The server creates and fills the index on its first start,
  and rebuilds it when it was built from another database (a dropped and
  re-created one) or with an older mapping; `server tm-reindex` rebuilds it
  on demand beside the live one and swaps the alias; `server tm-index-check
  [--repair]` compares it with Postgres.
- **Health.** `/health/complete` reports the index (`elasticsearch`) and
  answers 503 only when it cannot be searched; `/metrics` exposes `openloc_elasticsearch_reachable` and the queue's
  pending count, oldest age and parked rows.

## Observability

Two destinations with **different sensitivity rules**. Structured logs (slog,
ECS format) carry request, tenant and user identity from `logging.Scope`.
Error-tracking notices go to a third party and must not carry customer content
or credentials — hence the mandatory scrubber, which is a prerequisite for enabling `honeybadger.Handler` at all, not a refinement: the SDK
copies every request header (Cookie, Authorization), the full URL with query
string, and all query params into a notice with nothing gating it.

```mermaid
graph TD
    Req["HTTP request"]
    RID["middleware.RequestID"]
    Rec["middleware.Recoverer<br/>(outermost of the three —<br/>still owns the 500)"]
    ReqObs["requestObservability<br/>creates logging.Scope · logs once<br/>reports status ≥ 500"]
    HBH["honeybadger.Handler<br/>reports panic, then RE-PANICS"]
    Auth["auth.Middleware /<br/>auth.RequireIdentity"]
    AttID["attachIdentity<br/>claims → logging.Scope"]
    H["handler"]

    Scope["logging.Scope<br/>(mutable, context-carried)"]
    Logger["logging logger<br/>slog + ECS handler"]
    ET["errtrack.Capture<br/>ErrorClass + Fingerprint<br/>scrub · rate-limit"]

    Worker["asynq ErrorHandler<br/>terminal failures only"]
    Startup["fatal()<br/>report + FLUSH + exit"]

    ES["Log store<br/>(any ECS-compatible, e.g. Elasticsearch)"]
    HB["Honeybadger<br/>(third party · never content)"]

    FE["Browser (lib/errtrack)<br/>HB JS SDK · placeholder key<br/>scrub + throttle + filter"]
    Proxy["errtrack proxy<br/>POST /api/errtrack/v1/notices/js<br/>re-scrub · env/revision override<br/>attach real key · per-IP limit"]

    Req --> RID --> Rec --> ReqObs --> HBH --> Auth --> AttID --> H
    ReqObs -.creates.-> Scope
    AttID -.fills.-> Scope
    Scope -.read by.-> Logger
    Scope -.read by.-> ET
    ReqObs --> Logger
    ReqObs -->|"5xx, non-panic"| ET
    HBH -->|panic| ET
    Worker --> ET
    Worker --> Logger
    Startup --> ET
    Logger --> ES
    ET --> HB
    FE --> Proxy --> HB
```

Ordering is load-bearing. `honeybadger.Handler` re-panics after reporting, so
`Recoverer` sits outside it and still produces the 500 — and
`requestObservability` sits *inside* `Recoverer`, because from outside it would
see Recoverer's synthesised 500 as an ordinary response and report the same panic
twice. `TestPanicReportedExactlyOnce` fails with 2 notices if that regresses.

`logging.Scope` exists because a top-level middleware can see the final response
status but cannot read auth claims: `auth.Middleware` installs them by *replacing*
the request further down the chain, so the outer middleware still holds the
pre-auth context. A pointer in the context bridges that without `internal/auth`
knowing anything about observability.

5xx notices carry no Go error string, because `httputil.ServerError` discards
it.

### Monitoring

The app exposes operational numbers in the Prometheus format and decides
nothing: alert rules and notifications belong to the Prometheus stack that
scrapes it. `internal/promexport` serves `GET /metrics` on a listener of its
own (`METRICS_ADDR`, default `:9091`), never on the public HTTP server, and
the numbers carry no tenant data.

| Metric | Labels | Meaning |
|---|---|---|
| `openloc_jobs_stuck` | — | Jobs whose pipeline is queued or running with no progress for over 1 hour |
| `openloc_asynq_queue_size` | `queue`, `state` | Background tasks pending, active, scheduled or waiting to retry |
| `openloc_asynq_dead_tasks` | `queue` | Background tasks that failed for good, as asynq keeps them |
| `openloc_tasks_failed_total` | `task` | Background tasks that failed for good through a fault of ours |
| `openloc_http_server_errors_total` | `method`, `route` | 5xx responses sent, by route pattern |
| `openloc_dependency_up` | `dependency` | 1 when this replica reaches `postgres`, `redis` or `object_storage` |
| `openloc_collector_up` | `collector` | 0 when a scrape could not read a group above; those numbers are then missing, never 0 |
| `go_*`, `process_*` | — | Go runtime and process |

Every scrape reads the database, Redis and the bucket at once, within a few
seconds; a read that hangs counts as down. Adding a metric is one line where
the number is known:

```go
var exports = promexport.NewCounter("exports_total", "Files exported.")
```

Labels take values from a small fixed set: never an id, a user or text a
customer typed.

## MCP Surface

AI clients reach OpenLoc through `POST /mcp`, mounted **inside** the
authenticated route group so tool handlers can read tenant/user/role from the
same auth claims every REST handler sees. Tools are read, write or destructive;
a write needs a credential with write access, and the tool list a client sees
depends on the caller's role.

```mermaid
graph TD
    Client["MCP client<br/>(Claude Code / Desktop / agent)"]
    Browser["Built-in chat panel"]
    ChatH["chat.Handler<br/>agent loop · tenant's Claude key<br/>SSE over POST /api/chat"]
    InProc["ConnectInProcess<br/>(in-memory transport,<br/>claims ride the connect ctx)"]
    Mw["auth.Middleware<br/>PAT branch → memberships JOIN<br/>(role resolved per request)"]
    RL["Per-token rate limiter"]
    Pick{"tier?<br/>(role, and support team<br/>on /mcp only)"}
    MgrSrv["manager server<br/>34 tools (reads incl. 3 help-page reads;<br/>writes gated by token capability)"]
    LingSrv["linguist server<br/>(no project/job enumeration;<br/>help pages role-filtered)"]
    OpSrv["+ support team tools<br/>(every org's LLM call log;<br/>platform operators only)"]
    Wrap["tool wrapper<br/>role gate · write-capability gate<br/>error sanitising · audit"]
    BE["Backend interface"]
    Direct["directBackend<br/>tenant-scoped queries only"]
    HTTPBE["httpBackend<br/>(future stdio binary)"]
    PG[(PostgreSQL)]
    Audit[(mcp_tool_calls)]

    Client -->|"Bearer eltm_pat_…"| Mw
    Browser -->|"JWT cookie"| Mw
    Mw --> RL --> Pick
    Mw --> ChatH --> InProc
    InProc -->|owner/admin/PM| MgrSrv
    InProc -->|linguist| LingSrv
    Pick -->|owner/admin/PM| MgrSrv
    Pick -->|linguist| LingSrv
    Pick -->|platform operator, PAT/OAuth| OpSrv
    MgrSrv --> Wrap
    LingSrv --> Wrap
    OpSrv --> Wrap
    Wrap --> BE
    BE --> Direct --> PG
    BE -.not yet.-> HTTPBE
    Wrap -.fire-and-forget.-> Audit

    style HTTPBE stroke-dasharray: 5 5
```

The built-in chat is an MCP **client** of this same surface: its
agent loop calls `ConnectInProcess`, which connects the prebuilt server of the
user's role tier over an in-memory transport. The tiers are prebuilt per
role, each with and without the support team's tools; `/mcp` serves the
support tools to a platform operator (an account in `PLATFORM_ADMIN_EMAILS`,
checked per request, never an operator viewing an organization), and the
chat never does, because the chat runs on the signed-in organization's AI
vendor key and other organizations' data must not reach it. Identity rides the connect context (the
SDK propagates it into tool-handler contexts — pinned by
`TestInProcessContract/ClaimsPropagation`), so chat inherits tenant scoping, role
tiering and auditing without a PAT. Chat sessions have no `PATInfo`, so the
write gate fails closed: chat is read-only by construction, `token_id IS NULL`
marks its audit rows.

Two invariants worth knowing before touching this code:

- **No tool takes a tenant argument.** The PAT fixes the `(user, org)` pair, so a
  model cannot name someone else's org. Tool arguments carry only ids that are
  then verified against the caller's tenant.
- **`directBackend` bypasses the ownership middleware** (`RequireJobOwnership`,
  `RequireFileOwnership`, …) that protects the REST routes. Every query there must
  be tenant-scoped by parameter or structurally via `projects.tenant_id`, and
  every id-taking tool has a cross-tenant test. See the header comment in
  `internal/mcp/backend_direct.go`.

## Frontend Pages

```mermaid
graph LR
    Login["/signin"] --> Home
    AcceptInvite["/invite/:token<br/>(public)"] --> Home

    subgraph "Main Navigation"
        Home["/ Projects"]
        Templates["/templates"]
        TMs["/tms"]
        Engines["/engines"]
        Org["/org<br/>Organization"]
        Settings["/settings"]
    end

    Docs["/docs<br/>Help (public, own frame without the nav rail;<br/>with a docs host: 301 to its root)"]
    Docs --> DocsPage["/docs/:section/:page<br/>Markdown from /api/docs<br/>(go:embed, role-filtered; signed out: all-role pages)"]

    Home --> PD["/projects/:id<br/>Project Detail<br/>(Files + Analysis tabs)"]
    PD --> CAT["/projects/:id/jobs/:id/edit<br/>CAT Editor"]
    Templates --> TD["/templates/:id<br/>Template Detail"]
    TMs --> TP["/memories/profiles/:id<br/>TM Profile<br/>(TMs + match scoring)"]
    TMs --> TB["/tms/:id<br/>TM Browser<br/>(Import/Export TMX)"]
```

## Analysis Bands

Standard TMS analysis showing TM leverage, with a QE band for segments the QE+APE step approved.

```mermaid
graph LR
    subgraph "TM Leverage (standard)"
        R[Reps] --> E[100%]
        E --> F95[95-99%]
        F95 --> F85[85-94%]
        F85 --> F75[75-84%]
        F75 --> F50[50-74%]
        F50 --> New[New<br/>no TM match]
    end

    subgraph "QE"
        QE["QE approved<br/>= QE approved<br/>+ APE approved"]
    end

    style QE fill:#7c3aed,color:#fff
    style New fill:#94a3b8,color:#fff
```
