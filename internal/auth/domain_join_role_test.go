package auth_test

import (
	"net/http"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// Everyone who joins through the org's email domain joins as a customer,
// stored as "requester", and the membership records that they came through
// the domain. The org's settings carry what those customers may use in the
// portal.
func TestDomainAutoJoin_JoinsAsCustomer(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	tenant := testutil.SeedTenant(t, q, "Joiners")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@joiners.test", "pass", "owner")
	// A role picked for domain sign-ups before every one joined as a customer.
	if _, err := pool.Exec(testutil.Ctx(), "UPDATE tenants SET domain = $1, domain_join_role = 'project_manager' WHERE id = $2", "joiners.test", tenant.ID); err != nil {
		t.Fatal(err)
	}
	rec := testutil.DoRequestWithRole(t, router, "PUT", "/api/org/settings",
		map[string]any{"open_registration": true, "domain_portal_human": true}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if body := rec.Body.String(); !strings.Contains(body, `"domain_portal_human":true`) || strings.Contains(body, "domain_join_role") {
		t.Errorf("settings answer = %s, want domain_portal_human true and no domain_join_role", body)
	}

	user := testutil.SeedIdentity(t, q, "newbie@joiners.test")
	newProvisionHandler(q).MaterializeMembershipsForTest(testutil.Ctx(), user.ID, "newbie@joiners.test", "")
	m, err := q.GetMembership(testutil.Ctx(), db.GetMembershipParams{UserID: user.ID, TenantID: tenant.ID})
	if err != nil {
		t.Fatalf("expected a domain membership: %v", err)
	}
	if m.Role != "requester" {
		t.Errorf("stored role = %q, want requester", m.Role)
	}
	if m.JoinedVia == nil || *m.JoinedVia != "domain" {
		t.Errorf("joined_via = %v, want domain", m.JoinedVia)
	}
	if m.PortalHuman != nil {
		t.Errorf("portal_human = %v, want nil: a domain customer follows the org's setting", *m.PortalHuman)
	}
}
