package workflow_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/auth"
	"openloc/internal/workflow"
)

// A view stays done once its files moved on: a send back that reopens every
// joined task does not make it cancellable, so a cancel never drops the
// view's work and the later steps' edits.
func TestIntegrationViewCancelRefusedAfterSendBack(t *testing.T) {
	f := newViewFixture(t, "view-cancel-sent-back")
	v := f.standard(t)
	f.completeAll(t, v)
	for i, job := range f.jobs {
		if code, body := f.as(t, f.owner, auth.RoleOwner, "POST", fmt.Sprintf("/api/jobs/%d/workflow/reject", job), map[string]any{"reason": "Redo"}); code != http.StatusOK {
			t.Fatalf("send back job %c = %d: %s", 'A'+i, code, body)
		}
	}
	for i := range f.translate {
		if s := f.taskStatus(t, f.translate[i]); s == "completed" {
			t.Fatalf("job %c's Translate after the send back = %s, want reopened", 'A'+i, s)
		}
	}
	// The view read the pages poll shows the view done, and its joined tasks
	// in progress again: once its tasks are completed again, the files move
	// on a second time and the pages wait for it.
	got := f.get(t, v.ID, "")
	if got.DoneAt == nil {
		t.Error("the sent-back view's done_at is null")
	}
	if len(got.Members) != len(v.Members) {
		t.Fatalf("the sent-back view reads %d joined tasks, want %d", len(got.Members), len(v.Members))
	}
	for _, m := range got.Members {
		if m.Status != "in_progress" {
			t.Errorf("joined task %d after the send back = %s, want in_progress", m.TaskID, m.Status)
		}
	}
	code, body := f.cancel(t, v.ID)
	if code != http.StatusBadRequest || !strings.Contains(body, "moved on") {
		t.Errorf("cancel of a view done and sent back = %d %s, want 400 saying its files moved on", code, body)
	}
	if n := f.viewCount(t); n != 1 {
		t.Errorf("views after the refused cancel = %d, want 1", n)
	}
}

// Deleting a file of a view in progress through the file route cancels the
// view: no view keeps the other files joined, and their segments go back to
// how they were.
func TestIntegrationViewDeleteFileRouteCancelsView(t *testing.T) {
	f := newViewFixture(t, "view-delete-file-route")
	f.standard(t)
	before := f.text(t, "A0")
	f.draftOwn(t)
	if code, body := f.as(t, f.owner, auth.RoleOwner, "DELETE", fmt.Sprintf("/api/projects/%d/files/%d", f.projectID, f.files[1]), nil); code != http.StatusNoContent {
		t.Fatalf("delete file B = %d %s", code, body)
	}
	if n := f.viewCount(t); n != 0 {
		t.Errorf("views after deleting one of its files = %d, want 0", n)
	}
	if got := f.text(t, "A0"); got != before {
		t.Errorf("A0 after the delete = %q, want %q from before the view", got, before)
	}
}

// A cancel that comes while the view's files are moving on stops them: no
// file moves on once its view is cancelling, the view is not marked done,
// and the cancel then puts the work back. A view removed meanwhile stops
// them too.
func TestIntegrationViewAdvanceStopsOnceCancelled(t *testing.T) {
	stays := func(t *testing.T, f viewFixture) {
		t.Helper()
		for i := range f.translate {
			if s := f.taskStatus(t, f.translate[i]); s != "in_progress" {
				t.Errorf("job %c's Translate = %s, want in_progress (its view was cancelled before it moved on)", 'A'+i, s)
			}
		}
	}
	t.Run("cancelling", func(t *testing.T) {
		f := newViewFixture(t, "view-advance-cancelling")
		v := f.standard(t)
		before := f.text(t, "A0")
		f.draftOwn(t)
		defer workflow.OnViewJobAdvance(func() {
			if _, err := f.pool.Exec(context.Background(), `UPDATE task_views SET state = 'cancelling' WHERE id = $1`, v.ID); err != nil {
				t.Error(err)
			}
		})()
		f.completeAll(t, v)
		stays(t, f)
		var done bool
		if err := f.pool.QueryRow(context.Background(), `SELECT done_at IS NOT NULL FROM task_views WHERE id = $1`, v.ID).Scan(&done); err != nil {
			t.Fatal(err)
		}
		if done {
			t.Error("a cancelling view was marked done")
		}
		// The cancel's work, queued again as the sweep does, runs in place.
		if code, body := f.cancel(t, v.ID); code != http.StatusOK {
			t.Fatalf("cancel = %d %s", code, body)
		}
		if got := f.text(t, "A0"); got != before {
			t.Errorf("A0 after the cancel = %q, want %q from before the view", got, before)
		}
		if n := f.viewCount(t); n != 0 {
			t.Errorf("views after the cancel = %d, want 0", n)
		}
	})
	t.Run("removed", func(t *testing.T) {
		f := newViewFixture(t, "view-advance-removed")
		v := f.standard(t)
		defer workflow.OnViewJobAdvance(func() {
			if _, err := f.pool.Exec(context.Background(), `DELETE FROM task_views WHERE id = $1`, v.ID); err != nil {
				t.Error(err)
			}
		})()
		f.completeAll(t, v)
		stays(t, f)
	})
}

// A file delete and a step advance on the same file take their locks in one
// order, the job before the view: a delete that comes while an advance holds
// the job waits for it instead of deadlocking.
func TestIntegrationViewFileDeleteWaitsForAnAdvance(t *testing.T) {
	f := newViewFixture(t, "view-delete-lock-order")
	v := f.standard(t)
	ctx := context.Background()
	advance, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = advance.Rollback(ctx) }()
	// What a step advance holds first: the job's lock.
	if _, err := advance.Exec(ctx, `SELECT id FROM jobs WHERE id = $1 FOR UPDATE`, f.jobs[1]); err != nil {
		t.Fatal(err)
	}
	deleted := make(chan int, 1)
	go func() {
		code, _ := f.as(t, f.owner, auth.RoleOwner, "DELETE", fmt.Sprintf("/api/projects/%d/files/%d", f.projectID, f.files[1]), nil)
		deleted <- code
	}()
	// Wait until the delete is blocked on a lock.
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the delete never waited on a lock")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Then what the advance takes next: the view's row.
	if _, err := advance.Exec(ctx, `UPDATE task_views SET done_at = now() WHERE id = $1`, v.ID); err != nil {
		t.Fatalf("the advance's view lock: %v", err)
	}
	if err := advance.Commit(ctx); err != nil {
		t.Fatalf("commit the advance: %v", err)
	}
	if code := <-deleted; code != http.StatusNoContent {
		t.Errorf("delete of file B = %d, want 204 once the advance is done", code)
	}
}
