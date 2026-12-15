package vendorwork_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"openloc/internal/testutil"
)

// holdVendor puts the fixture vendor on hold; its open tasks continue.
func (f vendorFixture) holdVendor(t *testing.T) {
	t.Helper()
	want(t, "on hold", f.setVendorStatus(t, map[string]any{"status": "on_hold"}), http.StatusOK)
}

// An upload gives a vendor on hold no task through the step defaults it
// keeps: its steps start with nobody (the first with the uploader).
func TestIntegrationUploadSkipsAVendorOnHold(t *testing.T) {
	f := newVendorFixture(t)
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `UPDATE workflow_steps SET default_vendor_tenant_id = $1 WHERE id = ANY($2)`,
		f.vendor.ID, []int64{f.translationStep, f.reviewStep}); err != nil {
		t.Fatal(err)
	}
	f.holdVendor(t)

	rec := testutil.DoFileUpload(t, f.router, fmt.Sprintf("/api/projects/%d/files", f.project.ID),
		"brochure.json", "application/json", `{"greeting": "Hello"}`, f.owner.ID, f.client.ID)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	if n := testutil.CountRows(t, f.pool, `SELECT count(*) FROM job_step_assignments jsa
		JOIN jobs j ON j.id = jsa.job_id JOIN files fl ON fl.id = j.file_id
		WHERE fl.name = 'brochure.json' AND jsa.vendor_tenant_id = $1`, f.vendor.ID); n != 0 {
		t.Fatalf("the upload put %d tasks in the queue of a vendor on hold", n)
	}
}

// While a step keeps a vendor on hold as its default, the steps still save
// unchanged; picking that vendor as a new default is refused.
func TestIntegrationStepsSaveWithAKeptDefaultOnHold(t *testing.T) {
	f := newVendorFixture(t)
	if _, err := f.pool.Exec(context.Background(), `UPDATE workflow_steps SET default_vendor_tenant_id = $1 WHERE id = $2`, f.vendor.ID, f.reviewStep); err != nil {
		t.Fatal(err)
	}
	f.holdVendor(t)
	path := fmt.Sprintf("/api/projects/%d/workflow-steps", f.project.ID)
	keep := map[string]any{"steps": []map[string]any{
		{"existing_step_id": f.translationStep},
		{"existing_step_id": f.reviewStep, "default_vendor_tenant_id": f.vendor.ID},
	}}
	want(t, "save with the kept default", f.as(t, f.owner, f.client, "owner", "PUT", path, keep), http.StatusOK)

	pick := map[string]any{"steps": []map[string]any{
		{"existing_step_id": f.translationStep, "default_vendor_tenant_id": f.vendor.ID},
		{"existing_step_id": f.reviewStep, "default_vendor_tenant_id": f.vendor.ID},
	}}
	want(t, "a new default on hold", f.as(t, f.owner, f.client, "owner", "PUT", path, pick), http.StatusBadRequest)
}

// With On hold and Continue, a task already given to the vendor starts in
// its queue when its turn comes; a step that only defaults to it starts with
// nobody.
func TestIntegrationAdvanceKeepsTasksOfAVendorOnHold(t *testing.T) {
	f := newVendorFixture(t)
	f.toVendorQueue(t, f.review)
	f.holdVendor(t)

	want(t, "advance", f.as(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), map[string]any{}), http.StatusOK)
	if a := f.task(t, f.review); a.Status != "in_progress" || a.VendorTenantID == nil || *a.VendorTenantID != f.vendor.ID {
		t.Fatalf("review after advance: status %s vendor %v, want in progress in the vendor's queue", a.Status, a.VendorTenantID)
	}
}

func TestIntegrationAdvanceSkipsADefaultOnHold(t *testing.T) {
	f := newVendorFixture(t)
	if _, err := f.pool.Exec(context.Background(), `UPDATE workflow_steps SET default_vendor_tenant_id = $1 WHERE id = $2`, f.vendor.ID, f.reviewStep); err != nil {
		t.Fatal(err)
	}
	f.holdVendor(t)

	want(t, "advance", f.as(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), map[string]any{}), http.StatusOK)
	if a := f.task(t, f.review); a.Status != "in_progress" || a.VendorTenantID != nil || a.AssignedTo != nil {
		t.Fatalf("review after advance: status %s person %v vendor %v, want in progress with nobody", a.Status, a.AssignedTo, a.VendorTenantID)
	}
}

// Sending a job back to a step a vendor member on hold did reopens it in the
// vendor's queue, not on them.
func TestIntegrationRejectSkipsAMemberOnHold(t *testing.T) {
	f := newVendorFixture(t)
	f.translationDoneByVendor(t)
	want(t, "member on hold", f.setMemberStatus(t, f.vLing.ID, map[string]any{"status": "on_hold"}), http.StatusOK)

	f.reject(t)
	if a := f.task(t, f.translation); a.Status != "in_progress" || a.AssignedTo != nil || a.VendorTenantID == nil || *a.VendorTenantID != f.vendor.ID {
		t.Errorf("reopened task: status %s person %v vendor %v, want in progress in the vendor's queue", a.Status, a.AssignedTo, a.VendorTenantID)
	}
}

// A handed-in task sent back to a member on hold goes to the vendor's queue.
func TestIntegrationSendBackSkipsAMemberOnHold(t *testing.T) {
	f := newHandInFixture(t)
	id := f.handedInTask(t)
	want(t, "member on hold", f.setMemberStatus(t, f.vLing.ID, map[string]any{"status": "on_hold"}), http.StatusOK)

	want(t, "send back", f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/send-back", map[string]any{"task_ids": []int64{id}}), http.StatusOK)
	if a := f.task(t, id); a.AssignedTo != nil || a.VendorTenantID == nil || *a.VendorTenantID != f.vendor.ID {
		t.Errorf("sent-back task: person %v vendor %v, want the vendor's queue", a.AssignedTo, a.VendorTenantID)
	}
}

// libraryDefaults links the fixture's steps to step definitions, as the
// editor's library steps are, and gives Review the vendor as its default.
func (f vendorFixture) libraryDefaults(t *testing.T) (translationDef, reviewDef int64) {
	t.Helper()
	ctx := context.Background()
	tr := testutil.SeedStepDefinition(t, f.q, f.client.ID, "Translation", "human", "", nil)
	rv := testutil.SeedStepDefinition(t, f.q, f.client.ID, "Review", "human", "", nil)
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE workflow_steps SET step_definition_id = $1 WHERE id = $2`, []any{tr.ID, f.translationStep}},
		{`UPDATE workflow_steps SET step_definition_id = $1, default_vendor_tenant_id = $2 WHERE id = $3`, []any{rv.ID, f.vendor.ID, f.reviewStep}},
	} {
		if _, err := f.pool.Exec(ctx, stmt.sql, stmt.args...); err != nil {
			t.Fatal(err)
		}
	}
	return tr.ID, rv.ID
}

// The editor sends library steps by definition: the one keeping its default
// vendor on hold at its own place still saves.
func TestIntegrationLibraryStepsSaveWithAKeptDefaultOnHold(t *testing.T) {
	f := newVendorFixture(t)
	tr, rv := f.libraryDefaults(t)
	f.holdVendor(t)
	path := fmt.Sprintf("/api/projects/%d/workflow-steps", f.project.ID)
	want(t, "save the library steps", f.as(t, f.owner, f.client, "owner", "PUT", path, map[string]any{"steps": []map[string]any{
		{"step_definition_id": tr},
		{"step_definition_id": rv, "default_vendor_tenant_id": f.vendor.ID},
	}}), http.StatusOK)
}

// A kept default does not travel: the same step named again further down, or
// at another place, is a new default and refused for a vendor on hold, so no
// task lands in its queue.
func TestIntegrationKeptDefaultOnHoldDoesNotMove(t *testing.T) {
	f := newVendorFixture(t)
	tr, rv := f.libraryDefaults(t)
	f.holdVendor(t)
	path := fmt.Sprintf("/api/projects/%d/workflow-steps", f.project.ID)
	for name, steps := range map[string][]map[string]any{
		"the step named twice by id": {
			{"existing_step_id": f.translationStep}, {"existing_step_id": f.reviewStep, "default_vendor_tenant_id": f.vendor.ID},
			{"existing_step_id": f.reviewStep, "default_vendor_tenant_id": f.vendor.ID},
		},
		"the step appended by definition": {
			{"step_definition_id": tr}, {"step_definition_id": rv, "default_vendor_tenant_id": f.vendor.ID},
			{"step_definition_id": rv, "default_vendor_tenant_id": f.vendor.ID},
		},
		"the default moved to Translation": {
			{"step_definition_id": tr, "default_vendor_tenant_id": f.vendor.ID}, {"step_definition_id": rv},
		},
	} {
		want(t, name, f.as(t, f.owner, f.client, "owner", "PUT", path, map[string]any{"steps": steps}), http.StatusBadRequest)
	}
	if n := testutil.CountRows(t, f.pool, `SELECT count(*) FROM job_step_assignments WHERE vendor_tenant_id = $1`, f.vendor.ID); n != 0 {
		t.Fatalf("%d tasks went to the vendor on hold", n)
	}
}

// With On hold and Continue, a task already given to a vendor member on hold
// stays theirs when its turn comes.
func TestIntegrationAdvanceKeepsTasksOfAMemberOnHold(t *testing.T) {
	f := newVendorFixture(t)
	f.toVendorQueue(t, f.review)
	if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_assignments SET assigned_to = $1 WHERE id = $2`, f.vLing.ID, f.review); err != nil {
		t.Fatal(err)
	}
	want(t, "member on hold", f.setMemberStatus(t, f.vLing.ID, map[string]any{"status": "on_hold"}), http.StatusOK)

	want(t, "advance", f.as(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), map[string]any{}), http.StatusOK)
	if a := f.task(t, f.review); a.Status != "in_progress" || a.AssignedTo == nil || *a.AssignedTo != f.vLing.ID {
		t.Fatalf("review after advance: status %s person %v, want in progress with the member on hold", a.Status, a.AssignedTo)
	}
}

// A kept default is still refused once its vendor is turned off: the save
// never writes a disabled vendor back as a step's default.
func TestIntegrationKeptDefaultOfADisabledVendorIsRefused(t *testing.T) {
	f := newVendorFixture(t)
	tr, rv := f.libraryDefaults(t)
	if _, err := f.pool.Exec(context.Background(), `UPDATE tenants SET vendor_disabled_at = now() WHERE id = $1`, f.vendor.ID); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/projects/%d/workflow-steps", f.project.ID)
	want(t, "save with the disabled vendor kept", f.as(t, f.owner, f.client, "owner", "PUT", path, map[string]any{"steps": []map[string]any{
		{"step_definition_id": tr},
		{"step_definition_id": rv, "default_vendor_tenant_id": f.vendor.ID},
	}}), http.StatusBadRequest)
}
