package invite_test

import (
	"net/http"
	"strings"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// With a host of its own, the Portal is where a customer's invite opens; the
// team's opens the app. A customer's invite cannot be joined on the app's host.
func TestIntegrationInvite_LinksFollowTheRole(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	fake := &fakeSender{}
	r := apptest.NewTestRouterWithPortalHost(pool, fake)
	org := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUser(t, q, org.ID, "owner@acme.test", "pass")

	for _, c := range []struct {
		role, host string
		joinOnApp  int
	}{
		{"customer", apptest.PortalHost, http.StatusNotFound},
		{"linguist", apptest.AppHost, http.StatusOK},
	} {
		t.Run(c.role, func(t *testing.T) {
			email := c.role + "@acme.test"
			rec := apptest.DoOnHost(t, r, apptest.AppHost, http.MethodPost, "/api/invites", map[string]string{"email": email, "role": c.role}, testutil.TestJWT(owner.ID, org.ID))
			testutil.AssertStatus(t, rec, http.StatusCreated)
			_, link, ok := strings.Cut(fake.lastBody, `href="https://`+c.host+`/invite/`)
			if !ok {
				t.Fatalf("no invite link on %s in:\n%s", c.host, fake.lastBody)
			}
			token, _, _ := strings.Cut(link, `"`)
			person := testutil.SeedIdentity(t, q, email)
			rec = apptest.DoOnHost(t, r, apptest.AppHost, http.MethodPost, "/api/auth/invites/"+token+"/join", nil, testutil.IdentityJWT(person.ID))
			testutil.AssertStatus(t, rec, c.joinOnApp)
		})
	}
}
