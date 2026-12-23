package storeterms_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/auth"
	"openloc/internal/storeterms"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// An organization that must still accept the Store Terms is held on the
// Portal's own host as on a server with one host: each role gets the same
// answers there, and an owner's yes on the Portal's host lets everyone in.
func TestIntegrationStoreTerms_PortalHostHoldsAlike(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	one := apptest.NewTestRouterWithStoreTerms(pool, nil, true)
	two := apptest.NewTestRouterWithPortalHostTerms(pool)
	org := testutil.SeedTenant(t, q, "OldCo")

	portalToken := func(userID int64, role string) string {
		tok, err := auth.GenerateTokenSince(auth.Session{Portal: true}, userID, org.ID, role, testutil.TestJWTSecret, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	const accept = "/api/store-terms/accept"
	users := map[string]int64{}
	for _, c := range []struct {
		role           string
		status, accept int
	}{
		{auth.RoleCustomer, http.StatusOK, http.StatusForbidden},
		{auth.RoleLinguist, http.StatusOK, http.StatusForbidden},
		{auth.RoleProjectManager, http.StatusOK, http.StatusForbidden},
		{auth.RoleOwner, http.StatusOK, http.StatusOK},
	} {
		u := testutil.SeedUserWithRole(t, q, org.ID, c.role+"@old.test", "pass", auth.StoredRole(c.role))
		users[c.role] = u.ID
		for host, call := range map[string]func(method, path string) (int, string){
			"one host": func(method, path string) (int, string) {
				rec := testutil.DoRequestWithRole(t, one, method, path, nil, u.ID, org.ID, c.role)
				return rec.Code, rec.Body.String()
			},
			"Portal": func(method, path string) (int, string) {
				rec := apptest.DoOnHost(t, two, apptest.PortalHost, method, path, nil, portalToken(u.ID, c.role))
				return rec.Code, rec.Body.String()
			},
		} {
			if code, body := call(http.MethodGet, "/api/portal/config"); code != http.StatusForbidden || !strings.Contains(body, `"`+storeterms.CodeRequired+`"`) {
				t.Errorf("%s, %s: portal config = %d %s, want held", c.role, host, code, body)
			}
			if code, body := call(http.MethodGet, "/api/store-terms"); code != c.status {
				t.Errorf("%s, %s: status = %d %s, want %d", c.role, host, code, body, c.status)
			}
			if c.accept != http.StatusOK {
				if code, body := call(http.MethodPost, accept); code != c.accept {
					t.Errorf("%s, %s: accept = %d %s, want %d", c.role, host, code, body, c.accept)
				}
			}
		}
	}
	if n := countAcceptances(t, pool, org.ID); n != 0 {
		t.Fatalf("%d acceptances after refusals, want 0", n)
	}

	testutil.AssertStatus(t, apptest.DoOnHost(t, two, apptest.PortalHost, http.MethodPost, accept, nil, portalToken(users[auth.RoleOwner], auth.RoleOwner)), http.StatusOK)
	testutil.AssertStatus(t, apptest.DoOnHost(t, two, apptest.PortalHost, http.MethodGet, "/api/portal/config", nil, portalToken(users[auth.RoleCustomer], auth.RoleCustomer)), http.StatusOK)
}
