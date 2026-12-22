package appstore_test

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"openloc/internal/appstore"
	"openloc/internal/auth"
	"openloc/internal/storeterms"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

// termsStatus is the Store Terms status as role sees it.
func termsStatus(t *testing.T, router http.Handler, userID, tenantID int64, role string) storeterms.Status {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, router, "GET", "/api/store-terms", nil, userID, tenantID, role)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var body struct{ Data storeterms.Status }
	testutil.DecodeJSON(t, rec, &body)
	return body.Data
}

func changedIDs(st storeterms.Status) string {
	ids := make([]string, len(st.Changed))
	for i, p := range st.Changed {
		ids[i] = p.ID + "@" + p.Version
	}
	return strings.Join(ids, ",")
}

// On a self-hosted server: a server that is not connected never asks the
// Store; a connected one reads the Store Terms' version after its daily
// report. An acceptance with no version, ticked after the version's day,
// takes it silently; a later version shows the banner to owners and admins only,
// blocks nobody, and an owner's or admin's accept clears it for the whole
// organization, recording the version, who and when. A failed read shows
// nothing.
func TestIntegrationAppStore_StoreTermsBanner(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	store.notShared = true
	router, svc := apptest.NewTestRouterWithAppStoreAndTerms(t, pool,
		appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL}, nil, true, nil)
	ctx := testutil.Ctx()

	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner").ID
	admin := testutil.SeedUserWithRole(t, q, acme.ID, "admin@acme.example", "pw", "admin").ID
	linguist := testutil.SeedUserWithRole(t, q, acme.ID, "ling@acme.example", "pw", "linguist").ID
	// Accepted at setup, before the server knew any version.
	if err := auth.RecordStoreTerms(ctx, q, acme.ID, owner, ""); err != nil {
		t.Fatal(err)
	}
	// Another organization, which accepted the same way.
	initech := testutil.SeedTenant(t, q, "Initech")
	initechOwner := testutil.SeedUserWithRole(t, q, initech.ID, "owner@initech.example", "pw", "owner").ID
	if err := auth.RecordStoreTerms(ctx, q, initech.ID, initechOwner, ""); err != nil {
		t.Fatal(err)
	}
	daily := func() {
		t.Helper()
		if err := svc.HandleHeartbeat(ctx, nil); err != nil {
			t.Fatal(err)
		}
	}
	versionOf := func(tenantID int64) string {
		var v *string
		if err := pool.QueryRow(context.Background(), `SELECT terms_version FROM store_terms_acceptances WHERE tenant_id = $1`, tenantID).Scan(&v); err != nil {
			t.Fatal(err)
		}
		if v == nil {
			return ""
		}
		return *v
	}
	version := func() string { return versionOf(acme.ID) }

	// Not connected: no call to the Store, nothing shown.
	store.terms = &storeapi.Terms{Version: "2026-12-19", Markdown: "# Terms"}
	daily()
	if store.termsReads != 0 {
		t.Fatalf("a server that is not connected read the Store Terms %d times", store.termsReads)
	}
	if st := termsStatus(t, router, owner, acme.ID, "owner"); len(st.Changed) != 0 {
		t.Fatalf("banner on a server that is not connected: %s", changedIDs(st))
	}
	connectThroughStore(t, router, store, owner, acme.ID)

	// A failed read keeps what the server knew: nothing.
	store.terms = nil
	daily()
	if store.termsReads != 1 || version() != "" {
		t.Fatalf("after a failed read: %d reads, record version %q", store.termsReads, version())
	}
	if st := termsStatus(t, router, owner, acme.ID, "owner"); len(st.Changed) != 0 {
		t.Fatalf("banner with no known version: %s", changedIDs(st))
	}

	// The first version learned: the record takes it, no banner.
	store.terms = &storeapi.Terms{Version: "2026-12-19", Markdown: "# Terms"}
	daily()
	if version() != "2026-12-19" {
		t.Fatalf("record version after the first read = %q, want 2026-12-19", version())
	}
	if st := termsStatus(t, router, owner, acme.ID, "owner"); len(st.Changed) != 0 {
		t.Fatalf("banner for the version the organization took: %s", changedIDs(st))
	}

	// A newer version: owners and admins see the banner; nobody is held.
	store.terms = &storeapi.Terms{Version: "2027-01-05", Markdown: "# Terms"}
	daily()
	for _, u := range []struct {
		id   int64
		role string
	}{{owner, "owner"}, {admin, "admin"}} {
		if got := changedIDs(termsStatus(t, router, u.id, acme.ID, u.role)); got != "store-terms@2027-01-05" {
			t.Fatalf("%s banner = %q, want store-terms@2027-01-05", u.role, got)
		}
		testutil.AssertStatus(t, request(t, router, "GET", "/api/about", u.id, acme.ID, u.role), http.StatusOK)
	}
	if st := termsStatus(t, router, linguist, acme.ID, "linguist"); len(st.Changed) != 0 || st.SignInRequired {
		t.Fatalf("a linguist sees %+v", st)
	}
	testutil.AssertStatus(t, request(t, router, "GET", "/api/about", linguist, acme.ID, "linguist"), http.StatusOK)

	// A linguist cannot accept; a stale version is refused; the admin's
	// accept clears the banner for the organization.
	accept := func(userID int64, role, version string) int {
		return testutil.DoRequestWithRole(t, router, "POST", "/api/store-terms/accept",
			rawJSON(`{"accept_papers": [{"id": "store-terms", "version": "`+version+`"}]}`), userID, acme.ID, role).Code
	}
	if c := accept(linguist, "linguist", "2027-01-05"); c != http.StatusForbidden {
		t.Fatalf("a linguist accepts: %d", c)
	}
	if c := accept(admin, "admin", "2026-12-19"); c != http.StatusConflict {
		t.Fatalf("an accept of the old version: %d", c)
	}
	before := time.Now().Add(-time.Second)
	if c := accept(admin, "admin", "2027-01-05"); c != http.StatusOK {
		t.Fatalf("the accept: %d", c)
	}
	var by int64
	var at time.Time
	if err := pool.QueryRow(context.Background(), `SELECT user_id, accepted_at FROM store_terms_acceptances WHERE tenant_id = $1`, acme.ID).Scan(&by, &at); err != nil {
		t.Fatal(err)
	}
	if version() != "2027-01-05" || by != admin || at.Before(before) {
		t.Fatalf("record = %q by %d at %v; want 2027-01-05 by the admin %d, now", version(), by, at, admin)
	}
	if st := termsStatus(t, router, owner, acme.ID, "owner"); len(st.Changed) != 0 {
		t.Fatalf("banner after the admin's accept: %s", changedIDs(st))
	}
	// Initech's record and banner stay as they were.
	var initechBy int64
	if err := pool.QueryRow(context.Background(), `SELECT user_id FROM store_terms_acceptances WHERE tenant_id = $1`, initech.ID).Scan(&initechBy); err != nil {
		t.Fatal(err)
	}
	if versionOf(initech.ID) != "2026-12-19" || initechBy != initechOwner {
		t.Fatalf("Initech's record after Acme's accept = %q by %d", versionOf(initech.ID), initechBy)
	}
	if got := changedIDs(termsStatus(t, router, initechOwner, initech.ID, "owner")); got != "store-terms@2027-01-05" {
		t.Fatalf("Initech's banner after Acme's accept = %q", got)
	}

	// An acceptance made while the server knows a version takes that
	// version.
	globex := testutil.SeedTenant(t, q, "Globex")
	globexOwner := testutil.SeedUserWithRole(t, q, globex.ID, "owner@globex.example", "pw", "owner").ID
	testutil.AssertStatus(t, testutil.DoRequestWithRole(t, router, "POST", "/api/store-terms/accept", nil, globexOwner, globex.ID, "owner"), http.StatusOK)
	if st := termsStatus(t, router, globexOwner, globex.ID, "owner"); !st.Accepted || len(st.Changed) != 0 {
		t.Fatalf("Globex after its first accept = %+v", st)
	}
	if v := versionOf(globex.ID); v != "2027-01-05" {
		t.Fatalf("Globex's record version = %q, want 2027-01-05", v)
	}
}

// On a shared server the hosted papers follow the same rule: a newer version
// of a paper the organization accepts shows the banner (a vendor
// organization accepts only the Store Terms; the demo organization never
// sees it), and the accept writes the new versions into the organization's
// tick, also when given in its test organization; the next report carries
// them. Another organization's tick stays as it was.
func TestIntegrationAppStore_HostedPapersBanner(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	store.plan = storeapi.PlanHosted
	router, svc := apptest.NewTestRouterWithAppStoreAndTerms(t, pool,
		appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, []string{"ops@example.com"}, true, nil)
	ctx := testutil.Ctx()
	if err := svc.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}
	tick := func(userID, tenantID int64) {
		t.Helper()
		testutil.AssertStatus(t, testutil.DoRequestWithRole(t, router, "POST", "/api/store-terms/accept", rawJSON(`{`+tickPapers+`}`), userID, tenantID, "owner"), http.StatusOK)
	}
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner").ID
	tick(owner, acme.ID)
	globex := testutil.SeedTenant(t, q, "Globex")
	globexOwner := testutil.SeedUserWithRole(t, q, globex.ID, "owner@globex.example", "pw", "owner").ID
	tick(globexOwner, globex.ID)
	vendor := testutil.SeedVendorTenant(t, q, acme.ID, "Acme Vendor")
	vendorAdmin := testutil.SeedUserWithRole(t, q, vendor.ID, "admin@vendor.example", "pw", "admin").ID
	if err := auth.RecordStoreTerms(ctx, q, vendor.ID, vendorAdmin, testPapers[0].Version); err != nil {
		t.Fatal(err)
	}
	var demoID int64
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (name, slug, status, kind) VALUES ('Demo', 'demo-banner', 'approved', 'demo') RETURNING id`).Scan(&demoID); err != nil {
		t.Fatal(err)
	}
	guide := testutil.SeedUserWithRole(t, q, demoID, "guide@demo.example", "pw", "owner").ID
	// Even with a record of the old version, the demo is never asked.
	if err := auth.RecordStoreTerms(ctx, q, demoID, guide, testPapers[0].Version); err != nil {
		t.Fatal(err)
	}
	if st := termsStatus(t, router, owner, acme.ID, "owner"); st.SignInRequired || len(st.Changed) != 0 {
		t.Fatalf("after the tick = %+v", st)
	}

	// The Store changes every paper; only the ones accepted ask.
	store.papers = []storeapi.Paper{testPapers[0], testPapers[1], testPapers[2]}
	for i := range store.papers {
		store.papers[i].Version = "2027-01-05"
	}
	if err := svc.HandleHeartbeat(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if store.termsReads != 0 {
		t.Fatalf("a shared server read the Store Terms %d times; its papers carry the version", store.termsReads)
	}
	const both = "store-terms@2027-01-05,hosted-terms@2027-01-05"
	if got := changedIDs(termsStatus(t, router, owner, acme.ID, "owner")); got != both {
		t.Fatalf("banner = %q, want %s", got, both)
	}
	if got := changedIDs(termsStatus(t, router, vendorAdmin, vendor.ID, "admin")); got != "store-terms@2027-01-05" {
		t.Fatalf("vendor banner = %q, want the Store Terms only", got)
	}
	if st := termsStatus(t, router, guide, demoID, "owner"); len(st.Changed) != 0 {
		t.Fatalf("demo banner = %s", changedIDs(st))
	}
	testutil.AssertStatus(t, request(t, router, "GET", "/api/about", owner, acme.ID, "owner"), http.StatusOK)

	// Acme's owner accepts in its test organization: the tick of Acme takes
	// the new versions; Globex's stays as it was.
	testOrg, err := auth.EnsureTestOrg(ctx, pool, acme.ID)
	if err != nil {
		t.Fatal(err)
	}
	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/store-terms/accept",
		rawJSON(`{"accept_papers": [{"id": "store-terms", "version": "2027-01-05"}, {"id": "hosted-terms", "version": "2027-01-05"}]}`), owner, testOrg, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if st := termsStatus(t, router, owner, acme.ID, "owner"); len(st.Changed) != 0 {
		t.Fatalf("banner after the accept: %s", changedIDs(st))
	}
	var termsVersion string
	if err := pool.QueryRow(ctx, `SELECT terms_version FROM store_terms_acceptances WHERE tenant_id = $1`, acme.ID).Scan(&termsVersion); err != nil || termsVersion != "2027-01-05" {
		t.Fatalf("Acme's Store Terms record = %q, %v; want 2027-01-05", termsVersion, err)
	}
	if got := changedIDs(termsStatus(t, router, globexOwner, globex.ID, "owner")); got != both {
		t.Fatalf("Globex's banner after Acme's accept = %q, want %s", got, both)
	}
	report, err := svc.Report(ctx, "OpenLoc", "ops@openloc.example", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	papersOf := map[string]map[string]string{}
	for _, o := range report.Organizations {
		papersOf[o.ID] = map[string]string{}
		for _, p := range o.Papers {
			papersOf[o.ID][p.ID] = p.Version
		}
	}
	a, g := papersOf[strconv.FormatInt(acme.ID, 10)], papersOf[strconv.FormatInt(globex.ID, 10)]
	if a[storeapi.PaperHostedTerms] != "2027-01-05" || a[storeapi.PaperStoreTerms] != "2027-01-05" || a[storeapi.PaperHostedPrivacy] != "2026-12-11" {
		t.Fatalf("Acme's papers in the report = %v", a)
	}
	if g[storeapi.PaperHostedTerms] != "2026-12-11" || g[storeapi.PaperStoreTerms] != "2026-11-27" {
		t.Fatalf("Globex's papers in the report = %v", g)
	}
}

// A tick saved while the server knew no version takes the version the
// server learns later only when the tick is not older than that version: a
// tick from before shows the banner for it. The version is read after Sync
// now too, not only after the daily report.
func TestIntegrationAppStore_StoreTermsOlderTick(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	store.notShared = true
	router, svc := apptest.NewTestRouterWithAppStoreAndTerms(t, pool,
		appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL}, nil, true, nil)
	ctx := testutil.Ctx()

	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner").ID
	early := testutil.SeedTenant(t, q, "Early")
	earlyOwner := testutil.SeedUserWithRole(t, q, early.ID, "owner@early.example", "pw", "owner").ID
	for _, o := range []struct{ tenant, user int64 }{{acme.ID, owner}, {early.ID, earlyOwner}} {
		if err := auth.RecordStoreTerms(ctx, q, o.tenant, o.user, ""); err != nil {
			t.Fatal(err)
		}
	}
	// Early ticked while an older version was in force, before the server
	// connected.
	testutil.Exec(t, pool, `UPDATE store_terms_acceptances SET accepted_at = '2026-11-01T10:00:00Z' WHERE tenant_id = $1`, early.ID)
	connectThroughStore(t, router, store, owner, acme.ID)

	store.terms = &storeapi.Terms{Version: "2026-12-19", Markdown: "# Terms"}
	if err := svc.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if v, err := svc.StoreTermsVersion(ctx); err != nil || v != "2026-12-19" {
		t.Fatalf("version after Sync now = %q, %v; want 2026-12-19", v, err)
	}
	versionOf := func(tenantID int64) *string {
		var v *string
		if err := pool.QueryRow(ctx, `SELECT terms_version FROM store_terms_acceptances WHERE tenant_id = $1`, tenantID).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v := versionOf(acme.ID); v == nil || *v != "2026-12-19" {
		t.Fatalf("Acme's tick, made after the version, = %v; want 2026-12-19", v)
	}
	if v := versionOf(early.ID); v != nil {
		t.Fatalf("Early's older tick took the version %q", *v)
	}
	if got := changedIDs(termsStatus(t, router, earlyOwner, early.ID, "owner")); got != "store-terms@2026-12-19" {
		t.Fatalf("Early's banner = %q, want store-terms@2026-12-19", got)
	}
	if st := termsStatus(t, router, owner, acme.ID, "owner"); len(st.Changed) != 0 {
		t.Fatalf("Acme's banner = %s, want none", changedIDs(st))
	}

	// A version with no date gives no record a version and asks nothing of
	// a record without one; the server still keeps it.
	late := testutil.SeedTenant(t, q, "Late")
	lateOwner := testutil.SeedUserWithRole(t, q, late.ID, "owner@late.example", "pw", "owner").ID
	if err := auth.RecordStoreTerms(ctx, q, late.ID, lateOwner, ""); err != nil {
		t.Fatal(err)
	}
	store.terms = &storeapi.Terms{Version: "v7", Markdown: "# Terms"}
	if err := svc.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if v, err := svc.StoreTermsVersion(ctx); err != nil || v != "v7" {
		t.Fatalf("version after an undated read = %q, %v; want v7", v, err)
	}
	if v := versionOf(late.ID); v != nil {
		t.Fatalf("a record with no version took the undated version %q", *v)
	}
	if st := termsStatus(t, router, lateOwner, late.ID, "owner"); len(st.Changed) != 0 {
		t.Fatalf("banner for an undated version on a record with none = %s", changedIDs(st))
	}
	store.terms = &storeapi.Terms{Version: "2026-12-19", Markdown: "# Terms"}
	if err := svc.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/store-terms/accept",
		rawJSON(`{"accept_papers": [{"id": "store-terms", "version": "2026-12-19"}]}`), earlyOwner, early.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if v := versionOf(early.ID); v == nil || *v != "2026-12-19" {
		t.Fatalf("Early's record after its accept = %v", v)
	}
	if st := termsStatus(t, router, earlyOwner, early.ID, "owner"); len(st.Changed) != 0 {
		t.Fatalf("Early's banner after its accept = %s", changedIDs(st))
	}
}
