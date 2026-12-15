package auth_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// TestIntegrationLastAdminGuard pins the last-admin guard on both member
// mutations, demote and remove. Over HTTP the caller's live role decides, so
// a caller who passes the owner/admin gate is an admin themselves. The demote
// runs as a platform operator with no membership of its own, whose stated
// role stands, so only the count refuses it; the remove runs as a project
// manager stating admin, refused for that membership. The memberships table —
// what the guard counts — holds a single active admin: the target. Both
// mutations answer 409 and leave the row alone; a deactivated admin does not
// count. Once a second active admin exists, the demote goes through.
func TestIntegrationLastAdminGuard(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "LastAdminCorp")
	last := testutil.SeedUserWithRole(t, q, tenant.ID, "last@lastadmin.test", "pw", "admin")
	// Membership project_manager, stated role admin: the membership keeps the
	// caller out of the admin count.
	caller := testutil.SeedUserWithRole(t, q, tenant.ID, "caller@lastadmin.test", "pw", "project_manager")
	inactive := testutil.SeedUserWithRole(t, q, tenant.ID, "inactive@lastadmin.test", "pw", "admin")
	if _, err := pool.Exec(testutil.Ctx(), "UPDATE users SET is_active = false WHERE id = $1", inactive.ID); err != nil {
		t.Fatalf("deactivate admin: %v", err)
	}

	// Over HTTP an old admin token does not pass the gate.
	testutil.AssertStatus(t, testutil.DoRequestWithRole(t, router, "PUT",
		fmt.Sprintf("/api/members/%d/role", last.ID), map[string]string{"role": "linguist"},
		caller.ID, tenant.ID, "admin"), http.StatusForbidden)

	actor := auth.MemberActor{TenantID: tenant.ID, UserID: caller.ID, Role: "admin"}
	status := func(err error, ok int) int {
		if err == nil {
			return ok
		}
		rec := httptest.NewRecorder()
		auth.WriteMemberError(rec, err)
		return rec.Code
	}
	// The demote runs as a caller without a membership of its own (a platform
	// operator), whose stated role stands, so only the count decides it.
	operator := auth.MemberActor{TenantID: tenant.ID, UserID: caller.ID + 100000, Role: "admin", NoOwnMembership: true}
	demote := func(userID int64) int {
		_, err := auth.ChangeMemberRole(testutil.Ctx(), pool, operator, userID, "linguist")
		return status(err, http.StatusOK)
	}
	remove := func(userID int64) int {
		return status(auth.RemoveMember(testutil.Ctx(), pool, actor, userID), http.StatusNoContent)
	}
	want := func(got, want int) {
		t.Helper()
		if got != want {
			t.Fatalf("status %d, want %d", got, want)
		}
	}
	roleOf := func(userID int64) string {
		t.Helper()
		m, err := q.GetMembership(testutil.Ctx(), db.GetMembershipParams{UserID: userID, TenantID: tenant.ID})
		if err != nil {
			t.Fatalf("membership of user %d: %v", userID, err)
		}
		return m.Role
	}

	// One active admin: both mutations are refused and the row is untouched.
	want(demote(last.ID), http.StatusConflict)
	if got := roleOf(last.ID); got != "admin" {
		t.Fatalf("refused demote changed the role to %q", got)
	}
	want(remove(last.ID), http.StatusConflict)
	if got := roleOf(last.ID); got != "admin" {
		t.Fatalf("refused remove changed the membership, role now %q", got)
	}

	// A second active admin lifts the guard off the demote.
	second := testutil.SeedUserWithRole(t, q, tenant.ID, "second@lastadmin.test", "pw", "admin")
	want(demote(last.ID), http.StatusOK)
	if got := roleOf(last.ID); got != "linguist" {
		t.Fatalf("demote with a second admin present left the role %q, want linguist", got)
	}

	// The demotion moved the count: `second` is now the last active admin.
	want(remove(second.ID), http.StatusConflict)
	if got := roleOf(second.ID); got != "admin" {
		t.Fatalf("refused remove changed the membership, role now %q", got)
	}

	// And a third admin lifts the guard off the remove. The remove itself
	// re-reads the actor's live membership, which must be an enabled admin.
	testutil.SeedUserWithRole(t, q, tenant.ID, "third@lastadmin.test", "pw", "admin")
	// The guard let it through: the refusal is the actor's own, not the count's.
	var rule auth.MemberRuleError
	if err := auth.RemoveMember(testutil.Ctx(), pool, actor, second.ID); !errors.As(err, &rule) ||
		rule.Status != http.StatusConflict || rule.Msg != "your own access to this organization has ended" {
		t.Fatalf("remove by a project manager with a third admin present: %v, want the actor refused", err)
	}
	if _, err := pool.Exec(testutil.Ctx(), "UPDATE memberships SET role = 'admin' WHERE tenant_id = $1 AND user_id = $2", tenant.ID, caller.ID); err != nil {
		t.Fatalf("promote caller: %v", err)
	}
	want(remove(second.ID), http.StatusNoContent)
	if _, err := q.GetMembership(testutil.Ctx(), db.GetMembershipParams{UserID: second.ID, TenantID: tenant.ID}); err == nil {
		t.Fatal("remove with a third admin present left the membership in place")
	}
}
