package apptest

import (
	"crypto/ed25519"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/api"
	"openloc/internal/appstore"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/secrets"
	"openloc/internal/tenantdelete"
	"openloc/internal/testutil"
	"openloc/pkg/storeapi"
)

// NewTestRouterWithAppStore is the router with the Store connection on,
// talking to the store at cfg.StoreURL (an httptest server). operators are
// the platform admins; none means org owners manage the connection.
func NewTestRouterWithAppStore(t testing.TB, pool *pgxpool.Pool, cfg appstore.Config, operators []string) (chi.Router, *appstore.Service) {
	t.Helper()
	return NewTestRouterWithAppStoreAndTerms(t, pool, cfg, operators, nil)
}

// NewTestRouterWithAppStoreAndTerms is NewTestRouterWithAppStore on a server
// whose image ships terms (nil: none).
func NewTestRouterWithAppStoreAndTerms(t testing.TB, pool *pgxpool.Pool, cfg appstore.Config, operators []string, terms *storeapi.Terms) (chi.Router, *appstore.Service) {
	t.Helper()
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatal(err)
	}
	svc := appstore.NewService(db.New(pool), enc, cfg)
	svc.SetOrgCloser(tenantdelete.NewCloser(pool, operators))
	deps := testDeps(pool, nil, "", testutil.TestAICatalog(pool), nil)
	deps.PlatformAdminEmails = operators
	deps.AppStore = svc
	deps.StoreTerms = terms
	return api.NewRouter(deps), svc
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
