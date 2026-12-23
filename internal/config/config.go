package config

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	"openloc/internal/logging"
	"openloc/pkg/extsign"
)

type Config struct {
	Port        string
	DatabaseURL string
	RedisAddr   string
	S3Endpoint  string // Non-empty = S3-compatible store with static creds (SeaweedFS in dev); empty = real AWS S3 (IAM roles)
	S3AccessKey string // Only used with a static-credential endpoint
	S3SecretKey string // Only used with a static-credential endpoint
	S3Bucket    string
	JWTSecret   string

	// DatabaseMaxConns — DATABASE_MAX_CONNS, default 20. The most connections
	// one server process holds. The process also runs the background worker,
	// whose 10 tasks (WORKER_*_CONCURRENCY: 4 + 4 + 2) may each hold one, so
	// the default leaves 10 for requests. A pool_max_conns in DATABASE_URL
	// wins. Every process sharing the database adds its pool, plus one LISTEN
	// connection outside it, so the sum must stay under Postgres
	// max_connections (100 by default, 3 of them kept for superusers).
	DatabaseMaxConns int

	// Google OAuth SSO
	GoogleClientID     string
	GoogleClientSecret string
	// Microsoft (Entra ID) SSO — work/school accounts only. Empty
	// client ID disables the Microsoft sign-in routes (404), same as Google.
	MicrosoftClientID     string
	MicrosoftClientSecret string
	// SETUP_ENV_FILE: the env file the first-run setup page writes Google or
	// Microsoft keys to (the self-host stack mounts deploy/.env there). Empty =
	// the setup page offers password sign-in only.
	SetupEnvFile         string
	BaseURL              string   // e.g. http://localhost:9000 — this deployment's own origin, used for frontend redirects
	DocsHost             string   // DOCS_HOST, e.g. docs.openloc.com — the public help's one address, at its root; empty = help stays at /docs
	DeveloperHost        string   // DEVELOPER_HOST, e.g. developers.example.com — the public API docs' one address, at its root; empty = they stay at /api-docs
	DeveloperHostAliases []string // DEVELOPER_HOST_ALIASES, comma-separated old names of DEVELOPER_HOST (e.g. developer.example.com); each answers 301 to the same path there
	PortalHost           string   // PORTAL_HOST, e.g. portal.example.com — the translation Portal's own host, with its own sign-in; empty = the Portal is on BASE_URL's host
	DevAutoLogin         bool     // DEV_AUTO_LOGIN=true enables /api/auth/dev-login

	// Shared OAuth redirect URI. Providers accept only
	// exactly-registered redirect URIs and no wildcards, so every preview
	// deployment (one per branch, say) would need its own console entry.
	// Instead they all share the main deployment's registered URI, and the main
	// deployment forwards the authorization code to the one named in the OAuth
	// state.
	//
	//   OAuthRedirectBaseURL — OAUTH_REDIRECT_BASE_URL. Origin that owns the
	//                 registered redirect URI. Empty means this deployment owns
	//                 it (auth.NewOAuthRelay falls back to BaseURL), which is
	//                 the case for a single deployment and local dev.
	//   OAuthRelayDomain — OAUTH_RELAY_DOMAIN. Parent domain this deployment may
	//                 forward callbacks to; only `<label>.<domain>` is accepted.
	//                 Empty refuses every forward, so dev and tests never relay.
	//   OAuthRelayLabels — OAUTH_RELAY_LABELS, comma-separated. When set, the
	//                 only labels under that domain it forwards to.
	OAuthRedirectBaseURL string
	OAuthRelayDomain     string
	OAuthRelayLabels     []string
	// OpenAIAppsChallenge — OPENAI_APPS_CHALLENGE. The domain-verification
	// token OpenAI issues for a ChatGPT plugin submission, served at
	// /.well-known/openai-apps-challenge. Empty serves 404.
	OpenAIAppsChallenge string

	// Platform operators allowed to approve/reject self-serve
	// org signups. Comma-separated emails in PLATFORM_ADMIN_EMAILS.
	// This single list is both the approval-endpoint gate and the notification
	// recipient set — no super-admin role/table.
	PlatformAdminEmails []string

	// Parser sidecar (Python service for DOCX/PDF)
	ParserSidecarURL string // PARSER_SIDECAR_URL — default http://localhost:5200

	// LanguageTool (spell + grammar check). Self-hosted by default: the public
	// api.languagetool.org endpoint allows only 20 requests/IP/minute and caps
	// suggestions at the first 30 misspellings per check, neither of which
	// survives a document-wide check — and it would ship every customer segment
	// to a third party. Point SPELLCHECK_LT_URL at the public endpoint or a
	// LanguageTool Enterprise host if a deployment prefers that tradeoff.
	SpellcheckLTURL string // SPELLCHECK_LT_URL — default http://localhost:9008/v2/check

	// Elasticsearch finds the fuzzy TM candidates. Postgres holds the TM; the
	// index is a copy the server keeps in sync and can rebuild. The server
	// starts without it; only fuzzy TM lookups fail until it answers.
	ElasticsearchURL      string // ELASTICSEARCH_URL — default http://localhost:9010
	ElasticsearchPassword string // ELASTICSEARCH_PASSWORD — the built-in `elastic` user's; empty sends no credentials
	ElasticsearchIndex    string // ELASTICSEARCH_INDEX — the alias searches and writes use; default openloc-tm

	// Static file serving (production: Go serves React SPA)
	StaticDir string // STATIC_DIR — path to web/dist/; empty = disabled (dev uses Vite)

	// Email. One sender per deployment, picked by notification.NewSender:
	// SMTP when SMTP_HOST is set, Gmail when the Google service account is,
	// otherwise a console sender that logs emails (dev). Setting both is an
	// error.
	//   NotificationEmail             — the From address; for Gmail also the
	//                                   Workspace mailbox to impersonate
	//   NotificationServiceClientID   — Gmail: service-account JWT issuer
	//   NotificationServicePrivateKey — Gmail: service-account PEM private key
	//   SMTPHost, SMTPPort            — any SMTP server; port defaults to 587
	//   SMTPUsername, SMTPPassword    — both or neither (a relay without login)
	//   SMTPTLS                       — starttls | tls | none; empty = tls on
	//                                   port 465, starttls otherwise
	NotificationEmail             string // NOTIFICATION_EMAIL
	NotificationServiceClientID   string // NOTIFICATION_SERVICE_CLIENT_ID
	NotificationServicePrivateKey string // NOTIFICATION_SERVICE_PRIVATE_KEY
	SMTPHost                      string // SMTP_HOST
	SMTPPort                      int    // SMTP_PORT
	SMTPUsername                  string // SMTP_USERNAME
	SMTPPassword                  string // SMTP_PASSWORD
	SMTPTLS                       string // SMTP_TLS

	// AI provider secrets encryption. Any string; SHA-256'd to a 32-byte
	// AES-256-GCM key. Provider API keys are stored encrypted at rest.
	// Development falls back to DevAISecretsKey; every other ENV must set
	// AI_SECRETS_KEY or Validate refuses to start. Rotating it invalidates all
	// stored provider keys (they'd need re-connecting).
	AISecretsKey string

	// ExtensionTrustedKeys — EXTENSION_TRUSTED_KEYS, "<key_id>:<base64
	// Ed25519 public key>" pairs, comma-separated: the marketplace keys whose
	// counter-signatures give an extension a trust level, added to the built-in
	// store key (extension.BuiltinTrustedKeys); an entry with its key id
	// replaces it. With neither, every extension installs as sideloaded. The
	// Store's knock (storeapi.PathSyncRequest) must be signed by one of them.
	// Validate refuses a malformed value.
	ExtensionTrustedKeys string

	// ExtensionPreinstalledDir — EXTENSION_PREINSTALLED_DIR, the folder with
	// integrations.lock and the signed zips it pins (default: the image's
	// DefaultExtensionPreinstalledDir). `server migrate` installs them; the
	// server refuses to start while one is missing. A missing folder or lock
	// pins nothing.
	ExtensionPreinstalledDir string

	// ExtensionUpdates — EXTENSION_UPDATES, "on" (the default) or "off":
	// "off" stops the daily install of the Store's current versions of
	// pre-installed integrations; they then change only with a new image.
	ExtensionUpdates string

	// IntegrationSignInClients — INTEGRATION_SIGN_IN_CLIENTS, the client ids of
	// the operator's own vendor apps that integrations with a sign_in block
	// use, as "<integration id>=<client id>" pairs split by commas, such as
	// "salesforce=3MVG9…". An integration without one offers no sign-in.
	IntegrationSignInClients map[string]string

	// ExtensionSandboxesPerOrg — EXTENSION_SANDBOXES_PER_ORG, how many
	// reused sandboxes one organization may have for one integration
	// (default 4). ExtensionMaxSandboxes — EXTENSION_MAX_SANDBOXES, the limit
	// for the whole process; 0, the default, takes 30% of the memory limit
	// at 10 MB per sandbox (extension.MaxSandboxesFromMemory).
	ExtensionSandboxesPerOrg int
	ExtensionMaxSandboxes    int

	// ExtensionDevMode — EXTENSION_DEV_MODE, "off" (the default) or "on":
	// "on" helps a developer debug a custom (uploaded) integration: its own
	// error text and its stdout and stderr go to the log, and it may call
	// plain http, hosts without a dot such as localhost, and private
	// addresses. Never on a shared server.
	ExtensionDevMode string

	// OpenLoc Integration Store connection (internal/appstore).
	//   AppStoreURL            — APP_STORE_URL, the store's origin.
	//   AppStoreInstanceID     — APP_STORE_INSTANCE_ID, with
	//   AppStoreInstanceSecret — APP_STORE_INSTANCE_SECRET: credentials the
	//                            store issues for a hosted server;
	//                            it then needs no Connect step. Both or none.
	//   AppStoreCompany        — APP_STORE_COMPANY, the company such a server
	//                            reports (default: OpenLoc).
	AppStoreURL            string
	AppStoreInstanceID     string
	AppStoreInstanceSecret string
	AppStoreCompany        string
	// TrackerURL — TRACKER_URL, the issue tracker's origin (internal/tracker).
	// Users report issues to it and read them in its pages, through the
	// Store instance key; a server without Store access has no tracker. Set it
	// empty for none.
	TrackerURL string
	// TrackerTeamView — TRACKER_TEAM_VIEW (default false): platform admins
	// get the support team's view of Reported issues, every org's issues, at
	// /platform/issues. The tracker gives that view only to the servers it
	// names, so turn it on only on such a server.
	TrackerTeamView bool

	// The About page's instance details. Unset, the page says "Self-hosted"
	// and shows only the commit hash.
	//   HostName       — HOST_NAME, who runs this instance.
	//   HostURL        — HOST_URL, optional http(s) link for the name.
	//   ReleaseVersion — RELEASE_VERSION, the release this build is (v0.2.0);
	//                    a public image sets it from its release tag.
	HostName       string
	HostURL        string
	ReleaseVersion string

	// Our hosted instances, named on the sign-in page (hosting.go).
	//   HostingRegion         — HOSTING_REGION, this instance's region code, such
	//                           as "eu". Empty (self-hosted) shows nothing.
	//   HostingOtherInstances — HOSTING_OTHER_INSTANCES, the instances to link
	//                           to, as code=url, comma-separated. Empty = none.
	HostingRegion         string
	HostingOtherInstances string

	// Per-tenant LLM model catalog. The list of selectable
	// models is fetched from each vendor's API with the tenant's own key, so it
	// reflects what that key can actually reach.
	//
	//   AIModelListLimit      — AI_MODEL_LIST_LIMIT. How many models a vendor
	//                           offers in a picker, newest first. The full
	//                           fetched list still backs validation, so lowering
	//                           this can't invalidate an already-pinned model.
	//   AIModelRefreshMinutes — AI_MODEL_REFRESH_MINUTES. How often the cached
	//                           catalogs are refetched. Only entries someone is
	//                           still reading are refreshed — not every tenant
	//                           holding a key — so provider call volume tracks
	//                           active organizations, not the customer count.
	AIModelListLimit      int
	AIModelRefreshMinutes int

	// Periodic scheduler (asynq.Scheduler). Default true. In multi-replica
	// production, set RUN_SCHEDULER=false on all but ONE replica so the
	// hourly deadline scan doesn't fan out (asynq doesn't dedup periodic
	// task enqueues across multiple schedulers).
	RunScheduler bool

	// DemoOrg — DEMO_ORG. Keeps the shared, read-only demo organization:
	// built at server start and by `make seed`, refreshed
	// daily by the scheduler. Default on outside production, off in production
	// until it is switched on there deliberately.
	DemoOrg bool

	// TrustedProxyHops — TRUSTED_PROXY_HOPS. How many reverse proxies sit
	// between the internet and this server; decides which address the per-IP
	// rate limits key on (httputil.ClientIP). 0, the default, trusts no
	// forwarding header. Production behind the nginx ingress sets 1.
	TrustedProxyHops int

	// AsynqQueue namespaces this deployment's background tasks. Deployments
	// that share one Redis (preview deployments, say) need one queue each:
	// asynq has no key prefix, so deployments on a shared queue consume each
	// other's jobs and run them with the wrong code. Set per deployment;
	// empty = asynq's "default".
	AsynqQueue string

	// WorkerConcurrency is how many short background tasks (analyses,
	// notifications, sweeps, exports) one worker process runs at once;
	// WorkerLongConcurrency is how many pipeline and QE+APE tasks it runs at
	// once, on their own queue, so long tasks never take the short ones' slots;
	// WorkerConnectorConcurrency is how many content connector deliveries it
	// runs at once, on a third queue. WorkerLongTenantLimit is the most
	// pipeline and QE+APE tasks of one tenant a worker process runs at once,
	// also when no other tenant has any; 0 is no limit.
	WorkerConcurrency          int
	WorkerLongConcurrency      int
	WorkerLongTenantLimit      int
	WorkerConnectorConcurrency int

	// Persisted LLM call log (NDJSON batches in the bucket, one folder per org).
	//
	//   LLMDebugPersist    — LLM_DEBUG_PERSIST. On by default only on a
	//                        DEV_AUTO_LOGIN server; elsewhere capture costs
	//                        object writes and retains customer segment text,
	//                        so a deployment opts in.
	//   LLMDebugKeepCalls  — LLM_DEBUG_KEEP_CALLS. How many calls each org
	//                        keeps. The literal mirrors llmdebug.DefaultKeep;
	//                        config stays a leaf package rather than importing
	//                        a domain one for a constant.
	//   LLMDebugFlushSeconds — LLM_DEBUG_FLUSH_SECONDS. How long a partial batch
	//                          waits before being written. Also the /debug/llm
	//                          feed's worst-case lag, which is why the default
	//                          is 10 rather than 60: the viewer's whole point is
	//                          watching calls as they happen.
	LLMDebugPersist      bool
	LLMDebugKeepCalls    int
	LLMDebugFlushSeconds int

	// DeleteMachineOnlyProjects — DELETE_MACHINE_ONLY_PROJECTS, default off.
	// On, a daily sweep deletes each project whose workflow has no human step
	// and in which no person worked, 30 days after its last change
	// (internal/machineonly).
	DeleteMachineOnlyProjects bool

	// TrialAICredit is the trial AI credit's model at Amazon Bedrock
	// (trial_ai_credit.go).
	TrialAICredit TrialAICredit

	// Observability.
	//
	//   ECSLogging  — ECS_LOGGING. "fleet" switches structured logging to
	//                 ECS-shaped JSON for the logs-openloc-* data stream;
	//                 anything else gives human-readable text for local dev.
	//   Environment — ENV. Populates ECS service.environment and the
	//                 Honeybadger environment, which keeps notices from a test
	//                 deployment out of production alerting.
	//   Revision    — VERSION (the git hash the image was built from). ECS service.version, and the Honeybadger
	//                 `revision` context key: the Go SDK has no Revision
	//                 config field, so deploy correlation is a filterable
	//                 context value rather than a first-class release.
	//   HoneybadgerEnabled — HONEYBADGER_ENABLED. The on-switch for error
	//                 reporting, default off. Load blanks HoneybadgerAPIKey
	//                 unless it is true.
	//   HoneybadgerAPIKey — HONEYBADGER_API_KEY. Error reporting runs only when
	//                 this is set AND HoneybadgerEnabled is true.
	//   MetricsAddr — METRICS_ADDR, default ":9091". The address of the
	//                 Prometheus /metrics listener, apart from PORT so it is
	//                 never behind the public ingress.
	ECSLogging         string
	Environment        string
	Revision           string
	HoneybadgerEnabled bool
	HoneybadgerAPIKey  string
	MetricsAddr        string
}

func Load() Config {
	cfg := Config{
		Port:        envOr("PORT", "8080"),
		DatabaseURL: envOr("DATABASE_URL", "postgres://openloc:openloc@localhost:9002/openloc?sslmode=disable"),
		RedisAddr:   envOr("REDIS_ADDR", "localhost:9003"),
		S3Endpoint:  envOr("S3_ENDPOINT", "http://localhost:9004"),
		S3AccessKey: envOr("S3_ACCESS_KEY", "changeme-s3-access-key"),
		S3SecretKey: envOr("S3_SECRET_KEY", "changeme-s3-secret-key"),
		S3Bucket:    envOr("S3_BUCKET", "openloc"),
		JWTSecret:   envOr("JWT_SECRET", DevJWTSecret),

		GoogleClientID:        envOr("GOOGLE_CLIENT_ID", ""),
		GoogleClientSecret:    envOr("GOOGLE_CLIENT_SECRET", ""),
		MicrosoftClientID:     envOr("MICROSOFT_CLIENT_ID", ""),
		MicrosoftClientSecret: envOr("MICROSOFT_CLIENT_SECRET", ""),
		SetupEnvFile:          os.Getenv("SETUP_ENV_FILE"),
		BaseURL:               envOr("BASE_URL", "http://localhost:9000"),
		DocsHost:              strings.ToLower(envOr("DOCS_HOST", "")),
		DeveloperHost:         strings.ToLower(envOr("DEVELOPER_HOST", "")),
		DeveloperHostAliases:  parseCSVLower("DEVELOPER_HOST_ALIASES"),
		PortalHost:            strings.ToLower(strings.TrimSpace(envOr("PORTAL_HOST", ""))),
		DevAutoLogin:          envOr("DEV_AUTO_LOGIN", "") == "true",
		OAuthRedirectBaseURL:  envOr("OAUTH_REDIRECT_BASE_URL", ""),
		OAuthRelayDomain:      envOr("OAUTH_RELAY_DOMAIN", ""),
		OAuthRelayLabels:      parseCSVLower("OAUTH_RELAY_LABELS"),
		OpenAIAppsChallenge:   envOr("OPENAI_APPS_CHALLENGE", ""),

		PlatformAdminEmails: parseCSVLower("PLATFORM_ADMIN_EMAILS"),

		ParserSidecarURL: envOr("PARSER_SIDECAR_URL", "http://localhost:9007"),
		SpellcheckLTURL:  envOr("SPELLCHECK_LT_URL", "http://localhost:9008/v2/check"),

		ElasticsearchURL:      envOr("ELASTICSEARCH_URL", "http://localhost:9010"),
		ElasticsearchPassword: os.Getenv("ELASTICSEARCH_PASSWORD"),
		ElasticsearchIndex:    envOr("ELASTICSEARCH_INDEX", "openloc-tm"),
		StaticDir:             envOr("STATIC_DIR", ""),

		NotificationEmail:             envOr("NOTIFICATION_EMAIL", ""),
		NotificationServiceClientID:   envOr("NOTIFICATION_SERVICE_CLIENT_ID", ""),
		NotificationServicePrivateKey: envOr("NOTIFICATION_SERVICE_PRIVATE_KEY", ""),
		SMTPHost:                      envOr("SMTP_HOST", ""),
		SMTPPort:                      parseIntOr("SMTP_PORT", 587),
		SMTPUsername:                  envOr("SMTP_USERNAME", ""),
		SMTPPassword:                  envOr("SMTP_PASSWORD", ""),
		SMTPTLS:                       envOr("SMTP_TLS", ""),

		AISecretsKey:             os.Getenv("AI_SECRETS_KEY"),
		ExtensionTrustedKeys:     os.Getenv("EXTENSION_TRUSTED_KEYS"),
		ExtensionSandboxesPerOrg: parseIntOr("EXTENSION_SANDBOXES_PER_ORG", 4),
		ExtensionMaxSandboxes:    parseIntOr("EXTENSION_MAX_SANDBOXES", 0),
		ExtensionDevMode:         envOr("EXTENSION_DEV_MODE", "off"),
		ExtensionPreinstalledDir: envOr("EXTENSION_PREINSTALLED_DIR", DefaultExtensionPreinstalledDir),
		ExtensionUpdates:         envOr("EXTENSION_UPDATES", "on"),
		IntegrationSignInClients: signInClients(),
		AppStoreURL:              strings.TrimRight(envOr("APP_STORE_URL", DefaultAppStoreURL), "/"),
		AppStoreInstanceID:       os.Getenv("APP_STORE_INSTANCE_ID"),
		AppStoreInstanceSecret:   os.Getenv("APP_STORE_INSTANCE_SECRET"),
		AppStoreCompany:          envOr("APP_STORE_COMPANY", "OpenLoc"),
		TrackerURL:               trackerURL(),
		TrackerTeamView:          parseBoolOr("TRACKER_TEAM_VIEW", false),
		HostName:                 strings.TrimSpace(envOr("HOST_NAME", "")),
		HostURL:                  strings.TrimSpace(envOr("HOST_URL", "")),
		ReleaseVersion:           strings.TrimSpace(envOr("RELEASE_VERSION", "")),
		HostingRegion:            strings.ToLower(strings.TrimSpace(os.Getenv("HOSTING_REGION"))),
		HostingOtherInstances:    os.Getenv("HOSTING_OTHER_INSTANCES"),

		AIModelListLimit:      parseIntOr("AI_MODEL_LIST_LIMIT", 8),
		AIModelRefreshMinutes: parseIntOr("AI_MODEL_REFRESH_MINUTES", 30),

		// Default ON: dev + single-replica prod just work. Multi-replica
		// prod sets RUN_SCHEDULER=false on N-1 replicas (only one runs cron).
		// Lenient parsing — accepts every strconv.ParseBool form (0/f/F/false/
		// False/FALSE and the inverses).
		RunScheduler: parseBoolOr("RUN_SCHEDULER", true),
		AsynqQueue:   envOr("ASYNQ_QUEUE", ""),

		DatabaseMaxConns: parseIntOr("DATABASE_MAX_CONNS", 20),

		WorkerConcurrency:          parseIntOr("WORKER_CONCURRENCY", 4),
		WorkerLongConcurrency:      parseIntOr("WORKER_LONG_CONCURRENCY", 4),
		WorkerLongTenantLimit:      parseIntOr("WORKER_LONG_TENANT_LIMIT", 0),
		WorkerConnectorConcurrency: parseIntOr("WORKER_CONNECTOR_CONCURRENCY", 2),

		LLMDebugPersist:      parseBoolOr("LLM_DEBUG_PERSIST", envOr("DEV_AUTO_LOGIN", "") == "true"),
		LLMDebugKeepCalls:    parseIntOr("LLM_DEBUG_KEEP_CALLS", 1000),
		LLMDebugFlushSeconds: parseIntOr("LLM_DEBUG_FLUSH_SECONDS", 10),

		DeleteMachineOnlyProjects: parseBoolOr("DELETE_MACHINE_ONLY_PROJECTS", false),
		TrialAICredit:             loadTrialAICredit(),

		ECSLogging:         envOr("ECS_LOGGING", ""),
		Environment:        envOr("ENV", "development"),
		Revision:           envOr("VERSION", "dev"),
		HoneybadgerEnabled: parseBoolOr("HONEYBADGER_ENABLED", false),
		HoneybadgerAPIKey:  envOr("HONEYBADGER_API_KEY", ""),
		MetricsAddr:        envOr("METRICS_ADDR", ":9091"),
	}
	if cfg.AISecretsKey == "" && cfg.Environment == "development" {
		cfg.AISecretsKey = DevAISecretsKey
	}
	cfg.DemoOrg = parseBoolOr("DEMO_ORG", cfg.Environment != "production")
	cfg.TrustedProxyHops = parseIntOr("TRUSTED_PROXY_HOPS", 0)
	// Error reporting needs both the switch and the key. Blanking the key here
	// switches off backend notices (errtrack.Init installs the null backend),
	// the browser-notice proxy, and the /api/config error_reporting flag that
	// keeps the FE SDK off — one policy point for all three.
	if !cfg.HoneybadgerEnabled {
		cfg.HoneybadgerAPIKey = ""
	}
	return cfg
}

// DevAISecretsKey is the development-only AI_SECRETS_KEY. It is public, so it
// protects nothing; Load uses it only when ENV is "development".
const DevAISecretsKey = "dev-ai-secrets-key-change-me"

// DefaultExtensionPreinstalledDir is where the image keeps the pre-installed
// integrations (dockerfiles/openloc.dockerfile).
const DefaultExtensionPreinstalledDir = "/app/integrations"

// DefaultAppStoreURL is the OpenLoc Integration Store every server connects to
// unless APP_STORE_URL names another.
const DefaultAppStoreURL = "https://store.openloc.com"

// DefaultTrackerURL is the issue tracker every server reports to unless
// TRACKER_URL names another, or is set empty for none.
const DefaultTrackerURL = "https://tracker.modelfront.com"

// trackerURL is TRACKER_URL: unset is the default, empty is none.
func trackerURL() string {
	v, ok := os.LookupEnv("TRACKER_URL")
	if !ok {
		v = DefaultTrackerURL
	}
	return strings.TrimRight(strings.TrimSpace(v), "/")
}

// Validate reports configuration the server must not start with.
func (c Config) Validate() error {
	if c.AISecretsKey == "" {
		return errors.New("AI_SECRETS_KEY must be set when ENV is not development")
	}
	if c.DatabaseMaxConns < 1 || c.DatabaseMaxConns > math.MaxInt32 {
		return errors.New("DATABASE_MAX_CONNS must be 1 or more")
	}
	if c.WorkerLongTenantLimit < 0 {
		return errors.New("WORKER_LONG_TENANT_LIMIT must be 0 or more")
	}
	if c.TrustedProxyHops < 0 {
		return errors.New("TRUSTED_PROXY_HOPS must be 0 or more")
	}
	if _, err := extsign.ParseTrustedKeys(c.ExtensionTrustedKeys); err != nil {
		return fmt.Errorf("EXTENSION_TRUSTED_KEYS: %w", err)
	}
	if c.ExtensionUpdates != "on" && c.ExtensionUpdates != "off" {
		return errors.New(`EXTENSION_UPDATES must be "on" or "off"`)
	}
	if _, err := ParseSignInClients(os.Getenv("INTEGRATION_SIGN_IN_CLIENTS")); err != nil {
		return fmt.Errorf("INTEGRATION_SIGN_IN_CLIENTS: %w", err)
	}
	if c.ExtensionDevMode != "on" && c.ExtensionDevMode != "off" {
		return errors.New(`EXTENSION_DEV_MODE must be "on" or "off"`)
	}
	if (c.AppStoreInstanceID == "") != (c.AppStoreInstanceSecret == "") {
		return errors.New("APP_STORE_INSTANCE_ID and APP_STORE_INSTANCE_SECRET must be set together")
	}
	// The daily report names an admin email; a server whose store access comes
	// from its deployment takes it from the platform admins.
	if c.AppStoreInstanceID != "" && len(c.PlatformAdminEmails) == 0 {
		return errors.New("APP_STORE_INSTANCE_ID needs PLATFORM_ADMIN_EMAILS: the Store report names an admin email")
	}
	if !strings.HasPrefix(c.AppStoreURL, "https://") && !strings.HasPrefix(c.AppStoreURL, "http://localhost") {
		return errors.New("APP_STORE_URL must be an https:// origin")
	}
	if c.TrackerURL != "" && !strings.HasPrefix(c.TrackerURL, "https://") && !localOrigin(c.TrackerURL) {
		return errors.New("TRACKER_URL must be an https:// origin")
	}
	if err := c.ValidateDocHosts(); err != nil {
		return err
	}
	if err := c.ValidatePortalHost(); err != nil {
		return err
	}
	if c.HostURL != "" && !httpURL(c.HostURL) {
		return errors.New("HOST_URL must be an http:// or https:// URL")
	}
	if _, err := c.HostingInstances(); err != nil {
		return err
	}
	if c.Environment != "development" {
		if err := validateJWTSecret(c.JWTSecret); err != nil {
			return err
		}
	}
	return nil
}

// ValidateDocHosts checks the documentation hosts, for the app and for the
// docs-only server alike: an old name of DEVELOPER_HOST redirects to it, so
// it must not be DEVELOPER_HOST itself.
func (c Config) ValidateDocHosts() error {
	if c.DeveloperHost != "" && slices.Contains(c.DeveloperHostAliases, c.DeveloperHost) {
		return errors.New("DEVELOPER_HOST_ALIASES must not name DEVELOPER_HOST: an alias redirects to it")
	}
	return nil
}

// ValidatePortalHost checks PORTAL_HOST: a host name alone, and not one that
// already serves something else.
func (c Config) ValidatePortalHost() error {
	if c.PortalHost == "" {
		return nil
	}
	if u, err := url.Parse("https://" + c.PortalHost); err != nil || u.Hostname() != c.PortalHost {
		return errors.New("PORTAL_HOST must be a host name alone, such as portal.example.com: no https://, port or path")
	}
	base, err := url.Parse(c.BaseURL)
	if err != nil || base.Host == "" {
		return errors.New("PORTAL_HOST needs BASE_URL to be an http:// or https:// URL")
	}
	if c.PortalHost == strings.ToLower(base.Hostname()) || c.PortalHost == c.DocsHost || c.PortalHost == c.DeveloperHost ||
		slices.Contains(c.DeveloperHostAliases, c.PortalHost) {
		return errors.New("PORTAL_HOST must be a host of its own: not BASE_URL's and not a documentation host")
	}
	return nil
}

// httpURL reports whether v is an absolute http or https URL with a host.
func httpURL(v string) bool {
	u, err := url.Parse(v)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// DevJWTSecret is the development-only JWT_SECRET. It is public, so Validate
// refuses it outside development.
const DevJWTSecret = "dev-secret-change-me"

// minJWTSecretLen is the shortest JWT_SECRET accepted outside development.
const minJWTSecretLen = 32

func validateJWTSecret(secret string) error {
	switch {
	case secret == DevJWTSecret:
		return errors.New("JWT_SECRET must be set when ENV is not development")
	case strings.HasPrefix(strings.ToUpper(secret), "CHANGE_ME"):
		return errors.New("JWT_SECRET is still the CHANGE_ME placeholder; generate one with `openssl rand -hex 32`")
	case len(secret) < minJWTSecretLen:
		return fmt.Errorf("JWT_SECRET must be at least %d characters; generate one with `openssl rand -hex 32`", minJWTSecretLen)
	}
	return nil
}

// parseCSVLower reads a comma-separated env var into a slice of trimmed,
// lowercased, non-empty values. Returns nil if unset/empty. Used for
// PLATFORM_ADMIN_EMAILS so "A@x.com, b@x.com" → ["a@x.com","b@x.com"].
func parseCSVLower(key string) []string {
	raw := os.Getenv(key)
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if v := strings.ToLower(strings.TrimSpace(part)); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// parseBoolOr reads an env var and parses it via strconv.ParseBool, which
// accepts {1,t,T,TRUE,true,True} and {0,f,F,FALSE,false,False}. Returns
// `fallback` if unset OR unparseable; logs a warning on unparseable input
// so ops sees the typo instead of silently inheriting the default.
func parseBoolOr(key string, fallback bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(v)
	if err != nil {
		logging.Warn(context.Background(), err, "invalid boolean in environment; using the default", "config-invalid-bool", logging.Label("env_key", key), logging.Label("fallback", strconv.FormatBool(fallback)))
		return fallback
	}
	return parsed
}

// parseIntOr reads an env var as an int, falling back (with a warning) on
// unparseable input — same contract as parseBoolOr, so a typo is visible
// instead of silently inheriting the default.
func parseIntOr(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(v)
	if err != nil {
		logging.Warn(context.Background(), err, "invalid integer in environment; using the default", "config-invalid-int", logging.Label("env_key", key), logging.Label("fallback", strconv.Itoa(fallback)))
		return fallback
	}
	return parsed
}

// localOrigin reports an http origin on this machine, for development.
func localOrigin(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" {
		return false
	}
	h := u.Hostname()
	return h == "localhost" || h == "127.0.0.1"
}

// signInClients is INTEGRATION_SIGN_IN_CLIENTS for Load; a bad value is
// none here, and Validate refuses it.
func signInClients() map[string]string {
	m, err := ParseSignInClients(os.Getenv("INTEGRATION_SIGN_IN_CLIENTS"))
	if err != nil {
		return map[string]string{}
	}
	return m
}

// ParseSignInClients reads INTEGRATION_SIGN_IN_CLIENTS: "<id>=<client id>"
// pairs split by commas. Empty is none.
func ParseSignInClients(raw string) (map[string]string, error) {
	out := map[string]string{}
	for _, pair := range strings.Split(raw, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		id, clientID, ok := strings.Cut(pair, "=")
		id, clientID = strings.TrimSpace(id), strings.TrimSpace(clientID)
		if !ok || id == "" || clientID == "" {
			return nil, fmt.Errorf("%q must be <integration id>=<client id>", pair)
		}
		if _, dup := out[id]; dup {
			return nil, fmt.Errorf("%s is named twice", id)
		}
		out[id] = clientID
	}
	return out, nil
}
