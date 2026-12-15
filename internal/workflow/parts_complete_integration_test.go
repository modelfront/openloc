package workflow_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// split puts ling1 on positions 0–4 and ling2 on 5–9 and returns the part ids.
func (f partsFixture) split(t *testing.T) (int64, int64) {
	t.Helper()
	code, parts := f.put(t, auth.RoleOwner, f.owner, []map[string]any{
		{"start_position": 0, "assigned_to": f.ling1},
		{"start_position": 5, "assigned_to": f.ling2},
	})
	if code != http.StatusOK || len(parts) != 2 {
		t.Fatalf("split = %d, %d parts", code, len(parts))
	}
	return parts[0].ID, parts[1].ID
}

func (f partsFixture) completePart(t *testing.T, userID int64, role string, partID int64) (int, bool) {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, f.router, "POST", fmt.Sprintf("%s/%d/complete", f.partsPath(f.taskID), partID), nil, userID, f.tenantID, role)
	var resp struct {
		Data struct {
			StepAdvanced bool `json:"step_advanced"`
		} `json:"data"`
	}
	if rec.Code == http.StatusOK {
		testutil.DecodeJSON(t, rec, &resp)
	}
	return rec.Code, resp.Data.StepAdvanced
}

func (f partsFixture) currentStep(t *testing.T) int64 {
	t.Helper()
	job, err := f.q.GetJob(context.Background(), f.jobID)
	if err != nil {
		t.Fatalf("get job: %v", err)
	}
	if job.CurrentStepID == nil {
		return 0
	}
	return *job.CurrentStepID
}

func (f partsFixture) partStatuses(t *testing.T) []string {
	t.Helper()
	parts := f.storedParts(t, f.taskID)
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = p.Status
	}
	return out
}

// Each linguist completes their own part, never another's; the step moves
// on only when the last part is completed.
func TestIntegrationSplitTaskCompleteParts(t *testing.T) {
	f := newPartsFixture(t, "split-complete")
	p1, p2 := f.split(t)

	if code, _ := f.completePart(t, f.ling2, auth.RoleLinguist, p1); code != http.StatusForbidden {
		t.Errorf("ling2 completes ling1's part = %d, want 403", code)
	}
	code, advanced := f.completePart(t, f.ling1, auth.RoleLinguist, p1)
	if code != http.StatusOK || advanced {
		t.Fatalf("ling1 completes part 1 = %d advanced=%v, want 200 and no advance", code, advanced)
	}
	if got := f.currentStep(t); got != f.taskID {
		t.Fatalf("after one part the step is %d, want Translate %d", got, f.taskID)
	}
	// Completing it again changes nothing.
	if code, advanced := f.completePart(t, f.ling1, auth.RoleLinguist, p1); code != http.StatusOK || advanced {
		t.Fatalf("completing part 1 again = %d advanced=%v", code, advanced)
	}
	code, advanced = f.completePart(t, f.ling2, auth.RoleLinguist, p2)
	if code != http.StatusOK || !advanced {
		t.Fatalf("ling2 completes the last part = %d advanced=%v, want the step to advance", code, advanced)
	}
	if got := f.currentStep(t); got != f.reviewID {
		t.Fatalf("after the last part the step is %d, want Review %d", got, f.reviewID)
	}
}

// A part linguist cannot complete the whole step; a manager can, and that
// completes the open parts with it.
func TestIntegrationSplitTaskManagerCompletesStep(t *testing.T) {
	f := newPartsFixture(t, "split-mgr-complete")
	f.split(t)
	path := fmt.Sprintf("/api/jobs/%d/workflow/advance", f.jobID)
	rec := testutil.DoRequestWithRole(t, f.router, "POST", path, nil, f.ling1, f.tenantID, auth.RoleLinguist)
	testutil.AssertStatus(t, rec, http.StatusForbidden)

	rec = testutil.DoRequestWithRole(t, f.router, "POST", path, nil, f.owner, f.tenantID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := f.currentStep(t); got != f.reviewID {
		t.Fatalf("step = %d, want Review %d", got, f.reviewID)
	}
	if got := fmt.Sprint(f.partStatuses(t)); got != "[completed completed]" {
		t.Errorf("parts after the manager completed the step = %s", got)
	}
}

// Sending the job back to a split step reopens its parts.
func TestIntegrationSplitTaskRejectReopensParts(t *testing.T) {
	f := newPartsFixture(t, "split-reject")
	p1, p2 := f.split(t)
	f.completePart(t, f.ling1, auth.RoleLinguist, p1)
	f.completePart(t, f.ling2, auth.RoleLinguist, p2)
	if got := f.currentStep(t); got != f.reviewID {
		t.Fatalf("step = %d, want Review", got)
	}
	rec := testutil.DoRequest(t, f.router, "POST", fmt.Sprintf("/api/jobs/%d/workflow/reject", f.jobID), map[string]any{"reason": "redo"}, f.owner, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := f.currentStep(t); got != f.taskID {
		t.Fatalf("step after reject = %d, want Translate %d", got, f.taskID)
	}
	if got := fmt.Sprint(f.partStatuses(t)); got != "[open open]" {
		t.Errorf("parts after reject = %s, want both open", got)
	}
	// The part linguist writes again.
	if code, _ := f.completePart(t, f.ling1, auth.RoleLinguist, p1); code != http.StatusOK {
		t.Errorf("ling1 completes the reopened part = %d", code)
	}
}

// A manager reopens one completed part; a linguist may not.
func TestIntegrationSplitTaskReopenPart(t *testing.T) {
	f := newPartsFixture(t, "split-reopen")
	p1, _ := f.split(t)
	f.completePart(t, f.ling1, auth.RoleLinguist, p1)
	path := fmt.Sprintf("%s/%d/reopen", f.partsPath(f.taskID), p1)
	rec := testutil.DoRequestWithRole(t, f.router, "POST", path, nil, f.ling1, f.tenantID, auth.RoleLinguist)
	testutil.AssertStatus(t, rec, http.StatusForbidden)
	rec = testutil.DoRequest(t, f.router, "POST", path, nil, f.owner, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := fmt.Sprint(f.partStatuses(t)); got != "[open open]" {
		t.Errorf("parts after reopen = %s", got)
	}
}

// A part is a task on the linguist's Tasks list while it is open.
func TestIntegrationSplitTaskOnTasksList(t *testing.T) {
	f := newPartsFixture(t, "split-tasks")
	p1, _ := f.split(t)
	has := func(userID int64) bool {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, f.router, "GET", "/api/tasks", nil, userID, f.tenantID, auth.RoleLinguist)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var resp struct {
			Data []struct {
				JobID int64 `json:"job_id"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &resp)
		for _, r := range resp.Data {
			if r.JobID == f.jobID {
				return true
			}
		}
		return false
	}
	if !has(f.ling1) || !has(f.ling2) {
		t.Fatalf("both part linguists should see the job on their Tasks list")
	}
	f.completePart(t, f.ling1, auth.RoleLinguist, p1)
	if has(f.ling1) {
		t.Errorf("ling1 still sees the task after completing their part")
	}
	if !has(f.ling2) {
		t.Errorf("ling2 lost the task when ling1 completed")
	}
}

// A step split before it starts keeps its parts when the job reaches it: it
// takes no default assignee, and each part's linguist is told it is ready.
func TestIntegrationSplitStepStartsWithItsParts(t *testing.T) {
	f := newPartsFixture(t, "split-starts")
	ctx := context.Background()
	router, _ := apptest.NewTestRouterWithNotifications(f.pool, nil, nil)
	f.router = router
	review := f.storedTask(t, f.reviewID)
	if _, err := f.pool.Exec(ctx, `UPDATE workflow_steps SET default_assignee = $1 WHERE id = $2`, f.owner, review.WorkflowStepID); err != nil {
		t.Fatalf("set Review's default assignee: %v", err)
	}
	rec := testutil.DoRequest(t, f.router, "PUT", f.partsPath(f.reviewID), map[string]any{"parts": []map[string]any{
		{"start_position": 0, "assigned_to": f.ling1}, {"start_position": 5, "assigned_to": f.ling2},
	}}, f.owner, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	bells := func(userID int64) int {
		rows, err := f.q.ListNotifications(ctx, db.ListNotificationsParams{UserID: userID, TenantID: f.tenantID, PageLimit: 100})
		if err != nil {
			t.Fatalf("ListNotifications: %v", err)
		}
		return len(rows)
	}
	// The split itself tells both linguists once; wait for those first.
	testutil.WaitFor(t, func() bool { return bells(f.ling1) >= 1 && bells(f.ling2) >= 1 }, "the split's notices")
	before1, before2 := bells(f.ling1), bells(f.ling2)

	rec = testutil.DoRequest(t, f.router, "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.jobID), nil, f.owner, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := f.currentStep(t); got != f.reviewID {
		t.Fatalf("step = %d, want Review %d", got, f.reviewID)
	}
	if task := f.storedTask(t, f.reviewID); task.AssignedTo != nil {
		t.Errorf("the split Review took its default assignee %d", *task.AssignedTo)
	}
	if n := f.storedParts(t, f.reviewID); len(n) != 2 {
		t.Errorf("Review has %d parts, want 2", len(n))
	}
	testutil.WaitFor(t, func() bool { return bells(f.ling1) > before1 && bells(f.ling2) > before2 }, "each part's linguist told the step is ready")
}

// A clear that sends a finished workflow back to its first step reopens that
// step's completed parts.
func TestIntegrationSplitTaskClearReopensParts(t *testing.T) {
	f := newPartsFixture(t, "split-clear")
	p1, p2 := f.split(t)
	f.completePart(t, f.ling1, auth.RoleLinguist, p1)
	f.completePart(t, f.ling2, auth.RoleLinguist, p2)
	rec := testutil.DoRequest(t, f.router, "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.jobID), nil, f.owner, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := f.currentStep(t); got != 0 {
		t.Fatalf("the workflow is not finished: current step %d", got)
	}
	rec = testutil.DoRequest(t, f.router, "POST", fmt.Sprintf("/api/jobs/%d/clear-translations", f.jobID), map[string]any{"scope": "all"}, f.owner, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := f.currentStep(t); got != f.taskID {
		t.Fatalf("after the clear the step is %d, want Translate %d", got, f.taskID)
	}
	if got := fmt.Sprint(f.partStatuses(t)); got != "[open open]" {
		t.Errorf("parts after the clear = %s, want both open", got)
	}
}

// Completing a completed part again, while every part is done and the task is
// still in progress (its advance failed), moves the step on: the editor's
// "Finish the step" retry.
func TestIntegrationSplitTaskCompleteRetriesTheAdvance(t *testing.T) {
	f := newPartsFixture(t, "split-retry")
	p1, _ := f.split(t)
	if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_parts SET status = 'completed', completed_at = now() WHERE job_step_assignment_id = $1`, f.taskID); err != nil {
		t.Fatalf("complete every part: %v", err)
	}
	if got := f.currentStep(t); got != f.taskID {
		t.Fatalf("step = %d, want Translate still in progress", got)
	}
	code, advanced := f.completePart(t, f.ling1, auth.RoleLinguist, p1)
	if code != http.StatusOK || !advanced {
		t.Fatalf("retry = %d advanced=%v, want the step to advance", code, advanced)
	}
	if got := f.currentStep(t); got != f.reviewID {
		t.Fatalf("after the retry the step is %d, want Review %d", got, f.reviewID)
	}
}

// A part completion that waits for the task's lock while a send-back takes
// the task out of progress is refused once it gets the lock, and the part
// stays open.
func TestIntegrationSplitTaskCompleteRechecksUnderTheLock(t *testing.T) {
	f := newPartsFixture(t, "split-lock")
	ctx := context.Background()
	p1, _ := f.split(t)

	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT id FROM job_step_assignments WHERE id = $1 FOR UPDATE`, f.taskID); err != nil {
		t.Fatalf("lock the task: %v", err)
	}

	done := make(chan int, 1)
	go func() {
		rec := testutil.DoRequestWithRole(t, f.router, "POST", fmt.Sprintf("%s/%d/complete", f.partsPath(f.taskID), p1), nil, f.ling1, f.tenantID, auth.RoleLinguist)
		done <- rec.Code
	}()
	// The completion has read the task in progress and now waits for this
	// transaction's lock.
	testutil.WaitBlockedBy(t, f.pool, testutil.BackendPID(t, tx))
	if _, err := tx.Exec(ctx, `UPDATE job_step_assignments SET status = 'pending' WHERE id = $1`, f.taskID); err != nil {
		t.Fatalf("take the task out of progress: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	if code := <-done; code != http.StatusConflict {
		t.Fatalf("the waiting completion = %d, want 409", code)
	}
	if got := fmt.Sprint(f.partStatuses(t)); got != "[open open]" {
		t.Errorf("parts = %s, want both still open", got)
	}
}
