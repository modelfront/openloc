package auth_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// customerOrg is an ordinary org with one member of every role, and a second
// owner and admin so an equal rank can be tried.
type customerOrg struct {
	tenant, other                db.Tenant
	owner, owner2, admin, admin2 db.User
	pm, linguist, linguist2, req db.User
	otherOwner                   db.User
}

func newCustomerOrg(t *testing.T, q db.Querier) customerOrg {
	t.Helper()
	var o customerOrg
	o.tenant = testutil.SeedTenant(t, q, "Main Org")
	o.owner = testutil.SeedUserWithRole(t, q, o.tenant.ID, "owner@main.test", "pw", auth.RoleOwner)
	o.owner2 = testutil.SeedUserWithRole(t, q, o.tenant.ID, "owner2@main.test", "pw", auth.RoleOwner)
	o.admin = testutil.SeedUserWithRole(t, q, o.tenant.ID, "admin@main.test", "pw", auth.RoleAdmin)
	o.admin2 = testutil.SeedUserWithRole(t, q, o.tenant.ID, "admin2@main.test", "pw", auth.RoleAdmin)
	o.pm = testutil.SeedUserWithRole(t, q, o.tenant.ID, "pm@main.test", "pw", auth.RoleProjectManager)
	o.linguist = testutil.SeedUserWithRole(t, q, o.tenant.ID, "lin@main.test", "pw", auth.RoleLinguist)
	o.linguist2 = testutil.SeedUserWithRole(t, q, o.tenant.ID, "lin2@main.test", "pw", auth.RoleLinguist)
	o.req = testutil.SeedUserWithRole(t, q, o.tenant.ID, "req@main.test", "pw", auth.StoredRole(auth.RoleCustomer))
	o.other = testutil.SeedTenant(t, q, "Other Org")
	o.otherOwner = testutil.SeedUserWithRole(t, q, o.other.ID, "owner@other.test", "pw", auth.RoleOwner)
	return o
}

// An owner or admin of an ordinary org disables a member whose role ranks
// strictly below their own, and enables them again under the same rule.
// Nobody disables an equal, someone above them, or themselves; a project
// manager or linguist disables nobody; another org's member is not found.
func TestIntegrationCustomerDisableMember_RankRule(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	o := newCustomerOrg(t, q)

	disabled := func(userID int64) bool {
		t.Helper()
		m, err := q.GetMembership(ctx, db.GetMembershipParams{UserID: userID, TenantID: o.tenant.ID})
		if err != nil {
			t.Fatalf("GetMembership: %v", err)
		}
		return m.DisabledAt.Valid
	}
	reset := func() {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE memberships SET disabled_at = NULL, disabled_reason = NULL WHERE tenant_id = $1`, o.tenant.ID); err != nil {
			t.Fatal(err)
		}
	}
	call := func(actor db.User, role, action string, target db.User) int {
		t.Helper()
		return testutil.DoRequestWithRole(t, router, http.MethodPost,
			fmt.Sprintf("/api/members/%d/%s", target.ID, action), nil, actor.ID, o.tenant.ID, role).Code
	}

	for _, c := range []struct {
		name   string
		actor  db.User
		role   string
		target db.User
		want   int
	}{
		{"owner disables an admin", o.owner, auth.RoleOwner, o.admin, http.StatusOK},
		{"owner disables a manager", o.owner, auth.RoleOwner, o.pm, http.StatusOK},
		{"owner disables a linguist", o.owner, auth.RoleOwner, o.linguist, http.StatusOK},
		{"owner disables a customer", o.owner, auth.RoleOwner, o.req, http.StatusOK},
		{"owner disables another owner", o.owner, auth.RoleOwner, o.owner2, http.StatusForbidden},
		{"owner disables themselves", o.owner, auth.RoleOwner, o.owner, http.StatusBadRequest},
		{"admin disables a manager", o.admin, auth.RoleAdmin, o.pm, http.StatusOK},
		{"admin disables a linguist", o.admin, auth.RoleAdmin, o.linguist, http.StatusOK},
		{"admin disables a customer", o.admin, auth.RoleAdmin, o.req, http.StatusOK},
		{"admin disables another admin", o.admin, auth.RoleAdmin, o.admin2, http.StatusForbidden},
		{"admin disables an owner", o.admin, auth.RoleAdmin, o.owner, http.StatusForbidden},
		{"manager disables a linguist", o.pm, auth.RoleProjectManager, o.linguist, http.StatusForbidden},
		{"linguist disables a linguist", o.linguist2, auth.RoleLinguist, o.linguist, http.StatusForbidden},
	} {
		t.Run(c.name, func(t *testing.T) {
			reset()
			if got := call(c.actor, c.role, "disable", c.target); got != c.want {
				t.Fatalf("disable = %d, want %d", got, c.want)
			}
			if got, want := disabled(c.target.ID), c.want == http.StatusOK; got != want {
				t.Errorf("target disabled = %v, want %v", got, want)
			}
		})
	}

	t.Run("a role change does not get around the rank rule", func(t *testing.T) {
		reset()
		role := func(actor db.User, actorRole string, target db.User, to string) int {
			t.Helper()
			return testutil.DoRequestWithRole(t, router, http.MethodPut, fmt.Sprintf("/api/members/%d/role", target.ID),
				map[string]string{"role": to}, actor.ID, o.tenant.ID, actorRole).Code
		}
		if code := call(o.owner, auth.RoleOwner, "disable", o.admin2); code != http.StatusOK {
			t.Fatalf("owner disables admin = %d", code)
		}
		if code := role(o.admin, auth.RoleAdmin, o.admin2, auth.RoleLinguist); code != http.StatusForbidden {
			t.Errorf("admin demotes an admin the owner disabled = %d, want 403", code)
		}
		if code := call(o.admin, auth.RoleAdmin, "enable", o.admin2); code != http.StatusForbidden {
			t.Errorf("admin enables that admin after the demote attempt = %d, want 403", code)
		}
		if !disabled(o.admin2.ID) {
			t.Fatal("the admin the owner disabled was enabled")
		}
		if code := call(o.owner, auth.RoleOwner, "disable", o.linguist); code != http.StatusOK {
			t.Fatalf("owner disables linguist = %d", code)
		}
		if code := role(o.owner, auth.RoleOwner, o.linguist, auth.RoleOwner); code != http.StatusForbidden {
			t.Errorf("owner promotes a disabled linguist to owner = %d, want 403 (nobody could enable them)", code)
		}
		if code := role(o.admin, auth.RoleAdmin, o.linguist, auth.RoleProjectManager); code != http.StatusOK {
			t.Errorf("admin changes a disabled linguist to manager = %d, want 200", code)
		}
		if code := role(o.owner, auth.RoleOwner, o.admin2, auth.RoleLinguist); code != http.StatusOK {
			t.Errorf("owner demotes the disabled admin = %d, want 200", code)
		}
		if _, err := pool.Exec(ctx, `UPDATE memberships SET role = CASE user_id WHEN $2 THEN 'admin' ELSE 'linguist' END
			WHERE tenant_id = $1 AND user_id IN ($2, $3)`, o.tenant.ID, o.admin2.ID, o.linguist.ID); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("another org's owner does not find the member", func(t *testing.T) {
		reset()
		code := testutil.DoRequestWithRole(t, router, http.MethodPost,
			fmt.Sprintf("/api/members/%d/disable", o.linguist.ID), nil, o.otherOwner.ID, o.other.ID, auth.RoleOwner).Code
		if code != http.StatusNotFound {
			t.Errorf("cross-org disable = %d, want 404", code)
		}
		if disabled(o.linguist.ID) {
			t.Error("another org disabled the member")
		}
	})

	t.Run("enable follows the same rank rule", func(t *testing.T) {
		reset()
		if code := call(o.owner, auth.RoleOwner, "disable", o.admin2); code != http.StatusOK {
			t.Fatalf("owner disables admin = %d", code)
		}
		if code := call(o.admin, auth.RoleAdmin, "enable", o.admin2); code != http.StatusForbidden {
			t.Errorf("admin enables an admin the owner disabled = %d, want 403", code)
		}
		if !disabled(o.admin2.ID) {
			t.Fatal("an admin enabled another admin")
		}
		if code := call(o.pm, auth.RoleProjectManager, "enable", o.admin2); code != http.StatusForbidden {
			t.Errorf("manager enables = %d, want 403", code)
		}
		if code := call(o.owner, auth.RoleOwner, "enable", o.admin2); code != http.StatusOK {
			t.Errorf("owner enables the admin = %d, want 200", code)
		}
		if disabled(o.admin2.ID) {
			t.Error("the admin is still disabled")
		}
		if code := call(o.admin, auth.RoleAdmin, "disable", o.linguist); code != http.StatusOK {
			t.Fatalf("admin disables linguist = %d", code)
		}
		if code := call(o.admin, auth.RoleAdmin, "enable", o.linguist); code != http.StatusOK {
			t.Errorf("admin enables the linguist = %d, want 200", code)
		}
	})
}

// A disabled member of an ordinary org is refused in that org on every
// channel (session, personal access token) with membership_disabled, /me says
// so, their other org still works, and enabling gives the access back.
func TestIntegrationCustomerDisableMember_Gate(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	o := newCustomerOrg(t, q)
	testutil.SeedMembership(t, q, o.linguist.ID, o.other.ID, auth.RoleLinguist)
	pat := testutil.SeedAPIToken(t, q, o.tenant.ID, o.linguist.ID, "read", time.Hour)

	refused := func(t *testing.T, what string, code int, body []byte) {
		t.Helper()
		if code != http.StatusForbidden {
			t.Fatalf("%s = %d, want 403 (%s)", what, code, body)
		}
		var out struct {
			Error struct{ Code string } `json:"error"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatalf("%s body %q: %v", what, body, err)
		}
		if out.Error.Code != "membership_disabled" {
			t.Errorf("%s code = %q, want membership_disabled", what, out.Error.Code)
		}
	}

	testutil.AssertStatus(t, testutil.DoRequestWithRole(t, router, http.MethodPost,
		fmt.Sprintf("/api/members/%d/disable", o.linguist.ID), nil, o.admin.ID, o.tenant.ID, auth.RoleAdmin), http.StatusOK)

	rec := testutil.DoRequestWithRole(t, router, http.MethodGet, "/api/tasks", nil, o.linguist.ID, o.tenant.ID, auth.RoleLinguist)
	refused(t, "session GET /api/tasks", rec.Code, rec.Body.Bytes())
	rec = testutil.DoRequestWithRawToken(t, router, http.MethodGet, "/api/v1/projects", nil, pat)
	refused(t, "token GET /api/v1/projects", rec.Code, rec.Body.Bytes())

	rec = testutil.DoRequestWithRole(t, router, http.MethodGet, "/api/auth/me", nil, o.linguist.ID, o.tenant.ID, auth.RoleLinguist)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var me struct {
		Data map[string]any `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &me)
	if me.Data["membership_disabled"] != true {
		t.Errorf("/me = %v, want membership_disabled true", me.Data)
	}

	testutil.AssertStatus(t, testutil.DoRequestWithRole(t, router, http.MethodGet, "/api/tasks", nil,
		o.linguist.ID, o.other.ID, auth.RoleLinguist), http.StatusOK)

	testutil.AssertStatus(t, testutil.DoRequestWithRole(t, router, http.MethodPost,
		fmt.Sprintf("/api/members/%d/enable", o.linguist.ID), nil, o.admin.ID, o.tenant.ID, auth.RoleAdmin), http.StatusOK)
	testutil.AssertStatus(t, testutil.DoRequestWithRole(t, router, http.MethodGet, "/api/tasks", nil,
		o.linguist.ID, o.tenant.ID, auth.RoleLinguist), http.StatusOK)
}

// Disabling a member of an ordinary org takes them off its work, like
// removing them: no step names them as default, their running and waiting
// tasks go back to the queue and their segment holds are released. Done
// tasks keep who did them, and their work in another org stays.
func TestIntegrationCustomerDisableMember_ReleasesTheirWork(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	o := newCustomerOrg(t, q)
	testutil.SeedMembership(t, q, o.linguist.ID, o.other.ID, auth.RoleLinguist)
	here := seedOrgWork(t, pool, q, o.tenant.ID, o.linguist.ID)
	there := seedOrgWork(t, pool, q, o.other.ID, o.linguist.ID)
	p := testutil.SeedProject(t, q, o.tenant.ID, "Held", "en", []string{"de"})
	job := testutil.SeedJob(t, q, testutil.SeedFile(t, q, p.ID, "h.txt", db.FileFormatTxt).ID, "de")
	seg := testutil.SeedSegment(t, q, job.FileID, "Hello", 1)
	tr := testutil.SeedTranslation(t, q, seg.ID, "de", db.TranslationStatusNeedsReview)
	testutil.SeedHold(t, q, o.tenant.ID, job.ID, tr.ID, o.linguist.ID)

	rec := testutil.DoRequestWithRole(t, router, http.MethodPost,
		fmt.Sprintf("/api/members/%d/disable", o.linguist.ID), nil, o.owner.ID, o.tenant.ID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var body struct {
		Data struct {
			ReturnedTasks int `json:"returned_tasks"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &body)
	if body.Data.ReturnedTasks != 2 {
		t.Errorf("returned_tasks = %d, want 2 (the running and the waiting task)", body.Data.ReturnedTasks)
	}

	on := func(query string, id int64) bool {
		return testutil.CountRows(t, pool, query, id, o.linguist.ID) > 0
	}
	const stepDefault = "SELECT count(*) FROM workflow_steps WHERE id = $1 AND default_assignee = $2"
	const libDefault = "SELECT count(*) FROM workflow_definition_steps WHERE id = $1 AND default_assignee = $2"
	const task = "SELECT count(*) FROM job_step_assignments WHERE id = $1 AND assigned_to = $2"
	for _, c := range []struct {
		name  string
		query string
		id    int64
		want  bool
	}{
		{"project step default", stepDefault, here.projectStep, false},
		{"library step default", libDefault, here.libraryStep, false},
		{"running task", task, here.running, false},
		{"waiting task", task, here.waiting, false},
		{"done task", task, here.done, true},
		{"other org: project step default", stepDefault, there.projectStep, true},
		{"other org: running task", task, there.running, true},
	} {
		if got := on(c.query, c.id); got != c.want {
			t.Errorf("%s names the disabled member: %v, want %v", c.name, got, c.want)
		}
	}
	if n := testutil.CountRows(t, pool, "SELECT count(*) FROM translation_holds WHERE job_id = $1 AND user_id = $2", job.ID, o.linguist.ID); n != 0 {
		t.Errorf("%d segment holds left, want 0", n)
	}
}

// A disabled admin does not count as the admin an org must keep: a platform
// operator in the org as itself cannot demote the last enabled admin.
func TestIntegrationLastAdminGuard_IgnoresDisabledAdmins(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	org := testutil.SeedTenant(t, q, "Two Admins")
	last := testutil.SeedUserWithRole(t, q, org.ID, "last@two.test", "pw", auth.RoleAdmin)
	off := testutil.SeedUserWithRole(t, q, org.ID, "off@two.test", "pw", auth.RoleAdmin)
	if _, err := pool.Exec(ctx, `UPDATE memberships SET disabled_at = now(), disabled_reason = 'offboarded'
		WHERE tenant_id = $1 AND user_id = $2`, org.ID, off.ID); err != nil {
		t.Fatal(err)
	}
	operator := auth.MemberActor{TenantID: org.ID, UserID: off.ID + 1000, Role: auth.RoleOwner, NoOwnMembership: true}

	_, err := auth.ChangeMemberRole(ctx, pool, operator, last.ID, auth.RoleLinguist)
	var rule auth.MemberRuleError
	if !errors.As(err, &rule) || rule.Status != http.StatusConflict {
		t.Fatalf("demote the last enabled admin = %v, want a 409 last-admin refusal", err)
	}
	m, err := q.GetMembership(ctx, db.GetMembershipParams{UserID: last.ID, TenantID: org.ID})
	if err != nil {
		t.Fatal(err)
	}
	if m.Role != auth.RoleAdmin {
		t.Errorf("the last enabled admin is now %q", m.Role)
	}
}

// Removing a disabled admin takes no admin who can act away, so the last
// enabled admin may do it.
func TestIntegrationRemoveDisabledAdmin_WithOneEnabledAdminLeft(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	org := testutil.SeedTenant(t, q, "One Enabled Admin")
	enabled := testutil.SeedUserWithRole(t, q, org.ID, "on@one.test", "pw", auth.RoleAdmin)
	off := testutil.SeedUserWithRole(t, q, org.ID, "off@one.test", "pw", auth.RoleAdmin)
	if _, err := pool.Exec(ctx, `UPDATE memberships SET disabled_at = now(), disabled_reason = 'offboarded'
		WHERE tenant_id = $1 AND user_id = $2`, org.ID, off.ID); err != nil {
		t.Fatal(err)
	}

	actor := auth.MemberActor{TenantID: org.ID, UserID: enabled.ID, Role: auth.RoleAdmin}
	if err := auth.RemoveMember(ctx, pool, actor, off.ID); err != nil {
		t.Fatalf("remove the disabled admin: %v, want it removed", err)
	}
	if _, err := q.GetMembership(ctx, db.GetMembershipParams{UserID: off.ID, TenantID: org.ID}); err == nil {
		t.Error("the disabled admin is still a member")
	}
}
