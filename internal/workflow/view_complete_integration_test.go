package workflow_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// taskOf finds the created task of one kind.
func taskOf(t *testing.T, v viewJSON, kind string) viewTaskJSON {
	t.Helper()
	for _, task := range v.Tasks {
		if task.Kind == kind {
			return task
		}
	}
	t.Fatalf("no %s task in %+v", kind, v.Tasks)
	return viewTaskJSON{}
}

// The view's joined tasks complete together, through the step's advance,
// once every task the view created is completed: C, which holds no
// repetitions, waits for the Repetitions task like A and B. Only a task's
// linguist or a manager completes it.
func TestIntegrationViewCompletionCompletesInitialTasks(t *testing.T) {
	f := newViewFixture(t, "view-complete")
	v := f.standard(t)
	reps, tm, rest := taskOf(t, v, "repetitions"), taskOf(t, v, "tm_match"), taskOf(t, v, "rest")
	ling := auth.RoleLinguist

	if code, body := f.as(t, f.ling1, ling, "POST", f.taskPath(v.ID, tm.ID, "complete"), nil); code != http.StatusForbidden {
		t.Errorf("ling1 completing ling2's task = %d, want 403: %s", code, body)
	}
	if code, body := f.as(t, f.ling2, ling, "POST", f.taskPath(v.ID, tm.ID, "complete"), nil); code != http.StatusOK {
		t.Fatalf("ling2 completes the TM task = %d: %s", code, body)
	}
	for i := range f.translate {
		if s := f.taskStatus(t, f.translate[i]); s != "in_progress" {
			t.Errorf("job %c after the TM task = %s, want in_progress", 'A'+i, s)
		}
		// The Tasks tab's chip on each joined task reads "1/3 tasks done".
		if done, all := f.viewDone(t, f.translate[i]); done != 1 || all != 3 {
			t.Errorf("job %c's chip after the TM task = %d/%d done, want 1/3", 'A'+i, done, all)
		}
	}
	if code, body := f.as(t, f.ling3, ling, "POST", f.taskPath(v.ID, rest.ID, "complete"), nil); code != http.StatusOK {
		t.Fatalf("ling3 completes the rest = %d %s", code, body)
	}
	for i := range f.translate {
		if s := f.taskStatus(t, f.translate[i]); s != "in_progress" {
			t.Errorf("job %c while the repetitions are open = %s, want in_progress", 'A'+i, s)
		}
	}
	if code, body := f.as(t, f.ling1, ling, "POST", f.taskPath(v.ID, reps.ID, "complete"), nil); code != http.StatusOK {
		t.Fatalf("ling1 completes the repetitions = %d %s", code, body)
	}
	for i := range f.review {
		if s := f.taskStatus(t, f.review[i]); s != "in_progress" {
			t.Errorf("job %c's Review = %s, want in_progress", 'A'+i, s)
		}
	}
	// Completing again only retries the advances: nothing more moves.
	if code, body := f.as(t, f.ling1, ling, "POST", f.taskPath(v.ID, reps.ID, "complete"), nil); code != http.StatusOK {
		t.Errorf("completing a completed task again = %d %s", code, body)
	}
	for i := range f.review {
		if s := f.taskStatus(t, f.review[i]); s != "in_progress" {
			t.Errorf("job %c's Review after a second complete = %s, want in_progress", 'A'+i, s)
		}
	}
}

// The project's view list, read with ?progress=1 (the Tasks tab's Filtered
// view list), carries each created task's segments and words; without it,
// none, as before.
func TestIntegrationViewListProgress(t *testing.T) {
	f := newViewFixture(t, "view-list-progress")
	v := f.standard(t)
	var list struct {
		Data []struct {
			ID    int64 `json:"id"`
			Tasks []struct {
				Kind     string `json:"kind"`
				Segments *int32 `json:"segments"`
				Words    *int32 `json:"words"`
			} `json:"tasks"`
		} `json:"data"`
	}
	read := func(path string) string {
		code, body := f.as(t, f.owner, auth.RoleOwner, "GET", path, nil)
		if code != http.StatusOK {
			t.Fatalf("GET %s = %d %s", path, code, body)
		}
		list.Data = nil
		if err := json.Unmarshal([]byte(body), &list); err != nil {
			t.Fatal(err)
		}
		if len(list.Data) != 1 || list.Data[0].ID != v.ID {
			t.Fatalf("GET %s lists %+v, want view %d", path, list.Data, v.ID)
		}
		var got []string
		for _, task := range list.Data[0].Tasks {
			if task.Segments == nil || task.Words == nil {
				got = append(got, task.Kind+":-")
				continue
			}
			got = append(got, fmt.Sprintf("%s:%d/%d", task.Kind, *task.Segments, *task.Words))
		}
		return strings.Join(got, " ")
	}
	if got, want := read(f.viewsPath()+"?progress=1"), "repetitions:2/4 tm_match:3/3 rest:3/3"; got != want {
		t.Errorf("list with progress = %s, want %s", got, want)
	}
	if got, want := read(f.viewsPath()), "repetitions:- tm_match:- rest:-"; got != want {
		t.Errorf("list without progress = %s, want %s", got, want)
	}
}

// viewDone reads a joined task's completed view tasks and all view tasks
// from the Tasks tab's task list.
func (f viewFixture) viewDone(t *testing.T, taskID int64) (done, all int) {
	t.Helper()
	rows, err := f.q.ListProjectTasks(context.Background(), db.ListProjectTasksParams{ProjectID: f.projectID, TenantID: f.tenantID})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.ID == taskID {
			return int(r.TaskViewDone), len(r.TaskViewAssigneeNames)
		}
	}
	t.Fatalf("task %d is not in the project's task list", taskID)
	return 0, 0
}

// A created task holding segments of a job still at an earlier step waits:
// a view on the Review step cannot be completed before Translate is done.
func TestIntegrationViewCompleteWaitsForEarlierStep(t *testing.T) {
	f := newViewFixture(t, "view-wait")
	rec := testutil.DoRequestWithRole(t, f.router, "POST", f.viewsPath(), map[string]any{
		"task_ids": f.review[:], "tasks": []map[string]any{{"kind": "repetitions", "assigned_to": f.ling1}},
		"rest": map[string]any{"assigned_to": f.ling2},
	}, f.owner, f.tenantID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data viewJSON `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	reps := taskOf(t, resp.Data, "repetitions")
	if code, body := f.as(t, f.ling1, auth.RoleLinguist, "POST", f.taskPath(resp.Data.ID, reps.ID, "complete"), nil); code != http.StatusConflict {
		t.Errorf("completing a task whose files are at an earlier step = %d, want 409: %s", code, body)
	}
	// When Translate completes, the Review tasks start with nobody on them
	// (no default assignee): the view's tasks hold the people.
	if code, body := f.as(t, f.owner, auth.RoleOwner, "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.jobs[0]), map[string]any{}); code != http.StatusOK {
		t.Fatalf("complete A's Translate = %d: %s", code, body)
	}
	task, err := f.q.GetCurrentStepForJob(context.Background(), f.review[0])
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != "in_progress" || task.AssignedTo != nil {
		t.Errorf("A's Review = %s, assignee %v; want in progress with nobody", task.Status, task.AssignedTo)
	}
}

// A reject sends a job back: the created tasks holding its segments reopen.
// A manager reopens one task, and gives another linguist to an open one; a
// completed task keeps its linguist.
func TestIntegrationViewRejectAndReopen(t *testing.T) {
	f := newViewFixture(t, "view-reject")
	v := f.standard(t)
	ctx := context.Background()
	f.completeAll(t, v)
	if s := f.taskStatus(t, f.review[0]); s != "in_progress" {
		t.Fatalf("A's Review after every task = %s, want in_progress", s)
	}
	if code, body := f.as(t, f.owner, auth.RoleOwner, "POST", fmt.Sprintf("/api/jobs/%d/workflow/reject", f.jobs[2]), map[string]any{"reason": "Redo"}); code != http.StatusOK {
		t.Fatalf("reject C = %d: %s", code, body)
	}
	status := func(id int64) string {
		var s string
		if err := f.pool.QueryRow(ctx, `SELECT status FROM task_view_tasks WHERE id = $1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	// C holds TM (C1) and rest (C0) rows, no repetitions.
	tm, rest, reps := taskOf(t, v, "tm_match"), taskOf(t, v, "rest"), taskOf(t, v, "repetitions")
	if status(tm.ID) != "open" || status(rest.ID) != "open" || status(reps.ID) != "completed" {
		t.Errorf("after rejecting C: tm %s, rest %s, repetitions %s; want open, open, completed", status(tm.ID), status(rest.ID), status(reps.ID))
	}
	// The repetitions hold only rows of A and B, which moved on: nothing to reopen.
	if code, body := f.as(t, f.owner, auth.RoleOwner, "POST", f.taskPath(v.ID, reps.ID, "reopen"), nil); code != http.StatusConflict {
		t.Errorf("reopen a task whose files all moved on = %d, want 409: %s", code, body)
	}
	if code, body := f.as(t, f.owner, auth.RoleOwner, "PATCH", f.taskPath(v.ID, reps.ID, ""), map[string]any{"assigned_to": f.ling2}); code != http.StatusConflict {
		t.Errorf("give a completed task to someone else = %d, want 409: %s", code, body)
	}
	if code, body := f.as(t, f.owner, auth.RoleOwner, "PATCH", f.taskPath(v.ID, rest.ID, ""), map[string]any{"assigned_to": f.ling1, "deadline": "2030-01-02T15:00:00Z"}); code != http.StatusOK {
		t.Fatalf("give the open rest task to ling1 = %d: %s", code, body)
	}
	if code, body := f.as(t, f.ling1, auth.RoleLinguist, "PUT", fmt.Sprintf("/api/files/%d/translations/%d/draft", f.files[2], f.tr["C0"]), map[string]any{"human_text": "Neu"}); code != http.StatusOK {
		t.Errorf("ling1 on the rest task after the change = %d: %s", code, body)
	}
}

// The Tasks list shows each created task once, for its linguist, with its
// own segments; the joined tasks are no one's own work.
func TestIntegrationViewTasksList(t *testing.T) {
	f := newViewFixture(t, "view-tasks")
	v := f.standard(t)
	type row struct {
		JobID        int64 `json:"job_id"`
		TotalCount   int32 `json:"total_count"`
		FilteredView *struct {
			TaskID int64   `json:"task_id"`
			Kind   string  `json:"kind"`
			JobIDs []int64 `json:"job_ids"`
		} `json:"filtered_view"`
	}
	list := func(userID int64, role string) []row {
		rec := testutil.DoRequestWithRole(t, f.router, "GET", "/api/tasks", nil, userID, f.tenantID, role)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var resp struct {
			Data []row `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &resp)
		return resp.Data
	}
	mine := list(f.ling1, auth.RoleLinguist)
	if len(mine) != 1 || mine[0].FilteredView == nil || mine[0].FilteredView.Kind != "repetitions" ||
		mine[0].TotalCount != 2 || len(mine[0].FilteredView.JobIDs) != 3 {
		t.Fatalf("ling1's tasks = %+v, want the repetitions task alone, 2 segments over 3 jobs", mine)
	}
	all := list(f.owner, auth.RoleOwner)
	seen := map[int64]bool{}
	for _, r := range all {
		if r.FilteredView != nil {
			seen[r.FilteredView.TaskID] = true
		} else {
			for _, j := range f.jobs {
				if r.JobID == j {
					t.Errorf("joined job %d listed as its own task", j)
				}
			}
		}
	}
	if len(seen) != len(v.Tasks) {
		t.Errorf("owner's list holds %d created tasks, want %d", len(seen), len(v.Tasks))
	}
	rec := testutil.DoRequestWithRole(t, f.router, "GET", "/api/tasks/steps", nil, f.ling1, f.tenantID, auth.RoleLinguist)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"Translate"`) {
		t.Errorf("the Step filter lacks the view's step: %s", rec.Body.String())
	}
	// An archived project's view tasks leave the Tasks page, as its other
	// tasks do.
	if _, err := f.pool.Exec(context.Background(), `UPDATE projects SET archived_at = now() WHERE id = $1`, f.projectID); err != nil {
		t.Fatal(err)
	}
	if mine := list(f.ling1, auth.RoleLinguist); len(mine) != 0 {
		t.Errorf("ling1's tasks on an archived project = %+v, want none", mine)
	}
	for _, r := range list(f.owner, auth.RoleOwner) {
		if r.FilteredView != nil {
			t.Errorf("owner's list holds a view task of an archived project: %+v", r)
		}
	}
}
