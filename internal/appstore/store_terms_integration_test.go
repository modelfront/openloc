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
	"openloc/internal/storeterms"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsign"
	"openloc/pkg/storeapi"
)

// An organization that has not accepted the Store Terms cannot install from
// the Store: the sign-in hold refuses it and installs nothing. Once it
// accepted, installs ask nothing.
func TestIntegrationAppStoreTab_InstallNeedsAcceptance(t *testing.T) {
	store := newCatalogStore(t)
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithAppStoreTerms(t, pool, file.NewMemoryStore(),
		appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, CatalogTTL: time.Nanosecond},
		map[string]ed25519.PublicKey{"store1": seedKey(2).Public().(ed25519.PublicKey)}, true)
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
	installed := func() int64 {
		return testutil.CountRows(t, pool, `SELECT count(*) FROM extensions WHERE tenant_id = $1`, tenant.ID)
	}

	rec := install(t, router, owner.ID, tenant.ID, "owner")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"code":"`+storeterms.CodeRequired+`"`) {
		t.Fatalf("install before the yes: %d %s, want held", rec.Code, rec.Body)
	}
	if n := installed(); n != 0 {
		t.Fatalf("an install before the yes was saved (%d extensions)", n)
	}

	if err := auth.RecordStoreTerms(context.Background(), q, tenant.ID, owner.ID, ""); err != nil {
		t.Fatal(err)
	}
	testutil.AssertStatus(t, install(t, router, owner.ID, tenant.ID, "owner"), http.StatusCreated)
	if n := installed(); n != 1 {
		t.Fatalf("extensions after the yes = %d, want 1", n)
	}
}
