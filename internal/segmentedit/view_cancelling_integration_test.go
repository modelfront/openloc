package segmentedit_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/segmentedit"
	"openloc/internal/testutil"
)

// joinView joins the German job's task in a view in state, ready since now,
// and returns the view.
func (f *fixture) joinView(t *testing.T, state string) int64 {
	t.Helper()
	return f.viewOver(t, testutil.SeedJobStep(t, f.q, f.project.SettingsProfileID, f.jobs["de"].ID, &f.userID), state)
}

// viewOver joins the task step in a view in state, ready since now.
func (f *fixture) viewOver(t *testing.T, step int64, state string) int64 {
	t.Helper()
	var viewID int64
	if err := f.pool.QueryRow(t.Context(), `INSERT INTO task_views (tenant_id, project_id, target_language, workflow_step_id, state, ready_at)
		SELECT $1, $2, 'de', jsa.workflow_step_id, $4, now() FROM job_step_assignments jsa WHERE jsa.id = $3
		RETURNING id`, f.tenantID, f.project.ID, step, state).Scan(&viewID); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO task_view_members (task_view_id, job_step_assignment_id) VALUES ($1, $2)`, viewID, step)
	return viewID
}

func refusedAsCancelling(t *testing.T, what string, code int, body string) {
	t.Helper()
	if code != http.StatusConflict || !strings.Contains(body, "view_cancelling") {
		t.Errorf("%s while the view is cancelling = %d %s, want 409 view_cancelling", what, code, body)
	}
}

// A split, a join or an undo of a join on a file of a view being cancelled is
// refused, and changes nothing: the cancel puts each segment back from its
// copy, and a new piece has none. Once the view is ready, the join goes.
func TestIntegrationSplitJoin_RefusedWhileItsViewIsCancelling(t *testing.T) {
	f := newFixture(t)
	de := f.trs["de"]
	// Two pieces to join and a joined row to undo, made before the view.
	pieces := f.split(t, "de", de[0].ID, 5).TranslationIDs
	other := f.split(t, "de", de[1].ID, 5).TranslationIDs
	rec := f.join(t, "de", other...)
	if rec.Code != http.StatusOK {
		t.Fatalf("join = %d %s", rec.Code, rec.Body.String())
	}
	kept := testutil.DecodeData[segmentedit.Result](t, rec).TranslationIDs[0]
	viewID := f.joinView(t, "cancelling")
	before := f.state(t, "de")

	rec = f.post(t, "de", "split", splitBody(f.translation(t, kept), 5))
	refusedAsCancelling(t, "split", rec.Code, rec.Body.String())
	rec = f.join(t, "de", pieces...)
	refusedAsCancelling(t, "join", rec.Code, rec.Body.String())
	rec = f.unjoin(t, "de", kept)
	refusedAsCancelling(t, "undo of a join", rec.Code, rec.Body.String())
	if after := f.state(t, "de"); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Errorf("the job changed under the refusals")
	}

	f.exec(t, `UPDATE task_views SET state = 'ready' WHERE id = $1`, viewID)
	if rec := f.join(t, "de", pieces...); rec.Code != http.StatusOK {
		t.Errorf("join once the view is ready = %d %s, want 200", rec.Code, rec.Body.String())
	}
}

// A split, a join, or a join undone since the view began leaves segments the
// view's copy does not match: Cancel view is refused with the reason, and the
// view stays.
func TestIntegrationViewCancelRefusedAfterSegmentEdits(t *testing.T) {
	cancel := func(t *testing.T, f *fixture, viewID int64) {
		t.Helper()
		rec := testutil.DoRequest(t, f.router, http.MethodPost, fmt.Sprintf("/api/views/%d/rollback", viewID), nil, f.userID, f.tenantID)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "split or joined") {
			t.Errorf("cancel = %d %s, want 400 naming the split or join", rec.Code, rec.Body.String())
		}
		var n int
		if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM task_views WHERE id = $1 AND state = 'ready'`, viewID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Error("the view is not ready after the refused cancel")
		}
	}
	t.Run("split", func(t *testing.T) {
		f := newFixture(t)
		viewID := f.joinView(t, "ready")
		f.split(t, "de", f.trs["de"][0].ID, 5)
		cancel(t, f, viewID)
	})
	t.Run("undone join", func(t *testing.T) {
		f := newFixture(t)
		pieces := f.split(t, "de", f.trs["de"][0].ID, 5).TranslationIDs
		viewID := f.joinView(t, "ready")
		rec := f.join(t, "de", pieces...)
		if rec.Code != http.StatusOK {
			t.Fatalf("join = %d %s", rec.Code, rec.Body.String())
		}
		kept := testutil.DecodeData[segmentedit.Result](t, rec).TranslationIDs[0]
		if rec := f.unjoin(t, "de", kept); rec.Code != http.StatusOK {
			t.Fatalf("undo join = %d %s", rec.Code, rec.Body.String())
		}
		cancel(t, f, viewID)
	})
	t.Run("join undone during the view", func(t *testing.T) {
		f := newFixture(t)
		// The join is the row's last change on the task the view joins, so
		// it can still be undone once the view exists.
		step := testutil.SeedJobStep(t, f.q, f.project.SettingsProfileID, f.jobs["de"].ID, &f.userID)
		pieces := f.split(t, "de", f.trs["de"][0].ID, 5).TranslationIDs
		rec := f.join(t, "de", pieces...)
		if rec.Code != http.StatusOK {
			t.Fatalf("join = %d %s", rec.Code, rec.Body.String())
		}
		kept := testutil.DecodeData[segmentedit.Result](t, rec).TranslationIDs[0]
		viewID := f.viewOver(t, step, "ready")
		if rec := f.unjoin(t, "de", kept); rec.Code != http.StatusOK {
			t.Fatalf("undo join = %d %s", rec.Code, rec.Body.String())
		}
		cancel(t, f, viewID)
	})
}

// A split on the file of a view whose creation failed leaves it cancellable:
// it has no copy to fall out of step, and cancelling is its only way out.
func TestIntegrationViewCancelAfterSplitOnAFailedView(t *testing.T) {
	f := newFixture(t)
	viewID := f.joinView(t, "failed")
	f.split(t, "de", f.trs["de"][0].ID, 5)
	rec := testutil.DoRequest(t, f.router, http.MethodPost, fmt.Sprintf("/api/views/%d/rollback", viewID), nil, f.userID, f.tenantID)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel a failed view after a split = %d %s, want 200", rec.Code, rec.Body.String())
	}
	var n int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM task_views WHERE id = $1`, viewID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Error("the failed view is still there after its cancel")
	}
}
