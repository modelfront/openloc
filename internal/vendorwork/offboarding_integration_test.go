package vendorwork_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// handedInTask gives the vendor a second job of the fixture's project whose
// Translation task f.vLing holds and has handed in.
func (f actingFixture) handedInTask(t *testing.T) int64 {
	t.Helper()
	file := testutil.SeedFile(t, f.q, f.project.ID, "second.txt", db.FileFormatTxt)
	job := testutil.SeedJob(t, f.q, file.ID, "de")
	id := testutil.AssignStep(t, f.q, job.ID, f.translationStep, testutil.WorkflowStepSpec{Assignee: &f.vLing.ID, Status: "in_progress"})
	if _, err := f.pool.Exec(context.Background(),
		`UPDATE job_step_assignments SET vendor_tenant_id = $1, vendor_ready_at = now(), vendor_ready_by = $2 WHERE id = $3`,
		f.vendor.ID, f.vLing.ID, id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (f actingFixture) held(t *testing.T) bool {
	t.Helper()
	return testutil.CountRows(t, f.pool, `SELECT count(*) FROM translation_holds WHERE translation_id = $1`, f.translationID) > 0
}

func errorCode(t *testing.T, r *testRec) string {
	t.Helper()
	var out struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(r.body), &out); err != nil {
		t.Fatalf("error body %q: %v", r.body, err)
	}
	return out.Error.Code
}

// A vendor's admin offboards a linguist without removing them: the linguist
// loses access at once, their open task goes back to the queue and their
// holds in the client's job are released, while the task they handed in
// waits for delivery. Sending that task back puts it in the queue, not on
// the disabled linguist.
func TestIntegrationVendorAdminDisablesMember(t *testing.T) {
	f := newHandInFixture(t)
	handedIn := f.handedInTask(t)
	testutil.SeedHold(t, f.q, f.client.ID, f.job.ID, f.translationID, f.vLing.ID)
	disable := fmt.Sprintf("/api/members/%d/disable", f.vLing.ID)

	want(t, "a vendor PM disables", f.as(t, f.vPM, f.vendor, "project_manager", "POST", disable, nil), http.StatusForbidden)
	want(t, "a linguist disables", f.as(t, f.vNoPair, f.vendor, "linguist", "POST", disable, nil), http.StatusForbidden)
	want(t, "the admin disables themselves", f.as(t, f.vAdmin, f.vendor, "admin", "POST",
		fmt.Sprintf("/api/members/%d/disable", f.vAdmin.ID), nil), http.StatusBadRequest)
	want(t, "another vendor's admin disables", f.as(t, f.otherAdmin, f.otherVendor, "admin", "POST", disable, nil), http.StatusNotFound)
	want(t, "the client disables the vendor's member", f.as(t, f.owner, f.client, "owner", "POST", disable, nil), http.StatusNotFound)
	if a := f.task(t, f.translation); a.AssignedTo == nil {
		t.Fatal("a refused disable moved the task")
	}

	r := f.as(t, f.vAdmin, f.vendor, "admin", "POST", disable, nil)
	want(t, "the admin disables", r, http.StatusOK)
	if !strings.Contains(r.body, `"returned_tasks":1`) {
		t.Errorf("disable answered %s, want one task returned", r.body)
	}
	if a := f.task(t, f.translation); a.AssignedTo != nil || a.VendorTenantID == nil || *a.VendorTenantID != f.vendor.ID {
		t.Errorf("open task: person %v vendor %v, want the vendor's queue", a.AssignedTo, a.VendorTenantID)
	}
	if a := f.task(t, handedIn); a.AssignedTo == nil || *a.AssignedTo != f.vLing.ID {
		t.Errorf("handed-in task: person %v, want it to wait for delivery with the linguist", a.AssignedTo)
	}
	if f.held(t) {
		t.Error("the disabled linguist still holds a segment in the client's job")
	}
	if n := testutil.CountRows(t, f.pool,
		`SELECT count(*) FROM memberships WHERE tenant_id = $1 AND user_id = $2 AND disabled_at IS NOT NULL AND disabled_reason = 'offboarded'`,
		f.vendor.ID, f.vLing.ID); n != 1 {
		t.Errorf("membership not disabled as offboarded")
	}
	blocked := f.as(t, f.vLing, f.vendor, "linguist", "GET", "/api/tasks", nil)
	want(t, "the disabled linguist", blocked, http.StatusForbidden)
	if c := errorCode(t, blocked); c != "membership_disabled" {
		t.Errorf("code %q, want membership_disabled", c)
	}

	want(t, "send back", f.as(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/send-back",
		map[string]any{"task_ids": []int64{handedIn}}), http.StatusOK)
	if a := f.task(t, handedIn); a.AssignedTo != nil || a.VendorTenantID == nil {
		t.Errorf("sent-back task of a disabled linguist: person %v vendor %v, want the vendor's queue", a.AssignedTo, a.VendorTenantID)
	}

	want(t, "the admin enables", f.as(t, f.vAdmin, f.vendor, "admin", "POST",
		fmt.Sprintf("/api/members/%d/enable", f.vLing.ID), nil), http.StatusOK)
	want(t, "the enabled linguist", f.as(t, f.vLing, f.vendor, "linguist", "GET", "/api/tasks", nil), http.StatusOK)
	if a := f.task(t, f.translation); a.AssignedTo != nil {
		t.Error("enabling gave the task back; it stays in the queue")
	}
}

// The client may enable a vendor admin the 90-day rule disabled, but not one
// the vendor offboarded by hand: that is the vendor's call. The vendor's
// other admins may.
func TestIntegrationClientCannotUndoVendorOffboarding(t *testing.T) {
	f := newVendorFixture(t)
	second := testutil.SeedUserWithRole(t, f.q, f.vendor.ID, "second-admin@vendor.test", "pw", "admin")
	clientEnable := fmt.Sprintf("/api/vendor-orgs/%d/admins/%d/enable", f.vendor.ID, second.ID)

	if _, err := f.pool.Exec(context.Background(),
		`UPDATE memberships SET disabled_at = now(), disabled_reason = 'inactive' WHERE tenant_id = $1 AND user_id = $2`, f.vendor.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	want(t, "the vendor offboards an idle admin", f.as(t, f.vAdmin, f.vendor, "admin", "POST",
		fmt.Sprintf("/api/members/%d/disable", second.ID), nil), http.StatusOK)
	want(t, "the client enables an offboarded admin", f.as(t, f.owner, f.client, "owner", "POST", clientEnable, nil), http.StatusNotFound)
	if r := f.as(t, f.owner, f.client, "owner", "GET", "/api/vendor-orgs", nil); !strings.Contains(r.body, `"offboarded":true`) {
		t.Errorf("Vendors list does not mark the admin offboarded: %s", r.body)
	}
	want(t, "the vendor enables its admin", f.as(t, f.vAdmin, f.vendor, "admin", "POST",
		fmt.Sprintf("/api/members/%d/enable", second.ID), nil), http.StatusOK)

	if _, err := f.pool.Exec(context.Background(),
		`UPDATE memberships SET disabled_at = now(), disabled_reason = 'inactive' WHERE tenant_id = $1 AND user_id = $2`, f.vendor.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	want(t, "the client enables an idle admin", f.as(t, f.owner, f.client, "owner", "POST", clientEnable, nil), http.StatusOK)
}

// A client turns its vendor off: everyone there loses access at once, every
// open task of the vendor (queued, given to one of its people, handed in)
// comes back to the client with nobody on it, steps lose the vendor as
// default, holds in those jobs are released, and History records it. Done
// work keeps the vendor. Turning it on again opens the org, not the tasks.
func TestIntegrationClientDisablesVendorOrg(t *testing.T) {
	f := newHandInFixture(t)
	ctx := context.Background()
	handedIn := f.handedInTask(t)
	testutil.SeedHold(t, f.q, f.client.ID, f.job.ID, f.translationID, f.vLing.ID)
	doneFile := testutil.SeedFile(t, f.q, f.project.ID, "done.txt", db.FileFormatTxt)
	done := testutil.AssignStep(t, f.q, testutil.SeedJob(t, f.q, doneFile.ID, "de").ID, f.translationStep,
		testutil.WorkflowStepSpec{Assignee: &f.vLing.ID, Status: "completed"})
	for _, stmt := range []string{
		`UPDATE job_step_assignments SET vendor_tenant_id = $1 WHERE id = ` + fmt.Sprint(f.review),
		`UPDATE job_step_assignments SET vendor_tenant_id = $1 WHERE id = ` + fmt.Sprint(done),
		`UPDATE workflow_steps SET default_vendor_tenant_id = $1 WHERE id = ` + fmt.Sprint(f.reviewStep),
	} {
		if _, err := f.pool.Exec(ctx, stmt, f.vendor.ID); err != nil {
			t.Fatal(err)
		}
	}
	pm := testutil.SeedUserWithRole(t, f.q, f.client.ID, "pm@client.test", "pw", "project_manager")
	otherOwner := testutil.SeedUserWithRole(t, f.q, f.otherClient.ID, "owner@other.test", "pw", "owner")
	disable := fmt.Sprintf("/api/vendor-orgs/%d/status", f.vendor.ID)
	off := map[string]any{"status": "disabled", "note": "contract ended"}

	want(t, "the client's PM", f.as(t, pm, f.client, "project_manager", "PUT", disable, off), http.StatusForbidden)
	want(t, "another client", f.as(t, otherOwner, f.otherClient, "owner", "PUT", disable, off), http.StatusNotFound)
	want(t, "the vendor's own admin", f.as(t, f.vAdmin, f.vendor, "admin", "PUT", disable, off), http.StatusForbidden)
	want(t, "an ordinary org's id", f.as(t, f.owner, f.client, "owner", "PUT",
		fmt.Sprintf("/api/vendor-orgs/%d/status", f.otherClient.ID), off), http.StatusNotFound)

	r := f.as(t, f.owner, f.client, "owner", "PUT", disable, off)
	want(t, "the owner disables", r, http.StatusOK)
	if !strings.Contains(r.body, `"returned_tasks":3`) || !strings.Contains(r.body, `"cleared_defaults":1`) {
		t.Errorf("disable answered %s, want 3 tasks returned and 1 default cleared", r.body)
	}
	for name, id := range map[string]int64{"assigned": f.translation, "queued": f.review, "handed in": handedIn} {
		if a := f.task(t, id); a.AssignedTo != nil || a.VendorTenantID != nil {
			t.Errorf("%s task: person %v vendor %v, want the client's with nobody on it", name, a.AssignedTo, a.VendorTenantID)
		}
	}
	if n := testutil.CountRows(t, f.pool, `SELECT count(*) FROM job_step_assignments WHERE id = $1 AND vendor_ready_at IS NULL`, handedIn); n != 1 {
		t.Error("the returned task kept its hand-in")
	}
	if a := f.task(t, done); a.VendorTenantID == nil || *a.VendorTenantID != f.vendor.ID {
		t.Errorf("done task lost its vendor: %v", a.VendorTenantID)
	}
	if n := testutil.CountRows(t, f.pool, `SELECT count(*) FROM workflow_steps WHERE id = $1 AND default_vendor_tenant_id IS NULL`, f.reviewStep); n != 1 {
		t.Error("the step still defaults to the disabled vendor")
	}
	if f.held(t) {
		t.Error("the vendor's linguist still holds a segment in the returned job")
	}
	if n := testutil.CountRows(t, f.pool,
		`SELECT count(*) FROM project_events WHERE project_id = $1 AND event_type = 'workflow.vendor_tasks_returned'
		 AND details->>'vendor_org_name' = 'Vendor One' AND (details->>'count')::int = 3`, f.project.ID); n != 1 {
		t.Errorf("History has %d vendor-return events, want 1", n)
	}

	for _, who := range []struct {
		u          db.User
		role, path string
	}{{f.vAdmin, "admin", "/api/members"}, {f.vLing, "linguist", "/api/tasks"}} {
		r := f.as(t, who.u, f.vendor, who.role, "GET", who.path, nil)
		want(t, "a member of the disabled vendor", r, http.StatusForbidden)
		if c := errorCode(t, r); c != "vendor_org_disabled" {
			t.Errorf("%s: code %q, want vendor_org_disabled", who.role, c)
		}
	}
	if me := f.as(t, f.vAdmin, f.vendor, "admin", "GET", "/api/auth/me", nil); !strings.Contains(me.body, `"tenant_status":"vendor_disabled"`) {
		t.Errorf("/me does not report the disabled vendor: %s", me.body)
	}
	want(t, "assign to the disabled vendor", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.translation), map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusBadRequest)
	// A second vendor of the client, still on: the positive control for both lists.
	other := testutil.SeedVendorTenant(t, f.q, f.client.ID, "Vendor Still On")
	var assignable struct {
		Data []struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	r = f.as(t, f.owner, f.client, "owner", "GET", "/api/assignable-vendors", nil)
	want(t, "assignable vendors", r, http.StatusOK)
	decode(t, r, &assignable)
	offered := map[int64]bool{}
	for _, v := range assignable.Data {
		offered[v.ID] = true
	}
	if offered[f.vendor.ID] || !offered[other.ID] {
		t.Errorf("assignable vendors %+v: want the vendor still on, not the disabled one", assignable.Data)
	}
	var listed struct {
		Data []struct {
			ID         int64   `json:"id"`
			DisabledAt *string `json:"disabled_at"`
		} `json:"data"`
	}
	r = f.as(t, f.owner, f.client, "owner", "GET", "/api/vendor-orgs", nil)
	want(t, "vendors list", r, http.StatusOK)
	decode(t, r, &listed)
	states := map[int64]bool{}
	for _, v := range listed.Data {
		states[v.ID] = v.DisabledAt != nil
	}
	if disabled, ok := states[f.vendor.ID]; !ok || !disabled {
		t.Errorf("Vendors list does not show the vendor disabled: %+v", listed.Data)
	}
	if disabled, ok := states[other.ID]; !ok || disabled {
		t.Errorf("Vendors list does not show the other vendor as on: %+v", listed.Data)
	}

	enable := fmt.Sprintf("/api/vendor-orgs/%d/status", f.vendor.ID)
	on := map[string]any{"status": "active"}
	want(t, "another client enables", f.as(t, otherOwner, f.otherClient, "owner", "PUT", enable, on), http.StatusNotFound)
	want(t, "the client's PM enables", f.as(t, pm, f.client, "project_manager", "PUT", enable, on), http.StatusForbidden)
	want(t, "the vendor's admin enables", f.as(t, f.vAdmin, f.vendor, "admin", "PUT", enable, on), http.StatusForbidden)
	if n := testutil.CountRows(t, f.pool, `SELECT count(*) FROM tenants WHERE id = $1 AND vendor_disabled_at IS NOT NULL`, f.vendor.ID); n != 1 {
		t.Fatal("a refused enable turned the vendor on")
	}
	want(t, "the owner enables", f.as(t, f.owner, f.client, "owner", "PUT", enable, on), http.StatusOK)
	want(t, "the vendor's admin after enable", f.as(t, f.vAdmin, f.vendor, "admin", "GET", "/api/members", nil), http.StatusOK)
	if a := f.task(t, f.translation); a.VendorTenantID != nil {
		t.Error("enabling gave the vendor its tasks back")
	}
}
