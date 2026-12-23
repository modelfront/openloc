package appstore_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/appstore"
	"openloc/internal/auth"
	"openloc/internal/config"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// newEURouter is a shared EU server that links to the US one, with its Store
// answer in.
func newEURouter(t *testing.T, pool *pgxpool.Pool, store *fakeStore) chi.Router {
	t.Helper()
	router, svc := apptest.NewTestRouterInRegion(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted},
		"eu", []config.HostingInstance{{Region: "us", URL: "https://us.openloc.example"}})
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	return router
}

// A person learns in which region their email domain has its organization,
// unless it has an active one here, and learns nothing about another domain.
func TestIntegrationAppStore_OtherRegion(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	us := []string{"US.openloc.example"} // hosts compare without case
	store.elsewhere = map[string][]string{"acme.example": us, "active.example": us, "refused.example": us, "off.example": us,
		"unlinked.example": {"asia.openloc.example"}, "gmail.com": us}
	router := newEURouter(t, pool, store)
	testutil.SeedDomainTenant(t, q, "active.example", "active.example", "approved")
	refused := testutil.SeedDomainTenant(t, q, "refused.example", "refused.example", "pending")
	off := testutil.SeedDomainTenant(t, q, "off.example", "off.example", "suspended")
	outsider := testutil.SeedUserWithRole(t, q, off.ID, "bob@acme.example", "pw", "linguist")
	owner := testutil.SeedUserWithRole(t, q, refused.ID, "owner@refused.example", "pw", "owner")
	identity := func(email string) string { return testutil.IdentityJWT(testutil.SeedIdentity(t, q, email).ID) }
	operator, err := auth.GenerateImpersonationToken(auth.Session{}, owner.ID, refused.ID, auth.RoleOwner, testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]struct {
		token string
		want  bool
	}{
		"no organization here":                 {identity("ana@acme.example"), true},
		"the one here got no trial, its owner": {testutil.TestJWTWithRole(owner.ID, refused.ID, "owner"), true},
		"the one here got no trial, a person":  {identity("new@refused.example"), true},
		"the one here is turned off":           {identity("new@off.example"), true},
		"signed in to another company's":       {testutil.TestJWTWithRole(outsider.ID, off.ID, "linguist"), false},
		"an active one here":                   {identity("new@active.example"), false},
		"none anywhere":                        {identity("new@nobody.example"), false},
		"a server this one does not link to":   {identity("new@unlinked.example"), false},
		"a personal email":                     {identity("ana@gmail.com"), false},
		"an operator":                          {operator, false},
	} {
		rec := testutil.DoRequestWithRawToken(t, router, "GET", "/api/auth/other-region", nil, c.token)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var out struct {
			Data struct {
				Instance *config.HostingInstance `json:"instance"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &out)
		got := out.Data.Instance
		if c.want != (got != nil) || got != nil && *got != (config.HostingInstance{Region: "us", URL: "https://us.openloc.example"}) {
			t.Errorf("%s: %+v, want the US %v", name, got, c.want)
		}
	}
	for _, f := range store.finds {
		if f.InstanceID != hosted.InstanceID || f.Secret != hosted.Secret || strings.Contains(f.EmailDomain, "@") {
			t.Errorf("asked the Store %+v, want this server's credentials and a domain only", f)
		}
		if f.EmailDomain == "gmail.com" || f.EmailDomain == "active.example" {
			t.Errorf("asked the Store about %s for nothing", f.EmailDomain)
		}
	}
	if rec := testutil.DoRequestWithRawToken(t, router, "GET", "/api/auth/other-region", nil, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("signed out: %d, want 401", rec.Code)
	}
}

// A server the Store does not share asks about nobody.
func TestIntegrationAppStore_OtherRegionNotShared(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	store.notShared = true
	store.elsewhere = map[string][]string{"acme.example": {"us.openloc.example"}}
	router := newEURouter(t, pool, store)
	person := testutil.IdentityJWT(testutil.SeedIdentity(t, q, "ana@acme.example").ID)
	rec := testutil.DoRequestWithRawToken(t, router, "GET", "/api/auth/other-region", nil, person)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"instance":null`) || len(store.finds) != 0 {
		t.Errorf("not shared: %s, asked the Store %v", rec.Body, store.finds)
	}
}

// Nobody makes a second organization in the wrong region. A Store that fails
// stops no sign-up.
func TestIntegrationAppStore_CreateOrgInTheWrongRegion(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	store.elsewhere = map[string][]string{"acme.example": {"us.openloc.example"}, "globex.example": {"us.openloc.example"}}
	router := newEURouter(t, pool, store)

	rec := postSignUp(t, router, q, "ana@acme.example", `{`+tickPapers+`}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"other_region"`) ||
		!strings.Contains(rec.Body.String(), "Your organization is on US hosting. Switch to US to join it.") {
		t.Fatalf("create in the wrong region: %d %s", rec.Code, rec.Body)
	}
	domain := "acme.example"
	if _, err := q.GetTenantByDomain(testutil.Ctx(), &domain); err == nil {
		t.Fatal("the refused sign-up left an organization")
	}
	createOrg(t, router, q, "ana@new.example")

	store.findFails = true
	person := testutil.IdentityJWT(testutil.SeedIdentity(t, q, "bob@globex.example").ID)
	if rec := testutil.DoRequestWithRawToken(t, router, "GET", "/api/auth/other-region", nil, person); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("other region with the Store down: %d, want 503", rec.Code)
	}
	createOrg(t, router, q, "ana@globex.example")
}

// The report names each organization's own email domain on a shared server
// only, and leaves out a value the Store would refuse the report for.
func TestIntegrationAppStore_ReportEmailDomain(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	testutil.SeedDomainTenant(t, q, "acme.example", "acme.example", "approved")
	testutil.SeedDomainTenant(t, q, "not a domain", "not a domain", "approved")
	testutil.SeedTenant(t, q, "No domain")
	domains := func(notShared bool) map[string]string {
		t.Helper()
		store := newFakeStore(t)
		store.notShared = notShared
		_, svc := apptest.NewTestRouterWithAppStoreAndTerms(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil, false, nil)
		// The first answer says whether the server is shared; the next
		// report follows it.
		for i := range 2 {
			at := time.Now().AddDate(0, 0, i)
			svc.SetHeartbeatNow(func() time.Time { return at })
			if err := svc.Heartbeat(testutil.Ctx()); err != nil {
				t.Fatal(err)
			}
		}
		out := map[string]string{}
		for _, o := range store.reports[len(store.reports)-1].Report.Organizations {
			if o.EmailDomain != "" {
				out[o.Name] = o.EmailDomain
			}
		}
		return out
	}
	if got := domains(false); len(got) != 1 || got["acme.example"] != "acme.example" {
		t.Errorf("shared server: %v, want only acme.example", got)
	}
	if got := domains(true); len(got) != 0 {
		t.Errorf("a server the Store does not share sends %v", got)
	}
}
