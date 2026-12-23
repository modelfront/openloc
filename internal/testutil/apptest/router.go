package apptest

import (
	"context"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/ai"
	"openloc/internal/aiusage"
	"openloc/internal/api"
	"openloc/internal/chat"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/hold"
	"openloc/internal/mt"
	"openloc/internal/mt/mttest"
	"openloc/internal/notification"
	"openloc/internal/productdocs"
	"openloc/internal/publicapi"
	"openloc/internal/testutil"
	"openloc/internal/trialcredit"
)

// NewTestRouter creates a full API router backed by a real database.
// MT engines are resolved per-project through the profile's MT router — tests
// that exercise the MT phase must point the profile at one via SeedMTEngine +
// SeedMTRouterForProfile (see seedTranslateContext for the canonical
// pattern). nil Storage, nil Enqueuer. File-upload pre-translate is silently
// skipped when Enqueuer is nil — tests that need to observe the upload
// pipeline should use NewTestRouterWithEnqueuer.
func NewTestRouter(pool *pgxpool.Pool) chi.Router {
	return NewTestRouterWithEnqueuer(pool, nil)
}

// NewTestRouterWithEnqueuer is the same as NewTestRouter but wires a non-nil
// TaskEnqueuer. Pass a recording stub to assert what the upload hook (or any
// other enqueueing path) tries to schedule.
func NewTestRouterWithEnqueuer(pool *pgxpool.Pool, enqueuer api.TaskEnqueuer) chi.Router {
	return NewTestRouterWithSpellcheck(pool, enqueuer, "")
}

// NewTestRouterWithSpellcheck points the spell check handler at a specific
// LanguageTool URL — normally an httptest stub. Real LanguageTool responses
// depend on the server's rule set and dictionary version, so asserting against
// the live service would make tests flaky for reasons unrelated to our code.
// An empty ltURL leaves spell check pointed at nothing, which is correct for
// the tests that never call it.
func NewTestRouterWithSpellcheck(pool *pgxpool.Pool, enqueuer api.TaskEnqueuer, ltURL string) chi.Router {
	return NewTestRouterWithCatalog(pool, enqueuer, ltURL, testutil.TestAICatalog(pool))
}

// NewTestRouterWithCatalog points the AI model catalog at a specific provider
// double — normally one that fails, so a test can assert what the API reports
// when a vendor call goes wrong.
func NewTestRouterWithCatalog(pool *pgxpool.Pool, enqueuer api.TaskEnqueuer, ltURL string, catalog *ai.Catalog) chi.Router {
	return api.NewRouter(testDeps(pool, enqueuer, ltURL, catalog, nil))
}

// NewTestRouterWithTrialCredit is NewTestRouterWithCatalog on a server that
// offers credit.
func NewTestRouterWithTrialCredit(pool *pgxpool.Pool, catalog *ai.Catalog, credit *trialcredit.Service) chi.Router {
	deps := testDeps(pool, nil, "", catalog, nil)
	deps.TrialCredit = credit
	return api.NewRouter(deps)
}

// NewTestRouterWithKeyLimits shares limits with the router: the limit
// routes, the assistant and the AI calls use it.
func NewTestRouterWithKeyLimits(pool *pgxpool.Pool, limits *aiusage.Limiter) chi.Router {
	deps := testDeps(pool, nil, "", testutil.TestAICatalog(pool), nil)
	deps.KeyLimits = limits
	return api.NewRouter(deps)
}

// NewTestRouterWithChatLLM runs the assistant, and the live check of its
// keys, on llm's model clients.
func NewTestRouterWithChatLLM(pool *pgxpool.Pool, llm func(provider, apiKey, baseURL, model string) chat.LLM) chi.Router {
	deps := testDeps(pool, nil, "", testutil.TestAICatalog(pool), nil)
	deps.ChatLLM = llm
	return api.NewRouter(deps)
}

// NewTestRouterWithStorage keeps uploaded sources in memory. Publishing a
// draft reads them back to create its jobs, which the default nil store
// cannot serve.
func NewTestRouterWithStorage(pool *pgxpool.Pool, enqueuer api.TaskEnqueuer, store file.BlobStore) chi.Router {
	return api.NewRouter(testDeps(pool, enqueuer, "", testutil.TestAICatalog(pool), store))
}

// NewTestRouterWithHoldFeed is NewTestRouter with the segment hold stream
// on, ending when draining closes (nil never drains). The caller runs a
// pglisten.Listener the feed listens on.
func NewTestRouterWithHoldFeed(pool *pgxpool.Pool, feed *hold.Feed, draining <-chan struct{}) chi.Router {
	deps := testDeps(pool, nil, "", testutil.TestAICatalog(pool), nil)
	deps.HoldFeed = feed
	deps.Draining = draining
	return api.NewRouter(deps)
}

// NewTestRouterWithSessionRecheck is NewTestRouterWithHoldFeed whose open
// streams re-check their session every `every`.
func NewTestRouterWithSessionRecheck(pool *pgxpool.Pool, feed *hold.Feed, every time.Duration) chi.Router {
	deps := testDeps(pool, nil, "", testutil.TestAICatalog(pool), nil)
	deps.HoldFeed = feed
	deps.SessionRecheck = every
	return api.NewRouter(deps)
}

// NewTestRouterWithMTIntegrations runs the MT engines on the given
// integrations instead of the mock-only stand-in.
func NewTestRouterWithMTIntegrations(pool *pgxpool.Pool, in mt.Integrations) chi.Router {
	deps := testDeps(pool, nil, "", testutil.TestAICatalog(pool), nil)
	deps.MTIntegrations = in
	return api.NewRouter(deps)
}

// NewTestRouterWithSSO is NewTestRouter with Google and Microsoft sign-in
// offered (placeholder client ids), so sign-in rules may require them.
func NewTestRouterWithSSO(pool *pgxpool.Pool) chi.Router {
	deps := testDeps(pool, nil, "", testutil.TestAICatalog(pool), nil)
	deps.GoogleClientID, deps.GoogleClientSecret = "test-google-client", "test-google-secret"
	deps.MicrosoftClientID, deps.MicrosoftClientSecret = "test-microsoft-client", "test-microsoft-secret"
	return api.NewRouter(deps)
}

// NewTestRouterWithoutSecretsKey is NewTestRouter on a server with no
// AI_SECRETS_KEY: it cannot read authenticator secrets.
func NewTestRouterWithoutSecretsKey(pool *pgxpool.Pool) chi.Router {
	deps := testDeps(pool, nil, "", testutil.TestAICatalog(pool), nil)
	deps.AISecretsKey = ""
	return api.NewRouter(deps)
}

// NewTestRouterWithoutDemoOrg is NewTestRouter with the Playground off
// (DEMO_ORG=false), as in production by default.
func NewTestRouterWithoutDemoOrg(pool *pgxpool.Pool) chi.Router {
	deps := testDeps(pool, nil, "", testutil.TestAICatalog(pool), nil)
	deps.DemoOrg = false
	return api.NewRouter(deps)
}

// testDeps sends email as the dev server does with DEV_AUTO_LOGIN: recorded
// in an outbox and delivered to nobody, so the routes that need email (such
// as invites) work.
func testDeps(pool *pgxpool.Pool, enqueuer api.TaskEnqueuer, ltURL string, catalog *ai.Catalog, store file.BlobStore) api.Deps {
	return api.Deps{
		EmailSender:     &notification.RecordingSender{Next: &notification.ConsoleSender{}, Outbox: notification.NewOutbox(100)},
		AICatalog:       catalog,
		Queries:         db.New(pool),
		DB:              pool,
		Storage:         store,
		Enqueuer:        enqueuer,
		JWTSecret:       testutil.TestJWTSecret,
		BaseURL:         "http://localhost:5173",
		DevAutoLogin:    true,
		AISecretsKey:    testutil.TestAISecretsKey,
		SpellcheckLTURL: ltURL,
		DemoOrg:         true,
		Docs:            docsIndex(),
		APIDocs:         apiDocsIndex(),
		APISpec:         APISpec(),
		// "mock" engine rows translate with the mock integration's stand-in,
		// with no module and no vendor.
		MTIntegrations: mttest.Integrations{},
		ChatLLM:        func(_, _, _, _ string) chat.LLM { return answeringLLM{} },
	}
}

// answeringLLM is an assistant model that answers every request, so a saved
// key passes its live check with no vendor.
type answeringLLM struct{}

func (answeringLLM) Stream(_ context.Context, _ chat.Request, onDelta func(string)) (*chat.Turn, error) {
	onDelta("OK")
	return &chat.Turn{Text: "OK", StopReason: "end_turn"}, nil
}

// docsIndex parses the embedded user documentation once for every test router.
// The content is static, so a parse failure is a build-time mistake — panic
// rather than hand every test a nil index that mounts nothing.
func docsIndex() *productdocs.Index {
	docsOnce.Do(func() {
		idx, err := productdocs.Default()
		if err != nil {
			panic("apptest: embedded user documentation failed to parse: " + err.Error())
		}
		docsIdx = idx
	})
	return docsIdx
}

// apiDocsIndex is docsIndex for the API guides.
func apiDocsIndex() *productdocs.Index {
	apiDocsOnce.Do(func() {
		idx, err := productdocs.API()
		if err != nil {
			panic("apptest: embedded API guides failed to parse: " + err.Error())
		}
		apiDocsIdx = idx
	})
	return apiDocsIdx
}

// APISpec loads the customer API's OpenAPI document once for every test
// router and spec test.
func APISpec() *publicapi.Spec {
	apiSpecOnce.Do(func() {
		spec, err := publicapi.LoadSpec()
		if err != nil {
			panic("apptest: API specification failed to load: " + err.Error())
		}
		apiSpecVal = spec
	})
	return apiSpecVal
}

var (
	apiSpecOnce sync.Once
	apiSpecVal  *publicapi.Spec
	docsOnce    sync.Once
	docsIdx     *productdocs.Index
	apiDocsOnce sync.Once
	apiDocsIdx  *productdocs.Index
)
