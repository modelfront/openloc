package invite_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// An invite as "customer" is stored as "requester" and every list answers
// "customer"; a member stored as "requester" lists as "customer" and the
// Members role filter finds them by "customer". A role change to "customer"
// stores "requester", and the plain member list answers "customer".
func TestIntegrationCustomerRoleRoundTrip(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)

	org := testutil.SeedTenant(t, q, "Customer Org")
	owner := testutil.SeedUser(t, q, org.ID, "owner@customers.test", "pw")
	member := testutil.SeedUserWithRole(t, q, org.ID, "rita@customers.test", "pw", "requester")

	rec := testutil.DoRequestWithRole(t, router, http.MethodPost, "/api/invites",
		map[string]string{"email": "new@customers.test", "role": "customer"}, owner.ID, org.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var stored string
	if err := pool.QueryRow(ctx, `SELECT role FROM invites WHERE tenant_id = $1 AND email = 'new@customers.test'`, org.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != "requester" {
		t.Errorf("stored invite role = %q, want requester", stored)
	}

	rec = testutil.DoRequestWithRole(t, router, http.MethodGet, "/api/invites?status=pending", nil, owner.ID, org.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var invites struct {
		Data []struct{ Email, Role string } `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &invites)
	if len(invites.Data) != 1 || invites.Data[0].Role != "customer" {
		t.Errorf("pending invites = %+v, want the one invite as customer", invites.Data)
	}

	rec = testutil.DoRequestWithRole(t, router, http.MethodGet, "/api/members/page?role=customer", nil, owner.ID, org.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var page struct {
		Data []struct {
			ID   int64
			Role string
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &page)
	if len(page.Data) != 1 || page.Data[0].ID != member.ID || page.Data[0].Role != "customer" {
		t.Errorf("members filtered by customer = %+v, want only %d as customer", page.Data, member.ID)
	}

	linguist := testutil.SeedUserWithRole(t, q, org.ID, "lin@customers.test", "pw", "linguist")
	rec = testutil.DoRequestWithRole(t, router, http.MethodPut, fmt.Sprintf("/api/members/%d/role", linguist.ID),
		map[string]string{"role": "customer"}, owner.ID, org.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if err := pool.QueryRow(ctx, `SELECT role FROM memberships WHERE tenant_id = $1 AND user_id = $2`, org.ID, linguist.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != "requester" {
		t.Errorf("stored member role = %q, want requester", stored)
	}

	rec = testutil.DoRequestWithRole(t, router, http.MethodGet, "/api/members", nil, owner.ID, org.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var all struct {
		Data []struct {
			ID   int64
			Role string
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &all)
	customers := 0
	for _, m := range all.Data {
		if m.Role == "requester" {
			t.Errorf("member %d lists as requester", m.ID)
		}
		if m.Role == "customer" {
			customers++
		}
	}
	if customers != 2 {
		t.Errorf("members listed as customer = %d, want 2 (%+v)", customers, all.Data)
	}
}
