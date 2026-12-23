package joinrequest_test

import (
	"net/http"
	"strconv"
	"testing"

	"openloc/internal/auth"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// On the app's host a customer has no organization, so they may ask to join
// its team. Moving them to the team answers the request.
func TestIntegrationJoinRequest_CustomerAsksForTheTeam(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r := apptest.NewTestRouterWithPortalHost(pool, nil)
	org := testutil.SeedDomainTenant(t, q, "Acme", "acme.test", "approved")
	other := testutil.SeedTenant(t, q, "Other")
	owner := testutil.SeedUser(t, q, org.ID, "owner@acme.test", "pass")
	customer := testutil.SeedUserWithRole(t, q, org.ID, "c@acme.test", "pass", "requester")
	open := func(tenantID int64) (n int) {
		if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM org_join_requests WHERE user_id = $1 AND tenant_id = $2", customer.ID, tenantID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	const path = "/api/auth/join-request"
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, apptest.NewTestRouter(pool), http.MethodPost, path, nil, testutil.IdentityJWT(customer.ID)), http.StatusConflict)
	testutil.AssertStatus(t, apptest.DoOnHost(t, r, apptest.AppHost, http.MethodPost, path, nil, testutil.IdentityJWT(customer.ID)), http.StatusNoContent)
	if open(org.ID) != 1 {
		t.Fatal("the customer's request to join the team is not there")
	}
	// Another organization's request of the same person stays.
	if _, err := pool.Exec(t.Context(), "INSERT INTO org_join_requests (tenant_id, user_id) VALUES ($1, $2)", other.ID, customer.ID); err != nil {
		t.Fatal(err)
	}

	rec := apptest.DoOnHost(t, r, apptest.AppHost, http.MethodPut, "/api/members/"+strconv.FormatInt(customer.ID, 10)+"/role", map[string]string{"role": auth.RoleLinguist}, testutil.TestJWT(owner.ID, org.ID))
	if rec.Code >= 300 {
		t.Fatalf("role change: %d %s", rec.Code, rec.Body.String())
	}
	if open(org.ID) != 0 {
		t.Error("the request stays open after the customer joined the team")
	}
	if open(other.ID) != 1 {
		t.Error("another organization's request was closed too")
	}
}
