package invite_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// Adding a customer of this organization to the team by email moves them:
// their role changes, no invite is made, and their portal right to human
// translation goes, as with any move out of the customer role.
func TestIntegrationAddMovesACustomerToTheTeam(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)

	org := testutil.SeedTenant(t, q, "Move Org")
	owner := testutil.SeedUser(t, q, org.ID, "owner@move.test", "pw")
	rita := testutil.SeedUserWithRole(t, q, org.ID, "rita@move.test", "pw", "requester")
	if _, err := pool.Exec(ctx, `UPDATE memberships SET portal_human = true WHERE tenant_id = $1 AND user_id = $2`, org.ID, rita.ID); err != nil {
		t.Fatal(err)
	}

	rec := testutil.DoRequestWithRole(t, router, http.MethodPost, "/api/invites",
		map[string]string{"email": "rita@move.test", "role": "linguist"}, owner.ID, org.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var out struct {
		Data struct {
			Moved  bool   `json:"moved"`
			UserID int64  `json:"user_id"`
			Role   string `json:"role"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &out)
	if !out.Data.Moved || out.Data.UserID != rita.ID || out.Data.Role != "linguist" {
		t.Errorf("answer = %+v, want rita moved as linguist", out.Data)
	}
	var role string
	var human *bool
	if err := pool.QueryRow(ctx, `SELECT role, portal_human FROM memberships WHERE tenant_id = $1 AND user_id = $2`, org.ID, rita.ID).Scan(&role, &human); err != nil {
		t.Fatal(err)
	}
	if role != "linguist" || human != nil {
		t.Errorf("membership = %s, portal_human %v; want linguist with no portal right", role, human)
	}
	var invites int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM invites WHERE tenant_id = $1`, org.ID).Scan(&invites); err != nil {
		t.Fatal(err)
	}
	if invites != 0 {
		t.Errorf("%d invites made, want none", invites)
	}
}

// Someone already on the team is still refused, and a role the caller may not
// give is refused for a customer too: the move follows the role-change rules.
func TestIntegrationAddRefusesATeamMemberAndARoleBeyondTheCaller(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	org := testutil.SeedTenant(t, q, "Refuse Org")
	owner := testutil.SeedUser(t, q, org.ID, "owner@refuse.test", "pw")
	pm := testutil.SeedUserWithRole(t, q, org.ID, "pm@refuse.test", "pw", "project_manager")
	testutil.SeedUserWithRole(t, q, org.ID, "lin@refuse.test", "pw", "linguist")
	testutil.SeedUserWithRole(t, q, org.ID, "cus@refuse.test", "pw", "requester")

	rec := testutil.DoRequestWithRole(t, router, http.MethodPost, "/api/invites",
		map[string]string{"email": "lin@refuse.test", "role": "project_manager"}, owner.ID, org.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusConflict)
	if !strings.Contains(rec.Body.String(), "they are already on the team") {
		t.Errorf("body = %s, want it to say they are already on the team", rec.Body.String())
	}
	// Inviting a customer who already is one says so in those words.
	rec = testutil.DoRequestWithRole(t, router, http.MethodPost, "/api/invites",
		map[string]string{"email": "cus@refuse.test", "role": "requester"}, owner.ID, org.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusConflict)
	if !strings.Contains(rec.Body.String(), "they are already a customer of this organization") {
		t.Errorf("body = %s, want it to say they are already a customer", rec.Body.String())
	}

	rec = testutil.DoRequestWithRole(t, router, http.MethodPost, "/api/invites",
		map[string]string{"email": "cus@refuse.test", "role": "admin"}, pm.ID, org.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusForbidden)
}

// Moving a customer to the team is for an owner or admin, as Move to team is:
// a project manager may invite a linguist, but not turn a customer into one.
func TestIntegrationAddByAProjectManagerLeavesACustomerAlone(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	org := testutil.SeedTenant(t, q, "PM Org")
	pm := testutil.SeedUserWithRole(t, q, org.ID, "pm@pm.test", "pw", "project_manager")
	cus := testutil.SeedUserWithRole(t, q, org.ID, "cus@pm.test", "pw", "requester")

	rec := testutil.DoRequestWithRole(t, router, http.MethodPost, "/api/invites",
		map[string]string{"email": "cus@pm.test", "role": "linguist"}, pm.ID, org.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusForbidden)
	if role := membershipRole(t, pool, org.ID, cus.ID); role != "requester" {
		t.Errorf("role = %s, want requester", role)
	}
}

// A customer of another organization is invited like anyone new: their
// membership there stays as it is.
func TestIntegrationAddInvitesACustomerOfAnotherOrganization(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)

	orgA := testutil.SeedTenant(t, q, "Org A")
	orgB := testutil.SeedTenant(t, q, "Org B")
	owner := testutil.SeedUser(t, q, orgA.ID, "owner@a.test", "pw")
	rita := testutil.SeedUserWithRole(t, q, orgB.ID, "rita@b.test", "pw", "requester")
	if _, err := pool.Exec(ctx, `UPDATE memberships SET portal_human = true WHERE tenant_id = $1 AND user_id = $2`, orgB.ID, rita.ID); err != nil {
		t.Fatal(err)
	}

	rec := testutil.DoRequestWithRole(t, router, http.MethodPost, "/api/invites",
		map[string]string{"email": "rita@b.test", "role": "linguist"}, owner.ID, orgA.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var invites int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM invites WHERE tenant_id = $1`, orgA.ID).Scan(&invites); err != nil {
		t.Fatal(err)
	}
	if invites != 1 {
		t.Errorf("%d invites in org A, want 1", invites)
	}
	var role string
	var human *bool
	if err := pool.QueryRow(ctx, `SELECT role, portal_human FROM memberships WHERE tenant_id = $1 AND user_id = $2`, orgB.ID, rita.ID).Scan(&role, &human); err != nil {
		t.Fatal(err)
	}
	if role != "requester" || human == nil || !*human {
		t.Errorf("org B membership = %s, portal_human %v; want requester with the portal right", role, human)
	}
}

func membershipRole(t *testing.T, pool *pgxpool.Pool, tenantID, userID int64) string {
	t.Helper()
	var role string
	if err := pool.QueryRow(context.Background(), `SELECT role FROM memberships WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID).Scan(&role); err != nil {
		t.Fatal(err)
	}
	return role
}
