package vendorwork_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// projectIDs lists the project ids of a vendor project list response.
func projectIDs(t *testing.T, r *testRec) []int64 {
	t.Helper()
	var body struct {
		Data []struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &body); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
	out := make([]int64, len(body.Data))
	for i, d := range body.Data {
		out[i] = d.ID
	}
	return out
}

// countOf reads the count of a vendor task count response.
func countOf(t *testing.T, r *testRec) int32 {
	t.Helper()
	var body struct {
		Data struct {
			Count int32 `json:"count"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &body); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
	return body.Data.Count
}

// When the client archives a project, its work leaves the vendor's lists and
// counts; the work of the client's other projects stays.
func TestIntegrationVendorWork_ArchivedProjectLeavesTheVendorLists(t *testing.T) {
	f := newVendorFixture(t)
	f.sendToVendor(t, f.translation)

	archived := testutil.SeedProject(t, f.q, f.client.ID, "Old handbook", "en", []string{"de"})
	file := testutil.SeedFile(t, f.q, archived.ID, "old.txt", db.FileFormatTxt)
	job := testutil.SeedJob(t, f.q, file.ID, "de")
	archivedTask := testutil.SeedWorkflow(t, f.q, archived.SettingsProfileID, job.ID,
		testutil.WorkflowStepSpec{Name: "Translation", StepType: "human", Assignee: &f.inLinguist.ID, Status: "in_progress"},
	)[0]
	want(t, "send the other project's task to the vendor", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", job.ID, archivedTask), map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusOK)

	get := func(label, path string) *testRec {
		t.Helper()
		r := f.as(t, f.vAdmin, f.vendor, "admin", "GET", path, nil)
		want(t, label, r, http.StatusOK)
		return r
	}

	// Before the archive the vendor sees both projects, so the filter is what
	// removes one.
	if got := projectIDs(t, get("projects", "/api/vendor-work/projects")); !slices.Contains(got, archived.ID) || !slices.Contains(got, f.project.ID) {
		t.Fatalf("projects before the archive = %v, want %d and %d", got, f.project.ID, archived.ID)
	}
	if got := countOf(t, get("answer count", "/api/vendor-work/tasks/answer-count")); got != 2 {
		t.Fatalf("answer count before the archive = %d, want 2", got)
	}

	testutil.SetProjectArchived(t, f.pool, archived.ID, true)

	if got := projectIDs(t, get("projects", "/api/vendor-work/projects")); !slices.Equal(got, []int64{f.project.ID}) {
		t.Errorf("projects = %v, want only %d", got, f.project.ID)
	}
	for _, view := range []string{"answer", "all"} {
		if got := taskIDs(t, get("tasks "+view, "/api/vendor-work/tasks?view="+view)); !slices.Equal(got, []int64{f.translation}) {
			t.Errorf("tasks?view=%s = %v, want only %d", view, got, f.translation)
		}
	}
	if got := countOf(t, get("answer count", "/api/vendor-work/tasks/answer-count")); got != 1 {
		t.Errorf("answer count = %d, want 1", got)
	}
}

// taskRow reads a task's whole row, to tell whether a refused write changed it.
func taskRow(t *testing.T, f vendorFixture, id int64) string {
	t.Helper()
	var row string
	if err := f.pool.QueryRow(context.Background(),
		`SELECT row_to_json(j)::text FROM job_step_assignments j WHERE id = $1`, id).Scan(&row); err != nil {
		t.Fatal(err)
	}
	return row
}

// A vendor cannot answer, date or assign the task of an archived client
// project, and the task stays as it was; after unarchive the same writes go
// through, so the archive is what refused them.
func TestIntegrationVendorWork_ArchivedProjectRefusesVendorWrites(t *testing.T) {
	f := newVendorFixture(t)
	f.sendToVendor(t, f.translation)
	ids := []int64{f.translation}
	due := time.Now().Add(72 * time.Hour).UTC().Truncate(time.Second)
	writes := []struct {
		label, role, path string
		body              map[string]any
	}{
		{"accept", "admin", "/api/vendor-work/tasks/accept", map[string]any{"task_ids": ids}},
		{"set the due date", "project_manager", "/api/vendor-work/tasks/due-date", map[string]any{"task_ids": ids, "due_date": due.Format(time.RFC3339)}},
		{"assign", "admin", "/api/vendor-work/tasks/assign", map[string]any{"task_ids": ids, "user_id": f.vLing.ID}},
	}
	user := map[string]*db.User{"admin": &f.vAdmin, "project_manager": &f.vPM}

	testutil.SetProjectArchived(t, f.pool, f.project.ID, true)
	before := taskRow(t, f, f.translation)
	for _, w := range writes {
		want(t, w.label+" on the archived project", f.as(t, *user[w.role], f.vendor, w.role, "POST", w.path, w.body), http.StatusNotFound)
	}
	if after := taskRow(t, f, f.translation); after != before {
		t.Errorf("a refused write changed the task:\nbefore %s\nafter  %s", before, after)
	}

	testutil.SetProjectArchived(t, f.pool, f.project.ID, false)
	for _, w := range writes {
		want(t, w.label+" after unarchive", f.as(t, *user[w.role], f.vendor, w.role, "POST", w.path, w.body), http.StatusOK)
	}
	if got := f.vendorDeadline(t, f.translation); got == nil || !got.Equal(due) {
		t.Errorf("vendor due date after unarchive = %v, want %v", got, due)
	}
}

// A vendor manager cannot send back a handed-in task of an archived client
// project; after unarchive it can.
func TestIntegrationVendorWork_ArchivedProjectRefusesSendBack(t *testing.T) {
	f := newHandInFixture(t)
	sendBack := map[string]any{"task_ids": []int64{f.translation}}
	want(t, "hand in", f.as(t, f.vLing, f.vendor, "linguist", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), map[string]any{}), http.StatusOK)

	testutil.SetProjectArchived(t, f.vendorFixture.pool, f.project.ID, true)
	before := taskRow(t, f.vendorFixture, f.translation)
	r := f.as(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/send-back", sendBack)
	if r.code < 400 {
		t.Fatalf("send back on the archived project = %d %s, want a refusal", r.code, r.body)
	}
	if after := taskRow(t, f.vendorFixture, f.translation); after != before {
		t.Errorf("the refused send-back changed the task:\nbefore %s\nafter  %s", before, after)
	}

	testutil.SetProjectArchived(t, f.vendorFixture.pool, f.project.ID, false)
	want(t, "send back after unarchive", f.as(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/send-back", sendBack), http.StatusOK)
}
