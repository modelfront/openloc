package flowtest

import (
	"net/http"
	"strings"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// The bar that says the assistant has no key reads this route for every
// member, a linguist included, so no role gate may sit in front of it.
func TestIntegrationAssistantReady_EveryRoleReads(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	tenant := testutil.SeedTenant(t, q, "ReadyCorp")
	for _, role := range []string{"owner", "admin", "project_manager", "linguist"} {
		user := testutil.SeedUserWithRole(t, q, tenant.ID, role+"@test.com", "pass", role)
		rec := testutil.DoRequestWithRole(t, router, "GET", "/api/chat/ready", nil, user.ID, tenant.ID, role)
		testutil.AssertStatus(t, rec, http.StatusOK)
		if !strings.Contains(rec.Body.String(), `"assistant_ready":false`) {
			t.Errorf("%s: body = %s, want assistant_ready false (the organization has no key)", role, rec.Body.String())
		}
	}
}
