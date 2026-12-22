package storeterms_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	"openloc/internal/config"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/storeterms"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

// vendorStub answers every key check with 200, so a key saves.
func vendorStub(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	t.Cleanup(srv.Close)
	return srv.URL
}

type org struct {
	tenant db.Tenant
	owner  db.User
}

// newOrg seeds an organization with an owner.
func newOrg(t *testing.T, q db.Querier, name string) org {
	t.Helper()
	tenant := testutil.SeedTenant(t, q, name)
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@"+tenant.Slug+".test", "pass", "owner")
	return org{tenant: tenant, owner: owner}
}

func (o org) do(t *testing.T, router http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return testutil.DoRequestWithRole(t, router, method, path, body, o.owner.ID, o.tenant.ID, "owner")
}

// addKey adds a DeepL connection to the stub and a key on it.
func (o org) addKey(t *testing.T, router http.Handler, stub, name string) *httptest.ResponseRecorder {
	t.Helper()
	rec := o.do(t, router, "POST", "/api/ai/vendors/deepl/connections", map[string]any{"base_url": stub})
	if rec.Code != http.StatusCreated {
		return rec
	}
	var conn struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &conn)
	return o.do(t, router, "POST", "/api/ai/vendors/deepl/tokens", map[string]any{"name": name, "api_key": "dk-" + name, "connection_id": conn.Data.ID})
}

type statusBody struct {
	Data storeterms.Status `json:"data"`
}

func status(t *testing.T, router http.Handler, userID, tenantID int64, role string) storeterms.Status {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, router, "GET", "/api/store-terms", nil, userID, tenantID, role)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var out statusBody
	testutil.DecodeJSON(t, rec, &out)
	return out.Data
}

func countKeys(t *testing.T, pool *pgxpool.Pool, tenantID int64) int64 {
	t.Helper()
	return testutil.CountRows(t, pool, `SELECT count(*) FROM ai_vendor_tokens k JOIN ai_vendors v ON v.id = k.vendor_id WHERE v.tenant_id = $1`, tenantID)
}

func countAcceptances(t *testing.T, pool *pgxpool.Pool, tenantID int64) int64 {
	t.Helper()
	return testutil.CountRows(t, pool, `SELECT count(*) FROM store_terms_acceptances WHERE tenant_id = $1`, tenantID)
}

// accepted records tenantID's yes, as setup or sign-up does.
func accepted(t *testing.T, q db.Querier, tenantID, userID int64) {
	t.Helper()
	if err := auth.RecordStoreTerms(context.Background(), q, tenantID, userID, ""); err != nil {
		t.Fatal(err)
	}
}

// An organization that has not accepted cannot save a key for a
// pre-installed integration: the sign-in hold refuses it, and saves
// nothing. Once it accepted, a key saves with no question asked.
func TestIntegrationStoreTerms_KeyNeedsAcceptance(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithStoreTerms(pool, file.NewMemoryStore(), true)
	testutil.PreinstallMT(t, q, "deepl")
	stub := vendorStub(t)

	acme := newOrg(t, q, "Acme")
	rec := acme.addKey(t, router, stub, "Prod")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"code":"`+storeterms.CodeRequired+`"`) {
		t.Fatalf("a key before the yes: %d %s, want held", rec.Code, rec.Body)
	}
	if n := countKeys(t, pool, acme.tenant.ID); n != 0 {
		t.Fatalf("a key was saved before the yes (%d keys)", n)
	}

	globex := newOrg(t, q, "Globex")
	accepted(t, q, globex.tenant.ID, globex.owner.ID)
	testutil.AssertStatus(t, globex.addKey(t, router, stub, "Prod"), http.StatusCreated)
	if n := countKeys(t, pool, globex.tenant.ID); n != 1 {
		t.Fatalf("keys after the yes = %d, want 1", n)
	}
	// Another organization's yes never counts for Acme.
	if st := status(t, router, acme.owner.ID, acme.tenant.ID, "owner"); st.Accepted || !st.SignInRequired {
		t.Fatalf("Acme after Globex's yes = %+v", st)
	}
}

// The record keeps who and when, and no version; the first one is kept.
func TestIntegrationStoreTerms_Record(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithStoreTerms(pool, file.NewMemoryStore(), true)
	acme := newOrg(t, q, "Acme")
	admin := testutil.SeedUserWithRole(t, q, acme.tenant.ID, "admin@acme.test", "pass", "admin")

	before := time.Now().Add(-time.Second)
	testutil.AssertStatus(t, acme.do(t, router, "POST", "/api/store-terms/accept", nil), http.StatusOK)
	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/store-terms/accept", nil, admin.ID, acme.tenant.ID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)

	var userID int64
	var version *string
	var at time.Time
	if err := pool.QueryRow(context.Background(),
		`SELECT user_id, terms_version, accepted_at FROM store_terms_acceptances WHERE tenant_id = $1`, acme.tenant.ID).
		Scan(&userID, &version, &at); err != nil {
		t.Fatal(err)
	}
	if userID != acme.owner.ID || version != nil || at.Before(before) {
		t.Fatalf("record = user %d, version %v, at %v; want user %d, no version, now", userID, version, at, acme.owner.ID)
	}
	st := status(t, router, acme.owner.ID, acme.tenant.ID, "owner")
	if !st.Accepted || st.SignInRequired || st.AcceptedAt == nil || !st.AcceptedAt.Equal(at) {
		t.Fatalf("status after the yes = %+v", st)
	}
}

// Only an owner or admin accepts; a manager or a linguist gets 403 and no
// record.
func TestIntegrationStoreTerms_WhoMayAccept(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithStoreTerms(pool, file.NewMemoryStore(), true)
	tenant := testutil.SeedTenant(t, q, "Acme")
	pm := testutil.SeedUserWithRole(t, q, tenant.ID, "pm@acme.test", "pass", "project_manager")
	linguist := testutil.SeedUserWithRole(t, q, tenant.ID, "ling@acme.test", "pass", "linguist")
	admin := testutil.SeedUserWithRole(t, q, tenant.ID, "admin@acme.test", "pass", "admin")

	for _, u := range []struct {
		id   int64
		role string
	}{{pm.ID, "project_manager"}, {linguist.ID, "linguist"}} {
		rec := testutil.DoRequestWithRole(t, router, "POST", "/api/store-terms/accept", nil, u.id, tenant.ID, u.role)
		testutil.AssertStatus(t, rec, http.StatusForbidden)
	}
	if n := countAcceptances(t, pool, tenant.ID); n != 0 {
		t.Fatal("a manager or linguist recorded an acceptance")
	}

	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/store-terms/accept", nil, admin.ID, tenant.ID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var out statusBody
	testutil.DecodeJSON(t, rec, &out)
	if !out.Data.Accepted || out.Data.SignInRequired {
		t.Fatalf("accept answered %+v", out.Data)
	}
}

// A test organization follows its organization: held while it has not
// accepted, let in once it did, and a yes given in the test organization
// counts for the organization. The shared demo organization is never held.
func TestIntegrationStoreTerms_TestAndDemoOrgs(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithStoreTerms(pool, file.NewMemoryStore(), true)

	acme := newOrg(t, q, "Acme")
	var testID int64
	if err := pool.QueryRow(context.Background(),
		`INSERT INTO tenants (name, slug, status, test_of) VALUES ('Acme (test)', 'acme-test', 'approved', $1) RETURNING id`, acme.tenant.ID).
		Scan(&testID); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `INSERT INTO memberships (user_id, tenant_id, role) VALUES ($1, $2, 'owner')`, acme.owner.ID, testID)
	if st := status(t, router, acme.owner.ID, testID, "owner"); !st.SignInRequired {
		t.Fatalf("test organization of an organization without the yes = %+v, want held", st)
	}
	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/store-terms/accept", nil, acme.owner.ID, testID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if n := countAcceptances(t, pool, acme.tenant.ID); n != 1 {
		t.Fatalf("acceptances of the organization = %d, want 1", n)
	}
	if n := countAcceptances(t, pool, testID); n != 0 {
		t.Fatalf("the test organization has its own record (%d)", n)
	}
	testutil.AssertStatus(t, acme.do(t, router, "GET", "/api/about", nil), http.StatusOK)

	var demoID int64
	if err := pool.QueryRow(context.Background(),
		`INSERT INTO tenants (name, slug, status, kind) VALUES ('Demo', 'demo-org', 'approved', 'demo') RETURNING id`).
		Scan(&demoID); err != nil {
		t.Fatal(err)
	}
	guide := testutil.SeedUserWithRole(t, q, demoID, "guide@demo.test", "pass", "owner")
	testutil.AssertStatus(t, testutil.DoRequestWithRole(t, router, "GET", "/api/about", nil, guide.ID, demoID, "owner"), http.StatusOK)

	// Only the kind exempts: an ordinary organization named like the demo,
	// and a vendor organization, are held.
	lookalike := newOrg(t, q, "Demo")
	vendor := testutil.SeedVendorTenant(t, q, acme.tenant.ID, "Acme Vendor")
	vendorAdmin := testutil.SeedUserWithRole(t, q, vendor.ID, "admin@vendor.test", "pass", "admin")
	for _, who := range []struct{ user, tenant int64 }{{lookalike.owner.ID, lookalike.tenant.ID}, {vendorAdmin.ID, vendor.ID}} {
		if st := status(t, router, who.user, who.tenant, "owner"); !st.SignInRequired {
			t.Fatalf("organization %d without the yes = %+v, want held", who.tenant, st)
		}
	}
}

// With the hold off (tests that make organizations without the tick) nobody
// is held, and an owner can still accept.
func TestIntegrationStoreTerms_HoldOff(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithStoreTerms(pool, file.NewMemoryStore(), false)
	acme := newOrg(t, q, "Acme")

	if st := status(t, router, acme.owner.ID, acme.tenant.ID, "owner"); st.SignInRequired || st.Accepted {
		t.Fatalf("status with the hold off = %+v", st)
	}
	testutil.AssertStatus(t, acme.do(t, router, "GET", "/api/about", nil), http.StatusOK)
	testutil.AssertStatus(t, acme.do(t, router, "POST", "/api/store-terms/accept", nil), http.StatusOK)
	if n := countAcceptances(t, pool, acme.tenant.ID); n != 1 {
		t.Fatalf("acceptances = %d, want 1", n)
	}
}

// The sign-in page's settings give the Store Terms as the one paper the tick
// of a new organization shows, its name a link to the Store's Terms page.
func TestIntegrationStoreTerms_ConfigNamesThePaper(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithStoreTerms(pool, file.NewMemoryStore(), true)
	rec := testutil.DoRequest(t, router, "GET", "/api/auth/config", nil, 0, 0)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var body struct {
		StoreTerms storeapi.Paper `json:"store_terms"`
	}
	testutil.DecodeJSON(t, rec, &body)
	want := storeapi.Paper{ID: storeapi.PaperStoreTerms, Name: storeterms.TermsName, URL: storeterms.TermsURL(config.DefaultAppStoreURL), Accept: true}
	if body.StoreTerms != want {
		t.Fatalf("store_terms = %+v, want %+v", body.StoreTerms, want)
	}
}
