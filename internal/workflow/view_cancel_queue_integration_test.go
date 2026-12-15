package workflow_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/hibiken/asynq"

	"openloc/internal/auth"
	"openloc/internal/testutil"
	"openloc/internal/workflow"
)

const cancelTask = "filtered-view:cancel"

// builtView creates the standard view on a queued fixture and builds it.
func (f queuedFixture) builtView(t *testing.T) viewJSON {
	t.Helper()
	v := f.standard(t)
	if err := f.run(t); err != nil {
		t.Fatalf("build: %v", err)
	}
	return v
}

// snapshotRows counts the copies a view keeps.
func (f viewFixture) snapshotRows(t *testing.T, viewID int64) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM task_view_snapshots WHERE task_view_id = $1`, viewID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// cancelEvents counts the History lines of cancelled views, and those with
// no one named.
func (f viewFixture) cancelEvents(t *testing.T) (all, anonymous int) {
	t.Helper()
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*), count(*) FILTER (WHERE actor_id IS NULL) FROM project_events
		WHERE project_id = $1 AND event_type = 'workflow.filtered_view_rolled_back'`, f.projectID).Scan(&all, &anonymous); err != nil {
		t.Fatal(err)
	}
	return all, anonymous
}

// A cancel answers at once with the view cancelling; its tasks take no more
// work until the background work has put every segment back, a few per
// transaction, and removed the view.
func TestIntegrationViewCancelRunsInTheBackground(t *testing.T) {
	defer workflow.SetViewCopyBatch(2)()
	f := newQueuedFixture(t, "view-cancel-queued")
	v := f.builtView(t)
	before := f.text(t, "A0")
	f.draftOwn(t)
	code, body := f.cancel(t, v.ID)
	if code != http.StatusOK || !strings.Contains(body, `"state":"cancelling"`) {
		t.Fatalf("cancel = %d %s, want 200 with the view cancelling", code, body)
	}
	if s := f.state(t, v.ID); s != "cancelling" {
		t.Fatalf("view before the worker = %q, want cancelling", s)
	}
	if code, body := f.draftA0(t, "Noch einmal"); code != http.StatusForbidden {
		t.Errorf("a draft while the view is cancelling = %d %s, want 403", code, body)
	}
	if got := f.text(t, "A0"); got != "Wiederholt" {
		t.Errorf("A0 after the refused draft = %q, want the view's work unchanged", got)
	}
	if code, body := f.as(t, f.owner, auth.RoleOwner, "POST", f.taskPath(v.ID, v.Tasks[0].ID, "complete"), nil); code != http.StatusConflict {
		t.Errorf("complete a task while the view is cancelling = %d %s, want 409", code, body)
	}
	if err := f.run(t); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if n := f.viewCount(t); n != 0 {
		t.Errorf("views after the cancel ran = %d, want 0", n)
	}
	if got := f.text(t, "A0"); got != before {
		t.Errorf("A0 after the cancel = %q, want %q from before the view", got, before)
	}
	if all, _ := f.cancelEvents(t); all != 1 {
		t.Errorf("History lines of the cancel = %d, want 1", all)
	}
}

// A view has one cancel task, whoever asks again: a second Cancel view by
// another manager and a delete of one of its jobs queue none.
func TestIntegrationViewCancelQueuedOncePerView(t *testing.T) {
	f := newQueuedFixture(t, "view-cancel-once")
	v := f.builtView(t)
	pm := testutil.SeedUserWithRole(t, f.q, f.tenantID, "view-cancel-once-pm@test.com", "pw", auth.RoleProjectManager)
	if code, body := f.cancel(t, v.ID); code != http.StatusOK {
		t.Fatalf("cancel = %d %s", code, body)
	}
	if code, body := f.as(t, pm.ID, auth.RoleProjectManager, "POST", fmt.Sprintf("/api/views/%d/rollback", v.ID), nil); code != http.StatusOK {
		t.Fatalf("second cancel = %d %s", code, body)
	}
	if code, body := f.as(t, f.owner, auth.RoleOwner, "DELETE", fmt.Sprintf("/api/jobs/%d", f.jobs[2]), nil); code != http.StatusNoContent {
		t.Fatalf("delete job C = %d %s", code, body)
	}
	if n := f.queue.count(cancelTask); n != 1 {
		t.Errorf("cancel tasks queued = %d, want 1", n)
	}
}

// A second run of a cancel that starts between the first run's batches and
// finishes first leaves the first run nothing to do: every segment is back,
// the view is removed once, with one History line.
func TestIntegrationViewCancelSecondRunBetweenBatches(t *testing.T) {
	defer workflow.SetViewCopyBatch(2)()
	f := newQueuedFixture(t, "view-cancel-overlap")
	v := f.builtView(t)
	before := f.text(t, "A0")
	f.draftOwn(t)
	if code, body := f.cancel(t, v.ID); code != http.StatusOK {
		t.Fatalf("cancel = %d %s", code, body)
	}
	task := f.queue.tasks[0]
	batches := 0
	defer workflow.OnCancelBatch(func() {
		batches++
		if batches == 2 {
			if err := f.mux.ProcessTask(context.Background(), task); err != nil {
				t.Errorf("second run: %v", err)
			}
		}
	})()
	if err := f.run(t); err != nil {
		t.Fatalf("first run: %v", err)
	}
	if n := f.viewCount(t); n != 0 {
		t.Errorf("views after both runs = %d, want 0", n)
	}
	if got := f.text(t, "A0"); got != before {
		t.Errorf("A0 after both runs = %q, want %q from before the view", got, before)
	}
	if all, _ := f.cancelEvents(t); all != 1 {
		t.Errorf("History lines = %d, want 1", all)
	}
}

// A run that finds the view no longer cancelling restores nothing more.
func TestIntegrationViewCancelStopsWhenNotCancelling(t *testing.T) {
	defer workflow.SetViewCopyBatch(2)()
	f := newQueuedFixture(t, "view-cancel-stops")
	v := f.builtView(t)
	if code, body := f.cancel(t, v.ID); code != http.StatusOK {
		t.Fatalf("cancel = %d %s", code, body)
	}
	batches := 0
	defer workflow.OnCancelBatch(func() {
		batches++
		if batches == 2 {
			if _, err := f.pool.Exec(context.Background(), `UPDATE task_views SET state = 'ready' WHERE id = $1`, v.ID); err != nil {
				t.Error(err)
			}
		}
	})()
	if err := f.run(t); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if n := f.snapshotRows(t, v.ID); n != 6 {
		t.Errorf("copies left = %d, want 6 (one batch of 2 of 8 put back)", n)
	}
	if n := f.viewCount(t); n != 1 {
		t.Errorf("views = %d, want 1", n)
	}
}

// A view whose cancel had no batch for a while (a lost task, a worker that
// gave up) is queued again by the sweep, once; a cancel just begun is not.
// The cancel then finishes, with nobody named on its History line.
func TestIntegrationViewSweepFinishesStaleCancels(t *testing.T) {
	f := newQueuedFixture(t, "view-cancel-stale")
	createOne := func(task int64) int64 {
		rec := testutil.DoRequestWithRole(t, f.router, "POST", f.viewsPath(), map[string]any{
			"task_ids": []int64{task}, "tasks": []map[string]any{{"kind": "tm_match", "min_match": 0, "max_match": 101, "assigned_to": f.ling1}},
		}, f.owner, f.tenantID, auth.RoleOwner)
		testutil.AssertStatus(t, rec, http.StatusCreated)
		var resp struct {
			Data viewJSON `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &resp)
		return resp.Data.ID
	}
	stale, fresh := createOne(f.translate[0]), createOne(f.translate[1])
	if err := f.run(t); err != nil {
		t.Fatalf("build: %v", err)
	}
	before := f.text(t, "A0")
	f.draftOwn(t)
	if _, err := f.pool.Exec(context.Background(), `UPDATE task_views SET state = 'cancelling',
		updated_at = CASE WHEN id = $1 THEN now() - interval '1 hour' ELSE now() END WHERE id = ANY($2)`, stale, []int64{stale, fresh}); err != nil {
		t.Fatal(err)
	}
	if err := f.sweeper.ProcessTask(context.Background(), workflow.NewViewSweepTask()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if n := f.queue.count(cancelTask); n != 1 {
		t.Fatalf("cancels the sweep queued = %d, want 1", n)
	}
	var p struct {
		ViewID int64 `json:"view_id"`
	}
	for _, task := range f.queue.tasks {
		if task.Type() == cancelTask {
			if err := json.Unmarshal(task.Payload(), &p); err != nil {
				t.Fatal(err)
			}
		}
	}
	if p.ViewID != stale {
		t.Fatalf("the sweep queued the cancel of view %d, want the stale view %d", p.ViewID, stale)
	}
	if err := f.run(t); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if got := f.text(t, "A0"); got != before {
		t.Errorf("A0 after the cancel = %q, want %q from before the view", got, before)
	}
	if all, anonymous := f.cancelEvents(t); all != 1 || anonymous != 1 {
		t.Errorf("History lines = %d (%d with nobody named), want 1 with nobody named", all, anonymous)
	}
}

// Deleting a job or a file of a view in progress marks the view cancelling
// in the delete and queues the cancel; the worker puts the other files back.
func TestIntegrationViewDeleteQueuesTheCancel(t *testing.T) {
	for _, tc := range []struct {
		name string
		path func(f queuedFixture) string
	}{
		{"file", func(f queuedFixture) string { return fmt.Sprintf("/api/projects/%d/files/%d", f.projectID, f.files[1]) }},
		{"job", func(f queuedFixture) string { return fmt.Sprintf("/api/jobs/%d", f.jobs[1]) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newQueuedFixture(t, "view-delete-queued-"+tc.name)
			v := f.builtView(t)
			before := f.text(t, "A0")
			f.draftOwn(t)
			testutil.AssertStatus(t, testutil.DoRequestWithRole(t, f.router, "DELETE", tc.path(f), nil, f.owner, f.tenantID, auth.RoleOwner), http.StatusNoContent)
			if s := f.state(t, v.ID); s != "cancelling" {
				t.Fatalf("view after the delete = %q, want cancelling", s)
			}
			if n := f.queue.count(cancelTask); n != 1 {
				t.Fatalf("cancel tasks queued = %d, want 1", n)
			}
			if err := f.run(t); err != nil {
				t.Fatalf("cancel: %v", err)
			}
			if n := f.viewCount(t); n != 0 {
				t.Errorf("views after the cancel ran = %d, want 0", n)
			}
			if got := f.text(t, "A0"); got != before {
				t.Errorf("A0 after the cancel = %q, want %q from before the view", got, before)
			}
		})
	}
}

// Once a view's files move on, its copies go: no cancel reads them again.
func TestIntegrationViewDoneDropsItsCopies(t *testing.T) {
	defer workflow.SetViewCopyBatch(3)()
	f := newViewFixture(t, "view-done-copies")
	v := f.standard(t)
	if n := f.snapshotRows(t, v.ID); n != 8 {
		t.Fatalf("copies of the built view = %d, want one per translation (8)", n)
	}
	f.completeAll(t, v)
	if n := f.snapshotRows(t, v.ID); n != 0 {
		t.Errorf("copies of the done view = %d, want 0", n)
	}
	var done bool
	if err := f.pool.QueryRow(context.Background(), `SELECT done_at IS NOT NULL FROM task_views WHERE id = $1`, v.ID).Scan(&done); err != nil {
		t.Fatal(err)
	}
	if !done {
		t.Error("the view whose files moved on is not marked done")
	}
}

// A task of a view still being created, or being cancelled, answers 409 in
// the editor, not an empty editor, and its linguist's draft is refused with
// 403 and changes nothing.
func TestIntegrationViewEditorRefusesAViewBeingCreated(t *testing.T) {
	f := newViewFixture(t, "view-editor-creating")
	v := f.standard(t)
	reps := taskOf(t, v, "repetitions")
	before := f.text(t, "A0")
	for _, state := range []string{"creating", "cancelling"} {
		if _, err := f.pool.Exec(context.Background(), `UPDATE task_views SET state = $2 WHERE id = $1`, v.ID, state); err != nil {
			t.Fatal(err)
		}
		if code, _, _ := f.editorIndex(t, f.ling1, auth.RoleLinguist, fmt.Sprintf("&view_task=%d", reps.ID)); code != http.StatusConflict {
			t.Errorf("a task of a view %s = %d, want 409", state, code)
		}
		if code, body := f.draftA0(t, "Nein"); code != http.StatusForbidden {
			t.Errorf("a draft in a task of a view %s = %d %s, want 403", state, code, body)
		}
		if got := f.text(t, "A0"); got != before {
			t.Errorf("A0 after the refused draft in a view %s = %q, want %q", state, got, before)
		}
	}
}

// A cancel whose task failed for good is queued again by the sweep once its
// lock ran out, and the view ends cancelled, naming who cancelled it.
func TestIntegrationViewSweepRequeuesAFailedCancel(t *testing.T) {
	f := newQueuedFixture(t, "view-cancel-failed")
	v := f.builtView(t)
	before := f.text(t, "A0")
	f.draftOwn(t)
	if code, body := f.cancel(t, v.ID); code != http.StatusOK {
		t.Fatalf("cancel = %d %s", code, body)
	}
	restore := workflow.FailCancelBatches(1)
	if err := f.run(t); err == nil {
		t.Fatal("the cancel's run did not fail")
	}
	restore()
	if _, err := f.pool.Exec(context.Background(), `UPDATE task_views SET updated_at = now() - interval '1 hour' WHERE id = $1`, v.ID); err != nil {
		t.Fatal(err)
	}
	sweep := func() {
		t.Helper()
		if err := f.sweeper.ProcessTask(context.Background(), workflow.NewViewSweepTask()); err != nil {
			t.Fatalf("sweep: %v", err)
		}
	}
	sweep()
	if n := f.queue.count(cancelTask); n != 0 {
		t.Fatalf("cancels queued while the failed task's lock holds = %d, want 0", n)
	}
	f.queue.expireLocks()
	sweep()
	if n := f.queue.count(cancelTask); n != 1 {
		t.Fatalf("cancels queued once the lock ran out = %d, want 1", n)
	}
	if err := f.run(t); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if n := f.viewCount(t); n != 0 {
		t.Errorf("views after the cancel = %d, want 0", n)
	}
	if got := f.text(t, "A0"); got != before {
		t.Errorf("A0 after the cancel = %q, want %q", got, before)
	}
	var actor *int64
	if err := f.pool.QueryRow(context.Background(), `SELECT actor_id FROM project_events WHERE project_id = $1 AND event_type = 'workflow.filtered_view_rolled_back'`, f.projectID).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	if actor == nil || *actor != f.owner {
		t.Errorf("the cancel's History line names %v, want the manager who cancelled (%d)", actor, f.owner)
	}
}

// A copy that is still there when the cancel's last step comes (one a batch
// paged past) fails the run, so the task is tried again; the view and the
// copy stay, and the retry puts it back and finishes.
func TestIntegrationViewCancelFailsWithCopiesLeft(t *testing.T) {
	f := newQueuedFixture(t, "view-cancel-left")
	v := f.builtView(t)
	if code, body := f.cancel(t, v.ID); code != http.StatusOK {
		t.Fatalf("cancel = %d %s", code, body)
	}
	task := f.queue.tasks[0]
	batches := 0
	defer workflow.OnCancelBatch(func() {
		batches++
		if batches == 2 {
			// Below the first batch's key, so the second batch pages past it.
			if _, err := f.pool.Exec(context.Background(), `INSERT INTO task_view_snapshots
				(task_view_id, translation_id, status, locked, confirmed_via, step_edited, status_from_file, origin_edited, match_from_file, edit_distance, editing_time_ms)
				SELECT $1, t.id, t.status, t.locked, t.confirmed_via, t.step_edited, t.status_from_file, t.origin_edited, t.match_from_file, t.edit_distance, t.editing_time_ms
				FROM translations t WHERE t.id = $2`, v.ID, f.tr["A0"]); err != nil {
				t.Error(err)
			}
		}
	})()
	if err := f.mux.ProcessTask(context.Background(), task); err == nil {
		t.Fatal("the run with a copy left did not fail")
	}
	if s := f.state(t, v.ID); s != "cancelling" {
		t.Errorf("view after the failed run = %q, want cancelling", s)
	}
	if n := f.snapshotRows(t, v.ID); n != 1 {
		t.Errorf("copies after the failed run = %d, want 1", n)
	}
	if err := f.mux.ProcessTask(context.Background(), task); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if n := f.viewCount(t); n != 0 {
		t.Errorf("views after the retry = %d, want 0", n)
	}
}

const dropTask = "filtered-view:drop-copies"

// A done view's copies go on a task of their own, queued once after its
// files moved on; the copies stay until it runs. The sweep queues it for a
// done view that still keeps copies.
func TestIntegrationViewDropCopiesIsQueued(t *testing.T) {
	f := newQueuedFixture(t, "view-drop-queued")
	v := f.builtView(t)
	f.completeAll(t, v)
	advances := f.queue.tasks
	f.queue.tasks = nil
	for _, a := range advances {
		if err := f.sweeper.ProcessTask(context.Background(), a); err != nil {
			t.Fatalf("advance: %v", err)
		}
	}
	if n := f.queue.count(dropTask); n != 1 {
		t.Fatalf("drops queued after the advances = %d, want 1", n)
	}
	if n := f.snapshotRows(t, v.ID); n != 8 {
		t.Errorf("copies before the drop runs = %d, want 8", n)
	}
	f.queue.tasks = nil
	f.queue.expireLocks()
	if err := f.sweeper.ProcessTask(context.Background(), workflow.NewViewSweepTask()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if n := f.queue.count(dropTask); n != 1 {
		t.Fatalf("drops the sweep queued = %d, want 1", n)
	}
	if err := f.run(t); err != nil {
		t.Fatalf("drop: %v", err)
	}
	if n := f.snapshotRows(t, v.ID); n != 0 {
		t.Errorf("copies after the drop = %d, want 0", n)
	}
}

// The drop task leaves the copies of a view that is not done.
func TestIntegrationViewDropCopiesKeepsAViewInProgress(t *testing.T) {
	f := newQueuedFixture(t, "view-drop-not-done")
	v := f.builtView(t)
	body, err := json.Marshal(map[string]int64{"view_id": v.ID, "tenant_id": f.tenantID})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.mux.ProcessTask(context.Background(), asynq.NewTask(dropTask, body)); err != nil {
		t.Fatalf("drop: %v", err)
	}
	if n := f.snapshotRows(t, v.ID); n != 8 {
		t.Errorf("copies of a view in progress after a drop = %d, want 8", n)
	}
}
