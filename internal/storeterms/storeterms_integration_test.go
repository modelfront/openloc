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
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/storeterms"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

var shipped = &storeapi.Terms{Version: "2026-12-01", Markdown: "# OpenLoc Integration Store Terms\n\nUse the Store fairly."}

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
	connID int64
}

// newOrg seeds an organization with an owner and a DeepL connection to the
// stub.
func newOrg(t *testing.T, router http.Handler, q db.Querier, name, stub string) org {
	t.Helper()
	tenant := testutil.SeedTenant(t, q, name)
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@"+tenant.Slug+".test", "pass", "owner")
	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/ai/vendors/deepl/connections",
		map[string]any{"base_url": stub}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var conn struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &conn)
	return org{tenant: tenant, owner: owner, connID: conn.Data.ID}
}

func (o org) addKey(t *testing.T, router http.Handler, name string, accept bool) *httptest.ResponseRecorder {
	t.Helper()
	body := map[string]any{"name": name, "api_key": "dk-" + name, "connection_id": o.connID}
	if accept {
		body["accept_store_terms"] = true
	}
	return testutil.DoRequestWithRole(t, router, "POST", "/api/ai/vendors/deepl/tokens", body, o.owner.ID, o.tenant.ID, "owner")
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

// The first key for a pre-installed integration needs the yes; with it the
// server records who, when and which version together with the key; the
// second key asks nothing; another organization accepts for itself; a key
// for a provider that is not pre-installed never asks.
func TestIntegrationStoreTerms_FirstKey(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithStoreTerms(pool, file.NewMemoryStore(), shipped)
	stub := vendorStub(t)

	// Before DeepL is pre-installed, its key asks nothing.
	early := newOrg(t, router, q, "Early", stub)
	testutil.AssertStatus(t, early.addKey(t, router, "Before", false), http.StatusCreated)
	testutil.PreinstallMT(t, q, "deepl")

	acme := newOrg(t, router, q, "Acme", stub)
	st := status(t, router, acme.owner.ID, acme.tenant.ID, "owner")
	if !st.Shipped || st.Accepted || st.SignInRequired || st.Version != shipped.Version || st.Markdown != shipped.Markdown {
		t.Fatalf("status before the first key = %+v", st)
	}
	if len(st.Preinstalled) != 1 || st.Preinstalled[0] != "deepl" {
		t.Fatalf("preinstalled = %v, want [deepl]", st.Preinstalled)
	}

	rec := acme.addKey(t, router, "Prod", false)
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), `"field":"accept_store_terms"`) {
		t.Fatalf("refusal does not name the box: %s", rec.Body)
	}
	if n := countKeys(t, pool, acme.tenant.ID); n != 0 {
		t.Fatalf("a key without the yes was saved (%d keys)", n)
	}
	if n := countAcceptances(t, pool, acme.tenant.ID); n != 0 {
		t.Fatalf("a refused key recorded an acceptance")
	}

	before := time.Now().Add(-time.Second)
	testutil.AssertStatus(t, acme.addKey(t, router, "Prod", true), http.StatusCreated)
	var userID int64
	var version string
	var at time.Time
	if err := pool.QueryRow(context.Background(),
		`SELECT user_id, terms_version, accepted_at FROM store_terms_acceptances WHERE tenant_id = $1`, acme.tenant.ID).
		Scan(&userID, &version, &at); err != nil {
		t.Fatal(err)
	}
	if userID != acme.owner.ID || version != shipped.Version || at.Before(before) {
		t.Fatalf("record = user %d, version %q, at %v; want user %d, version %q, now", userID, version, at, acme.owner.ID, shipped.Version)
	}

	// The second key asks nothing.
	testutil.AssertStatus(t, acme.addKey(t, router, "Second", false), http.StatusCreated)
	if st := status(t, router, acme.owner.ID, acme.tenant.ID, "owner"); !st.Accepted || st.AcceptedVersion != shipped.Version || len(st.Preinstalled) != 0 {
		t.Fatalf("status after accepting = %+v", st)
	}

	// Another organization accepts for itself.
	globex := newOrg(t, router, q, "Globex", stub)
	if st := status(t, router, globex.owner.ID, globex.tenant.ID, "owner"); st.Accepted {
		t.Fatal("another organization's yes counted for Globex")
	}
	testutil.AssertStatus(t, globex.addKey(t, router, "Prod", false), http.StatusBadRequest)
}

// An operator signed in as the organization cannot give its yes with the
// first key: 403, no acceptance, no key.
func TestIntegrationStoreTerms_ImpersonatedFirstKey(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithStoreTerms(pool, file.NewMemoryStore(), shipped)
	testutil.PreinstallMT(t, q, "deepl")
	acme := newOrg(t, router, q, "Acme", vendorStub(t))
	imp, err := auth.GenerateImpersonationToken(auth.Session{}, acme.owner.ID, acme.tenant.ID, auth.RoleOwner, testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	rec := testutil.DoRequestWithRawToken(t, router, "POST", "/api/ai/vendors/deepl/tokens",
		map[string]any{"name": "Prod", "api_key": "dk-prod", "connection_id": acme.connID, "accept_store_terms": true}, imp)
	testutil.AssertStatus(t, rec, http.StatusForbidden)
	if !strings.Contains(rec.Body.String(), `"code":"store_terms_impersonated"`) {
		t.Fatalf("refusal = %s, want store_terms_impersonated", rec.Body)
	}
	if n := countAcceptances(t, pool, acme.tenant.ID); n != 0 {
		t.Fatal("an operator's yes was recorded")
	}
	if n := countKeys(t, pool, acme.tenant.ID); n != 0 {
		t.Fatalf("an operator's first key was saved (%d keys)", n)
	}
}

// The yes and the key are one transaction: a key that fails to save leaves
// no acceptance behind.
func TestIntegrationStoreTerms_YesAndKeyTogether(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	noTerms := apptest.NewTestRouterWithStoreTerms(pool, file.NewMemoryStore(), nil)
	router := apptest.NewTestRouterWithStoreTerms(pool, file.NewMemoryStore(), shipped)
	stub := vendorStub(t)
	acme := newOrg(t, router, q, "Acme", stub)
	// A key named "Prod" saved before DeepL was pre-installed.
	testutil.AssertStatus(t, acme.addKey(t, noTerms, "Prod", false), http.StatusCreated)
	testutil.PreinstallMT(t, q, "deepl")

	testutil.AssertStatus(t, acme.addKey(t, router, "Prod", true), http.StatusConflict)
	if n := countAcceptances(t, pool, acme.tenant.ID); n != 0 {
		t.Fatal("the yes was kept although its key was not saved")
	}
	testutil.AssertStatus(t, acme.addKey(t, router, "Other", true), http.StatusCreated)
	if n := countAcceptances(t, pool, acme.tenant.ID); n != 1 {
		t.Fatalf("acceptances = %d, want 1", n)
	}
}

// Only an owner or admin accepts; a manager or a linguist gets 403 and no
// record.
func TestIntegrationStoreTerms_WhoMayAccept(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithStoreTerms(pool, file.NewMemoryStore(), shipped)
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
	if !out.Data.Accepted || out.Data.AcceptedVersion != shipped.Version {
		t.Fatalf("accept answered %+v", out.Data)
	}
}

// A newer version of the terms asks nothing again: the record keeps the
// version first accepted.
func TestIntegrationStoreTerms_NewVersionKeepsTheFirst(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.test", "pass", "owner")

	if err := storeterms.New(q, pool, shipped).Accept(ctx, tenant.ID, owner.ID); err != nil {
		t.Fatal(err)
	}
	newer := storeterms.New(q, pool, &storeapi.Terms{Version: "2027-01-01", Markdown: "# New"})
	if err := newer.Accept(ctx, tenant.ID, owner.ID); err != nil {
		t.Fatal(err)
	}
	st, err := newer.Status(ctx, tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Accepted || st.AcceptedVersion != shipped.Version || st.Version != "2027-01-01" {
		t.Fatalf("status under newer terms = %+v", st)
	}
	if pending, err := newer.KeyNeedsTerms(ctx, tenant.ID, "deepl"); err != nil || pending {
		t.Fatalf("KeyNeedsTerms under newer terms = %v, %v", pending, err)
	}
}

// With no terms in the image there is no step: keys for a pre-installed
// integration save without the yes, and nobody is held at sign-in.
func TestIntegrationStoreTerms_NoTermsNoStep(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithStoreTerms(pool, file.NewMemoryStore(), nil)
	testutil.PreinstallMT(t, q, "deepl")
	acme := newOrg(t, router, q, "Acme", vendorStub(t))
	holdAtSignIn(t, pool, acme.tenant.ID)

	if st := status(t, router, acme.owner.ID, acme.tenant.ID, "owner"); st.Shipped || st.SignInRequired {
		t.Fatalf("status without terms = %+v", st)
	}
	testutil.AssertStatus(t, acme.addKey(t, router, "Prod", false), http.StatusCreated)
	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/store-terms/accept", nil, acme.owner.ID, acme.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusConflict)
	if n := countAcceptances(t, pool, acme.tenant.ID); n != 0 {
		t.Fatal("an acceptance was recorded without terms")
	}
}

// holdAtSignIn lists tenantID as the migration lists an organization that
// existed before the step.
func holdAtSignIn(t *testing.T, pool *pgxpool.Pool, tenantID int64) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `INSERT INTO store_terms_signin_required (tenant_id) VALUES ($1)`, tenantID); err != nil {
		t.Fatal(err)
	}
}
