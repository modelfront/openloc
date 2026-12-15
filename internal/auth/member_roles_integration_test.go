package auth_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

type memberView struct {
	ID          int64    `json:"id"`
	Role        string   `json:"role"`
	Roles       []string `json:"roles"`
	PortalHuman *bool    `json:"portal_human"`
	JoinedVia   *string  `json:"joined_via"`
}

// A project manager who also translates holds linguist as an extra role: the
// role change stores it, the member's page and the Members list answer both
// roles, and the Linguist filter finds them. Any other pair is refused.
func TestIntegrationMemberRoles_ExtraLinguist(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	org := testutil.SeedTenant(t, q, "Roles Org")
	owner := testutil.SeedUserWithRole(t, q, org.ID, "owner@roles.test", "pw", "owner")
	pm := testutil.SeedUserWithRole(t, q, org.ID, "pm@roles.test", "pw", "project_manager")

	put := func(roles ...string) int {
		return testutil.DoRequestWithRole(t, router, http.MethodPut, fmt.Sprintf("/api/members/%d/role", pm.ID),
			map[string]any{"roles": roles}, owner.ID, org.ID, "owner").Code
	}
	if code := put("linguist", "project_manager"); code != http.StatusOK {
		t.Fatalf("pm + linguist = %d, want 200", code)
	}
	var stored []string
	var role string
	if err := pool.QueryRow(testutil.Ctx(), `SELECT role, extra_roles FROM memberships WHERE tenant_id = $1 AND user_id = $2`, org.ID, pm.ID).Scan(&role, &stored); err != nil {
		t.Fatal(err)
	}
	if role != "project_manager" || !slices.Equal(stored, []string{"linguist"}) {
		t.Fatalf("stored = %s %v, want project_manager [linguist]", role, stored)
	}

	rec := testutil.DoRequestWithRole(t, router, http.MethodGet, fmt.Sprintf("/api/members/%d", pm.ID), nil, owner.ID, org.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var one struct{ Data memberView }
	testutil.DecodeJSON(t, rec, &one)
	if !slices.Equal(one.Data.Roles, []string{"project_manager", "linguist"}) {
		t.Errorf("member roles = %v, want [project_manager linguist]", one.Data.Roles)
	}

	rec = testutil.DoRequestWithRole(t, router, http.MethodGet, "/api/members/page?role=linguist", nil, owner.ID, org.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var page struct{ Data []memberView }
	testutil.DecodeJSON(t, rec, &page)
	if len(page.Data) != 1 || page.Data[0].ID != pm.ID {
		t.Errorf("Linguist filter = %+v, want only the project manager", page.Data)
	}

	// A pair SplitRoles refuses is a 400; TestSplitRoles holds every rule. No
	// roles at all falls back to the empty one-role form, also a 400.
	for _, roles := range [][]string{{"linguist", "customer"}, {}} {
		if code := put(roles...); code != http.StatusBadRequest {
			t.Errorf("roles %v = %d, want 400", roles, code)
		}
	}
	// One role clears the extra one.
	if code := put("project_manager"); code != http.StatusOK {
		t.Fatalf("pm alone = %d", code)
	}
	if err := pool.QueryRow(testutil.Ctx(), `SELECT extra_roles FROM memberships WHERE tenant_id = $1 AND user_id = $2`, org.ID, pm.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if len(stored) != 0 {
		t.Errorf("extra roles after one role = %v, want none", stored)
	}
}

// An owner who also translates adds linguist to their own roles: their main
// role stays as it is, so the only change a member makes to themselves is the
// extra role. Changing their own main role is still refused.
func TestIntegrationMemberRoles_OwnExtraLinguist(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	org := testutil.SeedTenant(t, q, "Own Roles Org")
	owner := testutil.SeedUserWithRole(t, q, org.ID, "owner@ownroles.test", "pw", "owner")

	put := func(roles ...string) int {
		return testutil.DoRequestWithRole(t, router, http.MethodPut, fmt.Sprintf("/api/members/%d/role", owner.ID),
			map[string]any{"roles": roles}, owner.ID, org.ID, "owner").Code
	}
	if code := put("owner", "linguist"); code != http.StatusOK {
		t.Fatalf("own owner + linguist = %d, want 200", code)
	}
	var role string
	var stored []string
	read := func() {
		t.Helper()
		if err := pool.QueryRow(testutil.Ctx(), `SELECT role, extra_roles FROM memberships WHERE tenant_id = $1 AND user_id = $2`, org.ID, owner.ID).Scan(&role, &stored); err != nil {
			t.Fatal(err)
		}
	}
	read()
	if role != "owner" || !slices.Equal(stored, []string{"linguist"}) {
		t.Fatalf("stored = %s %v, want owner [linguist]", role, stored)
	}
	if code := put("admin", "linguist"); code != http.StatusBadRequest {
		t.Errorf("own main role change = %d, want 400", code)
	}
	if code := put("owner"); code != http.StatusOK {
		t.Fatalf("own owner alone = %d, want 200", code)
	}
	read()
	if role != "owner" || len(stored) != 0 {
		t.Errorf("stored after dropping linguist = %s %v, want owner []", role, stored)
	}
}

// The Members list keeps the team and the customers apart (?group=), and a
// member's page is the org's own: another org's member is not found, and a
// project manager may not read it.
func TestIntegrationMembers_GroupsAndProfileScope(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	org := testutil.SeedTenant(t, q, "Groups Org")
	owner := testutil.SeedUserWithRole(t, q, org.ID, "owner@groups.test", "pw", "owner")
	pm := testutil.SeedUserWithRole(t, q, org.ID, "pm@groups.test", "pw", "project_manager")
	customer := testutil.SeedUserWithRole(t, q, org.ID, "rita@groups.test", "pw", "requester")
	other := testutil.SeedTenant(t, q, "Other Org")
	stranger := testutil.SeedUserWithRole(t, q, other.ID, "x@other.test", "pw", "requester")

	ids := func(path string) []int64 {
		rec := testutil.DoRequestWithRole(t, router, http.MethodGet, path, nil, owner.ID, org.ID, "owner")
		testutil.AssertStatus(t, rec, http.StatusOK)
		var page struct{ Data []memberView }
		testutil.DecodeJSON(t, rec, &page)
		out := []int64{}
		for _, m := range page.Data {
			out = append(out, m.ID)
		}
		slices.Sort(out)
		return out
	}
	if got, want := ids("/api/members/page?group=team"), []int64{owner.ID, pm.ID}; !slices.Equal(got, want) {
		t.Errorf("team = %v, want %v", got, want)
	}
	if got := ids("/api/members/page?group=customer"); !slices.Equal(got, []int64{customer.ID}) {
		t.Errorf("customers = %v, want [%d]", got, customer.ID)
	}
	if code := testutil.DoRequestWithRole(t, router, http.MethodGet, "/api/members/page?group=bogus", nil, owner.ID, org.ID, "owner").Code; code != http.StatusBadRequest {
		t.Errorf("unknown group = %d, want 400", code)
	}

	get := func(userID int64, actor db.User, role string) int {
		return testutil.DoRequestWithRole(t, router, http.MethodGet, fmt.Sprintf("/api/members/%d", userID), nil, actor.ID, org.ID, role).Code
	}
	if code := get(customer.ID, owner, "owner"); code != http.StatusOK {
		t.Errorf("own customer = %d, want 200", code)
	}
	if code := get(stranger.ID, owner, "owner"); code != http.StatusNotFound {
		t.Errorf("another org's member = %d, want 404", code)
	}
	if code := get(customer.ID, pm, "project_manager"); code != http.StatusForbidden {
		t.Errorf("project manager = %d, want 403", code)
	}
}

// A customer's own portal right is set, cleared back to the domain setting,
// and refused for anyone who is not a customer of this org.
func TestIntegrationMemberPortalRights(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	org := testutil.SeedTenant(t, q, "Rights Org")
	owner := testutil.SeedUserWithRole(t, q, org.ID, "owner@rights.test", "pw", "owner")
	pm := testutil.SeedUserWithRole(t, q, org.ID, "pm@rights.test", "pw", "project_manager")
	linguist := testutil.SeedUserWithRole(t, q, org.ID, "lin@rights.test", "pw", "linguist")
	customer := testutil.SeedUserWithRole(t, q, org.ID, "rita@rights.test", "pw", "requester")
	other := testutil.SeedTenant(t, q, "Other Org")
	stranger := testutil.SeedUserWithRole(t, q, other.ID, "x@other.test", "pw", "requester")

	set := func(userID int64, human any, actor db.User, role string) int {
		return testutil.DoRequestWithRole(t, router, http.MethodPut, fmt.Sprintf("/api/members/%d/portal-rights", userID),
			map[string]any{"human": human}, actor.ID, org.ID, role).Code
	}
	stored := func() *bool {
		var v *bool
		if err := pool.QueryRow(testutil.Ctx(), `SELECT portal_human FROM memberships WHERE tenant_id = $1 AND user_id = $2`, org.ID, customer.ID).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if code := set(customer.ID, true, owner, "owner"); code != http.StatusOK {
		t.Fatalf("set human = %d", code)
	}
	if v := stored(); v == nil || !*v {
		t.Errorf("stored = %v, want true", v)
	}
	if code := set(customer.ID, nil, owner, "owner"); code != http.StatusOK {
		t.Fatalf("follow domain = %d", code)
	}
	if v := stored(); v != nil {
		t.Errorf("stored = %v, want NULL (follows the domain)", *v)
	}
	if code := set(linguist.ID, true, owner, "owner"); code != http.StatusNotFound {
		t.Errorf("a linguist = %d, want 404", code)
	}
	if code := set(stranger.ID, true, owner, "owner"); code != http.StatusNotFound {
		t.Errorf("another org's customer = %d, want 404", code)
	}
	if code := set(customer.ID, true, pm, "project_manager"); code != http.StatusForbidden {
		t.Errorf("project manager = %d, want 403", code)
	}
}

// Accepting an invitation records that the person joined by invitation.
func TestIntegrationInviteAccept_RecordsJoinedVia(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	org := testutil.SeedTenant(t, q, "Invite Org")
	owner := testutil.SeedUserWithRole(t, q, org.ID, "owner@inv.test", "pw", "owner")
	token, err := testutil.RandomToken()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateInvite(ctx, db.CreateInviteParams{
		Kind: "member", TenantID: org.ID, Email: "new@inv.test", Role: "requester", InvitedBy: owner.ID,
		Token: token, ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
	}); err != nil {
		t.Fatal(err)
	}
	user := testutil.SeedIdentity(t, q, "new@inv.test")
	newProvisionHandler(q).MaterializeMembershipsForTest(ctx, user.ID, "new@inv.test", token)
	m, err := q.GetMembership(ctx, db.GetMembershipParams{UserID: user.ID, TenantID: org.ID})
	if err != nil {
		t.Fatalf("membership: %v", err)
	}
	if m.JoinedVia == nil || *m.JoinedVia != "invite" {
		t.Errorf("joined_via = %v, want invite", m.JoinedVia)
	}
}

// An owner moves a customer to the team with the same role change the Team
// window uses: they leave the Customers list for the Team list with the new
// role, and their own portal right, which only a customer has, is cleared.
// An admin may not make them an owner.
func TestIntegrationMemberRoles_CustomerMovesToTeam(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	org := testutil.SeedTenant(t, q, "Move Org")
	owner := testutil.SeedUserWithRole(t, q, org.ID, "owner@move.test", "pw", "owner")
	admin := testutil.SeedUserWithRole(t, q, org.ID, "admin@move.test", "pw", "admin")
	customer := testutil.SeedUserWithRole(t, q, org.ID, "rita@move.test", "pw", "requester")
	if _, err := pool.Exec(testutil.Ctx(), `UPDATE memberships SET portal_human = false WHERE tenant_id = $1 AND user_id = $2`, org.ID, customer.ID); err != nil {
		t.Fatal(err)
	}

	put := func(actor db.User, actorRole string, roles ...string) int {
		return testutil.DoRequestWithRole(t, router, http.MethodPut, fmt.Sprintf("/api/members/%d/role", customer.ID),
			map[string]any{"roles": roles}, actor.ID, org.ID, actorRole).Code
	}
	if code := put(admin, "admin", "owner"); code != http.StatusForbidden {
		t.Fatalf("admin makes a customer owner = %d, want 403", code)
	}
	if code := put(owner, "owner", "linguist"); code != http.StatusOK {
		t.Fatalf("customer to linguist = %d, want 200", code)
	}
	group := func(name string) []int64 {
		rec := testutil.DoRequestWithRole(t, router, http.MethodGet, "/api/members/page?group="+name, nil, owner.ID, org.ID, "owner")
		testutil.AssertStatus(t, rec, http.StatusOK)
		var page struct{ Data []memberView }
		testutil.DecodeJSON(t, rec, &page)
		out := []int64{}
		for _, m := range page.Data {
			out = append(out, m.ID)
		}
		return out
	}
	if !slices.Contains(group("team"), customer.ID) || slices.Contains(group("customer"), customer.ID) {
		t.Errorf("after the move: team %v, customers %v; want them on the team only", group("team"), group("customer"))
	}
	var role string
	var human *bool
	if err := pool.QueryRow(testutil.Ctx(), `SELECT role, portal_human FROM memberships WHERE tenant_id = $1 AND user_id = $2`, org.ID, customer.ID).Scan(&role, &human); err != nil {
		t.Fatal(err)
	}
	if role != "linguist" || human != nil {
		t.Errorf("stored role = %s, portal right = %v; want linguist, cleared", role, human)
	}
}
