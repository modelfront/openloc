package apptest

import (
	"crypto/ed25519"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/api"
	"openloc/internal/appstore"
	"openloc/internal/config"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/featureuse"
	"openloc/internal/file"
	"openloc/internal/hold"
	notif "openloc/internal/notification"
	"openloc/internal/secrets"
	"openloc/internal/tenantdelete"
	"openloc/internal/testutil"
)

// NewTestRouterWithAppStore is the router with the Store connection on,
// talking to the store at cfg.StoreURL (an httptest server). operators are
// the platform admins; none means org owners manage the connection.
func NewTestRouterWithAppStore(t testing.TB, pool *pgxpool.Pool, cfg appstore.Config, operators []string) (chi.Router, *appstore.Service) {
	t.Helper()
	return newAppStoreRouter(t, pool, nil, cfg, operators, false, nil)
}

// NewTestRouterWithAppStoreStorage is NewTestRouterWithAppStore with a blob
// store, for the routes that store what is uploaded.
func NewTestRouterWithAppStoreStorage(t testing.TB, pool *pgxpool.Pool, store file.BlobStore, cfg appstore.Config) (chi.Router, *appstore.Service) {
	t.Helper()
	return newAppStoreRouter(t, pool, store, cfg, nil, false, nil)
}

// NewTestRouterWithAppStoreAndTerms is NewTestRouterWithAppStore on a server
// that holds an organization without the Store Terms when hold is set and
// sends its emails, not the Store connection's, through sender (nil: none).
func NewTestRouterWithAppStoreAndTerms(t testing.TB, pool *pgxpool.Pool, cfg appstore.Config, operators []string, hold bool, sender notif.Sender) (chi.Router, *appstore.Service) {
	t.Helper()
	return newAppStoreRouter(t, pool, nil, cfg, operators, hold, sender)
}

// NewTestRouterInRegion is NewTestRouterWithAppStore on a hosted server of
// region that links to others (HOSTING_REGION, HOSTING_OTHER_INSTANCES).
func NewTestRouterInRegion(t testing.TB, pool *pgxpool.Pool, cfg appstore.Config, region string, others []config.HostingInstance) (chi.Router, *appstore.Service) {
	t.Helper()
	return newAppStoreRouter(t, pool, nil, cfg, nil, false, nil, func(d *api.Deps) {
		d.HostingRegion, d.HostingInstances = region, others
	})
}

func newAppStoreRouter(t testing.TB, pool *pgxpool.Pool, store file.BlobStore, cfg appstore.Config, operators []string, hold bool, sender notif.Sender, wire ...func(*api.Deps)) (chi.Router, *appstore.Service) {
	t.Helper()
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatal(err)
	}
	svc := appstore.NewService(db.New(pool), enc, cfg)
	svc.SetOrgCloser(tenantdelete.NewCloser(pool, operators))
	deps := testDeps(pool, nil, "", testutil.TestAICatalog(pool), store)
	deps.PlatformAdminEmails = operators
	deps.AppStore = svc
	deps.StoreTermsHold = hold
	deps.EmailSender = sender
	for _, w := range wire {
		w(&deps)
	}
	return api.NewRouter(deps), svc
}

// NewTestRouterWithFeatureUse is NewTestRouterWithAppStore with feature use
// counted as the server counts it (CountsFeatureUse), and with the hold
// streams' routes. The test flushes the counter itself; it has no timer.
// wire sets more of the router's dependencies, such as TMSearch.Wire.
func NewTestRouterWithFeatureUse(t testing.TB, pool *pgxpool.Pool, cfg appstore.Config, wire ...func(*api.Deps)) (chi.Router, *appstore.Service, *featureuse.Counter) {
	t.Helper()
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatal(err)
	}
	svc := appstore.NewService(db.New(pool), enc, cfg)
	counter := featureuse.New(db.New(pool), svc.CountsFeatureUse, svc.SharedNow)
	deps := testDeps(pool, nil, "", testutil.TestAICatalog(pool), nil)
	deps.AppStore = svc
	deps.FeatureUse = counter
	deps.HoldFeed = hold.NewFeed()
	for _, w := range wire {
		w(&deps)
	}
	return api.NewRouter(deps), svc, counter
}

// NewTestRouterWithAppStoreExtensions is NewTestRouterWithAppStore with the
// extension routes live: installs go to store and counter-signatures by keys
// give a trust level.
func NewTestRouterWithAppStoreExtensions(t testing.TB, pool *pgxpool.Pool, store file.BlobStore, cfg appstore.Config, keys map[string]ed25519.PublicKey) chi.Router {
	t.Helper()
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatal(err)
	}
	deps := testDeps(pool, nil, "", testutil.TestAICatalog(pool), store)
	deps.AppStore = appstore.NewService(db.New(pool), enc, cfg)
	deps.ExtensionTrustedKeys = keys
	return api.NewRouter(deps)
}
