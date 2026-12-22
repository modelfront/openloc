package appstore_test

import (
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

// On a shared server, an organization that never ticked the papers is held,
// with its test organization, until an owner or admin ticks them as the
// page showed them; members wait. Every plan ticks; a vendor organization
// that accepted the Store Terms is never held for the papers. A tick given in the test organization counts for its
// organization. The tick records the Store Terms too, goes to the Store with
// each report and with a waiting trial's start (after the tick), and a
// server the Store does not share holds nobody for the papers.
func TestIntegrationAppStore_HostedPapersHold(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	store.plan = storeapi.PlanHosted
	router, svc := apptest.NewTestRouterWithAppStoreAndTerms(t, pool,
		appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, []string{"ops@example.com"},
		true, nil)
	ctx := testutil.Ctx()

	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner").ID
	linguist := testutil.SeedUserWithRole(t, q, acme.ID, "ling@acme.example", "pw", "linguist").ID
	testOrg, err := auth.EnsureTestOrg(ctx, pool, acme.ID)
	if err != nil {
		t.Fatal(err)
	}
	big := testutil.SeedTenant(t, q, "Big")
	bigOwner := testutil.SeedUserWithRole(t, q, big.ID, "owner@big.example", "pw", "owner").ID
	bigUser := testutil.SeedUserWithRole(t, q, big.ID, "ling@big.example", "pw", "linguist").ID
	bigTest, err := auth.EnsureTestOrg(ctx, pool, big.ID)
	if err != nil {
		t.Fatal(err)
	}
	vendor := testutil.SeedVendorTenant(t, q, acme.ID, "Acme Vendor")
	if err := auth.RecordStoreTerms(ctx, q, vendor.ID, 0, ""); err != nil {
		t.Fatal(err)
	}
	vendorUser := testutil.SeedUserWithRole(t, q, vendor.ID, "ling@vendor.example", "pw", "linguist").ID
	id := func(n int64) string { return strconv.FormatInt(n, 10) }
	store.orgs = []storeapi.OrganizationAccess{{ID: id(big.ID), Plan: storeapi.PlanEnterprise, Access: storeapi.Access{State: storeapi.StateActive}}}
	store.trialsWaiting = []string{id(acme.ID)}
	if err := svc.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}

	about := func(userID, tenantID int64, role string) int {
		return request(t, router, "GET", "/api/about", userID, tenantID, role).Code
	}
	rec := request(t, router, "GET", "/api/about", linguist, acme.ID, "linguist")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "must accept the terms") {
		t.Fatalf("a member of an organization that did not tick: %d %s", rec.Code, rec.Body)
	}
	if c := about(owner, testOrg, "owner"); c != http.StatusForbidden {
		t.Fatalf("its test organization: %d", c)
	}
	if c := about(bigUser, big.ID, "linguist"); c != http.StatusForbidden {
		t.Fatalf("an Enterprise organization: %d", c)
	}
	if c := about(vendorUser, vendor.ID, "linguist"); c != http.StatusOK {
		t.Fatalf("a vendor organization: %d", c)
	}

	var st struct{ Data storeterms.Status }
	testutil.DecodeJSON(t, request(t, router, "GET", "/api/store-terms", linguist, acme.ID, "linguist"), &st)
	if !st.Data.SignInRequired || len(st.Data.Papers) != len(testPapers) || st.Data.Papers[1].Name != "Hosted Terms" {
		t.Fatalf("status = %+v", st.Data)
	}

	accept := func(userID int64, role, body string) *http.Response {
		return testutil.DoRequestWithRole(t, router, "POST", "/api/store-terms/accept", rawJSON(body), userID, acme.ID, role).Result()
	}
	if c := accept(linguist, "linguist", `{`+tickPapers+`}`).StatusCode; c != http.StatusForbidden {
		t.Fatalf("a member ticks: %d", c)
	}
	if c := accept(owner, "owner", `{"accept_store_terms": true}`).StatusCode; c != http.StatusBadRequest {
		t.Fatalf("the Store Terms alone: %d", c)
	}
	if c := accept(owner, "owner", `{"accept_papers": [{"id": "store-terms", "version": "2026-11-27"}]}`).StatusCode; c != http.StatusConflict {
		t.Fatalf("a tick on another list: %d", c)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM hosted_papers_acceptances`); n != 0 || len(store.signups) != 0 {
		t.Fatalf("a refused tick kept %d rows, %d sign-ups", n, len(store.signups))
	}
	if c := accept(owner, "owner", `{`+tickPapers+`}`).StatusCode; c != http.StatusOK {
		t.Fatalf("the tick: %d", c)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM hosted_papers_acceptances h JOIN store_terms_acceptances a USING (tenant_id)
		WHERE tenant_id = $1 AND h.user_id = $2 AND a.user_id = $2 AND a.terms_version = '2026-11-27'`, acme.ID, owner); n != 1 {
		t.Fatal("the tick is not recorded with the Store Terms")
	}
	testutil.AssertStatus(t, request(t, router, "POST", "/api/store-terms/start-trial", owner, acme.ID, "owner"), http.StatusOK)
	if len(store.signups) != 1 || !store.signups[0].Waiting || len(store.signups[0].Papers) != len(testPapers) {
		t.Fatalf("the waiting trial's start = %+v", store.signups)
	}
	if c := about(linguist, acme.ID, "linguist"); c != http.StatusOK {
		t.Fatalf("a member after the tick: %d", c)
	}
	if c := about(owner, testOrg, "owner"); c != http.StatusOK {
		t.Fatalf("the test organization after the tick: %d", c)
	}

	// The tick from the test organization counts for its organization.
	tickIn := func(body string) int {
		return testutil.DoRequestWithRole(t, router, "POST", "/api/store-terms/accept", rawJSON(body), bigOwner, bigTest, "owner").Code
	}
	if c := tickIn(`{"accept_store_terms": true}`); c != http.StatusBadRequest {
		t.Fatalf("the Store Terms alone on the sign-in page: %d", c)
	}
	if c := tickIn(`{` + tickPapers + `}`); c != http.StatusOK {
		t.Fatalf("the tick on the sign-in page: %d", c)
	}
	if c := about(bigUser, big.ID, "linguist"); c != http.StatusOK {
		t.Fatalf("a member after the tick in the test organization: %d", c)
	}

	report, err := svc.Report(ctx, "OpenLoc", "ops@openloc.example", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ticked := map[string]bool{id(acme.ID): true, id(big.ID): true}
	for _, o := range report.Organizations {
		if want := map[bool]int{true: len(testPapers)}[ticked[o.ID]]; len(o.Papers) != want {
			t.Fatalf("report organization %s carries %d papers", o.ID, len(o.Papers))
		}
		delete(ticked, o.ID)
	}
	if len(ticked) > 0 {
		t.Fatalf("the report misses %v", ticked)
	}

	// A server the Store does not share holds nobody for the papers.
	other := testutil.SeedTenant(t, q, "Other")
	otherUser := testutil.SeedUserWithRole(t, q, other.ID, "ling@other.example", "pw", "linguist").ID
	if err := auth.RecordStoreTerms(ctx, q, other.ID, 0, ""); err != nil {
		t.Fatal(err)
	}
	store.notShared = true
	if err := svc.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}
	if c := about(otherUser, other.ID, "linguist"); c != http.StatusOK {
		t.Fatalf("an organization on a server not shared: %d", c)
	}
	// Staff mark the server shared: the organization let in a moment ago
	// is held now.
	store.notShared = false
	if err := svc.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}
	if c := about(otherUser, other.ID, "linguist"); c != http.StatusForbidden {
		t.Fatalf("an organization after the server became shared: %d", c)
	}
}

// rawJSON is a request body that is already JSON.
type rawJSON string

func (r rawJSON) MarshalJSON() ([]byte, error) { return []byte(r), nil }
