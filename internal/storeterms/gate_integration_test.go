package storeterms_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/auth"
	"openloc/internal/file"
	"openloc/internal/storeterms"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// An organization that has not accepted (made by `server create-org`, an
// operator, or from before) is held, in the app, the customer API and /mcp,
// until its first owner or admin accepts; the router has no Store
// connection, so none is needed. A member sees the state and may sign out
// meanwhile. An organization that accepted when it was made gets in.
func TestIntegrationStoreTerms_SignInGate(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithStoreTerms(pool, file.NewMemoryStore(), true)

	old := testutil.SeedTenant(t, q, "OldCo")
	owner := testutil.SeedUserWithRole(t, q, old.ID, "owner@old.test", "pass", "owner")
	linguist := testutil.SeedUserWithRole(t, q, old.ID, "ling@old.test", "pass", "linguist")
	pat := testutil.SeedAPIToken(t, q, old.ID, owner.ID, "write", time.Hour)
	// A second held organization: one organization's yes never lets it in.
	other := testutil.SeedTenant(t, q, "OtherCo")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "owner@other.test", "pass", "owner")

	held := func(code int, body string) bool {
		return code == http.StatusForbidden && strings.Contains(body, `"code":"`+storeterms.CodeRequired+`"`)
	}
	for _, u := range []struct {
		id   int64
		role string
	}{{owner.ID, "owner"}, {linguist.ID, "linguist"}} {
		rec := testutil.DoRequestWithRole(t, router, "GET", "/api/about", nil, u.id, old.ID, u.role)
		if !held(rec.Code, rec.Body.String()) {
			t.Fatalf("%s before the yes: %d %s, want held", u.role, rec.Code, rec.Body)
		}
		if st := status(t, router, u.id, old.ID, u.role); !st.SignInRequired || st.Accepted {
			t.Fatalf("%s status = %+v, want sign-in required", u.role, st)
		}
	}
	for _, call := range []struct{ method, path string }{{"GET", "/api/v1/projects"}, {"POST", "/mcp"}} {
		rec := testutil.DoRequestWithRawToken(t, router, call.method, call.path, map[string]any{}, pat)
		if !held(rec.Code, rec.Body.String()) {
			t.Fatalf("%s before the yes: %d %s, want held", call.path, rec.Code, rec.Body)
		}
	}
	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/auth/logout", nil, linguist.ID, old.ID, "linguist")
	if held(rec.Code, rec.Body.String()) {
		t.Fatal("sign-out is held")
	}

	// A linguist cannot let the organization in; an operator signed in as
	// it cannot either.
	rec = testutil.DoRequestWithRole(t, router, "POST", "/api/store-terms/accept", nil, linguist.ID, old.ID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusForbidden)
	imp, err := auth.GenerateImpersonationToken(auth.Session{}, owner.ID, old.ID, auth.RoleOwner, testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	rec = testutil.DoRequestWithRawToken(t, router, "POST", "/api/store-terms/accept", nil, imp)
	testutil.AssertStatus(t, rec, http.StatusForbidden)
	if n := countAcceptances(t, pool, old.ID); n != 0 {
		t.Fatal("a refused accept recorded an acceptance")
	}

	rec = testutil.DoRequestWithRole(t, router, "POST", "/api/store-terms/accept", nil, owner.ID, old.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	for _, u := range []struct {
		id   int64
		role string
	}{{owner.ID, "owner"}, {linguist.ID, "linguist"}} {
		rec := testutil.DoRequestWithRole(t, router, "GET", "/api/about", nil, u.id, old.ID, u.role)
		testutil.AssertStatus(t, rec, http.StatusOK)
	}
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, router, "GET", "/api/v1/projects", nil, pat), http.StatusOK)
	rec = testutil.DoRequestWithRole(t, router, "GET", "/api/about", nil, otherOwner.ID, other.ID, "owner")
	if !held(rec.Code, rec.Body.String()) {
		t.Fatalf("other organization after OldCo's yes: %d %s, want held", rec.Code, rec.Body)
	}

	// An organization that accepted when it was made gets in.
	fresh := testutil.SeedTenant(t, q, "FreshCo")
	freshOwner := testutil.SeedUserWithRole(t, q, fresh.ID, "owner@fresh.test", "pass", "owner")
	freshLinguist := testutil.SeedUserWithRole(t, q, fresh.ID, "ling@fresh.test", "pass", "linguist")
	accepted(t, q, fresh.ID, freshOwner.ID)
	rec = testutil.DoRequestWithRole(t, router, "GET", "/api/about", nil, freshLinguist.ID, fresh.ID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if st := status(t, router, freshLinguist.ID, fresh.ID, "linguist"); st.SignInRequired || !st.Accepted {
		t.Fatalf("fresh organization status = %+v", st)
	}
}

// An organization that has not accepted and whose trial or license ended on
// a shared server is read-only; its owner can still accept the Store Terms,
// and then read as any read-only organization; other writes stay refused.
func TestIntegrationStoreTerms_ReadOnlyOrgCanAccept(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithStoreTerms(pool, file.NewMemoryStore(), true)

	old := testutil.SeedTenant(t, q, "OldCo")
	testutil.Exec(t, pool, `INSERT INTO shared_org_access (tenant_id, state) VALUES ($1, 'expired')`, old.ID)
	owner := testutil.SeedUserWithRole(t, q, old.ID, "owner@old.test", "pass", "owner")

	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/store-terms/accept", nil, owner.ID, old.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if n := countAcceptances(t, pool, old.ID); n != 1 {
		t.Fatalf("acceptances = %d, want 1", n)
	}
	testutil.AssertStatus(t, testutil.DoRequestWithRole(t, router, "GET", "/api/about", nil, owner.ID, old.ID, "owner"), http.StatusOK)
	rec = testutil.DoRequestWithRole(t, router, "POST", "/api/labels", map[string]any{"name": "x"}, owner.ID, old.ID, "owner")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"org_read_only"`) {
		t.Fatalf("a write after the yes: %d %s, want org_read_only", rec.Code, rec.Body)
	}
}
