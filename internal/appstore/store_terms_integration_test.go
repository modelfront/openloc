package appstore_test

import (
	"context"
	"crypto/ed25519"
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/appstore"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension/exttest"
	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsign"
	"openloc/pkg/storeapi"
)

// The organization's first install from the Store needs the yes to the
// Store Terms the image ships; with it, the yes is recorded and later
// installs ask nothing.
func TestIntegrationAppStoreTab_FirstInstallAcceptsTheTerms(t *testing.T) {
	store := newCatalogStore(t)
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	terms := &storeapi.Terms{Version: "2026-12-01", Markdown: "# Store Terms"}
	router := apptest.NewTestRouterWithAppStoreTerms(t, pool, file.NewMemoryStore(),
		appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, CatalogTTL: time.Nanosecond},
		map[string]ed25519.PublicKey{"store1": seedKey(2).Public().(ed25519.PublicKey)}, terms)
	connect(t, q, time.Now().Add(storeapi.KeyLifetime))
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	if _, err := q.UpsertExtensionPolicy(context.Background(), db.UpsertExtensionPolicyParams{
		TenantID: tenant.ID, AllowedTiers: []string{extsign.TierVerified, extsign.TierSideloaded},
	}); err != nil {
		t.Fatal(err)
	}
	dev, mp := seedKey(1), seedKey(2)
	store.publish("1.0.0", extsign.TierVerified, exttest.SignedZip(t, "1.0.0", dev, mp, extsign.Statement{}, "store1"))
	accepted := func() int64 {
		return testutil.CountRows(t, pool, `SELECT count(*) FROM store_terms_acceptances WHERE tenant_id = $1 AND user_id = $2 AND terms_version = $3`,
			tenant.ID, owner.ID, terms.Version)
	}

	rec := install(t, router, owner.ID, tenant.ID, "owner")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"field":"accept_store_terms"`) {
		t.Fatalf("install without the yes: %d %s", rec.Code, rec.Body)
	}
	if got := getCatalog(t, router, owner.ID, tenant.ID, "owner"); got.Data.Apps[0].InstalledVersion != "" || accepted() != 0 {
		t.Fatalf("a refused install changed something: %+v, %d acceptances", got.Data.Apps, accepted())
	}

	rec = testutil.DoRequestWithRole(t, router, "POST", "/api/app-store/apps/"+apptest.MockExtensionID+"/install",
		map[string]any{"accept_store_terms": true}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	if accepted() != 1 {
		t.Fatal("the yes was not recorded with the install")
	}

	store.publish("1.1.0", extsign.TierVerified, exttest.SignedZip(t, "1.1.0", dev, mp, extsign.Statement{}, "store1"))
	testutil.AssertStatus(t, install(t, router, owner.ID, tenant.ID, "owner"), http.StatusCreated)
}

// An operator signed in as the organization cannot give its yes with the
// first install: 403, no acceptance, nothing installed.
func TestIntegrationAppStoreTab_ImpersonatedFirstInstall(t *testing.T) {
	store := newCatalogStore(t)
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	terms := &storeapi.Terms{Version: "2026-12-01", Markdown: "# Store Terms"}
	router := apptest.NewTestRouterWithAppStoreTerms(t, pool, file.NewMemoryStore(),
		appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, CatalogTTL: time.Nanosecond},
		map[string]ed25519.PublicKey{"store1": seedKey(2).Public().(ed25519.PublicKey)}, terms)
	connect(t, q, time.Now().Add(storeapi.KeyLifetime))
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	if _, err := q.UpsertExtensionPolicy(context.Background(), db.UpsertExtensionPolicyParams{
		TenantID: tenant.ID, AllowedTiers: []string{extsign.TierVerified, extsign.TierSideloaded},
	}); err != nil {
		t.Fatal(err)
	}
	store.publish("1.0.0", extsign.TierVerified, exttest.SignedZip(t, "1.0.0", seedKey(1), seedKey(2), extsign.Statement{}, "store1"))
	imp, err := auth.GenerateImpersonationToken(auth.Session{}, owner.ID, tenant.ID, auth.RoleOwner, testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	rec := testutil.DoRequestWithRawToken(t, router, "POST", "/api/app-store/apps/"+apptest.MockExtensionID+"/install",
		map[string]any{"accept_store_terms": true}, imp)
	testutil.AssertStatus(t, rec, http.StatusForbidden)
	if !strings.Contains(rec.Body.String(), `"code":"store_terms_impersonated"`) {
		t.Fatalf("refusal = %s, want store_terms_impersonated", rec.Body)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM store_terms_acceptances WHERE tenant_id = $1`, tenant.ID); n != 0 {
		t.Fatal("an operator's yes was recorded")
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM extensions WHERE tenant_id = $1`, tenant.ID); n != 0 {
		t.Fatalf("an operator's first install was saved (%d extensions)", n)
	}
}
