package featureuse_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/api"
	"openloc/internal/appstore"
	"openloc/internal/auth"
	"openloc/internal/featureuse"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

const baseURL = "http://openloc.example"

// A server we host: until its first report the Store shares it.
var hosted = appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL,
	Hosted: &appstore.HostedCredentials{InstanceID: "hosted-1", Secret: "hosted-secret", Company: "OpenLoc", AdminEmail: "ops@openloc.example"}}

// countDay is the UTC day the counter counts on in these tests.
var countDay = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

// newCounting is the router and a counter whose clock stays on countDay.
func newCounting(t *testing.T, pool *pgxpool.Pool, cfg appstore.Config, wire ...func(*api.Deps)) (http.Handler, *appstore.Service, *featureuse.Counter) {
	t.Helper()
	router, svc, counter := apptest.NewTestRouterWithFeatureUse(t, pool, cfg, wire...)
	counter.SetNow(func() time.Time { return countDay.Add(13 * time.Hour) })
	return router, svc, counter
}

func call(t *testing.T, router http.Handler, path string, userID, tenantID int64) int {
	t.Helper()
	return callAs(t, router, path, testutil.AuthHeaderWithRole(userID, tenantID, "owner"))
}

func callAs(t *testing.T, router http.Handler, path, authorization string) int {
	t.Helper()
	return request(t, router, "GET", path, "", authorization)
}

// act is one action: it creates a project label, a use of projects.
func act(t *testing.T, router http.Handler, authorization string) int {
	t.Helper()
	return request(t, router, "POST", "/api/labels/", fmt.Sprintf(`{"name":"Label %d"}`, labels.Add(1)), authorization)
}

// labels numbers the labels act creates: a name is unique in its
// organization.
var labels atomic.Int64

func request(t *testing.T, router http.Handler, method, path, body, authorization string) int {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", authorization)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec.Code
}

// uses is an organization's counts on countDay, by feature.
func uses(t *testing.T, pool *pgxpool.Pool, tenantID int64) map[string]int64 {
	t.Helper()
	rows, err := pool.Query(context.Background(),
		`SELECT feature, uses FROM feature_use_daily WHERE tenant_id = $1 AND day = $2`, tenantID, countDay)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var f string
		var n int64
		if err := rows.Scan(&f, &n); err != nil {
			t.Fatal(err)
		}
		out[f] = n
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// activeRows is the number of active-user rows of an organization on
// countDay.
func activeRows(t *testing.T, pool *pgxpool.Pool, tenantID int64) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM feature_active_users WHERE tenant_id = $1 AND day = $2`, tenantID, countDay).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func flush(t *testing.T, c *featureuse.Counter) {
	t.Helper()
	if err := c.Flush(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
}

// On a shared server each organization's actions count under their feature
// and their organization only; a page opened is no use but makes the person
// active; a failed call and a route with no feature count nothing; a person
// counts once a day however often they call, and a later flush adds to the
// day.
func TestIntegrationFeatureUse_CountsPerOrganizationOnASharedServer(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, _, counter := newCounting(t, pool, hosted)
	alpha := testutil.SeedTenant(t, q, "Alpha")
	a1 := testutil.SeedUserWithRole(t, q, alpha.ID, "a1@alpha.example", "pw", "owner")
	a2 := testutil.SeedUserWithRole(t, q, alpha.ID, "a2@alpha.example", "pw", "owner")
	bravo := testutil.SeedTenant(t, q, "Bravo")
	b1 := testutil.SeedUserWithRole(t, q, bravo.ID, "b1@bravo.example", "pw", "owner")

	for range 3 {
		if code := act(t, router, testutil.AuthHeaderWithRole(a1.ID, alpha.ID, "owner")); code != 201 {
			t.Fatalf("create a label: %d", code)
		}
	}
	if code := call(t, router, "/api/tms/", a2.ID, alpha.ID); code != 200 {
		t.Fatalf("list memories: %d", code)
	}
	if code := call(t, router, "/api/projects/999999999", a2.ID, alpha.ID); code != 404 {
		t.Fatalf("missing project: %d, want 404", code)
	}
	if code := call(t, router, "/api/members", a2.ID, alpha.ID); code != 200 {
		t.Fatalf("list members: %d", code)
	}
	if code := act(t, router, testutil.AuthHeaderWithRole(b1.ID, bravo.ID, "owner")); code != 201 {
		t.Fatalf("create a label: %d", code)
	}
	flush(t, counter)

	if got := uses(t, pool, alpha.ID); len(got) != 1 || got[featureuse.Projects] != 3 {
		t.Fatalf("alpha's uses = %v, want projects 3 (no page, no 404, no members)", got)
	}
	if got := uses(t, pool, bravo.ID); len(got) != 1 || got[featureuse.Projects] != 1 {
		t.Fatalf("bravo's uses = %v, want projects 1", got)
	}
	if n := activeRows(t, pool, alpha.ID); n != 2 {
		t.Fatalf("alpha has %d active people, want 2", n)
	}
	if n := activeRows(t, pool, bravo.ID); n != 1 {
		t.Fatalf("bravo has %d active people, want 1", n)
	}

	if code := act(t, router, testutil.AuthHeaderWithRole(a1.ID, alpha.ID, "owner")); code != 201 {
		t.Fatalf("create a label: %d", code)
	}
	flush(t, counter)
	if got := uses(t, pool, alpha.ID); got[featureuse.Projects] != 4 {
		t.Fatalf("alpha's projects = %d after a second flush, want 4", got[featureuse.Projects])
	}
	if n := activeRows(t, pool, alpha.ID); n != 2 {
		t.Fatalf("alpha has %d active people after a second call of the same person, want 2", n)
	}
}

// selfHosted is a server we do not host: the Store never shares it.
var selfHosted = appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}

// featureRows is the number of feature use and active-user rows of every
// organization.
func featureRows(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(),
		`SELECT (SELECT count(*) FROM feature_use_daily) + (SELECT count(*) FROM feature_active_users)`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A self-hosted server counts feature use by default, like a shared one.
func TestIntegrationFeatureUse_SelfHostedCountsByDefault(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, svc, counter := newCounting(t, pool, selfHosted)
	if shared, err := svc.SharedNow(testutil.Ctx()); err != nil || shared {
		t.Fatalf("self-hosted server shared = %v, %v", shared, err)
	}
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	if code := act(t, router, testutil.AuthHeaderWithRole(owner.ID, acme.ID, "owner")); code != 201 {
		t.Fatalf("create a label: %d", code)
	}
	flush(t, counter)
	if got, n := uses(t, pool, acme.ID), activeRows(t, pool, acme.ID); got[featureuse.Projects] != 1 || n != 1 {
		t.Fatalf("self-hosted uses = %v, active people = %d, want projects 1 and 1 person", got, n)
	}
}

// An organization with its setting off counts nothing; another
// organization on the same server still counts.
func TestIntegrationFeatureUse_SettingOffCountsNothingForThatOrganization(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, svc, counter := newCounting(t, pool, selfHosted)
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	bravo := testutil.SeedTenant(t, q, "Bravo")
	b1 := testutil.SeedUserWithRole(t, q, bravo.ID, "b1@bravo.example", "pw", "owner")
	// The first call reads the setting, so the switch must reach the cache.
	if code := act(t, router, testutil.AuthHeaderWithRole(owner.ID, acme.ID, "owner")); code != 201 {
		t.Fatalf("create a label: %d", code)
	}
	if err := svc.SetFeatureUse(testutil.Ctx(), pool, acme.ID, false); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ user, tenant int64 }{{owner.ID, acme.ID}, {b1.ID, bravo.ID}} {
		if code := act(t, router, testutil.AuthHeaderWithRole(c.user, c.tenant, "owner")); code != 201 {
			t.Fatalf("create a label: %d", code)
		}
	}
	flush(t, counter)
	if got, n := uses(t, pool, acme.ID), activeRows(t, pool, acme.ID); len(got) != 0 || n != 0 {
		t.Fatalf("acme with its setting off wrote uses %v and %d active people, want none", got, n)
	}
	if got, n := uses(t, pool, bravo.ID), activeRows(t, pool, bravo.ID); got[featureuse.Projects] != 1 || n != 1 {
		t.Fatalf("bravo = uses %v, %d active people; want projects 1 and 1 person", got, n)
	}
}

// A call made while the setting is off is not counted at all: turned back
// on before the next flush, the server writes nothing for it.
func TestIntegrationFeatureUse_CallWhileOffIsNeverCounted(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, svc, counter := newCounting(t, pool, selfHosted)
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	if err := svc.SetFeatureUse(testutil.Ctx(), pool, acme.ID, false); err != nil {
		t.Fatal(err)
	}
	if code := act(t, router, testutil.AuthHeaderWithRole(owner.ID, acme.ID, "owner")); code != 201 {
		t.Fatalf("create a label: %d", code)
	}
	if err := svc.SetFeatureUse(testutil.Ctx(), pool, acme.ID, true); err != nil {
		t.Fatal(err)
	}
	flush(t, counter)
	if n := featureRows(t, pool); n != 0 {
		t.Fatalf("a call made with the setting off wrote %d feature use rows, want none", n)
	}
}

// A shared server counts even with a setting left off from before.
func TestIntegrationFeatureUse_SharedServerIgnoresTheSetting(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, _, counter := newCounting(t, pool, hosted)
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	if _, err := pool.Exec(context.Background(), `INSERT INTO feature_use_settings (tenant_id, send) VALUES ($1, false)`, acme.ID); err != nil {
		t.Fatal(err)
	}
	if code := act(t, router, testutil.AuthHeaderWithRole(owner.ID, acme.ID, "owner")); code != 201 {
		t.Fatalf("create a label: %d", code)
	}
	flush(t, counter)
	if got, n := uses(t, pool, acme.ID), activeRows(t, pool, acme.ID); got[featureuse.Projects] != 1 || n != 1 {
		t.Fatalf("shared server uses = %v, active people = %d, want projects 1 and 1 person", got, n)
	}
}

// A platform operator's "log in as" session is not the organization's use:
// it counts nothing.
func TestIntegrationFeatureUse_ImpersonatedSessionCountsNothing(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, _, counter := newCounting(t, pool, hosted)
	acme := testutil.SeedTenant(t, q, "Acme")
	operator := testutil.SeedIdentity(t, q, "ops@openloc.example")
	token, err := auth.GenerateImpersonationToken(auth.Session{}, operator.ID, acme.ID, auth.RoleOwner, testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if code := act(t, router, "Bearer "+token); code != 201 {
		t.Fatalf("operator creates a label: %d", code)
	}
	flush(t, counter)
	if got, n := uses(t, pool, acme.ID), activeRows(t, pool, acme.ID); len(got) != 0 || n != 0 {
		t.Fatalf("an impersonated call wrote uses %v and %d active people, want none", got, n)
	}
}
