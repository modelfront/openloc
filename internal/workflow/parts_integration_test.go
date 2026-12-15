package workflow_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// partsFixture is a job on its Translate step with ten one-word segments at
// positions 0–9 (position 0 has ten words), an owner and two linguists of
// the org.
type partsFixture struct {
	pool            *pgxpool.Pool
	q               db.Querier
	router          http.Handler
	owner, tenantID int64
	ling1, ling2    int64
	projectID       int64
	jobID, taskID   int64
	reviewID        int64
}

func newPartsFixture(t *testing.T, prefix string) partsFixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	ctx := context.Background()
	owner, tenantID := testutil.RegisterUser(t, q, prefix)
	l1 := testutil.SeedUserWithRole(t, q, tenantID, prefix+"-l1@test.com", "pw", auth.RoleLinguist)
	l2 := testutil.SeedUserWithRole(t, q, tenantID, prefix+"-l2@test.com", "pw", auth.RoleLinguist)
	testutil.SeedLanguagePair(t, q, tenantID, l1.ID, "en", "de")
	testutil.SeedLanguagePair(t, q, tenantID, l2.ID, "en", "de")
	proj := testutil.SeedProject(t, q, tenantID, prefix+" project", "en", []string{"de"})
	file := testutil.SeedFile(t, q, proj.ID, prefix+".txt", db.FileFormatTxt)
	job := testutil.SeedJob(t, q, file.ID, "de")
	for i := int32(0); i < 10; i++ {
		seg := testutil.SeedSegment(t, q, file.ID, fmt.Sprintf("Segment %d", i), i)
		testutil.SeedTranslation(t, q, seg.ID, "de", db.TranslationStatusNeedsReview)
	}
	if _, err := pool.Exec(ctx, `UPDATE segments SET word_count = CASE WHEN position = 0 THEN 10 ELSE 1 END WHERE file_id = $1`, file.ID); err != nil {
		t.Fatalf("set word counts: %v", err)
	}
	ids := testutil.SeedWorkflow(t, q, proj.SettingsProfileID, job.ID,
		testutil.WorkflowStepSpec{Name: "Translate", Assignee: &owner, Status: "in_progress"},
		testutil.WorkflowStepSpec{Name: "Review"},
	)
	return partsFixture{
		pool: pool, q: q, router: apptest.NewTestRouter(pool),
		owner: owner, tenantID: tenantID, ling1: l1.ID, ling2: l2.ID,
		projectID: proj.ID, jobID: job.ID, taskID: ids[0], reviewID: ids[1],
	}
}

func (f partsFixture) partsPath(taskID int64) string {
	return fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/parts", f.jobID, taskID)
}

type partJSON struct {
	ID            int64  `json:"id"`
	StartPosition int32  `json:"start_position"`
	EndPosition   *int32 `json:"end_position"`
	AssignedTo    *int64 `json:"assigned_to"`
	Status        string `json:"status"`
	Segments      int32  `json:"segments"`
	Words         int32  `json:"words"`
}

func (f partsFixture) put(t *testing.T, role string, userID int64, parts []map[string]any) (int, []partJSON) {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, f.router, "PUT", f.partsPath(f.taskID), map[string]any{"parts": parts}, userID, f.tenantID, role)
	var resp struct {
		Data []partJSON `json:"data"`
	}
	if rec.Code == http.StatusOK {
		testutil.DecodeJSON(t, rec, &resp)
	}
	return rec.Code, resp.Data
}

func (f partsFixture) list(t *testing.T, role string, userID int64) (int, []partJSON) {
	t.Helper()
	return f.listAt(t, role, userID, f.partsPath(f.taskID))
}

// progress lists the task's parts with their segments and words.
func (f partsFixture) progress(t *testing.T) []partJSON {
	t.Helper()
	code, parts := f.listAt(t, auth.RoleOwner, f.owner, f.partsPath(f.taskID)+"?progress=1")
	if code != http.StatusOK {
		t.Fatalf("GET parts with progress = %d", code)
	}
	return parts
}

// storedParts reads the task's parts straight from the database.
func (f partsFixture) storedParts(t *testing.T, taskID int64) []db.ListTaskPartsRow {
	t.Helper()
	parts, err := f.q.ListTaskParts(context.Background(), taskID)
	if err != nil {
		t.Fatalf("list parts: %v", err)
	}
	return parts
}

// partsState is what a part holds, for comparing two reads: id, start,
// assignee (0 for nobody) and status.
func partsState(parts []db.ListTaskPartsRow) string {
	var b strings.Builder
	for _, p := range parts {
		var who int64
		if p.AssignedTo != nil {
			who = *p.AssignedTo
		}
		fmt.Fprintf(&b, "%d@%d:%d:%s ", p.ID, p.StartPosition, who, p.Status)
	}
	return b.String()
}

// storedTask reads one task straight from the database.
func (f partsFixture) storedTask(t *testing.T, taskID int64) db.GetCurrentStepForJobRow {
	t.Helper()
	task, err := f.q.GetCurrentStepForJob(context.Background(), taskID)
	if err != nil {
		t.Fatalf("reload task: %v", err)
	}
	return task
}

func (f partsFixture) listAt(t *testing.T, role string, userID int64, path string) (int, []partJSON) {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, f.router, "GET", path, nil, userID, f.tenantID, role)
	var resp struct {
		Data []partJSON `json:"data"`
	}
	if rec.Code == http.StatusOK {
		testutil.DecodeJSON(t, rec, &resp)
	}
	return rec.Code, resp.Data
}

// A manager splits a task in two: each part has its range, words and
// assignee, the task loses its own assignee, both linguists now open the job,
// and an event records the split.
func TestIntegrationSplitTask(t *testing.T) {
	f := newPartsFixture(t, "split-task")
	code, parts := f.put(t, auth.RoleOwner, f.owner, []map[string]any{
		{"start_position": 0, "assigned_to": f.ling1},
		{"start_position": 4, "assigned_to": f.ling2, "deadline": "2030-01-01T10:00:00Z"},
	})
	if code != http.StatusOK {
		t.Fatalf("PUT parts = %d", code)
	}
	if len(parts) != 2 {
		t.Fatalf("got %d parts, want 2", len(parts))
	}
	if parts[0].StartPosition != 0 || parts[0].EndPosition == nil || *parts[0].EndPosition != 4 || parts[1].StartPosition != 4 || parts[1].EndPosition != nil {
		t.Errorf("parts = %+v, want positions 0–3 and 4 to the end", parts)
	}
	measured := f.progress(t)
	if measured[0].Segments != 4 || measured[0].Words != 13 || measured[1].Segments != 6 || measured[1].Words != 6 {
		t.Errorf("progress = %+v, want 4 segments / 13 words and 6 segments / 6 words", measured)
	}

	task := f.storedTask(t, f.taskID)
	if task.AssignedTo != nil || !task.Split {
		t.Errorf("split task: assigned_to=%v split=%v, want nobody and split", task.AssignedTo, task.Split)
	}

	for _, u := range []int64{f.ling1, f.ling2} {
		rec := testutil.DoRequestWithRole(t, f.router, "GET", fmt.Sprintf("/api/jobs/%d", f.jobID), nil, u, f.tenantID, auth.RoleLinguist)
		testutil.AssertStatus(t, rec, http.StatusOK)
	}
	if code, got := f.list(t, auth.RoleLinguist, f.ling1); code != http.StatusOK || len(got) != 2 {
		t.Errorf("a part's linguist lists the parts: %d, %d parts", code, len(got))
	}

	details := stepEventDetails(t, f.q, f.projectID, f.tenantID, "workflow.step_split")
	if details["parts"] != float64(2) {
		t.Errorf("step_split.parts = %v, want 2", details["parts"])
	}
}

// A linguist who holds no part, and no step of the job, does not open it.
func TestIntegrationSplitTaskOtherLinguistLockedOut(t *testing.T) {
	f := newPartsFixture(t, "split-other")
	if code, _ := f.put(t, auth.RoleOwner, f.owner, []map[string]any{
		{"start_position": 0, "assigned_to": f.ling1},
		{"start_position": 5},
	}); code != http.StatusOK {
		t.Fatalf("PUT parts = %d", code)
	}
	rec := testutil.DoRequestWithRole(t, f.router, "GET", fmt.Sprintf("/api/jobs/%d", f.jobID), nil, f.ling2, f.tenantID, auth.RoleLinguist)
	testutil.AssertStatus(t, rec, http.StatusForbidden)
}

// Only a manager changes the split; a linguist may not, not even one who
// holds a part.
func TestIntegrationSplitTaskManagerOnly(t *testing.T) {
	f := newPartsFixture(t, "split-gate")
	body := []map[string]any{{"start_position": 0, "assigned_to": f.ling1}, {"start_position": 5, "assigned_to": f.ling2}}
	if code, _ := f.put(t, auth.RoleProjectManager, f.owner, body); code != http.StatusOK {
		t.Fatalf("a project manager splits: %d", code)
	}
	if code, _ := f.put(t, auth.RoleLinguist, f.ling1, body); code != http.StatusForbidden {
		t.Errorf("a linguist PUT parts = %d, want 403", code)
	}
	rec := testutil.DoRequestWithRole(t, f.router, "GET", f.partsPath(f.taskID)+"/layout", nil, f.ling1, f.tenantID, auth.RoleLinguist)
	if rec.Code != http.StatusForbidden {
		t.Errorf("a linguist GET layout = %d, want 403", rec.Code)
	}
}

// Another org cannot read, measure, split, complete or reopen anything of
// the task, and the parts stay as they were.
func TestIntegrationSplitTaskCrossTenant(t *testing.T) {
	f := newPartsFixture(t, "split-xt")
	_, parts := f.put(t, auth.RoleOwner, f.owner, []map[string]any{{"start_position": 0, "assigned_to": f.ling1}, {"start_position": 5, "assigned_to": f.ling2}})
	if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_parts SET status = 'completed' WHERE id = $1`, parts[1].ID); err != nil {
		t.Fatalf("complete part 2: %v", err)
	}
	before := f.storedParts(t, f.taskID)
	other, otherTenant := testutil.RegisterUser(t, f.q, "split-xt-other")
	for _, c := range []struct{ method, path string }{
		{"GET", f.partsPath(f.taskID)},
		{"GET", f.partsPath(f.taskID) + "/layout"},
		{"PUT", f.partsPath(f.taskID)},
		{"POST", fmt.Sprintf("%s/%d/complete", f.partsPath(f.taskID), parts[0].ID)},
		{"POST", fmt.Sprintf("%s/%d/reopen", f.partsPath(f.taskID), parts[1].ID)},
	} {
		var body any
		if c.method == "PUT" {
			body = map[string]any{"parts": []map[string]any{{"start_position": 0}, {"start_position": 5}}}
		}
		rec := testutil.DoRequest(t, f.router, c.method, c.path, body, other, otherTenant)
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusForbidden {
			t.Errorf("%s %s from another org = %d, want 404 or 403", c.method, c.path, rec.Code)
		}
	}
	if after := f.storedParts(t, f.taskID); partsState(after) != partsState(before) {
		t.Fatalf("another org changed the parts:\n before %s\n after  %s", partsState(before), partsState(after))
	}
}

// A part of another task of the same org cannot be completed, reopened or
// rewritten through this task's path.
func TestIntegrationSplitTaskForeignPart(t *testing.T) {
	f := newPartsFixture(t, "split-foreign")
	f.put(t, auth.RoleOwner, f.owner, []map[string]any{{"start_position": 0, "assigned_to": f.ling1}, {"start_position": 5, "assigned_to": f.ling2}})
	// The Review task, not started yet, split too.
	rec := testutil.DoRequest(t, f.router, "PUT", f.partsPath(f.reviewID), map[string]any{"parts": []map[string]any{
		{"start_position": 0, "assigned_to": f.ling1}, {"start_position": 5, "assigned_to": f.ling2},
	}}, f.owner, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	review := f.storedParts(t, f.reviewID)
	if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_parts SET status = 'completed' WHERE id = $1`, review[1].ID); err != nil {
		t.Fatalf("complete review part: %v", err)
	}
	review = f.storedParts(t, f.reviewID)
	translate := f.storedParts(t, f.taskID)

	for _, c := range []struct {
		path string
		want int
	}{
		{fmt.Sprintf("%s/%d/complete", f.partsPath(f.taskID), review[0].ID), http.StatusNotFound},
		{fmt.Sprintf("%s/%d/reopen", f.partsPath(f.taskID), review[1].ID), http.StatusNotFound},
	} {
		rec := testutil.DoRequest(t, f.router, "POST", c.path, nil, f.owner, f.tenantID)
		testutil.AssertStatus(t, rec, c.want)
	}
	if code, _ := f.put(t, auth.RoleOwner, f.owner, []map[string]any{
		{"id": translate[0].ID, "start_position": 0, "assigned_to": f.ling1},
		{"id": review[0].ID, "start_position": 5, "assigned_to": f.ling2},
	}); code != http.StatusBadRequest {
		t.Errorf("PUT with another task's part id = %d, want 400", code)
	}
	if after := f.storedParts(t, f.reviewID); partsState(after) != partsState(review) {
		t.Errorf("the Review parts changed:\n before %s\n after  %s", partsState(review), partsState(after))
	}
	if after := f.storedParts(t, f.taskID); partsState(after) != partsState(translate) {
		t.Errorf("the Translate parts changed:\n before %s\n after  %s", partsState(translate), partsState(after))
	}
}

// The task of another job of the same org is not reachable through this
// job's path.
func TestIntegrationSplitTaskOfAnotherJob(t *testing.T) {
	f := newPartsFixture(t, "split-xjob")
	path := fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/parts", f.jobID, f.taskID+100000)
	rec := testutil.DoRequest(t, f.router, "PUT", path, map[string]any{"parts": []map[string]any{{"start_position": 0}, {"start_position": 5}}}, f.owner, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusNotFound)
}

// Starts that leave a part empty, or do not begin at the start of the file,
// are refused and nothing is stored.
func TestIntegrationSplitTaskRefusesBadStarts(t *testing.T) {
	f := newPartsFixture(t, "split-bad")
	for name, parts := range map[string][]map[string]any{
		"one part":         {{"start_position": 0}},
		"not from 0":       {{"start_position": 1}, {"start_position": 5}},
		"empty last part":  {{"start_position": 0}, {"start_position": 10}},
		"not increasing":   {{"start_position": 0}, {"start_position": 5}, {"start_position": 5}},
		"foreign assignee": {{"start_position": 0, "assigned_to": int64(999999999)}, {"start_position": 5}},
	} {
		if code, _ := f.put(t, auth.RoleOwner, f.owner, parts); code != http.StatusBadRequest {
			t.Errorf("%s: PUT parts = %d, want 400", name, code)
		}
	}
	if n := f.storedParts(t, f.taskID); len(n) != 0 {
		t.Fatalf("a refused split stored %d parts", len(n))
	}
}

// Moving a border keeps the parts (same ids) and changes only their ranges.
// Taking the split away leaves the task with nobody, ready to assign again.
func TestIntegrationSplitTaskRebalanceAndRemove(t *testing.T) {
	f := newPartsFixture(t, "split-move")
	_, parts := f.put(t, auth.RoleOwner, f.owner, []map[string]any{
		{"start_position": 0, "assigned_to": f.ling1},
		{"start_position": 4, "assigned_to": f.ling2},
	})
	code, moved := f.put(t, auth.RoleOwner, f.owner, []map[string]any{
		{"id": parts[0].ID, "start_position": 0, "assigned_to": f.ling1},
		{"id": parts[1].ID, "start_position": 7, "assigned_to": f.ling2},
	})
	if code != http.StatusOK {
		t.Fatalf("rebalance = %d", code)
	}
	if moved[0].ID != parts[0].ID || moved[1].ID != parts[1].ID || moved[1].StartPosition != 7 {
		t.Errorf("rebalance = %+v, want the same parts with the border at 7", moved)
	}
	if measured := f.progress(t); measured[0].Segments != 7 || measured[1].Segments != 3 {
		t.Errorf("after the rebalance the parts hold %d and %d segments, want 7 and 3", measured[0].Segments, measured[1].Segments)
	}

	if code, _ := f.put(t, auth.RoleOwner, f.owner, []map[string]any{}); code != http.StatusOK {
		t.Fatalf("remove split = %d", code)
	}
	if n := f.storedParts(t, f.taskID); len(n) != 0 {
		t.Fatalf("removing the split left %d parts", len(n))
	}
	rec := testutil.DoRequest(t, f.router, "POST", fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.jobID, f.taskID), map[string]any{"user_id": f.ling1}, f.owner, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
}

// A completed part keeps its range and its assignee: a write that moves its
// border, gives it away or drops it is refused, and the parts stay as they
// were.
func TestIntegrationSplitTaskCompletedPartKept(t *testing.T) {
	f := newPartsFixture(t, "split-done")
	_, parts := f.put(t, auth.RoleOwner, f.owner, []map[string]any{
		{"start_position": 0, "assigned_to": f.ling1},
		{"start_position": 4, "assigned_to": f.ling2},
		{"start_position": 7, "assigned_to": f.ling2},
	})
	if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_parts SET status = 'completed', completed_at = now() WHERE id = $1`, parts[1].ID); err != nil {
		t.Fatalf("complete part: %v", err)
	}
	for name, body := range map[string][]map[string]any{
		"move its start": {{"id": parts[0].ID, "start_position": 0, "assigned_to": f.ling1}, {"id": parts[1].ID, "start_position": 3, "assigned_to": f.ling2}, {"id": parts[2].ID, "start_position": 7, "assigned_to": f.ling2}},
		"move its end":   {{"id": parts[0].ID, "start_position": 0, "assigned_to": f.ling1}, {"id": parts[1].ID, "start_position": 4, "assigned_to": f.ling2}, {"id": parts[2].ID, "start_position": 8, "assigned_to": f.ling2}},
		"give it away":   {{"id": parts[0].ID, "start_position": 0, "assigned_to": f.ling1}, {"id": parts[1].ID, "start_position": 4, "assigned_to": f.ling1}, {"id": parts[2].ID, "start_position": 7, "assigned_to": f.ling2}},
		"drop it":        {{"id": parts[0].ID, "start_position": 0, "assigned_to": f.ling1}, {"id": parts[2].ID, "start_position": 4, "assigned_to": f.ling2}},
	} {
		if code, _ := f.put(t, auth.RoleOwner, f.owner, body); code != http.StatusConflict {
			t.Errorf("%s: PUT = %d, want 409", name, code)
		}
	}
	// Changing another part around it is fine.
	if code, _ := f.put(t, auth.RoleOwner, f.owner, []map[string]any{
		{"id": parts[0].ID, "start_position": 0, "assigned_to": f.ling2},
		{"id": parts[1].ID, "start_position": 4, "assigned_to": f.ling2},
		{"id": parts[2].ID, "start_position": 7, "assigned_to": f.ling1},
	}); code != http.StatusOK {
		t.Errorf("changing the open parts = %d, want 200", code)
	}
}

// A split task is assigned part by part: the single, job, bulk and vendor
// assigns refuse it.
func TestIntegrationSplitTaskRefusesWholeAssign(t *testing.T) {
	f := newPartsFixture(t, "split-assign")
	vendor := testutil.SeedVendorTenant(t, f.q, f.tenantID, "split-assign vendor")
	f.put(t, auth.RoleOwner, f.owner, []map[string]any{{"start_position": 0, "assigned_to": f.ling1}, {"start_position": 5, "assigned_to": f.ling2}})
	for _, c := range []struct {
		path string
		body any
	}{
		{fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.jobID, f.taskID), map[string]any{"user_id": f.owner}},
		{fmt.Sprintf("/api/jobs/%d/assign", f.jobID), map[string]any{"user_id": f.owner}},
		{fmt.Sprintf("/api/projects/%d/tasks/assign", f.projectID), map[string]any{"task_ids": []int64{f.taskID}, "user_id": f.owner}},
		{fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.jobID, f.taskID), map[string]any{"vendor_org_id": vendor.ID}},
		{fmt.Sprintf("/api/jobs/%d/assign", f.jobID), map[string]any{"vendor_org_id": vendor.ID}},
		{fmt.Sprintf("/api/projects/%d/tasks/assign", f.projectID), map[string]any{"task_ids": []int64{f.taskID}, "vendor_org_id": vendor.ID}},
	} {
		rec := testutil.DoRequest(t, f.router, "POST", c.path, c.body, f.owner, f.tenantID)
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
	}
	task := f.storedTask(t, f.taskID)
	if task.AssignedTo != nil || task.VendorTenantID != nil {
		t.Errorf("a whole-task assign went through: assigned_to=%v vendor=%v", task.AssignedTo, task.VendorTenantID)
	}
}

// A task with a vendor is not split.
func TestIntegrationSplitTaskRefusesVendorTask(t *testing.T) {
	f := newPartsFixture(t, "split-vendor")
	vendor := testutil.SeedVendorTenant(t, f.q, f.tenantID, "split-vendor org")
	if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_assignments SET assigned_to = NULL, vendor_tenant_id = $1 WHERE id = $2`, vendor.ID, f.taskID); err != nil {
		t.Fatalf("give the task to the vendor: %v", err)
	}
	if code, _ := f.put(t, auth.RoleOwner, f.owner, []map[string]any{{"start_position": 0}, {"start_position": 5}}); code != http.StatusBadRequest {
		t.Fatalf("split a vendor's task = %d, want 400", code)
	}
	if n := f.storedParts(t, f.taskID); len(n) != 0 {
		t.Fatalf("a vendor's task got %d parts", len(n))
	}
}

// A workflow edit's new default person or vendor leaves a split task alone,
// whether the task is in progress (a changed default) or waiting (a new step
// at its place).
func TestIntegrationSplitTaskKeepsItsPeopleOnWorkflowEdit(t *testing.T) {
	f := newPartsFixture(t, "split-edit")
	ctx := context.Background()
	f.put(t, auth.RoleOwner, f.owner, []map[string]any{{"start_position": 0, "assigned_to": f.ling1}, {"start_position": 5, "assigned_to": f.ling2}})
	rec := testutil.DoRequest(t, f.router, "PUT", f.partsPath(f.reviewID), map[string]any{"parts": []map[string]any{
		{"start_position": 0, "assigned_to": f.ling1}, {"start_position": 5, "assigned_to": f.ling2},
	}}, f.owner, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	translate, review := f.storedTask(t, f.taskID), f.storedTask(t, f.reviewID)

	if _, err := f.q.ReassignInFlightStepAssignments(ctx, db.ReassignInFlightStepAssignmentsParams{
		AssignedTo: &f.owner, WorkflowStepID: translate.WorkflowStepID, TenantID: f.tenantID,
	}); err != nil {
		t.Fatalf("reassign in flight: %v", err)
	}
	if _, err := f.q.ReseedWaitingStepAssignments(ctx, db.ReseedWaitingStepAssignmentsParams{
		AssignedTo: &f.owner, WorkflowStepID: review.WorkflowStepID, TenantID: f.tenantID,
	}); err != nil {
		t.Fatalf("reseed waiting: %v", err)
	}
	for _, id := range []int64{f.taskID, f.reviewID} {
		if task := f.storedTask(t, id); task.AssignedTo != nil || task.VendorTenantID != nil {
			t.Errorf("task %d took the new default: assigned_to=%v vendor=%v", id, task.AssignedTo, task.VendorTenantID)
		}
		if n := f.storedParts(t, id); len(n) != 2 {
			t.Errorf("task %d has %d parts, want its 2", id, len(n))
		}
	}
}

// A member who leaves the org loses their open parts.
func TestIntegrationSplitTaskMemberLeaves(t *testing.T) {
	f := newPartsFixture(t, "split-leave")
	f.put(t, auth.RoleOwner, f.owner, []map[string]any{{"start_position": 0, "assigned_to": f.ling1}, {"start_position": 5, "assigned_to": f.ling2}})
	rec := testutil.DoRequest(t, f.router, "DELETE", fmt.Sprintf("/api/members/%d", f.ling1), nil, f.owner, f.tenantID)
	if rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
		t.Fatalf("remove member = %d: %s", rec.Code, rec.Body.String())
	}
	parts := f.storedParts(t, f.taskID)
	if parts[0].AssignedTo != nil {
		t.Errorf("the leaver still holds part 1")
	}
	if parts[1].AssignedTo == nil || *parts[1].AssignedTo != f.ling2 {
		t.Errorf("part 2 changed hands: %v", parts[1].AssignedTo)
	}
}

// The layout measures the job: one row per position with its words.
func TestIntegrationSplitTaskLayout(t *testing.T) {
	f := newPartsFixture(t, "split-layout")
	rec := testutil.DoRequest(t, f.router, "GET", f.partsPath(f.taskID)+"/layout", nil, f.owner, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct {
		Data struct {
			Positions []struct {
				Position int32 `json:"position"`
				Words    int32 `json:"words"`
			} `json:"positions"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	if len(resp.Data.Positions) != 10 || resp.Data.Positions[0].Words != 10 || resp.Data.Positions[9].Words != 1 {
		t.Fatalf("positions = %+v, want 10 positions, the first with 10 words", resp.Data.Positions)
	}
}

// A part's new holder must be able to take the task: a linguist without the
// job's language pair is refused, as on a whole-task assign.
func TestIntegrationSplitTaskChecksAssigneeLimits(t *testing.T) {
	f := newPartsFixture(t, "split-limits")
	l3 := testutil.SeedUserWithRole(t, f.q, f.tenantID, "split-limits-l3@test.com", "pw", auth.RoleLinguist)
	if code, _ := f.put(t, auth.RoleOwner, f.owner, []map[string]any{
		{"start_position": 0, "assigned_to": f.ling1},
		{"start_position": 5, "assigned_to": l3.ID},
	}); code != http.StatusBadRequest {
		t.Fatalf("a part for a linguist without the pair = %d, want 400", code)
	}
	if n := f.storedParts(t, f.taskID); len(n) != 0 {
		t.Fatalf("the refused split stored %d parts", len(n))
	}
}
