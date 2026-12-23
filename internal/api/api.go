package api

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"openloc/internal/about"
	"openloc/internal/ai"
	"openloc/internal/aiengine"
	"openloc/internal/aiprompt"
	"openloc/internal/airouter"
	"openloc/internal/aisetup"
	"openloc/internal/aiusage"
	"openloc/internal/analysis"
	"openloc/internal/analysisbands"
	analyticsPkg "openloc/internal/analytics"
	"openloc/internal/appearance"
	"openloc/internal/appstore"
	"openloc/internal/attachbatch"
	"openloc/internal/auth"
	"openloc/internal/chat"
	"openloc/internal/cms"
	"openloc/internal/comments"
	"openloc/internal/config"
	"openloc/internal/customer"
	"openloc/internal/dashboard"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/datetimeformat"
	"openloc/internal/docseo"
	"openloc/internal/editor"
	"openloc/internal/extension"
	"openloc/internal/featureuse"
	"openloc/internal/file"
	"openloc/internal/filterprofile"
	"openloc/internal/flarepkg"
	"openloc/internal/getstarted"
	"openloc/internal/hold"
	"openloc/internal/httputil"
	"openloc/internal/invite"
	"openloc/internal/job"
	"openloc/internal/joinrequest"
	"openloc/internal/keyattach"
	"openloc/internal/label"
	"openloc/internal/language"
	"openloc/internal/llmdebug"
	"openloc/internal/llmlog"
	"openloc/internal/logging"
	mcppkg "openloc/internal/mcp"
	"openloc/internal/mt"
	"openloc/internal/mtdefaults"
	"openloc/internal/mtengine"
	"openloc/internal/mtrouter"
	notif "openloc/internal/notification"
	"openloc/internal/oauthserver"
	"openloc/internal/pipeline"
	"openloc/internal/planlimit"
	"openloc/internal/portal"
	"openloc/internal/portalhost"
	"openloc/internal/productdocs"
	"openloc/internal/project"
	"openloc/internal/projectarchive"
	"openloc/internal/projectdelete"
	"openloc/internal/projectevents"
	"openloc/internal/publicapi"
	"openloc/internal/qa"
	"openloc/internal/scopecomplete"
	"openloc/internal/secrets"
	"openloc/internal/segment"
	"openloc/internal/segmentationapi"
	"openloc/internal/segmentedit"
	"openloc/internal/spellcheck"
	"openloc/internal/stepdef"
	"openloc/internal/storeterms"
	"openloc/internal/suggestion"
	tmpl "openloc/internal/template"
	"openloc/internal/tenantdelete"
	"openloc/internal/terminology"
	"openloc/internal/timing"
	"openloc/internal/tmprofile"
	"openloc/internal/tmsearch"
	"openloc/internal/tracker"
	"openloc/internal/translation"
	"openloc/internal/translationmemory"
	"openloc/internal/trialcredit"
	"openloc/internal/userpair"
	"openloc/internal/vendoraccess"
	"openloc/internal/vendorwork"
	"openloc/internal/workflow"
	"openloc/internal/workflowlib"
	"openloc/pkg/storeapi"
)

// TaskEnqueuer enqueues background tasks for async processing. Production
// wiring (cmd/server/main.go) provides a *worker.Enqueuer that implements
// every method. Tests can implement only what they exercise — the
// analysis handler depends on EnqueueAnalysis via its own smaller
// interface (analysis.Enqueuer), so unrelated tests don't pay the cost
// of stubbing it.
type TaskEnqueuer interface {
	EnqueuePipeline(fileID int64, sourceLang, targetLang string, jobID, tenantID int64, phases pipeline.TranslatePhases, triggeredBy *int64) error
	EnqueueAnalysis(analysisID, tenantID int64) error
}

type Deps struct {
	// TMSearch finds fuzzy TM candidates (the *tmsearch.Client) and TMIndex
	// keeps the index in sync and reports its health. Nil in tests that never
	// search: every fuzzy lookup is then unavailable.
	TMSearch translationmemory.CandidateFinder
	TMIndex  *tmsearch.Indexer

	Queries       db.Querier
	DB            db.DBTX        // raw DB for batch operations
	Storage       file.BlobStore // nil = no file storage (tests)
	JWTSecret     string
	Enqueuer      TaskEnqueuer      // nil falls back to synchronous execution
	TaskCanceller job.TaskCanceller // nil skips asynq-level cancellation on delete

	// Auth / OAuth
	GoogleClientID        string
	GoogleClientSecret    string
	MicrosoftClientID     string
	MicrosoftClientSecret string
	// SetupEnvFile is the env file the first-run setup page writes Google or
	// Microsoft keys to (config.SetupEnvFile); "" = the page cannot save them.
	SetupEnvFile string
	BaseURL      string
	// Hosts of the public help and API docs (config.DocsHost, config.DeveloperHost),
	// each serving its site at the root; empty = the site stays at its /docs or
	// /api-docs prefix.
	DocsHost      string
	DeveloperHost string
	// Old names of DeveloperHost (config.DeveloperHostAliases); each answers 301 to it.
	DeveloperHostAliases []string
	// PortalHost is the Portal's own host (config.PortalHost); empty = the
	// Portal is on the app's.
	PortalHost   string
	DevAutoLogin bool
	// Shared OAuth redirect URI (config.OAuthRedirectBaseURL,
	// config.OAuthRelayDomain, config.OAuthRelayLabels). All empty = this deployment
	// owns its redirect URI and never relays, which is dev and test behaviour.
	OAuthRedirectBaseURL string
	OAuthRelayDomain     string
	OAuthRelayLabels     []string
	// IntegrationSignInClients are config.IntegrationSignInClients.
	IntegrationSignInClients map[string]string
	// OpenAI's domain-verification token (config.OpenAIAppsChallenge).
	OpenAIAppsChallenge string
	// Platform operators allowed to approve/reject self-serve org signups.
	// Same list gates /api/platform/* and receives signup emails.
	PlatformAdminEmails []string
	// Tracker is the issue tracker users report to (internal/tracker); nil
	// is none.
	Tracker *tracker.Service
	// DemoOrg keeps the Playground (config.DemoOrg). Off, nothing offers it:
	// entering is refused and saved tours are not listed.
	DemoOrg bool
	// PrebuildMCP builds every MCP tool tier with the router (mcp.Deps
	// Prebuild): the server sets it, so a tool that cannot register stops
	// the start. Off, a tier is built on its first call.
	PrebuildMCP bool
	// Reverse proxies in front of the server (config.TrustedProxyHops).
	TrustedProxyHops int

	// AI provider secrets encryption key (config.AISecretsKey). Any string;
	// SHA-256'd to an AES-256 key. Provider API keys are stored encrypted.
	AISecretsKey string

	// ExtensionHTTPClient is the client extensions reach their vendors with.
	// nil uses the extension runtime's default.
	ExtensionHTTPClient *http.Client
	// MTIntegrations are the integrations MT engine rows translate with. nil
	// uses the extension service's (mt.FromExtensions).
	MTIntegrations mt.Integrations
	// ExtensionTrustedKeys are the marketplace keys whose counter-signatures
	// give an extension its trust level (config.ExtensionTrustedKeys).
	ExtensionTrustedKeys map[string]ed25519.PublicKey
	// AppStore is this server's Store connection; nil leaves the
	// /api/platform/app-store routes out.
	AppStore *appstore.Service
	// FeatureUse counts each organization's feature use for the Store
	// report while the server counts it (appstore.Service.CountsFeatureUse);
	// nil counts nothing.
	FeatureUse *featureuse.Counter
	// TrialCredit is the trial AI credit; nil offers none.
	TrialCredit *trialcredit.Service

	// LanguageTool /v2/check endpoint (config.SpellcheckLTURL). Defaults to the
	// self-hosted compose service; see internal/config for why.
	SpellcheckLTURL string

	// Notifications
	NotificationService *notif.Service
	// KeyLimits enforces the AI keys' monthly token limits; nil builds one.
	// Tests pass their own to watch it from outside the router.
	KeyLimits *aiusage.Limiter
	// EmailSender delivers transactional emails (invites). Same sender the
	// notification service uses. nil disables invite emails.
	EmailSender notif.Sender
	// Dev-only record of the emails EmailSender sent, so E2E tests can follow
	// invite and reset links. Built in main.go only when DEV_AUTO_LOGIN=true;
	// nil (production) leaves GET /api/dev/outbox unmounted ⇒ 404.
	DevOutbox *notif.Outbox
	// Optional. If set, exposes the owner/admin /api/admin/notifications/deadline-check
	// for manual cron triggering (ops + smoke testing). nil disables the endpoint.
	NotificationScheduledHandler *notif.ScheduledHandler
	// Optional. If set, exposes GET /api/notifications/stream (SSE) for
	// real-time bell delivery. nil disables — the
	// frontend falls back to polling /api/notifications/count every 60s.
	NotificationBroker notif.Broker
	// Optional. If set, exposes GET /api/jobs/{jobID}/holds/stream (SSE), so an
	// open editor sees segment holds change at once; it must be listening
	// (hold.Feed.ListenOn a running pglisten.Listener). nil disables — the
	// editor polls GET /holds every 5 s.
	HoldFeed *hold.Feed
	// SessionRecheck is how often an open stream re-checks its browser
	// session; zero is auth.DefaultSessionRecheck.
	SessionRecheck time.Duration

	// Draining is closed when the process begins shutting down, so the
	// long-lived SSE handlers (notification stream, segment hold stream, chat
	// turn) can close their connections instead of holding
	// http.Server.Shutdown open until its deadline. Optional: nil means "never
	// drains", which is what tests want.
	Draining <-chan struct{}

	// Per-tenant LLM model catalog, listed by the vendors' integrations and
	// refreshed on a ticker in main.go. Optional: nil builds a catalog that
	// never fetches, which is what tests want — they prime it directly rather
	// than reaching a provider.
	AICatalog *ai.Catalog
	// AIEngines runs AI translation and review. Optional: nil runs them on the
	// router's own integrations; tests pass a double.
	AIEngines ai.Engines
	// ChatLLM builds the assistant's model client. Optional: nil calls the
	// vendors; tests pass a double.
	ChatLLM func(provider, apiKey, baseURL, model string) chat.LLM

	// Dev-only in-memory LLM call log (internal/llmdebug), for a dev server
	// that does not persist calls. Constructed in main.go only when
	// DEV_AUTO_LOGIN=true and persistence is off.
	//
	// Capture is wired from LLMDebugRecorder below; this field only decides
	// what the log routes read.
	LLMDebugRing *llmdebug.Ring

	// Where captured provider calls go. Set to the dev ring, the prod
	// *llmdebug.Store, or nil for no capture at all. Kept separate from
	// LLMDebugRing precisely so the two decisions — record vs. expose — can't
	// be conflated by a future edit.
	LLMDebugRecorder llmdebug.Recorder

	// Persisted log: reads back the NDJSON objects the Store wrote. Preferred
	// over the ring when both are set. The cross-org feed over it is
	// platform-owner only, except on a DEV_AUTO_LOGIN server.
	LLMDebugReader llmdebug.Log

	// Write-side counters for the persisted feed, surfaced alongside the entries
	// so "the entry is missing" can be told apart from "the entry was dropped or
	// its PUT failed" without pod-log access.
	LLMDebugStats llmdebug.StatsSource

	// The About page's instance details (HOST_NAME, HOST_URL, RELEASE_VERSION).
	HostName       string
	HostURL        string
	ReleaseVersion string

	// This hosted instance's region code and the other instances, for the
	// sign-in page (config.HostingRegion, config.HostingInstances).
	HostingRegion    string
	HostingInstances []config.HostingInstance

	// Observability. Environment and Revision are served to the SPA
	// via GET /api/config; HoneybadgerAPIKey enables the browser-notice proxy
	// (empty = disabled, the same fail-safe default as the backend reporter).
	// The key itself is never sent to a client. HoneybadgerEndpoint overrides
	// the upstream base URL — tests point it at an httptest.Server.
	Environment         string
	Revision            string
	HoneybadgerAPIKey   string
	HoneybadgerEndpoint string

	// In-app user documentation. main.go builds it from
	// the embedded content and refuses to start if a page is malformed. nil
	// leaves /api/docs unmounted — the shape tests use when they don't
	// exercise docs.
	Docs *productdocs.Index
	// API guides, served at /api/api-docs next to the OpenAPI reference.
	// nil leaves the route unmounted, like Docs.
	APIDocs *productdocs.Index
	// The customer API's OpenAPI document. main.go loads it and refuses to
	// start if it is invalid. nil leaves /api/v1 unmounted.
	APISpec *publicapi.Spec
	// The documentation sites' pages as plain HTML, for crawlers: /sitemap.xml
	// here, the pages themselves in main.go's SPA handler. Built by DocPages.
	DocPages *docseo.Sites
	// StoreTermsHold holds an organization that has not accepted the Store
	// Terms at sign-in. Always on in the server; off only in tests that make
	// organizations without the tick.
	StoreTermsHold bool
}

// Per-key budget for /api/v1, documented in the API guides' errors page.
const (
	publicAPIRPS   = 10
	publicAPIBurst = 40
)

func NewRouter(deps Deps) chi.Router {
	r := chi.NewRouter()

	// A nil catalog is a catalog that never fetches: empty model lists, and
	// model validation that can't reject what it can't see. Tests take this
	// path and prime it via Set when they need a list.
	catalog := deps.AICatalog
	if catalog == nil {
		catalog = ai.NewCatalog(nil, nil, ai.DefaultModelLimit)
	}

	// The monthly token limits of the AI keys: the pipeline's AI calls, the
	// assistant and the limit handler share one, so a changed limit and every
	// recorded call count at once in this process.
	keyLimits := deps.KeyLimits
	if keyLimits == nil {
		keyLimits = aiusage.NewLimiter(deps.Queries, nil)
	}
	if deps.NotificationService != nil {
		keyLimits.SetWarner(ai.NewKeyLimitWarner(deps.Queries, deps.NotificationService))
	}

	// Built once here rather than per route group: an MT engine keeps its key
	// on a vendor token and translates with an integration, so every path that
	// reads a provider's language catalog needs both. Integrations run QE+APE
	// and MT; the service is nil when AI secrets or storage are not
	// configured, which leaves MT engines unable to translate and the catalog
	// reads on the static tables.
	var mtDecryptor mtengine.Decryptor
	var extSvc *extension.Service
	var extEnc *secrets.Encryptor
	if enc, err := secrets.NewEncryptor(deps.AISecretsKey); err != nil {
		logging.Error(context.Background(), err,
			"MT engine catalogs limited to the built-in language lists", "mt-decryptor-unavailable")
	} else {
		mtDecryptor = enc
		if deps.Storage != nil {
			extEnc = enc
			extRuntime := extension.NewRuntime(deps.ExtensionHTTPClient, deps.LLMDebugRecorder)
			if deps.AppStore != nil {
				extRuntime.WithStoreGate(deps.AppStore.StoreGate)
			}
			extSvc = extension.NewService(deps.Queries, deps.Storage, enc, extRuntime).
				WithTrustedKeys(deps.ExtensionTrustedKeys)
		}
	}
	mtIntegrations := deps.MTIntegrations
	if mtIntegrations == nil && extSvc != nil {
		mtIntegrations = mt.FromExtensions(extSvc)
	}
	mtLanguages := mtengine.Languages{Dec: mtDecryptor, Integrations: mtIntegrations}

	r.Use(middleware.RequestID)
	r.Use(httputil.ClientIP(deps.TrustedProxyHops))
	useCoreMiddleware(r)
	hosts := portalhost.New(deps.BaseURL, deps.PortalHost)
	r.Use(hosts.Mark)
	r.Use(corsRules(hosts))
	r.Use(auth.PortalHostRoutes)

	r.Use(docSitesOnly(deps.BaseURL, docSites(deps.DocsHost, deps.DeveloperHost, deps.DeveloperHostAliases)))

	docHosts := []string{deps.DocsHost, deps.DeveloperHost}
	r.Use(blockCrawlers(docHosts))

	// Comments: one service for the app's routes, the customer API and the
	// MCP tools, so a mention notifies the same way on all three.
	commentSvc := comments.NewService(deps.Queries)
	if deps.NotificationService != nil {
		commentSvc.WithNotifier(comments.Notifier(workflow.AsyncNotifier(deps.NotificationService.Send)))
	}
	commentHandler := comments.NewHandler(deps.Queries, commentSvc)
	editorHandler := editor.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool))
	segmentEditSvc := segmentedit.NewService(deps.Queries, deps.DB.(*pgxpool.Pool), deps.Storage)
	segmentEditHandler := segmentedit.NewHandler(deps.Queries, segmentEditSvc)

	// Spell check (LanguageTool). Routes are registered inside the authenticated
	// group below: spell check sends text to LanguageTool, so it must never be
	// reachable without auth.
	spellcheckHandler := spellcheck.NewHandler(deps.Queries, spellcheck.NewClient(deps.SpellcheckLTURL))

	r.Get("/health", handleHealth)

	// The mock MT engine's vendor, where the mock integration sends its
	// texts. Outside production only, like the mock engine, and
	// unauthenticated: it only echoes what it gets.
	if mtdefaults.MockAvailable() {
		r.Post(mtdefaults.MockVendorPath+"/translate", mtdefaults.HandleMockTranslate)
	}

	// /health/scheduler — exposes the deadline cron's last-run state for
	// monitoring. Unauthenticated like /health so ops
	// dashboards can scrape it without juggling tokens. Returns enabled
	// flag + last_run_at (nullable, RFC3339) + last_run_dispatched.
	if deps.NotificationScheduledHandler != nil {
		r.Get("/health/scheduler", deps.NotificationScheduledHandler.HandleHealth)
	}

	// /health/complete — deep health check: DB connection + schema + migration
	// version, and the fuzzy TM search index (reachable, ready, outbox lag).
	// Use for monitoring dashboards, deploy verification, and manual checks.
	// NOT used for k8s probes (too heavy for every 5s check).
	r.Get("/health/complete", func(w http.ResponseWriter, r *http.Request) {
		if err := database.DeepHealthCheck(r.Context(), deps.DB.(*pgxpool.Pool)); err != nil {
			// Don't surface raw err.Error() — this endpoint is unauthenticated
			// (per the doc above) and the DeepHealthCheck error chain can include
			// connection strings, schema names, migration metadata. Log full
			// context server-side; return a stable category so dashboards can
			// alert without scraping internals.
			logging.Error(r.Context(), err, "health check unhealthy", "health-complete-unhealthy")
			httputil.JSON(w, http.StatusServiceUnavailable, map[string]string{
				"status": "unhealthy",
				"error":  "deep health check failed (see server logs)",
			})
			return
		}
		version := os.Getenv("VERSION")
		if version == "" {
			version = "dev"
		}
		body := map[string]any{"status": "healthy", "version": version}
		status := http.StatusOK
		if deps.TMIndex != nil {
			es, err := deps.TMIndex.Status(r.Context())
			if err != nil {
				logging.Error(r.Context(), err, "health check: TM index status unreadable", "health-complete-unhealthy")
			}
			body["elasticsearch"] = es
			if err != nil || !es.Healthy() {
				body["status"], status = "unhealthy", http.StatusServiceUnavailable
			}
		}
		httputil.JSON(w, status, body)
	})

	// /version — used by k8s liveness/readiness probes
	r.Get("/version", func(w http.ResponseWriter, r *http.Request) {
		version := os.Getenv("VERSION")
		if version == "" {
			version = "dev"
		}
		httputil.JSON(w, http.StatusOK, map[string]string{"version": version})
	})

	// /api/config — SPA bootstrap config, fetched once per page load.
	// Unauthenticated: the login page needs it too. error_reporting tells the
	// frontend whether to enable its Honeybadger SDK; the key itself never
	// leaves the server (notices are proxied through /api/errtrack below).
	r.Get("/api/config", handleAppConfig(deps))

	// Browser error notices → Honeybadger, with the API key attached
	// server-side (see errtrack_proxy.go). Unauthenticated (the JS SDK's
	// transport can't carry our bearer token), so rate-limited per IP:
	// 10/min with burst 5 — the client additionally throttles itself to
	// 5/min per error type and 10 per page load.
	noticeProxy := newErrtrackProxy(deps)
	errtrackLimiter := httputil.NewRateLimiter(10.0/60.0, 5)
	r.With(errtrackLimiter.Middleware).Post(errtrackNoticePath, noticeProxy.handleNotice)

	r.Get("/robots.txt", robotsTxt(deps.BaseURL, docHosts))
	r.Get("/sitemap.xml", sitemapXML(deps.DocPages))

	// Auth routes (public — no JWT required, rate-limited to prevent brute force)
	authHandler := auth.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool), deps.JWTSecret, deps.BaseURL, deps.DevAutoLogin, deps.EmailSender, deps.PlatformAdminEmails)
	// An organization delete runs on the worker; without a queue, in the request.
	if q, ok := deps.Enqueuer.(tenantdelete.TaskEnqueuer); ok {
		authHandler.SetTenantDeleteQueue(q)
	}
	if s, ok := deps.Storage.(projectdelete.ObjectStore); ok {
		authHandler.SetFileStore(s)
	}
	authHandler.SetPortalHost(deps.PortalHost)
	authHandler.SetDemoOrg(deps.DemoOrg)
	authHandler.SetHosting(deps.HostingRegion, deps.HostingInstances)
	// On a server we host and share, a new organization asks the Store for its
	// trial.
	if deps.AppStore != nil {
		authHandler.SetTrialSignup(deps.AppStore)
		authHandler.SetOrgFinder(deps.AppStore)
		authHandler.SetStoreSync(deps.AppStore)
	}
	oauthRelay := auth.NewOAuthRelay(deps.BaseURL, deps.OAuthRedirectBaseURL, deps.OAuthRelayDomain)
	oauthRelay.Labels = deps.OAuthRelayLabels
	oauthProviders := auth.NewOAuthProviders(oauthRelay.RedirectBaseURL, deps.GoogleClientID, deps.GoogleClientSecret, deps.MicrosoftClientID, deps.MicrosoftClientSecret)
	authHandler.SetOAuthProviders(oauthProviders)
	if err := authHandler.SetSetupEnvFile(deps.SetupEnvFile); err != nil {
		logging.Warn(context.Background(), err, "sign-in keys from the setup env file not loaded", "setup-env-file-unreadable")
	}
	// The authenticator secrets of two-step sign-in are encrypted like the AI
	// keys; without the key nobody can turn it on.
	if enc, err := secrets.NewEncryptor(deps.AISecretsKey); err != nil {
		logging.Error(context.Background(), err, "two-step sign-in unavailable", "two-step-unavailable")
	} else {
		authHandler.SetSecretBox(enc)
	}
	authLimiter := httputil.NewRateLimiter(5, 10) // 5 req/sec per IP, burst of 10

	r.Post("/api/auth/logout", authHandler.HandleLogout)
	r.Get("/api/auth/config", authHandler.HandleAuthConfig())
	// The Store's knock after staff mark this server shared or not: it only
	// queues a sync the server makes with its own credentials.
	if deps.AppStore != nil {
		r.With(authLimiter.Middleware).Post(storeapi.PathSyncRequest,
			appstore.NewHandler(deps.AppStore, deps.Queries, deps.DB.(*pgxpool.Pool), authHandler.IsPlatformAdmin).HandleSyncRequest)
	}
	// Rate-limit the unauthenticated sign-in entry points (5 rps/IP, burst 10).
	r.With(authLimiter.Middleware).Post("/api/auth/dev-login", authHandler.HandleDevLogin)
	r.With(authLimiter.Middleware).Get("/api/auth/google", authHandler.HandleGoogleLogin(oauthProviders.Google, oauthRelay))
	r.With(authLimiter.Middleware).Get("/api/auth/google/callback", authHandler.HandleGoogleCallback(oauthProviders.Google, oauthRelay))
	// The address registered with connector vendors' apps for signing in
	// (cms.SignInCallback): public, since it only forwards the browser.
	r.With(authLimiter.Middleware).Get(cms.SignInCallbackPath, cms.SignInCallback(oauthRelay))
	r.With(authLimiter.Middleware).Get("/api/auth/microsoft", authHandler.HandleMicrosoftLogin(oauthProviders.Microsoft, oauthRelay))
	r.With(authLimiter.Middleware).Get("/api/auth/microsoft/callback", authHandler.HandleMicrosoftCallback(oauthProviders.Microsoft, oauthRelay))
	// Email+password auth: login, invite-based account creation, and
	// password reset. All public + rate-limited like the OAuth entry points.
	r.With(authLimiter.Middleware).Post("/api/auth/login", authHandler.HandlePasswordLogin)
	r.With(authLimiter.Middleware).Post("/api/auth/setup", authHandler.HandleSetup)
	r.With(authLimiter.Middleware).Post("/api/auth/setup/provider", authHandler.HandleSetupProvider)
	r.With(authLimiter.Middleware).Post("/api/auth/login/two-step", authHandler.HandleTwoStepLogin)
	r.With(authLimiter.Middleware).Post("/api/auth/accept-invite", authHandler.HandleAcceptInvite)
	// Sign-up with an emailed code, on a server we host and share.
	r.With(authLimiter.Middleware).Post("/api/auth/signup", authHandler.HandleRequestSignupCode)
	r.With(authLimiter.Middleware).Post("/api/auth/signup/verify", authHandler.HandleVerifySignupCode)
	r.With(authLimiter.Middleware).Post("/api/auth/forgot-password", authHandler.HandleForgotPassword)
	r.With(authLimiter.Middleware).Post("/api/auth/reset-password", authHandler.HandleResetPassword)
	r.With(authLimiter.Middleware).Post("/api/auth/email-change/confirm", authHandler.HandleConfirmEmailChange)

	// One invite service for REST and MCP: it holds the per-user email budget.
	inviteSvc := invite.NewService(deps.Queries, hosts, deps.EmailSender)
	joinRequests := joinrequest.NewHandler(joinrequest.NewService(deps.Queries, deps.EmailSender, deps.NotificationService, deps.BaseURL, deps.PlatformAdminEmails))
	inviteHandler := invite.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool), deps.JWTSecret, inviteSvc)
	// Public invite-token lookup for the accept page (flat 404 on any invalid
	// token — not an oracle). Rate-limited like the other unauthenticated routes.
	r.With(authLimiter.Middleware).Get("/api/invites/lookup/{token}", inviteHandler.HandleLookup)

	// userExists closure — GetActiveUser returns ErrNoRows for both
	// deleted-from-DB and soft-deactivated users. The row
	// is fetched anyway, so the email comes for free — it feeds error-notice
	// identity (user_email in Honeybadger).
	userExists := auth.SessionUserLookup(deps.Queries)

	// tenantActive gates the pending/rejected orgs out of the app.
	// auth.ErrTenantNotApproved unless the tenant is 'approved'; auth.Middleware
	// turns that into a 403 org_pending. A vendor org also needs its client
	// approved.
	// It reports a membership the org disabled (by hand, or in a vendor org
	// for disuse). In a vendor org it also refuses a vendor org its client
	// turned off and records the caller's use of the org, at most once a day.
	tenantActive := func(ctx context.Context, tenantID, userID int64) (auth.TenantGate, error) {
		t, err := deps.Queries.GetTenantGate(ctx, db.GetTenantGateParams{TenantID: tenantID, UserID: userID})
		if err != nil {
			return auth.TenantGate{}, err
		}
		if t.Status != "approved" {
			return auth.TenantGate{}, auth.ErrTenantNotApproved
		}
		gate := auth.TenantGate{
			Kind:           t.Kind,
			ClientActive:   t.ClientStatus != nil && *t.ClientStatus == "approved",
			VendorDisabled: t.VendorDisabledAt.Valid,
			MemberDisabled: t.MemberDisabledAt.Valid,
			AI:             auth.VendorAIAccess{MCP: t.AiMcpAllowed, Assistant: t.AiAssistantAllowed, Edits: t.AiEditsAllowed},
			OnlineOnly:     t.OnlineOnly,
			ReadOnly:       t.ReadOnly,
			Test:           t.TestOf != nil,

			SignInRequirements: t.SignInRequirements,
		}
		if t.MemberRole != nil {
			gate.MemberRole = auth.NormalizeRole(*t.MemberRole)
		}
		if t.ClientTenantID != nil {
			gate.ClientTenantID = *t.ClientTenantID
		}
		if gate.Kind == auth.TenantKindVendor && gate.ClientActive && !gate.VendorDisabled {
			disabled, err := deps.Queries.TouchVendorMembership(ctx, db.TouchVendorMembershipParams{TenantID: tenantID, UserID: userID})
			// No row: not a member (an operator viewing the org).
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return auth.TenantGate{}, fmt.Errorf("vendor membership: %w", err)
			}
			gate.MemberDisabled = disabled
		}
		return gate, nil
	}

	// The issue tracker, a separate service; on only while this server has
	// Store access (tracker.Service.Access).
	trackerSvc := deps.Tracker
	if trackerSvc == nil {
		trackerSvc = tracker.NewService(deps.Queries, nil, "", hosts, nil)
	}

	// Identity-scoped routes: authenticated but no org selected yet.
	// The org picker lives here — accepts both identity and tenant tokens.
	r.Group(func(r chi.Router) {
		r.Use(auth.RequireIdentity(deps.JWTSecret, userExists, func(ctx context.Context, tenantID, userID int64) (string, error) {
			m, err := deps.Queries.GetMembership(ctx, db.GetMembershipParams{UserID: userID, TenantID: tenantID})
			return m.Role, err
		}))
		r.Use(attachIdentity(deps)) // identity into the logging.Scope
		r.Get("/api/auth/me", authHandler.HandleGetMe)
		r.Patch("/api/auth/me", authHandler.HandleUpdateMe)
		r.Get("/api/auth/email-change", authHandler.HandleEmailChangeCheck)
		r.With(authLimiter.Middleware).Post("/api/auth/email-change", authHandler.HandleRequestEmailChange)
		r.Get("/api/auth/orgs", authHandler.HandleListOrgs)
		// Two-step sign-in on the person's own account. Identity routes, so
		// they work while an org's sign-in rule refuses the session.
		r.Get("/api/auth/two-step", authHandler.HandleTwoStepStatus)
		r.With(authLimiter.Middleware).Post("/api/auth/two-step/setup", authHandler.HandleTwoStepSetup)
		r.With(authLimiter.Middleware).Post("/api/auth/two-step/enable", authHandler.HandleTwoStepEnable)
		r.With(authLimiter.Middleware).Post("/api/auth/two-step/verify", authHandler.HandleTwoStepVerify)
		r.With(authLimiter.Middleware).Post("/api/auth/two-step/disable", authHandler.HandleTwoStepDisable)
		r.Post("/api/auth/orgs/{tenantID}/select", authHandler.HandleSelectOrg)
		// An invite link opened while signed in with the invited address.
		r.With(authLimiter.Middleware).Post("/api/auth/invites/{token}/join", authHandler.HandleJoinInvite)
		r.Post("/api/auth/orgs/{tenantID}/test/select", authHandler.HandleSelectTestOrg)
		// The shared read-only demo organization: any
		// signed-in user may enter it and leave it again.
		r.With(authLimiter.Middleware).Post("/api/auth/demo/enter", authHandler.HandleEnterDemo)
		r.Post("/api/auth/demo/leave", authHandler.HandleLeaveDemo)
		r.Post("/api/auth/impersonation/exit", authHandler.HandleExitImpersonation)
		// Self-serve org signup: an identity with no org creates one
		// (pending operator approval) and becomes its owner.
		r.With(authLimiter.Middleware).Post("/api/auth/orgs", authHandler.HandleCreateOrg)
		// A person whose email domain already has an org asks its owners and
		// admins to invite them.
		r.With(authLimiter.Middleware).Post("/api/auth/join-request", joinRequests.HandleRequest)
		// The portal's sign-in page: any signed-in person joins the portal
		// of their email domain's org, or asks for access while it is off.
		r.With(auth.PortalHostOnly, authLimiter.Middleware).Post("/api/auth/portal/join", authHandler.HandleJoinPortal)
		r.With(auth.PortalHostOnly, authLimiter.Middleware).Post("/api/auth/portal/request", joinRequests.HandlePortalRequest)
		// Any signed-in person: the region where their email domain has its
		// organization, when it is not this one.
		r.With(authLimiter.Middleware).Get("/api/auth/other-region", authHandler.HandleOtherRegion)
		// On a server we host and share, an owner or admin of the new org
		// starts its trial (the handler checks the role).
		r.With(authLimiter.Middleware).Post("/api/auth/start-trial", authHandler.HandleStartSignupTrial)

		// This server's Store connection: platform admins, or an org
		// owner when no platform admins are configured. The report preview
		// shows a platform admin every organization; an owner sees only their
		// own organization and its installed integrations, with the server's
		// counts and totals.
		if deps.AppStore != nil {
			h := appstore.NewHandler(deps.AppStore, deps.Queries, deps.DB.(*pgxpool.Pool), authHandler.IsPlatformAdmin)
			r.Route("/api/platform/app-store", func(r chi.Router) {
				r.Use(authHandler.RequireInstanceAdmin)
				r.Get("/", h.HandleStatus)
				r.Get("/report", h.HandleReport)
				r.Post("/connect", h.HandleConnect)
				r.Post("/sync", h.HandleSync)
				r.Get("/callback", h.HandleCallback)
				r.Delete("/", h.HandleDisconnect)
			})
		}

		// Platform operator surface: list every org and drive its
		// lifecycle (approve/reject signups, disable/enable existing orgs).
		// Gated by PLATFORM_ADMIN_EMAILS on top of a valid identity.
		r.Group(func(r chi.Router) {
			r.Use(authHandler.RequirePlatformAdmin)
			r.Get("/api/platform/orgs", authHandler.HandleListPlatformOrgs)
			// Provision an org for a customer + seat its owner via an
			// owner-role invite.
			r.Post("/api/platform/orgs", authHandler.HandlePlatformCreateOrg)
			r.Post("/api/platform/orgs/{tenantID}/status", authHandler.HandleSetOrgStatus)
			// Delete a disabled or rejected customer org, in the background.
			r.Delete("/api/platform/orgs/{tenantID}", authHandler.HandlePlatformDeleteOrg)
			// Operator impersonation: enter an org to inspect/support it.
			r.Post("/api/platform/orgs/{tenantID}/login", authHandler.HandleLoginAsOrg)
			// Or sign in as one of its members, with that member's access.
			r.Get("/api/platform/orgs/{tenantID}/members", authHandler.HandlePlatformOrgMembers)
			r.Post("/api/platform/orgs/{tenantID}/users/{userID}/login", authHandler.HandleLoginAsUser)
			// Turn off two-step sign-in of one of its members who lost their
			// codes, whatever other orgs they are in.
			r.Post("/api/platform/orgs/{tenantID}/users/{userID}/two-step/reset", authHandler.HandlePlatformResetTwoStep)
			// The support team's view of Reported issues: every org's
			// issues, in the tracker's pages. Platform admins only, on a
			// server that offers it; the tracker decides who gets it.
			r.Post("/api/platform/issues/embed-pass", tracker.NewHandler(trackerSvc).HandleTeamEmbedPass)

			// The cross-org LLM call feed over persisted objects.
			// Platform-owner only: it shows every org's segment text and must
			// never be reachable by a tenant admin. A dev server mounts it in
			// the member group instead (see openLLMFeed), so the path is
			// mounted exactly once.
			if deps.LLMDebugReader != nil && !openLLMFeed(deps) {
				r.Get("/api/debug/llm/calls",
					llmdebug.NewHandler(deps.LLMDebugReader).WithStats(deps.LLMDebugStats).HandleList)
			}
		})
	})

	// OAuth 2.1 authorization server: lets Claude/ChatGPT
	// connect to /mcp on a user's behalf. Discovery + authorize + token are
	// PUBLIC by design — the whole point is that clients arrive uncredentialed;
	// each handler enforces exactly what it needs.
	oauthSrv := oauthserver.NewServer(deps.Queries, deps.JWTSecret, deps.BaseURL)
	r.Get("/.well-known/oauth-authorization-server", oauthSrv.HandleAuthServerMetadata)
	r.Get("/.well-known/oauth-protected-resource", oauthSrv.HandleProtectedResourceMetadata)
	r.Get("/.well-known/oauth-protected-resource/mcp", oauthSrv.HandleProtectedResourceMetadata)
	r.Get("/.well-known/openai-apps-challenge", openAIAppsChallenge(deps.OpenAIAppsChallenge))
	r.Get("/.well-known/microsoft-identity-association.json", microsoftIdentityAssociation(deps.MicrosoftClientID))
	// Per-IP rate limit, same as every other public sign-in route: /register
	// writes a client row per call and /authorize triggers an outbound CIMD
	// fetch, so anonymous floods need a ceiling.
	r.With(authLimiter.Middleware).Get("/oauth/authorize", oauthSrv.HandleAuthorize)
	r.With(authLimiter.Middleware).Post("/oauth/authorize", oauthSrv.HandleAuthorize)
	r.With(authLimiter.Middleware).Post("/oauth/token", oauthSrv.HandleToken)
	r.With(authLimiter.Middleware).Post("/oauth/register", oauthSrv.HandleRegister)

	// Shared by the authenticated group below and the explicit /mcp chain.
	// A vendor org's member works their client's job in the editor while they
	// hold a task of it (vendorwork.NewGrant).
	authMW := auth.Middleware(deps.JWTSecret, userExists, tenantActive, auth.NewPATResolver(deps.Queries), oauthserver.NewResolver(deps.Queries),
		auth.WithVendorWork(vendorwork.NewGrant(deps.Queries)), auth.WithSessionRecheck(deps.SessionRecheck))
	// An organization gets in, by the app, /api/v1 or /mcp, only once an
	// owner or admin accepted the Store Terms; on a shared server, also only
	// once it ticked the hosted papers. This also keeps an organization that
	// has not accepted from saving a key for a pre-installed integration or
	// installing from the Store.
	storeTerms := storeterms.New(deps.Queries, deps.DB.(*pgxpool.Pool), deps.StoreTermsHold)
	if deps.AppStore != nil {
		storeTerms.SetPapers(deps.AppStore)
	}
	storeURL := deps.AppStore.URL()
	if storeURL == "" {
		storeURL = config.DefaultAppStoreURL
	}
	storeTerms.SetTermsURL(storeterms.TermsURL(storeURL))
	authHandler.SetStoreTermsPaper(storeTerms.Paper)

	// The user help and the API guides — public. A signed-in caller gets the
	// pages for their role; an anonymous one (anyone, and every visitor on the
	// docs and developer hosts) gets the pages every role may read. Global
	// product content, not tenant data: no tenant scoping.
	mountDocs(r, deps.Docs, deps.APIDocs, deps.APISpec, auth.Optional(authMW), attachIdentity(deps))

	// MCP server. Constructed up here because /mcp mounts outside
	// the authenticated group (see below) while the built-in chat inside the
	// group shares the same instance.
	mcpBackend := mcppkg.WithInsightDeps(
		mcppkg.NewDirectBackendWithPool(deps.Queries, deps.DB.(*pgxpool.Pool), deps.Docs, catalog, mtLanguages, deps.Storage),
		mcppkg.InsightDeps{AnalysisEnqueuer: deps.Enqueuer, Invites: inviteSvc})
	mcppkg.WireTracker(mcpBackend, trackerSvc)
	mcppkg.WireOperators(mcpBackend, deps.PlatformAdminEmails)
	mcppkg.WireTrialCredit(mcpBackend, deps.TrialCredit)
	// The LLM call log tools search the same log /debug/llm reads.
	llmLog := llmLogOf(deps)
	mcppkg.WireLLMLog(mcpBackend, llmLog)
	// The same log, filtered to the caller's org, backs the AI and MT "Logs" tabs.
	llmLogSvc := llmlog.New(deps.Queries, llmLog)
	mcpServer, mcpErr := mcppkg.NewServer(mcppkg.Deps{
		Backend:    mcpBackend,
		Audit:      deps.Queries,
		Version:    os.Getenv("VERSION"),
		ConfirmKey: mcppkg.DeriveConfirmKey([]byte(deps.JWTSecret)),
		// Lets a read-scoped Claude/ChatGPT grant re-authorize for write.
		StepUpChallenge: oauthSrv.WriteScopeChallenge(),
		IssueReports:    trackerSvc.Configured(),
		LLMLog:          llmLog != nil,
		// A vendor org's member works the client's job from their AI tool
		// on the editor's grant.
		VendorGrant: vendorwork.TargetGrant(deps.Queries),
		Prebuild:    deps.PrebuildMCP,
	})
	if mcpErr != nil {
		logging.Error(context.Background(), mcpErr, "MCP endpoint disabled", "mcp-disabled")
	}

	// /mcp gets an EXPLICIT chain (outside the group) so the 401s that
	// auth.Middleware writes carry the RFC 9728 WWW-Authenticate pointer —
	// that header on a 401 is how Claude/ChatGPT discover the authorization
	// server. Order: wwwAuth ⟶ auth ⟶ per-token rate limit ⟶ listen guard ⟶
	// cancel on drain ⟶ MCP handler. A client's subscriptions/listen request
	// stays open until its context ends, so shutdown cancels it and the client
	// reconnects to a live replica; the guard refuses the listen forms the SDK
	// never lets end. Tool calls keep their context, so they still answer
	// while the server drains.
	if mcpErr == nil {
		r.With(oauthSrv.WWWAuthenticate401, authMW, storeTerms.Gate, mcppkg.NewTokenRateLimiter().Middleware,
			mcppkg.GuardListen, httputil.CancelOnDrain(deps.Draining, mcppkg.IsListenRequest)).
			Handle("/mcp", mcpServer.Handler())
	}

	// All other API routes require a selected org (tenant-scoped token).
	//
	// Three credential types reach this group: the
	// browser's HS256 JWT (cookie or Bearer), personal access tokens, and OAuth
	// access tokens (which the middleware confines to /mcp). The paths are
	// mutually exclusive — see auth.Middleware.
	r.Group(func(r chi.Router) {
		r.Use(authMW)
		r.Use(attachIdentity(deps)) // identity into the logging.Scope
		r.Use(deps.FeatureUse.Middleware)
		r.Use(storeTerms.Gate)
		// The Store Terms: every member reads the state (the held page says
		// who may accept); an owner or admin accepts.
		// "Start trial" starts a trial staff gave in the Store, once the
		// organization accepted.
		var startTrial storeterms.TrialStarter
		if deps.AppStore != nil {
			startTrial = deps.AppStore.StartWaitingTrial
		}
		storeTermsHandler := storeterms.NewHandler(storeTerms, startTrial)
		r.Get("/api/store-terms", storeTermsHandler.HandleStatus)
		r.With(auth.RequireRole("owner", "admin")).Post("/api/store-terms/accept", storeTermsHandler.HandleAccept)
		r.With(auth.RequireRole("owner", "admin")).Post("/api/store-terms/start-trial", storeTermsHandler.HandleStartTrial)
		if deps.AppStore != nil {
			featureUse := appstore.NewHandler(deps.AppStore, deps.Queries, deps.DB.(*pgxpool.Pool), authHandler.IsPlatformAdmin)
			r.With(auth.RequireRole("owner", "admin")).Get("/api/app-store/feature-use", featureUse.HandleFeatureUse)
			r.With(auth.RequireRole("owner", "admin")).Put("/api/app-store/feature-use", featureUse.HandleSetFeatureUse)
		}
		// Dev-only role switcher (404s in prod). Not vendor-blocked — a vendor
		// must be able to switch back out. See RoleSwitcher in the header.
		r.Post("/api/auth/dev-role", authHandler.HandleDevSetRole)

		// Single-segment spell check — backs the live underlines in the editor.
		// Any authenticated member; the text comes from the segment they're
		// already editing.
		r.Post("/api/spellcheck", spellcheckHandler.HandleCheck)

		// The About page: version, host and connections. Any member.
		r.Get("/api/about", about.NewHandler(about.Instance{
			Version: deps.Revision, ReleaseVersion: deps.ReleaseVersion, HostName: deps.HostName, HostURL: deps.HostURL,
		}, deps.AppStore, deps.Tracker).HandleGet)

		// Invites — managers (owner/admin/PM). The invite service decides which
		// invites each may touch: nobody handles a role above their own, and PMs
		// handle only linguist (vendor) invites.
		r.Route("/api/invites", func(r chi.Router) {
			r.Use(auth.RequireManager())
			r.Post("/", inviteHandler.HandleCreate)
			r.Get("/", inviteHandler.HandleList)
			// The Members tab's Accepted invites: paged and searched.
			r.Get("/accepted", inviteHandler.HandleListAccepted)
			r.Delete("/{inviteID}", inviteHandler.HandleDelete)
			r.Post("/{inviteID}/resend", inviteHandler.HandleResend)
		})
		// Managers (owner/admin/PM) may LIST members — the assignee pickers
		// (Assign job, workflow-step default assignee) need it. Role changes /
		// (de)activation stay owner/admin.
		r.With(auth.RequireManager()).Get("/api/members", authHandler.HandleListMembers)
		// The org's own LLM calls (AI and MT "Logs" tabs): managers and up, like
		// the AI and MT pages. Mounted only when the server keeps a log.
		if llmLogSvc.Enabled() {
			h := llmlog.NewHandler(llmLogSvc)
			r.With(auth.RequireManager()).Get("/api/llm-calls", h.HandleList)
			r.With(auth.RequireManager()).Get("/api/llm-calls/{callID}", h.HandleGet)
		}
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireRole("owner", "admin"))
			// The Members tab's Vendors list: the client's own vendor orgs.
			r.Get("/api/vendor-orgs", authHandler.HandleListVendorOrgs)
			// The Team list's join requests: list, and dismiss one.
			r.Get("/api/join-requests", joinRequests.HandleList)
			r.Delete("/api/join-requests/{requestID}", joinRequests.HandleDismiss)
			// The Members tab's list: paged, searched and filtered; the
			// filters offer only values with a hit.
			r.Get("/api/members/page", authHandler.HandleListMembersPage)
			r.Get("/api/members/facets", authHandler.HandleMemberFacets)
			r.Get("/api/vendor-orgs/facets", authHandler.HandleVendorOrgFacets)
			// One vendor org's page: the client's own vendor orgs only.
			r.Get("/api/vendor-orgs/{vendorID}", authHandler.HandleGetVendorOrg)
			r.Get("/api/members/{userID}", authHandler.HandleGetMember)
			// What one customer may use in the portal.
			r.Put("/api/members/{userID}/portal-rights", authHandler.HandleSetMemberPortalRights)
			r.Put("/api/members/{userID}/role", handleUpdateMemberRole(deps.Queries, deps.DB.(*pgxpool.Pool), deps.NotificationService))
			// The steps and domains a member may take (a vendor org's admins:
			// only those its client allows the vendor org).
			r.Put("/api/members/{userID}/limits", authHandler.HandleSetMemberLimits)
			// The Members tab's banner: linguists who can't take tasks.
			r.Get("/api/members/without-pairs", authHandler.HandleListLinguistsWithoutPairs)
			// Per-org removal: deletes the membership, not the account.
			r.Delete("/api/members/{userID}", authHandler.HandleRemoveMember)
			// Turning a member's access off without removing them, and on
			// again: owner/admin, for a member whose role ranks below theirs
			// (in a vendor org, its admins also act on other admins). A client
			// enables the vendor admins its vendor disabled for disuse.
			r.Post("/api/members/{userID}/enable", authHandler.HandleEnableMember)
			r.Post("/api/members/{userID}/disable", authHandler.HandleDisableMember)
			// Turning off two-step sign-in of a member who lost their codes:
			// the rank rule of disable, and only for a person in no other org.
			r.Post("/api/members/{userID}/two-step/reset", authHandler.HandleResetMemberTwoStep)
			// A vendor org's admins set the status of its members (Testing,
			// Active, On hold, Disabled, Archived); the handler refuses an
			// ordinary org and applies the disable and enable rank rules.
			r.Put("/api/members/{userID}/status", authHandler.HandleSetMemberStatus)
			r.Post("/api/vendor-orgs/{vendorID}/admins/{userID}/enable", authHandler.HandleEnableVendorAdmin)
			// What the client lets one of its vendor orgs do with AI channels.
			r.Put("/api/vendor-orgs/{vendorID}/ai-access", authHandler.HandleSetVendorAIAccess)
			// Offboarding: the client turns a vendor org off (its open tasks
			// come back) and on again; nothing is deleted.
			vendorAccess := vendoraccess.New(deps.DB.(*pgxpool.Pool), deps.Queries)
			r.Put("/api/vendor-orgs/{vendorID}/status", vendorAccess.HandleSetStatus)
			// Whether that vendor org works the client's tasks online only.
			r.Put("/api/vendor-orgs/{vendorID}/online-only", authHandler.HandleSetVendorOnlineOnly)
			// Whether that vendor org's linguists may write comments the
			// client reads.
			r.Put("/api/vendor-orgs/{vendorID}/linguist-comments", authHandler.HandleSetVendorLinguistComments)
			// The steps and domains that vendor org may take.
			r.Put("/api/vendor-orgs/{vendorID}/limits", authHandler.HandleSetVendorLimits)
		})

		// User language pairs. Managers read; replace is owner/admin.
		userpairHandler := userpair.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool))
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireManager())
			r.Get("/api/users/by-language-pair", userpairHandler.HandleListUsersForPair)
			r.Get("/api/users/{userID}/language-pairs", userpairHandler.HandleList)
		})
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireRole("owner", "admin"))
			r.Put("/api/users/{userID}/language-pairs", userpairHandler.HandleReplace)
		})

		// Customers. Managers list, create and rename customers;
		// delete is owner-only.
		customerHandler := customer.NewHandler(deps.Queries)
		r.Route("/api/customers", func(r chi.Router) {
			// Managers (owner/admin/PM) see + create + rename customers.
			r.Use(auth.RequireManager())
			r.Get("/", customerHandler.HandleList)
			r.Get("/{customerID}", customerHandler.HandleGet)
			r.Get("/{customerID}/project-count", customerHandler.HandleProjectCount)
			r.Post("/", customerHandler.HandleCreate)
			r.Patch("/{customerID}", customerHandler.HandleUpdate)
			// Delete customer is owner-only.
			r.With(auth.RequireRole("owner")).Delete("/{customerID}", customerHandler.HandleDelete)
		})

		// Project labels: tenant-defined classifiers with a fixed value set.
		// Manager surface (owner/admin/PM) — a PM fills the project form, so a
		// PM adds the label it needs. Deleting a whole label is owner-only,
		// matching customers: it disappears from every project that
		// used it. Retiring one value stays with the managers who add them.
		labelHandler := label.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool))
		r.Route("/api/labels", func(r chi.Router) {
			r.Use(auth.RequireManager())
			r.Get("/", labelHandler.HandleList)
			r.Post("/", labelHandler.HandleCreate)
			r.Post("/{labelID}/values", labelHandler.HandleCreateValue)
			r.Get("/{labelID}/values/{valueID}/project-count", labelHandler.HandleValueProjectCount)
			// Removing anything is admin-or-above. A manager shapes the
			// vocabulary by adding to it; deleting a value unsets it on every
			// project that picked it, which is past a manager's day-to-day
			// project work.
			r.With(auth.RequireRole("owner", "admin")).Delete("/{labelID}/values/{valueID}", labelHandler.HandleDeleteValue)
			r.With(auth.RequireRole("owner", "admin")).Delete("/{labelID}", labelHandler.HandleDelete)
		})

		// Step definitions + workflow libraries. Manager
		// surface end to end: reads and writes are owner/admin/project_manager.
		stepDefHandler := stepdef.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool))
		r.Route("/api/step-definitions", func(r chi.Router) {
			r.Use(auth.RequireManager())
			r.Get("/", stepDefHandler.HandleList)
			r.Post("/", stepDefHandler.HandleCreate)
			r.Get("/{stepDefinitionID}", stepDefHandler.HandleGet)
			r.Put("/{stepDefinitionID}", stepDefHandler.HandleUpdate)
			r.Delete("/{stepDefinitionID}", stepDefHandler.HandleDelete)
		})
		workflowLibHandler := workflowlib.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool))
		r.Route("/api/workflows", func(r chi.Router) {
			r.Use(auth.RequireManager())
			r.Get("/", workflowLibHandler.HandleList)
			r.Post("/", workflowLibHandler.HandleCreate)
			r.Get("/pretranslate-only", workflowLibHandler.HandleGetPretranslate)
			r.Get("/{workflowID}", workflowLibHandler.HandleGet)
			r.Put("/{workflowID}", workflowLibHandler.HandleUpdate)
			r.Delete("/{workflowID}", workflowLibHandler.HandleDelete)
		})

		// AI provider connections. Managers see connection status;
		// connecting/disconnecting (which handles API keys) is owner/admin-only.
		// Keys are verified live, then stored encrypted — never returned to JS.
		aiSetup := aisetup.NewService(deps.Queries, deps.DB.(*pgxpool.Pool), catalog, deps.TrialCredit)
		var aiHandler *ai.Handler
		if enc, err := secrets.NewEncryptor(deps.AISecretsKey); err != nil {
			logging.Error(context.Background(), err, "AI providers disabled", "ai-providers-disabled")
		} else {
			aiHandler = ai.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool), enc, ai.NewHTTPTester(), catalog).WithKeyLimits(keyLimits).
				WithEngineKeyAdded(aiSetup.SourceAdded)
			if extSvc != nil {
				aiHandler.WithExtensions(extSvc)
				// Extensions: listing is manager-level like vendors; installing,
				// renaming and removing one is owner/admin.
				// The icon is for every member: it shows wherever the provider does.
				extHandler := extension.NewHandler(extSvc).WithStoreURL(deps.AppStore.URL())
				r.Route("/api/ai/extensions", func(r chi.Router) {
					r.Get("/{extID}/icon", extHandler.HandleIcon)
					r.With(auth.RequireManager()).Get("/", extHandler.HandleList)
					r.With(auth.RequireManager()).Get("/preinstalled", extHandler.HandleListPreinstalled)
					r.With(auth.RequireRole("owner", "admin")).Post("/", extHandler.HandleUpload)
					r.With(auth.RequireRole("owner", "admin")).Post("/inspect", extHandler.HandleInspect)
					r.With(auth.RequireRole("owner", "admin")).Patch("/{extID}", extHandler.HandleUpdateDetails)
					r.With(auth.RequireRole("owner", "admin")).Delete("/{extID}", extHandler.HandleDelete)
					// Which trust levels may be installed: read like the
					// list, changed by the people who install.
					r.With(auth.RequireManager()).Get("/policy", extHandler.HandleGetPolicy)
					r.With(auth.RequireRole("owner", "admin")).Put("/policy", extHandler.HandlePutPolicy)
				})
				// The store tab: browsing is for managers, like the
				// extension list; installing is owner/admin, like an upload.
				if deps.AppStore != nil {
					storeHandler := appstore.NewStoreHandler(deps.AppStore, extSvc)
					r.Route("/api/app-store", func(r chi.Router) {
						r.With(auth.RequireManager()).Get("/catalog", storeHandler.HandleCatalog)
						r.With(auth.RequireRole("owner", "admin")).Post("/apps/{appID}/install", storeHandler.HandleInstall)
					})
				}
			}
			r.Route("/api/ai/vendors", func(r chi.Router) {
				r.Use(auth.RequireManager())
				r.Get("/", aiHandler.HandleList)
				r.With(auth.RequireRole("owner", "admin")).Post("/{provider}/tokens", aiHandler.HandleCreateToken)
				r.With(auth.RequireRole("owner", "admin")).Patch("/{provider}/tokens/{tokenID}", aiHandler.HandleUpdateToken)
				r.With(auth.RequireRole("owner", "admin")).Delete("/{provider}/tokens/{tokenID}", aiHandler.HandleDeleteToken)
				// Engines that lost their key, and the engines a key serves:
				// owner/admin, the people who add and delete keys.
				keyAttach := keyattach.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool), catalog)
				r.With(auth.RequireRole("owner", "admin")).Get("/{provider}/tokens/{tokenID}/keyless-engines", keyAttach.HandleKeyless)
				r.With(auth.RequireRole("owner", "admin")).Post("/{provider}/tokens/{tokenID}/attach", keyAttach.HandleAttach)
				r.With(auth.RequireRole("owner", "admin")).Get("/{provider}/tokens/{tokenID}/engines", keyAttach.HandleUsing)
				// A language model key's tokens per month and its monthly
				// limits: owner/admin, the people who hold the bill.
				r.With(auth.RequireRole("owner", "admin")).Get("/key-usage", aiHandler.HandleListKeyUsage)
				r.With(auth.RequireRole("owner", "admin")).Get("/{provider}/tokens/{tokenID}/usage", aiHandler.HandleGetKeyUsage)
				r.With(auth.RequireRole("owner", "admin")).Put("/{provider}/tokens/{tokenID}/limit", aiHandler.HandlePutKeyLimit)
				// Connections: the endpoint a token points at.
				// Same gating as tokens — reading is manager-level, writing is
				// owner/admin.
				r.Get("/connections", aiHandler.HandleListConnections)
				r.With(auth.RequireRole("owner", "admin")).Post("/{provider}/connections", aiHandler.HandleCreateConnection)
				r.With(auth.RequireRole("owner", "admin")).Patch("/{provider}/connections/{connectionID}", aiHandler.HandleUpdateConnection)
				r.With(auth.RequireRole("owner", "admin")).Delete("/{provider}/connections/{connectionID}", aiHandler.HandleDeleteConnection)
			})
		}

		// Personal access tokens — the credential MCP clients and
		// headless agents present. Any authenticated member may manage their own
		// tokens at their own role; the handlers enforce that managers (and only
		// managers) can list/revoke org-wide. Deliberately NOT manager-gated at
		// the route level: a linguist needs their own token to use the CAT-editor
		// tools from an agent.
		r.Route("/api/api-tokens", func(r chi.Router) {
			r.Get("/", authHandler.HandleListAPITokens)
			r.Post("/", authHandler.HandleCreateAPIToken)
			r.Delete("/{tokenID}", authHandler.HandleRevokeAPIToken)
		})

		// Connected apps: the caller's OAuth grants. The MCP
		// endpoint itself is mounted OUTSIDE this group (see the explicit
		// wwwAuth⟶auth⟶rate-limit chain above), so it isn't here.
		r.Get("/api/oauth/connections", oauthSrv.HandleListConnections)
		r.Delete("/api/oauth/connections/{familyID}", oauthSrv.HandleRevokeConnection)

		// Dashboards: shared and personal
		// dashboards of charts backed by the metrics semantic layer. The whole
		// group is manager-tier; writes and deletes are gated per dashboard in
		// the handler (see below).
		dashboardHandler := dashboard.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool))
		r.Route("/api/dashboards", func(r chi.Router) {
			r.Use(auth.RequireManager())
			// Each person's own Pinned view: references to charts they can see.
			dashboardHandler.MountPinned(r, "")
			r.Get("/", dashboardHandler.HandleList)
			r.Get("/{dashboardID}", dashboardHandler.HandleGet)
			r.Get("/charts/{chartID}/data", dashboardHandler.HandleChartData)
			r.Get("/{dashboardID}/filter-options", dashboardHandler.HandleFilterOptions)
			r.Get("/metrics-catalog", dashboardHandler.HandleMetricsCatalog)
			r.Post("/", dashboardHandler.HandleCreateDashboard)
			r.Post("/{dashboardID}/charts", dashboardHandler.HandleCreateChart)
			// Writes are NOT gated here: a shared dashboard needs owner/admin,
			// but a personal one belongs to its owner, who may be a project
			// manager. dashboard.mayWrite holds both rules in one place —
			// splitting them across router and handler is how they drift.
			r.Post("/{dashboardID}/duplicate", dashboardHandler.HandleDuplicateDashboard)
			r.Post("/charts/{chartID}/share", dashboardHandler.HandleShareChart)
			r.Delete("/charts/{chartID}/share", dashboardHandler.HandleRevokeChartShare)
			r.Put("/{dashboardID}/name", dashboardHandler.HandleRenameDashboard)
			r.Put("/charts/{chartID}/title", dashboardHandler.HandleRenameChart)
			r.Put("/charts/{chartID}", dashboardHandler.HandleUpdateChart)
			r.Put("/charts/{chartID}/filters", dashboardHandler.HandleUpdateChartControls)
			r.Post("/{dashboardID}/filters/remove", dashboardHandler.HandleRemoveDashboardFilter)
			r.Post("/charts/{chartID}/filters/remove", dashboardHandler.HandleRemoveChartFilter)
			r.Put("/{dashboardID}/filters", dashboardHandler.HandleUpdateFilters)
			r.Put("/{dashboardID}/visibility", dashboardHandler.HandleSetVisibility)
			r.Put("/charts/{chartID}/dashboard", dashboardHandler.HandleMoveChart)
			r.Post("/charts/{chartID}/copy", dashboardHandler.HandleCopyChart)
			r.Put("/{dashboardID}/chart-order", dashboardHandler.HandleReorderCharts)
			r.Put("/order", dashboardHandler.HandleReorderDashboards)
			r.Get("/shared-count", dashboardHandler.HandleSharedCount)
			r.Post("/reset-defaults", dashboardHandler.HandleResetDefaults)
			r.Delete("/{dashboardID}", dashboardHandler.HandleDeleteDashboard)
			r.Delete("/charts/{chartID}", dashboardHandler.HandleDeleteChart)
		})

		// Chart share links. Deliberately OUTSIDE the
		// manager-tier group above: the token IS the authorization, so a
		// linguist who was sent one may open that chart even though they cannot
		// browse dashboards. Still inside the authed group — a share link is for
		// signed-in colleagues, not the public — and the query is tenant-scoped,
		// so a leaked link shows another organisation nothing.
		r.Get("/api/shared/charts/{token}", dashboardHandler.HandleGetSharedChart)
		r.Get("/api/shared/charts/{token}/data", dashboardHandler.HandleSharedChartData)

		// Built-in chat: agent loop over the tenant's Claude key with
		// tools served by the SAME MCP server over an in-process transport —
		// one tool surface for Desktop and chat. Requires both the MCP server
		// and a working secrets key; degrades to route-off like MCP itself.
		if mcpErr != nil {
			logging.Warn(context.Background(), nil, "built-in chat disabled: MCP server unavailable", "chat-disabled-no-mcp")
		} else if chatEnc, err := secrets.NewEncryptor(deps.AISecretsKey); err != nil {
			logging.Error(context.Background(), err, "built-in chat disabled", "chat-disabled")
		} else {
			chatHandler := chat.NewHandler(deps.Queries, chatEnc, mcpServer, deps.Draining, catalog)
			chatHandler.SetKeyLimits(keyLimits)
			chatHandler.SetStorage(deps.Storage)
			chatHandler.SetPlayground(deps.DemoOrg)
			chatHandler.SetTracker(trackerSvc)
			chatHandler.SetTrialCredit(deps.TrialCredit)
			if deps.ChatLLM != nil {
				chatHandler.SetLLMFactory(deps.ChatLLM)
			}
			if aiHandler != nil {
				aiHandler.WithAssistantCheck(chatHandler.CheckKey)
			}
			r.Route("/api/chat", func(r chi.Router) {
				r.Post("/", chatHandler.HandleSend)
				// Runs one guarded tool call the user approved on a confirm card.
				r.Post("/confirm", chatHandler.HandleConfirm)
				// The user sent the assistant's issue report from the form; the
				// conversation records it (any member, their own conversation).
				r.Post("/issue-reported", chatHandler.HandleIssueReported)
				// A file attached in the panel, for the import tools (any member).
				r.Post("/uploads", chatHandler.HandleUpload)
				// The caller's own upload, when it is an image: a screenshot the
				// report form shows and attaches (any member, their own uploads).
				r.Get("/uploads/{uploadID}", chatHandler.HandleUploadImage)
				// Playbooks for the caller's role; saved tours run without the model.
				r.Get("/playbooks", chatHandler.HandleListPlaybooks)
				// Tour cards read aloud on the org's OpenAI key (any member).
				r.Get("/speech", chatHandler.HandleSpeechStatus)
				r.Post("/speech", chatHandler.HandleSpeech)
				r.Get("/models", chatHandler.HandleListModels)
				// Whether the assistant has a key or the trial AI credit to run on (any member).
				r.Get("/ready", chatHandler.HandleReady)
				// Prompt-card suggestions read dashboard definitions — manager data.
				r.With(auth.RequireManager()).Get("/suggest-chart", chatHandler.HandleSuggestChart)
				r.Get("/conversations", chatHandler.HandleListConversations)
				r.Get("/conversations/{id}/messages", chatHandler.HandleGetMessages)
				r.Delete("/conversations/{id}", chatHandler.HandleDeleteConversation)
			})
		}

		// Owner-only: close the organization; its data is deleted in the background.
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireRole("owner"))
			r.Delete("/api/tenants/current", authHandler.HandleDeleteTenant)
		})

		projectHandler := project.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool))
		// Task notices (a vendor told of the tasks it received) go out on a
		// detached goroutine, like the workflow's.
		var taskNotify workflow.OnEventFunc
		if deps.NotificationService != nil {
			taskNotify = workflow.AsyncNotifier(deps.NotificationService.Send)
		}
		projectHandler.SetNotifier(taskNotify)
		// A workflow edit that appends a hybrid/ai step to a
		// job whose steps had all finished starts it — run its QE+APE then.
		if aiEnq, ok := deps.Enqueuer.(workflow.AIStepEnqueuer); ok {
			projectHandler.SetAIStepEnqueuer(aiEnq)
		}
		// A deleted project is purged on the worker; without a queue, in the request.
		if q, ok := deps.Enqueuer.(projectdelete.TaskEnqueuer); ok {
			projectHandler.SetDeleteQueue(q)
		}
		if s, ok := deps.Storage.(projectdelete.ObjectStore); ok {
			projectHandler.SetFileStore(s)
		}
		projectEventsHandler := projectevents.NewHandler(deps.Queries)
		segmentHandler := segment.NewHandler(deps.Queries)
		pipelineSvc := pipeline.NewService(deps.Queries, pipeline.NewPgxTxRunner(deps.DB.(*pgxpool.Pool)), deps.Storage).
			SetTMSearch(deps.tmFinder(), deps.tmWaiter()).
			SetQAFindings(qa.NewService(deps.Queries)).
			SetFeatureUse(deps.FeatureUse)
		// The runs a request does itself (Apply MT, Re-run AI step) count
		// against the plan's allowance of words a day like the worker's.
		if deps.AppStore != nil {
			pipelineSvc.SetAllowance(deps.AppStore)
		}
		// AI-as-MT: let the pipeline resolve AI engines of type 'mt'
		// into live provider calls. Without a valid secrets key, AI engines
		// simply can't be used as MT (PhaseSkipNoProvider); classic MT is
		// unaffected.
		// Shared with the worker's wiring in cmd/server/main.go — see
		// Service.ConfigureAI for why this is one function and not two copies.
		// Paired with the "[worker]" line in cmd/server/main.go: together they
		// say whether capture is wired on the synchronous path, the automatic
		// one, or both.
		logging.Info(context.Background(), "pipeline LLM debug capture", "pipeline-llm-debug-capture", logging.Label("enabled", strconv.FormatBool(deps.LLMDebugRecorder != nil)))
		aiEngines := deps.AIEngines
		if aiEngines == nil && extSvc != nil {
			aiEngines = extSvc
		}
		if _, err := pipelineSvc.ConfigureAI(deps.AISecretsKey, aiEngines, catalog, keyLimits, deps.TrialCredit); err != nil {
			logging.Error(context.Background(), err, "AI-as-MT disabled", "ai-as-mt-disabled")
		}
		if extSvc != nil {
			pipelineSvc.SetExtensions(extSvc)
		}
		pipelineSvc.SetMTIntegrations(mtIntegrations)
		// Signs and verifies the provenance of Resources-panel suggestions:
		// the TM-match and MT-preview endpoints sign, the draft save verifies.
		suggestions := suggestion.NewSigner([]byte(deps.JWTSecret))
		translationHandler := translation.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool), pipelineSvc, qa.NewService(deps.Queries))
		translationHandler.SetSuggestionSigner(suggestions)
		holdHandler := hold.NewHandler(hold.NewService(deps.Queries, deps.DB.(*pgxpool.Pool)))
		pipelineHandler := pipeline.NewHandler(deps.Queries, pipelineSvc)
		// An upload whose tasks enter a vendor's queue tells the vendor.
		fileHandler := file.NewWiredHandler(deps.Queries, deps.DB.(*pgxpool.Pool), deps.Storage, deps.Enqueuer, taskNotify)
		// A new file must fit in the storage of the plan. Without a Store
		// connection nothing is limited.
		var planLimits planlimit.Checker
		if deps.AppStore != nil {
			planLimits = deps.AppStore
		}
		fileHandler.SetPlanLimits(planLimits)
		// Publishing a draft turns its uploads into jobs.
		projectHandler.SetFileMaterializer(fileHandler)
		// Background batches of files: the assistant's uploads and the files of
		// a MadCap Flare project. Without a long-task queue (tests) a batch runs
		// before its request returns.
		var attachQueue attachbatch.TaskEnqueuer
		if q, ok := deps.Enqueuer.(attachbatch.TaskEnqueuer); ok {
			attachQueue = q
		}
		attachBatches := attachbatch.New(deps.DB.(*pgxpool.Pool), fileHandler, deps.Storage, attachQueue)
		flareSvc := flarepkg.New(deps.DB.(*pgxpool.Pool), deps.Storage, attachBatches, pipelineSvc)
		flareSvc.SetPlanLimits(planLimits)
		flareHandler := flarepkg.NewHandler(flareSvc)

		// Content connectors: a connection holds an access token, so creating,
		// editing and removing one is owner/admin; managers read connections,
		// their items and history, and press Sync now.
		if extSvc != nil {
			var cmsQueue cms.TaskEnqueuer
			if q, ok := deps.Enqueuer.(cms.TaskEnqueuer); ok {
				cmsQueue = q
			}
			cmsHandler := cms.NewHandler(cms.New(cms.Deps{
				Queries: deps.Queries, Pool: deps.DB.(*pgxpool.Pool), Encryptor: extEnc, Extensions: extSvc,
				Files: fileHandler, Limits: planLimits, Export: pipelineSvc, Queue: cmsQueue, BaseURL: deps.BaseURL,
				SignInClients: deps.IntegrationSignInClients, Relay: oauthRelay,
			}))
			r.Route("/api/integrations", func(r chi.Router) {
				r.Use(auth.RequireManager())
				r.Get("/connectors", cmsHandler.HandleConnectors)
				r.Get("/connections", cmsHandler.HandleList)
				r.Get("/connections/{connectionID}", cmsHandler.HandleGet)
				r.Get("/connections/{connectionID}/items", cmsHandler.HandleItems)
				r.Get("/connections/{connectionID}/runs", cmsHandler.HandleRuns)
				r.Post("/connections/{connectionID}/sync", cmsHandler.HandleSync)
				r.With(auth.RequireRole("owner", "admin")).Post("/connections", cmsHandler.HandleCreate)
				r.With(auth.RequireRole("owner", "admin")).Patch("/connections/{connectionID}", cmsHandler.HandleUpdate)
				r.With(auth.RequireRole("owner", "admin")).Delete("/connections/{connectionID}", cmsHandler.HandleDelete)
				r.With(auth.RequireRole("owner", "admin")).Post("/sign-in", cmsHandler.HandleSignInStart)
				r.With(auth.RequireRole("owner", "admin")).Post("/sign-in/finish", cmsHandler.HandleSignInFinish)
			})
		}

		r.Route("/api/projects", func(r chi.Router) {
			// A customer reads their own portal requests as projects: the list,
			// one project and its download (customerAllowed opens just these).
			r.With(auth.RequireManagerOrCustomer(deps.Queries)).Get("/", projectHandler.HandleList)
			r.With(auth.RequireManagerOrCustomer(deps.Queries)).Get("/{projectID}", projectHandler.HandleGet)
			// Batch download → one ZIP. Single-item
			// downloads deliberately go through the job/file routes below so
			// linguists can reach them from the CAT editor.
			r.With(auth.RequireManagerOrCustomer(deps.Queries)).Post("/{projectID}/download", pipelineHandler.HandleProjectDownload)
			// The History and Settings tabs; a customer reads them on their own
			// request, read-only, the history without emails or error text.
			r.With(auth.RequireManagerOrCustomer(deps.Queries)).Get("/{projectID}/settings", projectHandler.HandleGetSettings)
			r.With(auth.RequireManagerOrCustomer(deps.Queries)).Get("/{projectID}/events", projectEventsHandler.HandleList)

			// Linguists never reach the project-management surface — they work
			// only through /api/tasks + the job/file groups. Managers
			// (owner/admin/PM) get everything here EXCEPT delete.
			r.Group(func(r chi.Router) {
				r.Use(auth.RequireManager())
				r.Post("/", projectHandler.HandleCreate)
				// Static segment — registered before /{projectID} so the intent is
				// obvious at a glance (chi's trie prefers static over param either
				// way; same shape as /api/tms/concordance).
				r.Get("/creators", projectHandler.HandleListCreators)
				// The New Project wizard's autosave + its "Create project" click.
				// Manager-level like POST /.
				r.Put("/{projectID}/draft", projectHandler.HandleSaveDraft)
				r.Post("/{projectID}/publish", projectHandler.HandlePublish)
				// Archive and unarchive stay open on an archived project, and so does
				// delete: owner/admin only (PM cannot delete), except a draft, which the
				// manager filling the wizard in may throw away with Discard. The route
				// group is manager; the rest of the delete gate is in the handler, the
				// same shape as deleting a file from a draft.
				r.Post("/{projectID}/archive", projectHandler.HandleArchive)
				r.Post("/{projectID}/unarchive", projectHandler.HandleUnarchive)
				r.Delete("/{projectID}", projectHandler.HandleDelete)
				// Trash: the deleted projects an owner or admin may still restore, or
				// delete for good at once.
				r.With(auth.RequireRole("owner", "admin")).Get("/trash", projectHandler.HandleListTrash)
				r.With(auth.RequireRole("owner", "admin")).Post("/{projectID}/restore", projectHandler.HandleRestore)
				r.With(auth.RequireRole("owner", "admin")).Delete("/trash/{projectID}", projectHandler.HandleDeleteForever)

				// Every other write to a project is refused while it is archived.
				r.Group(func(r chi.Router) {
					r.Use(projectarchive.RefuseWrites(deps.Queries, projectarchive.ByProject("projectID")))
					// Manager-level: rename/status/customer, project config, clear.
					r.Patch("/{projectID}", projectHandler.HandleUpdateMetadata)
					r.Patch("/{projectID}/settings", projectHandler.HandleUpdateSettings)
					r.Put("/{projectID}/tms", projectHandler.HandleSetTMAssignments)
					r.Put("/{projectID}/terminology", projectHandler.HandleSetTermAssignments)
					r.Put("/{projectID}/workflow-steps", projectHandler.HandleSetWorkflowSteps)
					r.Post("/{projectID}/workflow-steps/preview", projectHandler.HandlePreviewWorkflowSteps)
					// Label picks live on their own routes rather than inside the
					// project payload: the project list would otherwise pay for a
					// join per row to render a page that does not show them.
					r.Get("/{projectID}/labels", labelHandler.HandleListProjectLabels)
					r.Put("/{projectID}/labels", labelHandler.HandleSetProjectLabels)
					r.Post("/{projectID}/workflow/apply", projectHandler.HandleApplyWorkflow)
					r.Post("/{projectID}/workflow/save-as", projectHandler.HandleSaveWorkflowAs)
					r.Post("/{projectID}/workflow/detach", projectHandler.HandleDetachWorkflow)
					// Templates are create-time-only (pass template_id to POST
					// /api/projects); a template is made from the New project form
					// (POST /api/templates carries the same setup payload).
					// TM profile link: link via PATCH /settings (tm_profile_id); these are
					// the other two directions.
					r.Post("/{projectID}/tms/detach", projectHandler.HandleDetachTMProfile)
					r.Post("/{projectID}/save-tm-profile", projectHandler.HandleSaveTMProfile)
					r.Post("/{projectID}/clear-translations", projectHandler.HandleClearTranslations)

					// Per-project spell check dictionary — the persistence behind
					// "Ignore all". Inherits this group's RequireManager, so adding a
					// word is owner/admin/PM; removing one re-opens findings for the
					// whole project, so it's owner/admin only.
					r.Route("/{projectID}/spellcheck-dictionary", func(r chi.Router) {
						r.Get("/", spellcheckHandler.HandleListDictionary)
						r.Post("/", spellcheckHandler.HandleAddDictionaryWord)
						r.With(auth.RequireRole("owner", "admin")).
							Delete("/{wordID}", spellcheckHandler.HandleDeleteDictionaryWord)
					})

					r.Route("/{projectID}/files", func(r chi.Router) {
						r.Get("/", fileHandler.HandleList)
						r.Post("/", fileHandler.HandleUpload)
						// What the upload asks about a file: the column layout of an
						// Excel workbook without language codes, and where a generic
						// XML file stores its character limit. Read before the
						// upload, changed after while the project is a draft.
						r.Post("/inspect", fileHandler.HandleInspect)
						r.Get("/{fileID}/xlsx-layout", fileHandler.HandleGetXLSXLayout)
						r.Put("/{fileID}/xlsx-layout", fileHandler.HandleSetXLSXLayout)
						r.Get("/{fileID}/xml-limit", fileHandler.HandleGetXMLLimit)
						r.Put("/{fileID}/xml-limit", fileHandler.HandleSetXMLLimit)
						r.Get("/{fileID}", fileHandler.HandleGet)
						r.Patch("/{fileID}", fileHandler.HandleRename)
						// Owner/admin, plus any manager while the project is a draft —
						// the handler checks the project.
						r.Delete("/{fileID}", fileHandler.HandleDelete)
					})
					// A MadCap Flare project as one zip: upload, import its files,
					// download it translated per language. Manager, as this group;
					// the download is a read, so it stays open on an archived project.
					r.Route("/{projectID}/flare-packages", func(r chi.Router) {
						r.Get("/", flareHandler.HandleList)
						r.Post("/", flareHandler.HandleUpload)
						r.Post("/{packageID}/import", flareHandler.HandleImport)
						r.Post("/{packageID}/retry", flareHandler.HandleRetry)
						r.Get("/{packageID}/download", flareHandler.HandleDownload)
					})
				})
			})
		})

		tmHandler := translationmemory.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool))
		tmHandler.SetSuggestionSigner(suggestions)
		tmHandler.SetCandidateFinder(deps.tmFinder())
		if deps.TMIndex != nil {
			tmHandler.SetIndexCatchUp(deps.TMIndex)
		}
		r.Get("/api/tms/concordance", tmHandler.HandleConcordanceSearch)
		// /api/jobs/{jobID}/tm-matches is mounted inside the RequireJobOwnership
		// route group below — see r.Route("/api/jobs/{jobID}", ...).
		r.Route("/api/tms", func(r chi.Router) {
			// Concordance (/api/tms/concordance) is registered separately above
			// and stays open to vendors as translator tooling; TM management does not.
			r.Use(auth.RequireManager())
			r.Get("/", tmHandler.HandleListCollections)
			r.Post("/", tmHandler.HandleCreateCollection)

			// All {tmID} routes verify TM belongs to current tenant
			r.Route("/{tmID}", func(r chi.Router) {
				r.Use(auth.RequireTMOwnership(deps.Queries))
				r.Get("/", tmHandler.HandleGetCollection)
				r.Patch("/", tmHandler.HandleRenameCollection)
				r.Get("/entries", tmHandler.HandleListEntries)
				r.Get("/entries/{entryID}/history", tmHandler.HandleListEntryHistory)
				r.Get("/language-pairs", tmHandler.HandleListLanguagePairs)
				r.Get("/editors", tmHandler.HandleListEditors)
				r.Post("/import", tmHandler.HandleImportTMX)
				r.Post("/import/preview", tmHandler.HandlePreviewXLIFFImport)
				r.Post("/import/sheet/preview", tmHandler.HandlePreviewSheetImport)
				r.Get("/imports", tmHandler.HandleListImports)
				r.Get("/imports/{importID}/report", tmHandler.HandleDownloadImportReport)
				r.Get("/conflicts", tmHandler.HandleListConflicts)
				r.Get("/conflicts/export", tmHandler.HandleExportConflicts)
				r.Post("/conflicts/resolve", tmHandler.HandleResolveConflicts)
				r.Get("/export", tmHandler.HandleExportTMX)
				// Manager-level TM content edits (import, find-replace and edit
				// are PM-allowed). Inherit the parent RequireManager.
				r.Delete("/entries/{entryID}", tmHandler.HandleDeleteEntry)
				r.Patch("/entries/{entryID}", tmHandler.HandleUpdateEntry)
				r.Post("/find-replace", tmHandler.HandleTMFindReplace)
				// Delete the whole TM collection is owner/admin only (PM cannot).
				r.With(auth.RequireRole("owner", "admin")).Delete("/", tmHandler.HandleDeleteCollection)
			})
		})

		// TM profiles: a reusable bundle of TMs + match scoring that projects and
		// templates link to live. Managers manage them like TMs; deleting one is
		// owner/admin only, and refused while any project or template follows it.
		tmProfileHandler := tmprofile.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool))
		r.Route("/api/tm-profiles", func(r chi.Router) {
			r.Use(auth.RequireManager())
			r.Get("/", tmProfileHandler.HandleList)
			r.Post("/", tmProfileHandler.HandleCreate)
			r.Get("/{profileID}", tmProfileHandler.HandleGet)
			r.Patch("/{profileID}", tmProfileHandler.HandleUpdate)
			r.Put("/{profileID}/tms", tmProfileHandler.HandleSetTMAssignments)
			r.With(auth.RequireRole("owner", "admin")).Delete("/{profileID}", tmProfileHandler.HandleDelete)
		})

		// AI prompts + AI engines. Managers read; owner/admin write.
		aiPromptHandler := aiprompt.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool), catalog)
		r.Route("/api/ai/prompts", func(r chi.Router) {
			r.Use(auth.RequireManager())
			r.Get("/", aiPromptHandler.HandleList)
			// Assembles a draft prompt for display. Manager-read despite the
			// POST — it writes nothing and reads no tenant data.
			r.Post("/preview", aiPromptHandler.HandlePreview)
			r.With(auth.RequireRole("owner", "admin")).Post("/", aiPromptHandler.HandleCreate)
			r.With(auth.RequireRole("owner", "admin")).Patch("/{promptID}", aiPromptHandler.HandleUpdate)
			r.With(auth.RequireRole("owner", "admin")).Delete("/{promptID}", aiPromptHandler.HandleDelete)
		})

		aiEngineHandler := aiengine.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool), catalog).WithCredit(deps.TrialCredit)
		r.Route("/api/ai/engines", func(r chi.Router) {
			r.Use(auth.RequireManager())
			r.Get("/", aiEngineHandler.HandleList)
			r.With(auth.RequireRole("owner", "admin")).Post("/", aiEngineHandler.HandleCreate)
			r.With(auth.RequireRole("owner", "admin")).Patch("/{engineID}", aiEngineHandler.HandleUpdate)
			r.With(auth.RequireRole("owner", "admin")).Delete("/{engineID}", aiEngineHandler.HandleDelete)
		})

		// AI routers: target language → QE+APE engine maps
		// that workflow steps point at. Same posture as engines: manager-read,
		// owner/admin-write.
		aiRouterHandler := airouter.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool))
		r.Route("/api/ai/routers", func(r chi.Router) {
			r.Use(auth.RequireManager())
			r.Get("/", aiRouterHandler.HandleList)
			r.Get("/{routerID}", aiRouterHandler.HandleGet)
			r.With(auth.RequireRole("owner", "admin")).Post("/", aiRouterHandler.HandleCreate)
			r.With(auth.RequireRole("owner", "admin")).Put("/{routerID}", aiRouterHandler.HandleUpdate)
			r.With(auth.RequireRole("owner", "admin")).Delete("/{routerID}", aiRouterHandler.HandleDelete)
		})

		// Customer portal: owner, admin, project managers and customers use
		// it for their own requests and setups; owner/admin configure it (the
		// handler mounts both).
		portalSvc := portal.NewService(deps.Queries, deps.DB.(*pgxpool.Pool), mtDecryptor)
		if deps.NotificationService != nil {
			portalSvc.WithNotifier(portal.NewNotifier(deps.Queries, deps.NotificationService.Send))
		}
		portalHandler := portal.NewHandler(portalSvc, fileHandler, pipelineSvc, pipelineSvc, projectHandler, fileHandler)
		portalHandler.RegisterApp(r)
		mcppkg.WirePortal(mcpBackend, mcppkg.PortalServices{Service: portalSvc, Translator: pipelineSvc})

		// MT routers: target language → MT engine maps that settings profiles
		// point at. Same posture as MT engines: every op is manager-level.
		mtRouterHandler := mtrouter.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool), mtLanguages)
		r.Route("/api/mt-routers", func(r chi.Router) {
			r.Use(auth.RequireManager())
			r.Get("/", mtRouterHandler.HandleList)
			r.Post("/", mtRouterHandler.HandleCreate)
			r.Get("/{routerID}", mtRouterHandler.HandleGet)
			r.Put("/{routerID}", mtRouterHandler.HandleUpdate)
			r.Delete("/{routerID}", mtRouterHandler.HandleDelete)
		})

		mtEngineHandler := mtengine.NewHandler(deps.Queries, mtLanguages)
		r.Route("/api/mt-engines", func(r chi.Router) {
			// All MT-engine ops (incl. delete) are PM-allowed.
			r.Use(auth.RequireManager())
			r.Get("/{engineID}/languages", mtEngineHandler.HandleLanguages)
			// Before /{engineID} would shadow it.
			r.Get("/catalog", mtEngineHandler.HandleCatalog)
			r.Get("/", mtEngineHandler.HandleList)
			r.Post("/", mtEngineHandler.HandleCreate)
			r.Patch("/{engineID}", mtEngineHandler.HandleUpdate)
			r.Delete("/{engineID}", mtEngineHandler.HandleDelete)
		})

		templateHandler := tmpl.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool))
		r.Route("/api/templates", func(r chi.Router) {
			r.Use(auth.RequireManager())
			r.Get("/", templateHandler.HandleList)
			r.Post("/", templateHandler.HandleCreate)
			r.Get("/{templateID}", templateHandler.HandleGet)
			r.Patch("/{templateID}", templateHandler.HandleUpdate)
			// A template presets a project's labels, so it carries picks the
			// same way a project does.
			r.Get("/{templateID}/labels", labelHandler.HandleListTemplateLabels)
			r.Put("/{templateID}/labels", labelHandler.HandleSetTemplateLabels)
			r.Post("/{templateID}/duplicate", templateHandler.HandleDuplicate)
			r.Put("/{templateID}/tms", templateHandler.HandleSetTMAssignments)
			r.Post("/{templateID}/tms/detach", templateHandler.HandleDetachTMProfile)
			r.Post("/{templateID}/save-tm-profile", templateHandler.HandleSaveTMProfile)
			r.Put("/{templateID}/terminology", templateHandler.HandleSetTermAssignments)
			r.Get("/{templateID}/workflow-steps", templateHandler.HandleListSteps)
			r.Put("/{templateID}/workflow-steps", templateHandler.HandleSetSteps)
			r.Post("/{templateID}/workflow/apply", templateHandler.HandleApplyWorkflow)
			r.Post("/{templateID}/workflow/save-as", templateHandler.HandleSaveWorkflowAs)
			r.Post("/{templateID}/workflow/detach", templateHandler.HandleDetachWorkflow)
			// Template delete is PM-allowed.
			r.Delete("/{templateID}", templateHandler.HandleDelete)
		})

		termHandler := terminology.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool))
		// Term lookup is translator tooling (the CAT editor's terminology
		// sidebar) — open to vendors. Registered outside the management route
		// below so the vendor block there doesn't cut it off.
		r.Get("/api/terminology/lookup", termHandler.HandleLookup)
		r.Route("/api/terminology", func(r chi.Router) {
			r.Use(auth.RequireManager())
			r.Get("/", termHandler.HandleListBases)
			r.Post("/", termHandler.HandleCreateBase)
			r.Get("/{baseID}", termHandler.HandleGetBase)
			r.Patch("/{baseID}", termHandler.HandleUpdateBase)
			// Concept-centric CRUD (Phase 4 concept editor)
			r.Get("/{baseID}/concepts", termHandler.HandleListConcepts)
			r.Post("/{baseID}/concepts", termHandler.HandleCreateConcept)
			r.Get("/{baseID}/concepts/{conceptID}", termHandler.HandleGetConcept)
			r.Patch("/{baseID}/concepts/{conceptID}", termHandler.HandleUpdateConcept)
			r.Delete("/{baseID}/concepts/{conceptID}", termHandler.HandleDeleteConcept)
			r.Post("/{baseID}/concepts/{conceptID}/terms", termHandler.HandleAddTerm)
			r.Patch("/{baseID}/concepts/{conceptID}/terms/{termID}", termHandler.HandleUpdateTerm)
			r.Delete("/{baseID}/concepts/{conceptID}/terms/{termID}", termHandler.HandleDeleteTerm)
			r.Post("/{baseID}/import", termHandler.HandleImportCSV)
			r.Get("/{baseID}/export", termHandler.HandleExportCSV)
			r.Get("/{baseID}/languages", termHandler.HandleListBaseLanguages)
			r.Post("/{baseID}/import-tbx", termHandler.HandleImportTBX)
			r.Post("/{baseID}/import/preview", termHandler.HandlePreviewSheet)
			r.Post("/{baseID}/import/sheet", termHandler.HandleImportSheet)
			r.Get("/{baseID}/export-tbx", termHandler.HandleExportTBX)
			// Admin-only: term base deletion
			r.Group(func(r chi.Router) {
				r.Use(auth.RequireRole("owner", "admin"))
				r.Delete("/{baseID}", termHandler.HandleDeleteBase)
			})
		})

		// Comments per translation (translationID-scoped; not under /api/files).
		// Writes to one translation (its comments, its QA) are refused while
		// its project is archived.
		translationArchived := projectarchive.RefuseWrites(deps.Queries, projectarchive.ByTranslation("translationID"))
		r.Route("/api/translations/{translationID}/comments", func(r chi.Router) {
			// Vendors may only see/add comments on their assigned work.
			r.Use(auth.RequireLinguistTranslationAccess(deps.Queries))
			r.Use(translationArchived)
			r.Get("/", commentHandler.HandleList)
			r.Get("/mentionable", commentHandler.HandleMentionable)
			r.Post("/", commentHandler.HandleCreate)
			r.Delete("/{commentID}", commentHandler.HandleDelete)
			r.Post("/{commentID}/resolve", commentHandler.HandleResolve)
			r.Post("/{commentID}/reopen", commentHandler.HandleReopen)
			// A vendor's member shares their vendor's internal thread with the client.
			r.Post("/{commentID}/share", commentHandler.HandleShare)
		})

		// Jobs (the file routes below use it too)
		jobHandler := job.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool), pipelineSvc, deps.Enqueuer)
		jobHandler.SetSuggestionSigner(suggestions)
		if deps.TaskCanceller != nil {
			jobHandler.SetCanceller(deps.TaskCanceller)
		}
		if deps.NotificationService != nil {
			jobHandler.SetFailureNotifier(deps.NotificationService)
			jobHandler.SetSettledNotifier(portal.NewNotifier(deps.Queries, deps.NotificationService.Send))
		}
		// Synchronous pipeline runs are detached from their request context;
		// draining is what still cancels them on shutdown.
		jobHandler.SetDraining(deps.Draining)

		// All /api/files/{fileID}/* routes are gated by RequireFileOwnership at
		// the route-group level. Pairs with inline
		// GetFileTenant / GetSegmentTenant / GetTranslationTenant in handlers
		// (defense-in-depth, matches the RequireTMOwnership + inline-check
		// convention in the TM surface).
		r.Route("/api/files/{fileID}", func(r chi.Router) {
			r.Use(auth.RequireFileOwnership(deps.Queries))
			// Vendors may only touch files they're assigned to. No-op for every
			// other role. It passes on any job of the file, so the handlers of
			// translations, export, propagate and comment counts also require
			// the job of the language they touch.
			r.Use(auth.RequireLinguistFileAccess(deps.Queries))
			// Every write to the file is refused while its project is archived.
			r.Use(projectarchive.RefuseWrites(deps.Queries, projectarchive.ByFile("fileID")))

			r.Route("/segments", func(r chi.Router) {
				r.Get("/", segmentHandler.HandleList)
				r.Get("/{segmentID}", segmentHandler.HandleGet)
			})

			r.Route("/translations", func(r chi.Router) {
				r.Get("/", translationHandler.HandleListByFile)
				// Bulk draft save. Registered before the /{translationID}
				// patterns so chi doesn't route "batch-draft" as an id.
				r.Put("/batch-draft", translationHandler.HandleBatchDraft)
				r.Get("/{translationID}", translationHandler.HandleGet)
				r.Put("/{translationID}", translationHandler.HandleUpdateHuman)
				r.Put("/{translationID}/draft", translationHandler.HandleSaveDraft)
				// Locking approves the segment and makes it read-only, so it is a
				// manager's decision. Unlocking is open to anyone who may edit the
				// file: a translator unlocks a segment to change it.
				// Tenant isolation is enforced via the file-level middleware AND inline
				// GetTranslationInFileTenant — the role gate is the *additional* defense.
				r.With(auth.RequireManager()).Post("/{translationID}/lock", translationHandler.HandleLock)
				r.Post("/{translationID}/unlock", translationHandler.HandleUnlock)
				// Unconfirm has the confirm's gate: everyone with access to the
				// file's job.
				r.Post("/{translationID}/unconfirm", translationHandler.HandleUnconfirm)
				// Clear a segment's translation is an editor action — allowed for
				// everyone with access to the file (managers + assigned linguists).
				// File-level access is already
				// enforced by RequireFileOwnership + RequireLinguistFileAccess above.
				r.Post("/{translationID}/clear", translationHandler.HandleClear)
			})

			// Comment counts per file (batch — avoids N+1)
			r.Get("/comment-counts", commentHandler.HandleCountByFile)
			r.Post("/propagate", translationHandler.HandlePropagate)

			// XLIFF import (round-trip after external editing) — every role.
			// A linguist must hold the task of the imported language; the
			// handler checks that, since the file-level gate above passes on
			// any of the file's tasks.
			r.Post("/reimport", fileHandler.HandleReimport)
			r.Post("/reimport-xliff", fileHandler.HandleReimport)
			// Write every job of the file to the write TMs, in any step.
			r.With(auth.RequireManager()).Post("/save-to-tm", jobHandler.HandleSaveFileToTM)

			r.Get("/export", pipelineHandler.HandleExportFile)
			// The untouched upload. Mounted here, not on
			// the manager-gated project group, so linguists/vendors can pull
			// the source document from the CAT editor's Download menu.
			r.Get("/download", fileHandler.HandleDownloadSource)
		})

		// Segmentation profiles: every member reads and previews; owners, admins
		// and project managers write (RequireManager, in Routes).
		segmentationHandler := segmentationapi.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool))
		r.Route("/api/segmentation-profiles", func(r chi.Router) {
			segmentationHandler.Routes(r, auth.RequireManager())
		})

		// Filter profiles: every member reads; owners, admins and project
		// managers write (RequireManager, in Routes).
		filterProfileHandler := filterprofile.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool))
		r.Route("/api/filter-profiles", func(r chi.Router) {
			filterProfileHandler.Routes(r, auth.RequireManager())
		})

		// QA
		qaHandler := qa.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool))
		r.Route("/api/qa-profiles", func(r chi.Router) {
			r.Use(auth.RequireManager())
			r.Get("/", qaHandler.HandleListProfiles)
			r.Post("/", qaHandler.HandleCreateProfile)
			r.Get("/{profileID}", qaHandler.HandleGetProfile)
			r.Patch("/{profileID}", qaHandler.HandleUpdateProfile)
			r.Put("/{profileID}/scope", qaHandler.HandleUpdateProfileScope)
			r.Delete("/{profileID}", qaHandler.HandleDeleteProfile)
			r.Get("/{profileID}/rules", qaHandler.HandleListRules)
			r.Post("/{profileID}/rules", qaHandler.HandleUpsertRule)
			r.Put("/{profileID}/rules", qaHandler.HandleUpsertRules)
			r.Delete("/{profileID}/rules/{ruleID}", qaHandler.HandleDeleteRule)
			r.Get("/{profileID}/export", qaHandler.HandleExportProfile)
			r.Post("/import", qaHandler.HandleImportProfile)
			r.Post("/{profileID}/import", qaHandler.HandleReplaceProfileRules)
			r.Post("/{profileID}/duplicate", qaHandler.HandleDuplicateProfile)
		})
		r.With(auth.RequireLinguistTranslationAccess(deps.Queries)).
			Get("/api/translations/{translationID}/qa", qaHandler.HandleTranslationQA)
		// POST re-runs + persists QA for the single edited
		// segment — the CAT editor calls it after autosave so badges stay fresh.
		r.With(auth.RequireLinguistTranslationAccess(deps.Queries), translationArchived).
			Post("/api/translations/{translationID}/qa", qaHandler.HandleRunTranslationQA)
		// Ignore / un-ignore one finding. Editor action (linguist=Yes when
		// assigned); the flag flips on the stored row, nothing is recomputed.
		r.With(auth.RequireLinguistTranslationAccess(deps.Queries), translationArchived).
			Post("/api/translations/{translationID}/qa/{checkType}/ignore", qaHandler.HandleIgnoreQAFinding)
		r.With(auth.RequireLinguistTranslationAccess(deps.Queries), translationArchived).
			Delete("/api/translations/{translationID}/qa/{checkType}/ignore", qaHandler.HandleUnignoreQAFinding)

		// Segment history — every recorded change to one segment, newest first.
		// Read-only; same access as comments + QA (managers and owners/admins
		// anywhere, linguists on their assigned segments only).
		r.With(auth.RequireLinguistTranslationAccess(deps.Queries)).
			Get("/api/translations/{translationID}/history", translationHandler.HandleHistory)
		// How each finished workflow step left one segment. Same access as
		// history.
		r.With(auth.RequireLinguistTranslationAccess(deps.Queries)).
			Get("/api/translations/{translationID}/step-statuses", translationHandler.HandleStepStatuses)

		// Languages
		langHandler := language.NewHandler(deps.Queries)
		r.Get("/api/languages", langHandler.HandleList)

		// Jobs: jobHandler is built above, before the file routes that use it.
		// The MCP project and file tools run the same services as these routes.
		mcppkg.WireProjectOps(mcpBackend, mcppkg.ProjectOpsServices{
			Projects: projectHandler, Files: fileHandler, Jobs: jobHandler, Exports: pipelineSvc,
			AttachBatches: attachBatches,
		})
		// Tasks — jobs assigned on each job's current step, plus the step names
		// for the page's Step filter. Open to every authenticated role (this is
		// the vendor's home page). Owner/admin see every assignee's tasks,
		// everyone else only their own; the handler scopes it, and the query is
		// tenant-scoped, so it never leaks other tenants' work.
		r.Get("/api/tasks", jobHandler.HandleListMyTasks)
		r.Get("/api/tasks/steps", jobHandler.HandleListTaskSteps)
		// A vendor organization's side of its client's work: the projects with
		// its tasks, their analyses and the assignment of a task to one of its
		// members are for its admins and project managers; every member lists
		// their own tasks.
		var vendorAnalyses analysis.Enqueuer
		if deps.Enqueuer != nil {
			vendorAnalyses = deps.Enqueuer
		}
		vendorWork := vendorwork.NewHandler(deps.Queries, deps.DB.(*pgxpool.Pool), taskNotify, jobHandler.Service, vendorAnalyses)
		mcppkg.WireVendorWork(mcpBackend, vendorWork.Service)
		r.Get("/api/vendor-work/tasks", vendorWork.HandleListTasks)
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireManager())
			r.Get("/api/vendor-work/projects", vendorWork.HandleListProjects)
			r.Get("/api/vendor-work/projects/{projectID}", vendorWork.HandleGetProject)
			r.Get("/api/vendor-work/projects/{projectID}/analyses", vendorWork.HandleListAnalyses)
			r.Post("/api/vendor-work/projects/{projectID}/analyses", vendorWork.HandleCreateAnalysis)
			r.Get("/api/vendor-work/analyses/{analysisID}", vendorWork.HandleGetAnalysis)
			r.Get("/api/vendor-work/analyses/{analysisID}/export", vendorWork.HandleExportAnalysis)
			r.Delete("/api/vendor-work/analyses/{analysisID}", vendorWork.HandleDeleteAnalysis)
			r.Get("/api/vendor-work/candidates", vendorWork.HandleListCandidates)
			r.Post("/api/vendor-work/tasks/assign", vendorWork.HandleAssign)
			r.Post("/api/vendor-work/tasks/due-date", vendorWork.HandleSetDueDate)
			r.Get("/api/vendor-work/tasks/ready-count", vendorWork.HandleReadyCount)
			r.Get("/api/vendor-work/tasks/returned-count", vendorWork.HandleReturnedCount)
			r.Get("/api/vendor-work/internal-comments", vendorWork.HandleInternalComments)
			r.Post("/api/vendor-work/tasks/send-back", vendorWork.HandleSendBack)
			r.Get("/api/vendor-work/tasks/answer-count", vendorWork.HandleAnswerCount)
			r.Post("/api/vendor-work/tasks/accept", vendorWork.HandleAnswer(vendorwork.AnswerAccept))
			r.Post("/api/vendor-work/tasks/decline", vendorWork.HandleAnswer(vendorwork.AnswerDecline))
			r.Post("/api/vendor-work/tasks/propose-deadline", vendorWork.HandleAnswer(vendorwork.AnswerPropose))
		})
		// What the vendor org's admins may put on their members' steps and
		// domains, and what nobody can take.
		r.With(auth.RequireRole("owner", "admin")).Get("/api/vendor-work/limit-options", vendorWork.HandleLimitOptions)
		// analysisHandler is declared here (outer scope) because the job group
		// below also uses it (HandleJobLeverage). deps.Enqueuer satisfies
		// analysis.Enqueuer; when nil, HandleCreate inserts the row with no
		// worker dispatched (UI shows 'pending' — the honest state).
		analysisHandler := analysis.NewHandler(deps.Queries, deps.Enqueuer)
		timingHandler := timing.NewHandler(deps.Queries)

		// Project jobs-list + analysis + saved-analyses + pretranslate surface.
		// All blocked for vendors — they reach only their own jobs via
		// /api/tasks and the job group. Pre-translate makes paid MT calls; the
		// billing TODO (RequireRole for MT quota) still stands for members.
		r.With(auth.RequireManagerOrCustomer(deps.Queries)).Get("/api/projects/{projectID}/jobs", jobHandler.HandleListByProject)
		// Saved analyses are read by a customer on their own request too: the
		// handler holds an analysis id to its project. Creating and deleting
		// stay manager-only.
		r.With(auth.RequireManagerOrCustomer(deps.Queries)).Get("/api/projects/{projectID}/analyses", analysisHandler.HandleList)
		r.With(auth.RequireManagerOrCustomer(deps.Queries)).Get("/api/analyses/{analysisID}", analysisHandler.HandleGet)
		r.With(auth.RequireManagerOrCustomer(deps.Queries)).Get("/api/analyses/{analysisID}/export", analysisHandler.HandleExport)
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireManager())
			r.Post("/api/projects/{projectID}/analyses", analysisHandler.HandleCreate)
			r.Delete("/api/analyses/{analysisID}", analysisHandler.HandleDelete)
			// Pre-translation writes the project; a saved analysis is a report and
			// stays open on an archived project.
			r.With(projectarchive.RefuseWrites(deps.Queries, projectarchive.ByProject("projectID"))).
				Post("/api/projects/{projectID}/pretranslate", jobHandler.HandleProjectPretranslate)
			// Processing-time panel. Manager+ like the
			// sibling analysis/productivity reads: it exposes per-engine and
			// per-model latency, which is operational data rather than
			// something a linguist needs while translating.
			r.Get("/api/projects/{projectID}/timings", timingHandler.HandleProjectTimings)
		})
		// Workflow. Notifications go out on a detached goroutine (see
		// workflow.AsyncNotifier) so a slow sender never stalls the request.
		var onWorkflowEvent workflow.OnEventFunc
		if deps.NotificationService != nil {
			onWorkflowEvent = workflow.AsyncNotifier(deps.NotificationService.Send)
		}
		workflowHandler := workflow.NewHandler(deps.Queries, pipeline.NewPgxTxRunner(deps.DB.(*pgxpool.Pool)), onWorkflowEvent)
		// Predict-on-start for QE+APE workflow steps. A nil enqueuer skips
		// predict.
		var wfAIEnq workflow.AIStepEnqueuer
		if e, ok := deps.Enqueuer.(workflow.AIStepEnqueuer); ok {
			wfAIEnq = e
		}
		workflowHandler.WithAIStep(wfAIEnq)
		jobHandler.SetWorkflow(workflowHandler.Service())
		// Filtered views build and move their files on in the background;
		// without a long-task queue (tests) that runs before the request
		// returns.
		var viewQueue workflow.ViewQueue
		if q, ok := deps.Enqueuer.(workflow.ViewQueue); ok {
			viewQueue = q
		}
		workflowHandler.Service().WithViews(viewQueue, jobHandler.Service)
		fileHandler.SetViews(workflowHandler.Service())
		// Every step assignment of every job in a project, for the project
		// page's task matrix. Manager-only, like the project jobs list.
		r.With(auth.RequireManager()).Get("/api/projects/{projectID}/tasks", workflowHandler.HandleListProjectTasks)
		r.With(auth.RequireManager()).Get("/api/projects/{projectID}/tasks/part-words", workflowHandler.HandleListProjectPartWords)
		r.With(auth.RequireManager(), projectarchive.RefuseWrites(deps.Queries, projectarchive.ByProject("projectID"))).
			Post("/api/projects/{projectID}/tasks/assign", workflowHandler.HandleAssignProjectTasks)
		// Filtered views: a manager joins tasks of the project and shares
		// their segments out as new tasks by filter. Creating, previewing,
		// the words bar's TM match spread, listing, cancelling,
		// reassigning, reopening, and downloading and updating a created
		// task from XLIFF are manager-only.
		// Reading one view takes a manager, a created task of it, or a task
		// of the org's own on one of its jobs at any step (checked in the
		// service); completing a created task takes its linguist or a
		// manager. Every write is refused on an archived project; the
		// preview and the spread are reads sent as POST and stay open.
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireManager())
			r.Get("/api/projects/{projectID}/views", workflowHandler.HandleListViews)
			r.With(projectarchive.RefuseWrites(deps.Queries, projectarchive.ByProject("projectID"))).
				Post("/api/projects/{projectID}/views", workflowHandler.HandleCreateView)
			r.Post("/api/projects/{projectID}/views/preview", workflowHandler.HandlePreviewView)
			r.Post("/api/projects/{projectID}/views/match-spread", workflowHandler.HandleViewMatchSpread)
		})
		r.Route("/api/views/{viewID}", func(r chi.Router) {
			r.Use(projectarchive.RefuseWrites(deps.Queries, projectarchive.ByView("viewID")))
			r.Get("/", workflowHandler.HandleGetView)
			// The path is the API's name for a cancel.
			r.With(auth.RequireManager()).Post("/rollback", workflowHandler.HandleCancelView)
			r.With(auth.RequireManager()).Patch("/tasks/{taskID}", workflowHandler.HandleUpdateViewTask)
			r.Post("/tasks/{taskID}/complete", workflowHandler.HandleCompleteViewTask)
			// A created task's own segments as bilingual XLIFF, and back.
			r.With(auth.RequireManager()).Get("/tasks/{taskID}/export", pipelineHandler.HandleExportViewTask)
			r.With(auth.RequireManager()).Post("/tasks/{taskID}/reimport", fileHandler.HandleReimportViewTask)
			r.With(auth.RequireManager()).Post("/tasks/{taskID}/reopen", workflowHandler.HandleReopenViewTask)
		})
		// The vendor orgs a task may go to, for the assign pickers. Manager-
		// level, like assigning.
		r.With(auth.RequireManager()).Get("/api/assignable-vendors", workflowHandler.HandleListAssignableVendors)
		// Who the assign pickers offer, each with whether their limits let them
		// take the tasks. Manager-level, like assigning.
		r.With(auth.RequireManager()).Get("/api/assign-candidates", workflowHandler.HandleAssignCandidates)
		// Approve or reject the deadlines vendors proposed for up to 200 tasks
		// at once. Manager-only, like the one-task route.
		r.With(auth.RequireManager()).Post("/api/vendor-deadlines", workflowHandler.HandleAnswerVendorDeadlines)

		// The MCP job/segment tools run on these same service instances, so a
		// tool and its REST route share wiring as well as code.
		mcppkg.WireJobOps(mcpBackend, mcppkg.JobOpsServices{
			Jobs:         jobHandler.Service,
			Workflow:     workflowHandler.Service(),
			Translations: translationHandler.Service,
			Comments:     commentSvc,
			TMMatches:    tmHandler,
		})
		// One hold stream handler for both editor routes, so a user's open
		// streams count against one cap.
		var holdStream *hold.StreamHandler
		if deps.HoldFeed != nil {
			holdStream = hold.NewStreamHandler(deps.HoldFeed, deps.Draining)
		}
		// The CAT editor over several jobs of a project opened together
		// (?jobs=1,2,3): the same handlers as the single-job editor routes.
		// editor.RequestScope gates every request: the jobs must be in the
		// caller's organization and this project, share one target language,
		// and a linguist must be assigned to each. Any member it admits may
		// use them, like the job group's editor routes; writes keep each
		// job's task edit gate, and completing keeps each step's own rule.
		scopeJobs := func(w http.ResponseWriter, r *http.Request) (hold.Scope, bool) {
			scope, ok := editor.RequestScope(w, r, deps.Queries)
			return hold.Scope{JobIDs: scope.JobIDs(), ViewTasks: scope.ViewTasks}, ok
		}
		scopeCompleteHandler := scopecomplete.NewHandler(deps.Queries, translationHandler.Service,
			workflowHandler.Service(), jobHandler.Service)
		r.Route("/api/projects/{projectID}/editor", func(r chi.Router) {
			r.Get("/index", editorHandler.HandleIndex)
			r.Get("/rows", editorHandler.HandleRows)
			r.Get("/search", editorHandler.HandleSearch)
			r.Get("/refs", editorHandler.HandleRefs)
			r.Get("/word", editorHandler.HandleWordCandidates)
			r.Get("/fuzzy", editorHandler.HandleFuzzy)
			r.Get("/comment-counts", editorHandler.HandleCommentCounts)
			r.Get("/edits", editorHandler.HandleEdits)
			r.Get("/holds", holdHandler.List(scopeJobs))
			if holdStream != nil {
				r.Get("/holds/stream", holdStream.Stream(scopeJobs))
			}
			// Writes: refused while the project is archived. The scope is
			// checked first, so a caller it refuses never learns that the
			// project is archived. Reads, and the QA report download of the
			// stored findings, stay open.
			r.Group(func(r chi.Router) {
				r.Use(editor.RequireScope(deps.Queries),
					projectarchive.RefuseWrites(deps.Queries, projectarchive.ByProject("projectID")))
				r.Post("/propagate", translationHandler.HandlePropagateScope)
				r.Post("/complete", scopeCompleteHandler.HandleComplete)
				r.Post("/run-qa", qaHandler.HandleScopeRunQA)
			})
			// QA over the scope's files: one report, and a run per job (above).
			r.Get("/qa-report", qaHandler.HandleScopeQAReport)
			// Downloads the stored findings as one HTML page; the editor
			// runs QA first, through run-qa.
			r.Post("/qa-report/export", qaHandler.HandleScopeExportQAReport)
		})

		// All /api/jobs/{jobID}/* routes are gated by RequireJobOwnership at the
		// route-group level — pairs with
		// inline GetJobTenant in the workflow + QA handlers (defense-in-depth,
		// matches the RequireTMOwnership + inline-check convention).
		r.Route("/api/jobs/{jobID}", func(r chi.Router) {
			r.Use(auth.RequireJobOwnership(deps.Queries))
			// Linguists may only touch jobs assigned to them. No-op for every
			// other role (their tenant scope from RequireJobOwnership applies).
			r.Use(auth.RequireLinguistJobAccess(deps.Queries))

			// Open on an archived project: the QA report download (its QA run
			// writes only the stored findings), the spell check, which writes
			// nothing, letting go of a segment hold, and stopping a run, which
			// halts automation rather than changing the work.
			r.Post("/qa-report/export", qaHandler.HandleExportQAReport)
			r.Post("/spellcheck", spellcheckHandler.HandleCheckJob)
			r.Delete("/holds/{translationID}", holdHandler.HandleRelease)
			// Stop a running pre-translation / QE+APE run. Same gate as Apply
			// TM/MT (managers + assigned linguist): stopping is not destructive
			// — saved segments are kept and Apply resumes from there.
			r.Post("/stop", jobHandler.HandleStopJob)

			// Every other write to the job is refused while its project is archived.
			r.Group(func(r chi.Router) {
				r.Use(projectarchive.RefuseWrites(deps.Queries, projectarchive.ByJob("jobID")))
				r.Get("/", jobHandler.HandleGet)
				r.Get("/translations", jobHandler.HandleTranslations)
				// The CAT editor loads a light index, then the rows on screen; any
				// member the group admits may read them, like /translations.
				r.Route("/editor", func(r chi.Router) {
					r.Get("/index", editorHandler.HandleIndex)
					r.Get("/rows", editorHandler.HandleRows)
					r.Get("/search", editorHandler.HandleSearch)
					r.Get("/refs", editorHandler.HandleRefs)
					r.Get("/word", editorHandler.HandleWordCandidates)
					r.Get("/fuzzy", editorHandler.HandleFuzzy)
					r.Get("/comment-counts", editorHandler.HandleCommentCounts)
					r.Get("/edits", editorHandler.HandleEdits)
				})
				// Split and join one job's rows. Any member the group admits (a
				// linguist assigned to the job, or a manager); the job's current
				// task and the rows' state gate it in the service.
				r.Post("/segments/split", segmentEditHandler.HandleSplit)
				r.Post("/segments/join", segmentEditHandler.HandleJoin)
				r.Post("/segments/unjoin", segmentEditHandler.HandleUnjoin)
				// The editor's term quick-add. Any member the group admits; the
				// handler saves a linguist's term as pending.
				r.Get("/term-bases", termHandler.HandleListJobTermBases)
				r.Post("/terms", termHandler.HandleQuickAddJobTerm)
				r.Post("/terms/inserted", termHandler.HandleTermInserted)
				// Segment holds: who has a segment open in the editor. Any member
				// the group admits; taking one also needs an editable task.
				r.Get("/holds", holdHandler.HandleList)
				r.Put("/holds/{translationID}", holdHandler.HandleAcquire)
				if holdStream != nil {
					r.Get("/holds/stream", holdStream.HandleStream)
				}
				// Each segment's previous workflow step, for the editor.
				r.Get("/step-statuses", jobHandler.HandleStepStatuses)
				// Live job-level leverage for the CAT-editor status bar. Kept inside
				// the job group so the assignment gate covers it.
				r.Get("/leverage", analysisHandler.HandleJobLeverage)
				r.Get("/tm-matches", tmHandler.HandleTMMatches)
				r.Get("/mt-preview", jobHandler.HandleMTPreview)
				// Apply TM/MT + Clear are editor actions — linguist=Yes.
				r.Post("/tm-apply", jobHandler.HandleTMApply)
				r.Post("/mt-apply", jobHandler.HandleMTApply)
				// Re-run the automation an errored task failed in. The handler
				// gates the AI step to managers; pre-translation has Apply TM/MT's
				// gate (managers + assigned linguist).
				r.Post("/rerun", jobHandler.HandleRerun)
				// Skip a failed AI run on a hybrid step. Manager-only, gated in
				// the handler like the AI step's re-run.
				r.Post("/skip-ai-step", jobHandler.HandleSkipAIStep)
				r.Post("/clear-translations", jobHandler.HandleClearTranslations)
				// Bulk actions on the editor's segment selection, with the
				// single-segment routes' gates: lock is managers only, unlock any
				// member with access to the job (clear: up to the first human or
				// hybrid step, checked in the service).
				r.With(auth.RequireManager()).Post("/translations/lock", translationHandler.HandleLockSegments)
				r.Post("/translations/unlock", translationHandler.HandleUnlockSegments)
				r.Post("/translations/clear", jobHandler.HandleClearSegments)
				// Confirm has the single confirm's gate: any member with job access.
				r.Post("/translations/confirm", translationHandler.HandleConfirmSegments)
				r.Post("/translations/confirm-all", translationHandler.HandleConfirmAll)
				// Unconfirm: the confirm's gate.
				r.Post("/translations/unconfirm", translationHandler.HandleUnconfirmSegments)
				r.Get("/export", jobHandler.HandleExport)
				// The editor's document preview: the export's gate.
				r.Get("/preview", jobHandler.HandlePreview)
				r.Post("/complete", jobHandler.HandleComplete)
				r.Post("/find-replace", translationHandler.HandleFindReplace)
				r.Post("/run-qa", qaHandler.HandleRunQA)
				r.Get("/qa-report", qaHandler.HandleQAReport)
				// Manager-only (owner/admin/PM): delete job, assign, re-run AI step.
				r.Group(func(r chi.Router) {
					r.Use(auth.RequireManager())
					r.Delete("/", jobHandler.HandleDeleteJob)
					r.Post("/assign", jobHandler.HandleAssignJob)
					// Write the job's segments to the write TMs, in any step.
					r.Post("/save-to-tm", jobHandler.HandleSaveJobToTM)
					// Re-run the active QE+APE step.
					r.Post("/ai-step", jobHandler.HandleAIStep)
				})

				// Workflow step operations. Advance (Complete) + reject are gated
				// inside the handlers (assigned user OR sufficient role); step
				// (re)assignment is manager-only.
				r.Route("/workflow", func(r chi.Router) {
					r.Get("/steps", workflowHandler.HandleListJobSteps)
					r.Post("/advance", workflowHandler.HandleAdvanceStep)
					r.Post("/reject", workflowHandler.HandleRejectStep)
					r.With(auth.RequireManager()).Post("/steps/{stepID}/assign", workflowHandler.HandleAssignStep)
					// Deadline lives on the assignment. Manager-only.
					r.With(auth.RequireManager()).Patch("/steps/{stepID}/deadline", workflowHandler.HandleSetStepDeadline)
					// Approve or reject the deadline a vendor proposed. Manager-only.
					r.With(auth.RequireManager()).Post("/steps/{stepID}/vendor-deadline", workflowHandler.HandleAnswerVendorDeadline)
					// A task split into parts, one linguist per part. Reading
					// takes job access; measuring and changing the split is
					// manager-only.
					r.Get("/steps/{stepID}/parts", workflowHandler.HandleListParts)
					r.With(auth.RequireManager()).Get("/steps/{stepID}/parts/layout", workflowHandler.HandlePartsLayout)
					r.With(auth.RequireManager()).Put("/steps/{stepID}/parts", workflowHandler.HandleSetParts)
					// The part's linguist or a manager completes a part (checked
					// in the service); a manager reopens one.
					r.Post("/steps/{stepID}/parts/{partID}/complete", workflowHandler.HandleCompletePart)
					r.With(auth.RequireManager()).Post("/steps/{stepID}/parts/{partID}/reopen", workflowHandler.HandleReopenPart)
				})
			})
		})

		// Customer API. Same credential and the same gates as the app routes
		// it mirrors (see internal/publicapi), plus its own per-key budget
		// separate from /mcp's. Browser sessions pass the limiter untouched.
		if deps.APISpec != nil {
			v1Limiter := auth.NewTokenRateLimiter("api-v1", publicAPIRPS, publicAPIBurst)
			r.Route("/api/v1", func(r chi.Router) {
				r.Use(v1Limiter.Middleware)
				publicapi.Register(r, publicapi.Handlers{
					Queries:  deps.Queries,
					Pool:     deps.DB.(*pgxpool.Pool),
					Spec:     deps.APISpec,
					Projects: projectHandler,
					Files:    fileHandler,
					Jobs:     jobHandler,

					Translations: translationHandler,
					Comments:     commentSvc,
					TMs:          tmHandler,
					Glossaries:   termHandler,
					Templates:    templateHandler,
					AIPrompts:    aiPromptHandler,
					Invites:      inviteSvc,
					AICatalog:    catalog,
					Segmentation: segmentationHandler,
					SegmentEdit:  segmentEditSvc,
					Auth:         authHandler,
					Workflow:     workflowHandler,
				})
				portalHandler.RegisterV1(r)
			})
		}

		// Notifications
		notifHandler := notif.NewHandler(deps.Queries)
		r.Route("/api/notifications", func(r chi.Router) {
			r.Get("/", notifHandler.HandleList)
			r.Get("/count", notifHandler.HandleUnreadCount)
			r.Post("/read-all", notifHandler.HandleMarkAllRead)
			r.Patch("/{notificationID}/read", notifHandler.HandleMarkRead)
			// Real-time SSE delivery. Optional — if
			// the broker isn't wired (test harness without notifications),
			// we leave the endpoint off entirely and the frontend falls
			// back to its existing 30s polling cadence.
			if deps.NotificationBroker != nil {
				sseHandler := notif.NewSSEHandler(deps.NotificationBroker, deps.Queries, deps.Draining)
				r.Get("/stream", sseHandler.HandleStream)
			}
		})
		r.Get("/api/notification-preferences", notifHandler.HandleGetPreferences)

		// Any member, every role and vendor orgs alike, sends a report from
		// the form and opens the tracker's issue pages for themselves; the
		// tracker shows managers the org's issues and anyone else their own.
		th := tracker.NewHandler(trackerSvc)
		r.Post("/api/issues", th.HandleCreate)
		r.Post("/api/issues/embed-pass", th.HandleEmbedPass)
		r.Put("/api/notification-preferences", notifHandler.HandleUpdatePreferences)

		// Dev cross-org LLM call feed (/platform/logs page). Production
		// mounts the SAME path inside the platform-admin group above — one
		// path, one registration, so chi can't see a duplicate pattern.
		if openLLMFeed(deps) {
			r.Get("/api/debug/llm/calls", llmdebug.NewHandler(llmLogOf(deps)).WithStats(deps.LLMDebugStats).HandleList)
		}
		// Dev email outbox, for E2E tests that follow an emailed link. It holds
		// live tokens, so it needs both the outbox and the dev-login flag.
		if deps.DevOutbox != nil && deps.DevAutoLogin {
			r.Get("/api/dev/outbox", deps.DevOutbox.HandleList)
		}

		// Per-user appearance (palettes) — personal setting, any authenticated
		// role, keyed by user so it follows the user across orgs.
		appearanceHandler := appearance.NewHandler(deps.Queries)
		r.Get("/api/appearance", appearanceHandler.HandleGet)
		r.Put("/api/appearance", appearanceHandler.HandleUpdate)

		// Date and time format: the organization's default (owner/admin) and
		// each person's own choice (any member).
		dateTimeFormatHandler := datetimeformat.NewHandler(deps.Queries)
		r.Get("/api/datetime-format", dateTimeFormatHandler.HandleGet)
		r.Put("/api/datetime-format/me", dateTimeFormatHandler.HandleUpdateMe)
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireRole("owner", "admin"))
			r.Put("/api/org/datetime-format", dateTimeFormatHandler.HandleUpdateOrg)
		})

		// The Start page: owners, admins and
		// project managers; the organization's steps are owner/admin.
		var getStartedStore getstarted.Store
		if deps.AppStore != nil {
			getStartedStore = deps.AppStore
		}
		getStartedHandler := getstarted.NewHandler(deps.Queries, getStartedStore, deps.TrialCredit, authHandler.IsInstanceAdmin).
			WithFirstProject(aiSetup, deps.DB.(*pgxpool.Pool))
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireManager())
			r.Get("/api/get-started", getStartedHandler.HandleGet)
			r.Post("/api/get-started/mcp-skip", getStartedHandler.HandleSkipMCP)
			r.Put("/api/get-started/hidden", getStartedHandler.HandleHidden)
			// A project manager too: it prepares one fixed setup from the key
			// or credit an owner or admin gave the organization.
			r.Post("/api/get-started/first-project", getStartedHandler.HandleFirstProject)
			r.With(auth.RequireRole("owner", "admin")).Post("/api/get-started/skip", getStartedHandler.HandleSkip)
		})

		// The trial AI credit: every member reads it (the chat and the
		// Assistant's page), an owner or admin turns it on or off.
		trialCreditHandler := trialcredit.NewHandler(deps.TrialCredit).WithTranslationOn(aiSetup.SourceAdded)
		r.Get("/api/trial-ai-credit", trialCreditHandler.HandleGet)
		r.With(auth.RequireRole("owner", "admin")).Put("/api/trial-ai-credit", trialCreditHandler.HandleSet)

		// Org-level notification rules — never a vendor. They switch a
		// notification off for every member, so managers read and only
		// owner/admin change them.
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireManager())
			r.Get("/api/org/notification-rules", notifHandler.HandleGetOrgRules)
			r.With(auth.RequireRole("owner", "admin")).Put("/api/org/notification-rules", notifHandler.HandleUpdateOrgRules)
		})

		// Manual deadline-check trigger for the caller's org (owner/admin; dev/ops use). Off in
		// tests where the scheduled handler isn't wired.
		if deps.NotificationScheduledHandler != nil {
			r.Group(func(r chi.Router) {
				r.Use(auth.RequireRole("owner", "admin"))
				r.Post("/api/admin/notifications/deadline-check", deps.NotificationScheduledHandler.HandleManualDeadlineCheck)
			})
		}

		// Org settings: registration, word counting and analysis bands
		r.Get("/api/org/settings", handleGetOrgSettings(deps.Queries))
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireRole("owner", "admin"))
			r.Put("/api/org/settings", handleUpdateOrgSettings(deps.Queries))
			// How people must sign in to reach the org (owner and admin only).
			r.Get("/api/org/sign-in-rules", authHandler.HandleListSignInRules)
			r.Put("/api/org/sign-in-rules", authHandler.HandleSetSignInRule)
			r.Post("/api/org/sign-in-rules/preview", authHandler.HandlePreviewSignInRule)
			// The Usage page: the numbers the report sends the Store.
			if deps.AppStore != nil {
				r.Get("/api/org/usage", appstore.NewUsageHandler(deps.AppStore).HandleGet)
			}
		})

		// Analytics — member-level reads are blocked for vendors (they must not
		// enumerate org/project productivity).
		analyticsHandler := analyticsPkg.NewHandler(deps.Queries)
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireManager())
			r.Get("/api/analytics/productivity", analyticsHandler.HandleOrgProductivity)
			r.Get("/api/projects/{projectID}/productivity", analyticsHandler.HandleProjectProductivity)
			r.Get("/api/projects/{projectID}/productivity/by-step", analyticsHandler.HandleProjectStepProductivity)
		})
	})

	return r
}

// --- Org settings handlers ---

type orgSettingsResponse struct {
	// OpenRegistration lets everyone with an address on Domain join on the
	// portal's sign-in page, as a customer.
	OpenRegistration bool    `json:"open_registration"`
	Domain           *string `json:"domain"`
	// DomainPortalHuman is what those who joined through the domain may use in
	// the portal: workflows with a human step too, or without one only.
	DomainPortalHuman bool `json:"domain_portal_human"`
	// CountNumbersAsWords counts a standalone number as one word in files
	// uploaded from now on.
	CountNumbersAsWords bool `json:"count_numbers_as_words"`
	// AnalysisBands is the bands of a saved analysis with their weights; every
	// project and template without fuzzy bands of its own follows them.
	AnalysisBands analysisbands.Setup `json:"analysis_bands"`
}

func orgSettingsOf(t db.Tenant) (orgSettingsResponse, error) {
	bands, err := analysisbands.Parse(t.AnalysisBands)
	if err != nil {
		return orgSettingsResponse{}, err
	}
	return orgSettingsResponse{
		OpenRegistration:    t.OpenRegistration,
		Domain:              t.Domain,
		DomainPortalHuman:   t.DomainPortalHuman,
		CountNumbersAsWords: t.CountNumbersAsWords,
		AnalysisBands:       bands,
	}, nil
}

// writeOrgSettings answers with the organization's settings.
func writeOrgSettings(w http.ResponseWriter, r *http.Request, q db.Querier, tenantID int64) {
	tenant, err := q.GetTenant(r.Context(), tenantID)
	if err != nil {
		httputil.ServerError(w, "load", "tenant")
		return
	}
	resp, err := orgSettingsOf(tenant)
	if err != nil {
		logging.Error(r.Context(), err, "org analysis bands unreadable", "org_settings.bands_decode")
		httputil.ServerError(w, "load", "settings")
		return
	}
	httputil.JSON(w, http.StatusOK, resp)
}

func handleGetOrgSettings(q db.Querier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeOrgSettings(w, r, q, auth.TenantIDFromContext(r.Context()))
	}
}

func handleUpdateOrgSettings(q db.Querier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			OpenRegistration    *bool `json:"open_registration"`
			DomainPortalHuman   *bool `json:"domain_portal_human"`
			CountNumbersAsWords *bool `json:"count_numbers_as_words"`
			// Absent or null keeps the stored bands.
			AnalysisBands *analysisbands.Setup `json:"analysis_bands"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httputil.BadRequest(w, "invalid request body")
			return
		}
		var bands []byte
		if req.AnalysisBands != nil {
			if err := req.AnalysisBands.Validate(); err != nil {
				httputil.ServiceError(w, err, "update", "settings")
				return
			}
			var err error
			if bands, err = json.Marshal(req.AnalysisBands); err != nil {
				httputil.ServerError(w, "update", "settings")
				return
			}
		}
		tenantID := auth.TenantIDFromContext(r.Context())
		if err := q.UpdateTenantSettings(r.Context(), db.UpdateTenantSettingsParams{
			ID:                  tenantID,
			OpenRegistration:    req.OpenRegistration,
			DomainPortalHuman:   req.DomainPortalHuman,
			CountNumbersAsWords: req.CountNumbersAsWords,
			AnalysisBands:       bands,
		}); err != nil {
			httputil.ServerError(w, "update", "settings")
			return
		}
		writeOrgSettings(w, r, q, tenantID)
	}
}

func handleUpdateMemberRole(q db.Querier, pool *pgxpool.Pool, n *notif.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, err := httputil.ParseID(r, "userID")
		if err != nil {
			httputil.BadRequest(w, "invalid user ID")
			return
		}
		// roles is every role the member holds; role is the one-role form.
		var req struct {
			Role  string   `json:"role"`
			Roles []string `json:"roles"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httputil.BadRequest(w, "invalid request body")
			return
		}
		if len(req.Roles) == 0 {
			req.Roles = []string{req.Role}
		}
		actor := auth.ActorFromContext(r.Context())
		prev, err := auth.ChangeMemberRoles(r.Context(), pool, actor, userID, req.Roles)
		if err != nil {
			auth.WriteMemberError(w, err)
			return
		}
		// ChangeMemberRoles accepted them, so they split.
		role, extras, _ := auth.SplitRoles(req.Roles)
		notifyVendorAdminAdded(r.Context(), q, n, actor, prev, role)
		httputil.JSON(w, http.StatusOK, map[string]any{"status": "ok", "role": role, "roles": auth.MemberRoles(role, extras)})
	}
}

// llmLogOf is the LLM call log the routes read: the persisted one when the
// server keeps it, else the dev ring, else nil.
func llmLogOf(deps Deps) llmdebug.Log {
	if deps.LLMDebugReader != nil {
		return deps.LLMDebugReader
	}
	if deps.LLMDebugRing != nil {
		return deps.LLMDebugRing
	}
	return nil
}

// openLLMFeed reports a dev server, where every member may read the
// cross-org LLM call feed: a ring exists only under DEV_AUTO_LOGIN, and a
// persisted log is open only there too.
func openLLMFeed(deps Deps) bool {
	return deps.LLMDebugRing != nil || (deps.DevAutoLogin && deps.LLMDebugReader != nil)
}
