package auth_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// changeEmailNow runs the whole link flow for userID and fails the test
// unless it succeeds.
func (e emailChangeEnv) changeEmailNow(t *testing.T, userID int64, newEmail string) {
	t.Helper()
	status, codeStr, token := e.request(t, userID, newEmail)
	if status != http.StatusAccepted || token == "" {
		t.Fatalf("request = %d %s", status, codeStr)
	}
	if status, codeStr, _ := e.confirm(t, token); status != http.StatusOK {
		t.Fatalf("confirm = %d %s", status, codeStr)
	}
}

// A member whose own email change disabled them is enabled by any enabled
// owner or admin of the org, except that only an owner enables an owner: an
// admin enables another admin here, which the rank rule of a hand disable
// refuses. A project manager enables nobody. Enabling clears the previous
// address and gives the member their role back.
func TestIntegrationEmailChange_EnableRule(t *testing.T) {
	e, cleanup := newEmailChangeEnv(t)
	defer cleanup()
	o := newCustomerOrg(t, e.q)

	enable := func(actor db.User, role string, target db.User) int {
		t.Helper()
		return testutil.DoRequestWithRole(t, e.router, http.MethodPost,
			fmt.Sprintf("/api/members/%d/enable", target.ID), nil, actor.ID, o.tenant.ID, role).Code
	}

	e.changeEmailNow(t, o.admin.ID, "admin@main-new.test")
	e.changeEmailNow(t, o.owner.ID, "owner@main-new.test")
	e.changeEmailNow(t, o.linguist.ID, "lin@main-new.test")

	for _, c := range []struct {
		name   string
		actor  db.User
		role   string
		target db.User
		want   int
	}{
		{"a manager enables a linguist", o.pm, auth.RoleProjectManager, o.linguist, http.StatusForbidden},
		{"an admin enables an owner", o.admin2, auth.RoleAdmin, o.owner, http.StatusForbidden},
		{"an admin enables an admin", o.admin2, auth.RoleAdmin, o.admin, http.StatusOK},
		{"an admin enables a linguist", o.admin2, auth.RoleAdmin, o.linguist, http.StatusOK},
		{"an owner enables an owner", o.owner2, auth.RoleOwner, o.owner, http.StatusOK},
	} {
		if got := enable(c.actor, c.role, c.target); got != c.want {
			t.Errorf("%s = %d, want %d", c.name, got, c.want)
		}
	}
	for _, u := range []db.User{o.admin, o.owner, o.linguist} {
		m := e.membership(t, u.ID, o.tenant.ID)
		if m.DisabledAt.Valid || m.DisabledReason != nil || m.PreviousEmail != nil {
			t.Errorf("%s after enable: disabled %v reason %v previous %v", u.Email, m.DisabledAt.Valid, m.DisabledReason, m.PreviousEmail)
		}
	}

	// The relaxed rule is only for an email change: an admin an owner
	// disabled by hand still needs an owner.
	if code := testutil.DoRequestWithRole(t, e.router, http.MethodPost, fmt.Sprintf("/api/members/%d/disable", o.admin.ID), nil, o.owner.ID, o.tenant.ID, auth.RoleOwner).Code; code != http.StatusOK {
		t.Fatalf("owner disables admin = %d", code)
	}
	if got := enable(o.admin2, auth.RoleAdmin, o.admin); got != http.StatusForbidden {
		t.Errorf("an admin enables an admin an owner disabled by hand = %d, want 403", got)
	}
}

// After the change the member cannot work in the org; once an owner enables
// them they enter it with the new email and their old role, and the work
// assigned to them (a segment hold, running and waiting tasks, step defaults)
// is still theirs.
func TestIntegrationEmailChange_EnabledMemberWorksAgain(t *testing.T) {
	e, cleanup := newEmailChangeEnv(t)
	defer cleanup()

	org := testutil.SeedTenant(t, e.q, "Back Org")
	owner := testutil.SeedUserWithRole(t, e.q, org.ID, "owner@back.test", "pw", auth.RoleOwner)
	me := testutil.SeedUserWithRole(t, e.q, org.ID, "lin@back.test", "pw", auth.RoleLinguist)
	work := seedOrgWork(t, e.pool, e.q, org.ID, me.ID)
	p := testutil.SeedProject(t, e.q, org.ID, "Held", "en", []string{"de"})
	file := testutil.SeedFile(t, e.q, p.ID, "h.txt", db.FileFormatTxt)
	held := testutil.SeedTranslation(t, e.q, testutil.SeedSegment(t, e.q, file.ID, "Hello", 0).ID, "de", db.TranslationStatusNeedsReview)
	testutil.SeedHold(t, e.q, org.ID, testutil.SeedJob(t, e.q, file.ID, "de").ID, held.ID, me.ID)

	status, codeStr, token := e.request(t, me.ID, "lin@back-new.test")
	if status != http.StatusAccepted || token == "" {
		t.Fatalf("request = %d %s", status, codeStr)
	}
	status, codeStr, rec := e.confirm(t, token)
	if status != http.StatusOK {
		t.Fatalf("confirm = %d %s", status, codeStr)
	}
	identity := cookieValue(rec, "openloc_token")
	// enter selects the org with the confirming browser's session and returns
	// /me and the status of their task list, read with the org token.
	enter := func() (map[string]any, int) {
		t.Helper()
		code, body := do(t, e.router, http.MethodPost, fmt.Sprintf("/api/auth/orgs/%d/select", org.ID), identity, nil)
		if code != http.StatusOK {
			t.Fatalf("select org = %d %v", code, body)
		}
		orgToken := body["token"].(string)
		code, meBody := do(t, e.router, http.MethodGet, "/api/auth/me", orgToken, nil)
		if code != http.StatusOK {
			t.Fatalf("/me in the org = %d %v", code, meBody)
		}
		tasks, _ := do(t, e.router, http.MethodGet, "/api/tasks", orgToken, nil)
		return meBody["data"].(map[string]any), tasks
	}

	if data, tasks := enter(); data["membership_disabled"] != true || tasks != http.StatusForbidden {
		t.Fatalf("before enable: membership_disabled %v, tasks %d; want true and 403", data["membership_disabled"], tasks)
	}

	rec2 := testutil.DoRequestWithRole(t, e.router, http.MethodPost,
		fmt.Sprintf("/api/members/%d/enable", me.ID), nil, owner.ID, org.ID, auth.RoleOwner)
	testutil.AssertStatus(t, rec2, http.StatusOK)

	data, tasks := enter()
	if data["membership_disabled"] == true || tasks != http.StatusOK {
		t.Errorf("after enable: membership_disabled %v, tasks %d; want not disabled and 200", data["membership_disabled"], tasks)
	}
	if data["email"] != "lin@back-new.test" || data["role"] != auth.RoleLinguist {
		t.Errorf("after enable: email %v role %v, want the new email and linguist", data["email"], data["role"])
	}

	for name, q := range map[string][2]any{
		"the segment hold":    {"SELECT count(*) FROM translation_holds WHERE translation_id = $1 AND user_id = $2", held.ID},
		"the running task":    {"SELECT count(*) FROM job_step_assignments WHERE id = $1 AND assigned_to = $2", work.running},
		"the waiting task":    {"SELECT count(*) FROM job_step_assignments WHERE id = $1 AND assigned_to = $2", work.waiting},
		"the step default":    {"SELECT count(*) FROM workflow_steps WHERE id = $1 AND default_assignee = $2", work.projectStep},
		"the library default": {"SELECT count(*) FROM workflow_definition_steps WHERE id = $1 AND default_assignee = $2", work.libraryStep},
	} {
		if testutil.CountRows(t, e.pool, q[0].(string), q[1], me.ID) == 0 {
			t.Errorf("%s is no longer theirs", name)
		}
	}
}

// A client org enables a vendor admin its vendor disabled for disuse, never
// one whose own email change disabled them: that is the vendor's call.
func TestIntegrationEmailChange_ClientDoesNotEnableVendorAdmin(t *testing.T) {
	e, cleanup := newEmailChangeEnv(t)
	defer cleanup()

	client := testutil.SeedTenant(t, e.q, "Client Org")
	clientOwner := testutil.SeedUserWithRole(t, e.q, client.ID, "owner@client.test", "pw", auth.RoleOwner)
	vendor := testutil.SeedVendorTenant(t, e.q, client.ID, "Vendor Org")
	vAdmin := testutil.SeedIdentity(t, e.q, "admin@vendor.test")
	testutil.SeedMembership(t, e.q, vAdmin.ID, vendor.ID, auth.RoleAdmin)
	vAdmin2 := testutil.SeedIdentity(t, e.q, "admin2@vendor.test")
	testutil.SeedMembership(t, e.q, vAdmin2.ID, vendor.ID, auth.RoleAdmin)

	e.changeEmailNow(t, vAdmin.ID, "admin@vendor-new.test")
	// An account made without a name has its email as its name: the name
	// follows the change, so lists stop showing the old address.
	if u, err := e.q.GetUser(context.Background(), vAdmin.ID); err != nil || u.Name != "admin@vendor-new.test" {
		t.Errorf("name = %q (%v), want the new email", u.Name, err)
	}
	// The client's Vendors list says so, so it offers no Enable that would fail.
	list := testutil.DoRequestWithRole(t, e.router, http.MethodGet, "/api/vendor-orgs", nil, clientOwner.ID, client.ID, auth.RoleOwner)
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), `"email":"admin@vendor-new.test","disabled":true,"offboarded":false,"archived":false,"email_changed":true`) {
		t.Errorf("vendor list = %d %s, want the admin marked email_changed", list.Code, list.Body.String())
	}
	code := testutil.DoRequestWithRole(t, e.router, http.MethodPost,
		fmt.Sprintf("/api/vendor-orgs/%d/admins/%d/enable", vendor.ID, vAdmin.ID), nil, clientOwner.ID, client.ID, auth.RoleOwner).Code
	if code != http.StatusNotFound {
		t.Errorf("client enables the vendor admin = %d, want 404", code)
	}
	if !e.membership(t, vAdmin.ID, vendor.ID).DisabledAt.Valid {
		t.Error("the client enabled a vendor admin who changed their email")
	}
	code = testutil.DoRequestWithRole(t, e.router, http.MethodPost,
		fmt.Sprintf("/api/members/%d/enable", vAdmin.ID), nil, vAdmin2.ID, vendor.ID, auth.RoleAdmin).Code
	if code != http.StatusOK {
		t.Errorf("the other vendor admin enables them = %d, want 200", code)
	}
}
