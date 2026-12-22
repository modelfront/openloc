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
	"openloc/internal/testutil"
)

// NewTestRouterWithStoreTerms is the router of a server that holds an
// organization without the Store Terms at sign-in when hold is set, with the
// extension routes on store.
func NewTestRouterWithStoreTerms(pool *pgxpool.Pool, store file.BlobStore, hold bool) chi.Router {
	deps := testDeps(pool, nil, "", testutil.TestAICatalog(pool), store)
	deps.StoreTermsHold = hold
	return api.NewRouter(deps)
}

// NewTestRouterWithAppStoreTerms is NewTestRouterWithAppStoreExtensions on a
// server that holds an organization without the Store Terms when hold is set.
func NewTestRouterWithAppStoreTerms(t testing.TB, pool *pgxpool.Pool, store file.BlobStore, cfg appstore.Config, keys map[string]ed25519.PublicKey, hold bool) chi.Router {
	t.Helper()
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatal(err)
	}
	deps := testDeps(pool, nil, "", testutil.TestAICatalog(pool), store)
	deps.AppStore = appstore.NewService(db.New(pool), enc, cfg)
	deps.ExtensionTrustedKeys = keys
	deps.StoreTermsHold = hold
	return api.NewRouter(deps)
}
