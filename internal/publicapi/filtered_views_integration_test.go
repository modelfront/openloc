package publicapi_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/testutil"
)

// A manager joins a task in a filtered view, reads it and sets its task's
// linguist and due date; the linguist completes the task; a manager cancels
// the view. Every answer is checked against the spec.
func TestIntegrationV1_FilteredViewFlow(t *testing.T) {
	q, router, cleanup := newRouter(t)
	defer cleanup()
	f := newFixture(t, q, router, "Views")
	owner, linguist := f.keys["owner"], f.keys["linguist"]
	testutil.SeedLanguagePair(t, q, f.tenant.ID, f.users["linguist"].ID, "en", "de")
	task := f.repeatedTask(t)

	rec := f.client.do(http.MethodPost, f.path("/projects/{projectID}/views"), map[string]any{
		"task_ids": []int64{task},
		"tasks":    []map[string]any{{"kind": "repetitions", "assigned_to": f.users["linguist"].ID}},
	}, owner)
	wantStatus(t, rec, http.StatusCreated)
	type viewJSON struct {
		ID    int64 `json:"id"`
		Tasks []struct {
			ID       int64 `json:"id"`
			Segments int32 `json:"segments"`
		} `json:"tasks"`
	}
	view := testutil.DecodeData[viewJSON](t, rec)
	if len(view.Tasks) != 1 || view.Tasks[0].Segments != 2 {
		t.Fatalf("created view = %+v, want one task of 2 segments", view)
	}
	viewPath := fmt.Sprintf("/api/v1/views/%d", view.ID)
	taskPath := fmt.Sprintf("%s/tasks/%d", viewPath, view.Tasks[0].ID)

	wantStatus(t, f.client.do(http.MethodGet, f.path("/projects/{projectID}/views"), nil, owner), http.StatusOK)
	// The counts are a scan of every segment: sent only when asked for.
	rec = f.client.do(http.MethodGet, viewPath, nil, linguist)
	wantStatus(t, rec, http.StatusOK)
	for _, key := range []string{`"segments"`, `"words"`, `"confirmed"`} {
		if strings.Contains(rec.Body.String(), key) {
			t.Errorf("a view read without progress carries %s: %s", key, rec.Body.String())
		}
	}
	rec = f.client.do(http.MethodGet, viewPath+"?progress=1&rows=1", nil, linguist)
	wantStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"segments":2`) {
		t.Errorf("a view read with progress lacks the task's segments: %s", rec.Body.String())
	}
	rec = f.client.do(http.MethodPatch, taskPath, map[string]any{"assigned_to": f.users["linguist"].ID, "deadline": "2030-01-02T15:00:00Z"}, owner)
	wantStatus(t, rec, http.StatusOK)
	type taskJSON struct {
		AssignedTo *int64  `json:"assigned_to"`
		Deadline   *string `json:"deadline"`
	}
	changed := testutil.DecodeData[struct {
		Tasks []taskJSON `json:"tasks"`
	}](t, rec)
	if got := changed.Tasks[0]; got.Deadline == nil || *got.Deadline != "2030-01-02T15:00:00Z" || got.AssignedTo == nil || *got.AssignedTo != f.users["linguist"].ID {
		t.Errorf("task after the change = %+v, want the linguist and 2030-01-02T15:00:00Z", got)
	}
	// Reopening an open task changes nothing.
	wantStatus(t, f.client.do(http.MethodPost, taskPath+"/reopen", nil, owner), http.StatusOK)
	// Cancelling a view in progress removes it (no queue here: the
	// background work runs in the request); the task is a normal task again
	// and joins a new view.
	wantStatus(t, f.client.do(http.MethodPost, viewPath+"/rollback", nil, owner), http.StatusOK)
	wantStatus(t, f.client.do(http.MethodGet, viewPath, nil, owner), http.StatusNotFound)
	rec = f.client.do(http.MethodPost, f.path("/projects/{projectID}/views"), map[string]any{
		"task_ids": []int64{task},
		"tasks":    []map[string]any{{"kind": "repetitions", "assigned_to": f.users["linguist"].ID}},
	}, owner)
	wantStatus(t, rec, http.StatusCreated)
	view = testutil.DecodeData[viewJSON](t, rec)
	viewPath = fmt.Sprintf("/api/v1/views/%d", view.ID)
	taskPath = fmt.Sprintf("%s/tasks/%d", viewPath, view.Tasks[0].ID)
	// An archived project takes no write on its views; reading stays open.
	wantStatus(t, f.client.do(http.MethodPost, f.path("/projects/{projectID}/archive"), nil, owner), http.StatusOK)
	rec = f.client.do(http.MethodPost, taskPath+"/complete", nil, linguist)
	wantStatus(t, rec, http.StatusConflict)
	if !strings.Contains(rec.Body.String(), "project_archived") {
		t.Errorf("complete on an archived project = %s, want project_archived", rec.Body.String())
	}
	views := func() int {
		rec := f.client.do(http.MethodGet, f.path("/projects/{projectID}/views"), nil, owner)
		wantStatus(t, rec, http.StatusOK)
		return len(testutil.DecodeData[[]viewJSON](t, rec))
	}
	before := views()
	rec = f.client.do(http.MethodPost, f.path("/projects/{projectID}/views"), map[string]any{
		"task_ids": []int64{task},
		"tasks":    []map[string]any{{"kind": "repetitions", "assigned_to": f.users["linguist"].ID}},
	}, owner)
	wantStatus(t, rec, http.StatusConflict)
	if !strings.Contains(rec.Body.String(), "project_archived") {
		t.Errorf("create a view on an archived project = %s, want project_archived", rec.Body.String())
	}
	if after := views(); after != before {
		t.Errorf("views after the refused create = %d, want %d", after, before)
	}
	wantStatus(t, f.client.do(http.MethodGet, viewPath, nil, owner), http.StatusOK)
	wantStatus(t, f.client.do(http.MethodPost, f.path("/projects/{projectID}/unarchive"), nil, owner), http.StatusOK)
	// The file has one step, so completing the task finishes its workflow.
	rec = f.client.do(http.MethodPost, taskPath+"/complete", nil, linguist)
	wantStatus(t, rec, http.StatusOK)
	if !testutil.DecodeData[struct {
		Completed bool `json:"completed"`
	}](t, rec).Completed {
		t.Errorf("complete answered %s, want completed", rec.Body.String())
	}
	// The job's one step was the view's, so its workflow is done and the job
	// is completed on the server.
	ctx := context.Background()
	joined, err := q.GetCurrentStepForJob(ctx, task)
	if err != nil {
		t.Fatal(err)
	}
	if j, err := q.GetJob(ctx, joined.JobID); err != nil || j.Status != "completed" {
		t.Errorf("job after the view's last task = %q (%v), want completed", j.Status, err)
	}
	// A done view's files have moved on: a cancel is refused, and the view
	// stays.
	rec = f.client.do(http.MethodPost, viewPath+"/rollback", nil, owner)
	wantStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "moved on") {
		t.Errorf("cancel of a done view = %s, want the reason", rec.Body.String())
	}
	wantStatus(t, f.client.do(http.MethodGet, viewPath, nil, owner), http.StatusOK)
}
