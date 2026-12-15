package vendorwork_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/auth"
	"openloc/internal/testutil"
	"openloc/internal/vendoraccess"
)

// setMemberStatus is the vendor's admin setting userID's status.
func (f vendorFixture) setMemberStatus(t *testing.T, userID int64, body map[string]any) *testRec {
	t.Helper()
	return f.as(t, f.vAdmin, f.vendor, "admin", "PUT", fmt.Sprintf("/api/members/%d/status", userID), body)
}

func (f vendorFixture) membershipColumn(t *testing.T, userID int64, column string) string {
	t.Helper()
	var v *string
	if err := f.pool.QueryRow(context.Background(), `SELECT `+column+`::text FROM memberships WHERE tenant_id = $1 AND user_id = $2`, f.vendor.ID, userID).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v == nil {
		return ""
	}
	return *v
}

// Only a vendor org's admins set member statuses, never their own and never
// in an ordinary org.
func TestIntegrationMemberStatusRules(t *testing.T) {
	f := newVendorFixture(t)
	path := fmt.Sprintf("/api/members/%d/status", f.vLing.ID)
	hold := map[string]any{"status": "on_hold"}

	want(t, "the vendor's PM", f.as(t, f.vPM, f.vendor, "project_manager", "PUT", path, hold), http.StatusForbidden)
	want(t, "another vendor's admin", f.as(t, f.otherAdmin, f.otherVendor, "admin", "PUT", path, hold), http.StatusNotFound)
	want(t, "the admin's own status", f.as(t, f.vAdmin, f.vendor, "admin", "PUT",
		fmt.Sprintf("/api/members/%d/status", f.vAdmin.ID), hold), http.StatusBadRequest)
	want(t, "an ordinary org", f.as(t, f.owner, f.client, "owner", "PUT",
		fmt.Sprintf("/api/members/%d/status", f.inLinguist.ID), hold), http.StatusBadRequest)
	want(t, "an end time for active", f.setMemberStatus(t, f.vLing.ID, map[string]any{"status": "active", "on_hold_until": "2030-01-01T00:00:00Z"}), http.StatusBadRequest)
	if got := f.membershipColumn(t, f.vLing.ID, "work_status"); got != "active" {
		t.Fatalf("a refused change set the status to %q", got)
	}
}

// A member on hold keeps their access and the task they have, but the
// vendor's Assign gives them nothing new until they are back.
func TestIntegrationMemberOnHoldTakesNoNewWork(t *testing.T) {
	f := newVendorFixture(t)
	f.toVendorQueue(t, f.translation, f.review)
	want(t, "assign translation", f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign",
		map[string]any{"task_ids": []int64{f.translation}, "user_id": f.vLing.ID}), http.StatusOK)

	want(t, "on hold", f.setMemberStatus(t, f.vLing.ID, map[string]any{"status": "on_hold", "note": "vacation"}), http.StatusOK)
	if a := f.task(t, f.translation); a.AssignedTo == nil || *a.AssignedTo != f.vLing.ID {
		t.Fatal("a hold took the member's task")
	}
	want(t, "the member on hold signs in", f.as(t, f.vLing, f.vendor, "linguist", "GET", "/api/tasks", nil), http.StatusOK)

	cands := f.as(t, f.vAdmin, f.vendor, "admin", "GET", fmt.Sprintf("/api/vendor-work/candidates?task_ids=%d", f.review), nil)
	want(t, "candidates", cands, http.StatusOK)
	if strings.Contains(cands.body, fmt.Sprintf(`"id":%d,`, f.vLing.ID)) {
		t.Error("the vendor's Assign offers a member on hold")
	}
	want(t, "assign to a member on hold", f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign",
		map[string]any{"task_ids": []int64{f.review}, "user_id": f.vLing.ID}), http.StatusBadRequest)

	page := f.as(t, f.vAdmin, f.vendor, "admin", "GET", "/api/members/page", nil)
	want(t, "members page", page, http.StatusOK)
	if !strings.Contains(page.body, `"status":{"status":"on_hold","on_hold_until":null,"note":"vacation"}`) {
		t.Errorf("the Members tab does not show the hold: %s", page.body)
	}

	want(t, "back to active", f.setMemberStatus(t, f.vLing.ID, map[string]any{"status": "active"}), http.StatusOK)
	cands = f.as(t, f.vAdmin, f.vendor, "admin", "GET", fmt.Sprintf("/api/vendor-work/candidates?task_ids=%d", f.review), nil)
	if !strings.Contains(cands.body, fmt.Sprintf(`"id":%d,`, f.vLing.ID)) {
		t.Errorf("the vendor's Assign leaves out a member back from hold: %s", cands.body)
	}
	want(t, "assign once back", f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign",
		map[string]any{"task_ids": []int64{f.review}, "user_id": f.vLing.ID}), http.StatusOK)
}

// Archived turns the membership off like Disabled; the client cannot enable
// an archived admin, and setting the member back to Active enables them and
// forgets the reason.
func TestIntegrationMemberArchived(t *testing.T) {
	f := newVendorFixture(t)
	admin2 := testutil.SeedUserWithRole(t, f.q, f.vendor.ID, "admin2@vendor.test", "pw", "admin")

	want(t, "archive", f.setMemberStatus(t, admin2.ID, map[string]any{"status": "archived", "note": "left the agency"}), http.StatusOK)
	if got := f.membershipColumn(t, admin2.ID, "disabled_reason"); got != "archived" {
		t.Fatalf("reason %q, want archived", got)
	}
	want(t, "the archived admin", f.as(t, admin2, f.vendor, "admin", "GET", "/api/members", nil), http.StatusForbidden)
	want(t, "the client enables an archived admin", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/vendor-orgs/%d/admins/%d/enable", f.vendor.ID, admin2.ID), nil), http.StatusNotFound)
	list := f.as(t, f.owner, f.client, "owner", "GET", "/api/vendor-orgs", nil)
	want(t, "vendors list", list, http.StatusOK)
	if !strings.Contains(list.body, `"archived":true`) {
		t.Errorf("the client's Vendors list does not mark the archived admin: %s", list.body)
	}

	want(t, "back to testing", f.setMemberStatus(t, admin2.ID, map[string]any{"status": "testing"}), http.StatusOK)
	want(t, "the admin once back", f.as(t, admin2, f.vendor, "admin", "GET", "/api/members", nil), http.StatusOK)
	if got := f.membershipColumn(t, admin2.ID, "work_status"); got != "testing" {
		t.Errorf("status %q, want testing", got)
	}
	if got := f.membershipColumn(t, admin2.ID, "status_note"); got != "" {
		t.Errorf("the reason %q outlived the status", got)
	}
}

// A hold ends when the member is disabled: enabling them again, by the
// status or by Enable, never leaves them silently on hold.
func TestIntegrationDisableEndsAMemberHold(t *testing.T) {
	f := newVendorFixture(t)
	want(t, "testing", f.setMemberStatus(t, f.vLing.ID, map[string]any{"status": "testing"}), http.StatusOK)
	want(t, "on hold", f.setMemberStatus(t, f.vLing.ID, map[string]any{"status": "on_hold"}), http.StatusOK)
	want(t, "disable", f.setMemberStatus(t, f.vLing.ID, map[string]any{"status": "disabled", "note": "left"}), http.StatusOK)
	want(t, "enable", f.as(t, f.vAdmin, f.vendor, "admin", "POST", fmt.Sprintf("/api/members/%d/enable", f.vLing.ID), nil), http.StatusOK)
	if got := f.membershipColumn(t, f.vLing.ID, "work_status"); got != "testing" {
		t.Errorf("status after enable %q, want testing, the status before the hold", got)
	}
}

// The hold sweep never leaves a vendor org without an enabled admin: an
// admin whose hold ended while no other admin is enabled stays on hold,
// and is disabled by the first sweep after another admin is enabled again.
func TestIntegrationHoldSweepKeepsTheLastAdmin(t *testing.T) {
	f := newVendorFixture(t)
	ctx := context.Background()
	admin2 := testutil.SeedUserWithRole(t, f.q, f.vendor.ID, "admin2@vendor.test", "pw", "admin")
	want(t, "admin2 on hold", f.setMemberStatus(t, admin2.ID, map[string]any{"status": "on_hold",
		"on_hold_until": time.Now().Add(time.Hour).Format(time.RFC3339)}), http.StatusOK)
	// The admin on hold turns the other admin off.
	want(t, "admin2 disables the first admin", f.as(t, admin2, f.vendor, "admin", "PUT",
		fmt.Sprintf("/api/members/%d/status", f.vAdmin.ID), map[string]any{"status": "disabled"}), http.StatusOK)
	if _, err := f.pool.Exec(ctx, `UPDATE memberships SET on_hold_until = on_hold_until - interval '2 hours' WHERE tenant_id = $1 AND user_id = $2`, f.vendor.ID, admin2.ID); err != nil {
		t.Fatal(err)
	}

	sweep := vendoraccess.NewHoldSweeper(f.pool, f.q)
	if err := sweep.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.membershipColumn(t, admin2.ID, "disabled_at"); got != "" {
		t.Fatal("the sweep disabled the vendor org's last enabled admin")
	}
	if got := f.membershipColumn(t, admin2.ID, "work_status"); got != "on_hold" {
		t.Fatalf("the last admin's status %q, want on_hold", got)
	}
	want(t, "the last admin", f.as(t, admin2, f.vendor, "admin", "GET", "/api/members", nil), http.StatusOK)
	// The check the sweep makes under its locks, past the list's own filter.
	keeps := func(userID int64) bool {
		t.Helper()
		ok, err := auth.KeepsAnAdminWithout(ctx, f.q, f.vendor.ID, userID)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if keeps(admin2.ID) {
		t.Error("turning off the last enabled admin keeps an admin, says the check")
	}
	if !keeps(f.vLing.ID) {
		t.Error("turning off a linguist leaves no admin, says the check")
	}

	want(t, "admin2 enables the first admin", f.as(t, admin2, f.vendor, "admin", "PUT",
		fmt.Sprintf("/api/members/%d/status", f.vAdmin.ID), map[string]any{"status": "active"}), http.StatusOK)
	if !keeps(admin2.ID) {
		t.Error("with another admin enabled, the check still refuses")
	}
	if err := sweep.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.membershipColumn(t, admin2.ID, "disabled_reason"); got != "offboarded" {
		t.Fatalf("with another admin enabled, the ended hold left reason %q, want offboarded", got)
	}
}
