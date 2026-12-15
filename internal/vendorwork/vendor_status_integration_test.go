package vendorwork_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/testutil"
	"openloc/internal/vendoraccess"
)

// setVendorStatus is the client's owner setting the fixture vendor's status.
func (f vendorFixture) setVendorStatus(t *testing.T, body map[string]any) *testRec {
	t.Helper()
	return f.as(t, f.owner, f.client, "owner", "PUT", fmt.Sprintf("/api/vendor-orgs/%d/status", f.vendor.ID), body)
}

// toVendorQueue puts tasks in the fixture vendor's queue, accepted.
func (f vendorFixture) toVendorQueue(t *testing.T, ids ...int64) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_assignments SET vendor_tenant_id = $1, assigned_to = NULL WHERE id = ANY($2)`, f.vendor.ID, ids); err != nil {
		t.Fatal(err)
	}
	f.accepted(t, ids...)
}

// assignableVendorIDs is what the client's assign pickers offer.
func (f vendorFixture) assignableVendorIDs(t *testing.T) map[int64]bool {
	t.Helper()
	r := f.as(t, f.owner, f.client, "owner", "GET", "/api/assignable-vendors", nil)
	want(t, "assignable vendors", r, http.StatusOK)
	var out struct {
		Data []struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &out); err != nil {
		t.Fatal(err)
	}
	ids := map[int64]bool{}
	for _, v := range out.Data {
		ids[v.ID] = true
	}
	return ids
}

func (f vendorFixture) vendorColumn(t *testing.T, column string) string {
	t.Helper()
	var v *string
	if err := f.pool.QueryRow(context.Background(), `SELECT `+column+`::text FROM tenants WHERE id = $1`, f.vendor.ID).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v == nil {
		return ""
	}
	return *v
}

// Only the client's owners and admins set a vendor's status, only for their
// own vendor, and a request that breaks a rule changes nothing.
func TestIntegrationVendorStatusRules(t *testing.T) {
	f := newVendorFixture(t)
	pm := testutil.SeedUserWithRole(t, f.q, f.client.ID, "pm@client.test", "pw", "project_manager")
	otherOwner := testutil.SeedUserWithRole(t, f.q, f.otherClient.ID, "owner@other.test", "pw", "owner")
	path := fmt.Sprintf("/api/vendor-orgs/%d/status", f.vendor.ID)
	hold := map[string]any{"status": "on_hold"}

	want(t, "the client's PM", f.as(t, pm, f.client, "project_manager", "PUT", path, hold), http.StatusForbidden)
	want(t, "the vendor's own admin", f.as(t, f.vAdmin, f.vendor, "admin", "PUT", path, hold), http.StatusForbidden)
	want(t, "another client", f.as(t, otherOwner, f.otherClient, "owner", "PUT", path, hold), http.StatusNotFound)
	want(t, "an ordinary org's id", f.as(t, f.owner, f.client, "owner", "PUT",
		fmt.Sprintf("/api/vendor-orgs/%d/status", f.otherClient.ID), hold), http.StatusNotFound)

	inAnHour := time.Now().Add(time.Hour).Format(time.RFC3339)
	anHourAgo := time.Now().Add(-time.Hour).Format(time.RFC3339)
	for name, body := range map[string]map[string]any{
		"an unknown status":          {"status": "pending"},
		"an end time for active":     {"status": "active", "on_hold_until": inAnHour},
		"an end time in the past":    {"status": "on_hold", "on_hold_until": anHourAgo},
		"a date with no time":        {"status": "on_hold", "on_hold_until": "2030-01-01"},
		"a note over 500 characters": {"status": "archived", "note": strings.Repeat("é", 501)},
	} {
		want(t, name, f.setVendorStatus(t, body), http.StatusBadRequest)
	}
	if got := f.vendorColumn(t, "vendor_work_status"); got != "active" {
		t.Fatalf("a refused change set the status to %q", got)
	}
	if got := f.vendorColumn(t, "vendor_disabled_at"); got != "" {
		t.Fatal("a refused change turned the vendor off")
	}
	// 500 characters is the limit, counted in characters, not bytes.
	want(t, "a note of 500 characters", f.setVendorStatus(t, map[string]any{"status": "testing", "note": strings.Repeat("é", 500)}), http.StatusOK)
}

// A vendor on hold keeps its access and the tasks it has, but no assign path
// offers or takes it until it is Testing or Active again.
func TestIntegrationVendorOnHoldTakesNoNewWork(t *testing.T) {
	f := newVendorFixture(t)
	f.toVendorQueue(t, f.translation)
	tomorrow := time.Now().Add(24 * time.Hour).Format(time.RFC3339)

	r := f.setVendorStatus(t, map[string]any{"status": "on_hold", "note": "holidays", "on_hold_until": tomorrow})
	want(t, "put on hold", r, http.StatusOK)
	if f.vendorColumn(t, "vendor_on_hold_until") == "" {
		t.Fatal("the hold's end was not stored")
	}
	if a := f.task(t, f.translation); a.VendorTenantID == nil || *a.VendorTenantID != f.vendor.ID {
		t.Fatal("a hold took the vendor's task back")
	}
	want(t, "the vendor's admin on hold", f.as(t, f.vAdmin, f.vendor, "admin", "GET", "/api/members", nil), http.StatusOK)

	if f.assignableVendorIDs(t)[f.vendor.ID] {
		t.Error("the assign pickers offer a vendor on hold")
	}
	assign := f.as(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/projects/%d/tasks/assign", f.project.ID),
		map[string]any{"task_ids": []int64{f.review}, "vendor_org_id": f.vendor.ID})
	want(t, "assign to a vendor on hold", assign, http.StatusBadRequest)
	if a := f.task(t, f.review); a.VendorTenantID != nil {
		t.Fatal("a refused assign put the task in the vendor's queue")
	}

	want(t, "back to testing", f.setVendorStatus(t, map[string]any{"status": "testing"}), http.StatusOK)
	if !f.assignableVendorIDs(t)[f.vendor.ID] {
		t.Error("the assign pickers leave out a vendor in Testing")
	}
	assign = f.as(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/projects/%d/tasks/assign", f.project.ID),
		map[string]any{"task_ids": []int64{f.review}, "vendor_org_id": f.vendor.ID})
	want(t, "assign to a vendor in Testing", assign, http.StatusOK)
	if got := f.vendorColumn(t, "vendor_on_hold_until"); got != "" {
		t.Errorf("leaving the hold kept its end date %s", got)
	}
}

// Disabled and Archived end access, each with an optional note, and the
// Vendors list filters on both.
func TestIntegrationVendorDisabledAndArchived(t *testing.T) {
	f := newVendorFixture(t)
	f.toVendorQueue(t, f.translation)

	want(t, "archive", f.setVendorStatus(t, map[string]any{"status": "archived"}), http.StatusOK)
	if got := f.vendorColumn(t, "vendor_disabled_kind"); got != "archived" {
		t.Fatalf("kind %q, want archived", got)
	}
	if a := f.task(t, f.translation); a.VendorTenantID != nil {
		t.Error("archiving left the vendor its task")
	}
	want(t, "the vendor's admin once archived", f.as(t, f.vAdmin, f.vendor, "admin", "GET", "/api/members", nil), http.StatusForbidden)

	list := func(status string) string {
		r := f.as(t, f.owner, f.client, "owner", "GET", "/api/vendor-orgs?status="+status, nil)
		want(t, "list "+status, r, http.StatusOK)
		return r.body
	}
	vendorName := fmt.Sprintf(`"name":%q`, f.vendor.Name)
	if !strings.Contains(list("archived"), vendorName) || strings.Contains(list("active"), vendorName) || strings.Contains(list("disabled"), vendorName) {
		t.Error("the status filter does not put the vendor under Archived only")
	}
	if strings.Contains(list(""), vendorName) || !strings.Contains(list("all"), vendorName) {
		t.Error("the Vendors list shows an archived vendor by default, or hides it under All")
	}
	want(t, "an unknown filter", f.as(t, f.owner, f.client, "owner", "GET", "/api/vendor-orgs?status=pending", nil), http.StatusBadRequest)

	want(t, "disable", f.setVendorStatus(t, map[string]any{"status": "disabled", "note": "quality dispute"}), http.StatusOK)
	if !strings.Contains(list("disabled"), `"note":"quality dispute"`) {
		t.Error("the Vendors list does not show the note")
	}
	want(t, "back to active", f.setVendorStatus(t, map[string]any{"status": "active"}), http.StatusOK)
	want(t, "the vendor's admin once active", f.as(t, f.vAdmin, f.vendor, "admin", "GET", "/api/members", nil), http.StatusOK)
	if got := f.vendorColumn(t, "vendor_status_note"); got != "" {
		t.Errorf("the reason %q outlived the status", got)
	}
}

// daysUnused dates the last use of the vendor's memberships (all, or one).
func (f vendorFixture) daysUnused(t *testing.T, days int, userID int64) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), `UPDATE memberships SET last_active_at = now() - make_interval(days => $3)
		WHERE tenant_id = $1 AND ($2 = 0 OR user_id = $2)`, f.vendor.ID, userID, days); err != nil {
		t.Fatal(err)
	}
}

// staleMembers counts the vendor's enabled memberships unused for over a day.
func (f vendorFixture) staleMembers(t *testing.T, userID int64) int64 {
	t.Helper()
	return testutil.CountRows(t, f.pool, `SELECT count(*) FROM memberships WHERE tenant_id = $1 AND ($2 = 0 OR user_id = $2)
		AND disabled_at IS NULL AND last_active_at < now() - interval '1 day'`, f.vendor.ID, userID)
}

// The hold sweep disables a vendor org whose hold has ended, as a Disable by
// hand does: no note, its open tasks back with the client, no step default
// on it; its work status goes back to the one before the hold.
func TestIntegrationHoldSweepDisablesAVendor(t *testing.T) {
	f := newVendorFixture(t)
	ctx := context.Background()
	f.toVendorQueue(t, f.review)
	if _, err := f.pool.Exec(ctx, `UPDATE workflow_steps SET default_vendor_tenant_id = $1 WHERE id = $2`, f.vendor.ID, f.reviewStep); err != nil {
		t.Fatal(err)
	}
	want(t, "testing", f.setVendorStatus(t, map[string]any{"status": "testing"}), http.StatusOK)
	until := time.Now().Add(time.Hour).Format(time.RFC3339)
	want(t, "on hold", f.setVendorStatus(t, map[string]any{"status": "on_hold", "note": "holidays", "on_hold_until": until}), http.StatusOK)
	if n := testutil.CountRows(t, f.pool, `SELECT count(*) FROM tenants WHERE id = $1 AND vendor_on_hold_until = $2::timestamptz`, f.vendor.ID, until); n != 1 {
		t.Fatalf("the hold's end was not stored as %s: %q", until, f.vendorColumn(t, "vendor_on_hold_until"))
	}

	sweep := vendoraccess.NewHoldSweeper(f.pool, f.q)
	if err := sweep.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.vendorColumn(t, "vendor_disabled_at"); got != "" {
		t.Fatal("a hold ending in an hour disabled the vendor already")
	}

	// The end comes.
	if _, err := f.pool.Exec(ctx, `UPDATE tenants SET vendor_on_hold_until = vendor_on_hold_until - interval '2 hours' WHERE id = $1`, f.vendor.ID); err != nil {
		t.Fatal(err)
	}
	if err := sweep.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.vendorColumn(t, "vendor_disabled_kind"); got != "disabled" {
		t.Fatalf("kind after the hold: %q, want disabled", got)
	}
	for column, want := range map[string]string{"vendor_status_note": "", "vendor_on_hold_until": "", "vendor_work_status": "testing"} {
		if got := f.vendorColumn(t, column); got != want {
			t.Errorf("%s after the hold: %q, want %q", column, got, want)
		}
	}
	if a := f.task(t, f.review); a.VendorTenantID != nil {
		t.Error("the vendor kept its open task")
	}
	if n := testutil.CountRows(t, f.pool, `SELECT count(*) FROM workflow_steps WHERE default_vendor_tenant_id = $1`, f.vendor.ID); n != 0 {
		t.Error("a step kept the disabled vendor as default")
	}
	want(t, "the vendor's admin", f.as(t, f.vAdmin, f.vendor, "admin", "GET", "/api/members", nil), http.StatusForbidden)
}

// The hold sweep disables a member whose hold has ended, in a vendor org that
// is not on hold: their open tasks go back to the vendor's queue.
func TestIntegrationHoldSweepDisablesAMember(t *testing.T) {
	f := newVendorFixture(t)
	ctx := context.Background()
	f.toVendorQueue(t, f.translation)
	want(t, "assign", f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign",
		map[string]any{"task_ids": []int64{f.translation}, "user_id": f.vLing.ID}), http.StatusOK)
	want(t, "testing", f.setMemberStatus(t, f.vLing.ID, map[string]any{"status": "testing"}), http.StatusOK)
	until := time.Now().Add(time.Hour).Format(time.RFC3339)
	want(t, "on hold", f.setMemberStatus(t, f.vLing.ID, map[string]any{"status": "on_hold", "note": "parental leave",
		"on_hold_until": until}), http.StatusOK)
	if n := testutil.CountRows(t, f.pool, `SELECT count(*) FROM memberships WHERE tenant_id = $1 AND user_id = $2 AND on_hold_until = $3::timestamptz`,
		f.vendor.ID, f.vLing.ID, until); n != 1 {
		t.Fatalf("the hold's end was not stored as %s: %q", until, f.membershipColumn(t, f.vLing.ID, "on_hold_until"))
	}
	// The end comes.
	if _, err := f.pool.Exec(ctx, `UPDATE memberships SET on_hold_until = on_hold_until - interval '2 hours' WHERE tenant_id = $1 AND user_id = $2`, f.vendor.ID, f.vLing.ID); err != nil {
		t.Fatal(err)
	}

	if err := vendoraccess.NewHoldSweeper(f.pool, f.q).Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.membershipColumn(t, f.vLing.ID, "disabled_reason"); got != "offboarded" {
		t.Fatalf("reason after the hold: %q, want offboarded", got)
	}
	want(t, "the linguist after the hold", f.as(t, f.vLing, f.vendor, "linguist", "GET", "/api/tasks", nil), http.StatusForbidden)
	for column, want := range map[string]string{"on_hold_until": "", "status_note": "", "work_status": "testing"} {
		if got := f.membershipColumn(t, f.vLing.ID, column); got != want {
			t.Errorf("%s after the hold: %q, want %q", column, got, want)
		}
	}
	if a := f.task(t, f.translation); a.AssignedTo != nil || a.VendorTenantID == nil || *a.VendorTenantID != f.vendor.ID {
		t.Errorf("task: person %v vendor %v, want the vendor's queue", a.AssignedTo, a.VendorTenantID)
	}
	if got := f.membershipColumn(t, f.vPM.ID, "disabled_at"); got != "" {
		t.Error("the sweep disabled a member who was not on hold")
	}
}

// Leaving a hold by hand restarts the 90 days too, for the vendor org's
// people and for a member.
func TestIntegrationLeavingAHoldRestartsTheDays(t *testing.T) {
	f := newVendorFixture(t)
	want(t, "vendor on hold", f.setVendorStatus(t, map[string]any{"status": "on_hold"}), http.StatusOK)
	f.daysUnused(t, 80, 0)
	want(t, "vendor active", f.setVendorStatus(t, map[string]any{"status": "active"}), http.StatusOK)
	if n := f.staleMembers(t, 0); n != 0 {
		t.Errorf("%d members kept their days after the vendor's hold", n)
	}

	want(t, "member on hold", f.setMemberStatus(t, f.vLing.ID, map[string]any{"status": "on_hold"}), http.StatusOK)
	f.daysUnused(t, 80, 0)
	want(t, "member active", f.setMemberStatus(t, f.vLing.ID, map[string]any{"status": "active"}), http.StatusOK)
	if n := f.staleMembers(t, f.vLing.ID); n != 0 {
		t.Error("the member kept their days after their hold")
	}
	if n := f.staleMembers(t, f.vPM.ID); n != 1 {
		t.Error("a member's hold restarted another member's days")
	}
}

// Sending a job back to a step a vendor on hold did reopens it with the
// client, nobody on it: a vendor on hold gets no new work.
func TestIntegrationRejectSkipsAVendorOnHold(t *testing.T) {
	f := newVendorFixture(t)
	f.translationDoneByVendor(t)
	want(t, "on hold", f.setVendorStatus(t, map[string]any{"status": "on_hold"}), http.StatusOK)

	f.reject(t)
	if a := f.task(t, f.translation); a.Status != "in_progress" || a.AssignedTo != nil || a.VendorTenantID != nil {
		t.Errorf("reopened task: status %s person %v vendor %v, want in progress with the client, nobody on it", a.Status, a.AssignedTo, a.VendorTenantID)
	}
}

// A hold ends when the vendor org is turned off: the status before the hold
// is what it comes back to.
func TestIntegrationDisableEndsAVendorHold(t *testing.T) {
	f := newVendorFixture(t)
	want(t, "testing", f.setVendorStatus(t, map[string]any{"status": "testing"}), http.StatusOK)
	want(t, "on hold", f.setVendorStatus(t, map[string]any{"status": "on_hold"}), http.StatusOK)
	want(t, "archive", f.setVendorStatus(t, map[string]any{"status": "archived"}), http.StatusOK)
	if got := f.vendorColumn(t, "vendor_work_status"); got != "testing" {
		t.Errorf("work status while archived %q, want testing, the status before the hold", got)
	}
}
