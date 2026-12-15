package workflow_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// The standard view: ling1 holds the repetitions (A0, B0), ling2 the TM
// task (A1, B1, C1), ling3 the rest (A2, B2, C0). A created task's linguist
// writes only the rows of their open task, whatever the route: a one-row
// write is refused, a write of chosen rows leaves the other rows alone, a
// write over a whole file is refused.
func TestIntegrationViewGuardsEveryWrite(t *testing.T) {
	f := newViewFixture(t, "view-guard")
	f.standard(t)
	ling := auth.RoleLinguist
	filesA := fmt.Sprintf("/api/files/%d", f.files[0])
	jobA := fmt.Sprintf("/api/jobs/%d", f.jobs[0])
	updatedAt := func(name string) string {
		var ts time.Time
		if err := f.pool.QueryRow(context.Background(), `SELECT updated_at FROM translations WHERE id = $1`, f.tr[name]).Scan(&ts); err != nil {
			t.Fatalf("updated_at: %v", err)
		}
		return ts.Format(time.RFC3339Nano)
	}
	refused := []struct {
		name, method, path string
		body               any
	}{
		{"save draft", "PUT", fmt.Sprintf("%s/translations/%d/draft", filesA, f.tr["A1"]), map[string]any{"human_text": "Fremd"}},
		{"save", "PUT", fmt.Sprintf("%s/translations/%d", filesA, f.tr["A1"]), map[string]any{"human_text": "Fremd"}},
		{"split segment", "POST", jobA + "/segments/split", map[string]any{"translation_id": f.tr["A1"], "offset": 2, "expected_updated_at": updatedAt("A1")}},
		{"join across tasks", "POST", jobA + "/segments/join", map[string]any{"rows": []map[string]any{
			{"translation_id": f.tr["A0"], "expected_updated_at": updatedAt("A0")},
			{"translation_id": f.tr["A1"], "expected_updated_at": updatedAt("A1")},
		}}},
		{"apply TM", "POST", jobA + "/tm-apply", nil},
		{"clear the file", "POST", jobA + "/clear-translations", map[string]any{"scope": "all"}},
	}
	for _, c := range refused {
		code, body := f.as(t, f.ling1, ling, c.method, c.path, c.body)
		if code != http.StatusForbidden || !strings.Contains(body, `"code":"outside_part"`) {
			t.Errorf("%s outside the linguist's task = %d, want 403 outside_part: %s", c.name, code, body)
		}
	}
	skipped := []struct {
		name, method, path string
		body               any
	}{
		{"confirm selection", "POST", jobA + "/translations/confirm", map[string]any{"translation_ids": []int64{f.tr["A1"], f.tr["A0"]}}},
		{"batch draft", "PUT", filesA + "/translations/batch-draft", map[string]any{"fixes": []map[string]any{{"translation_id": f.tr["A2"], "human_text": "Fremd"}}}},
		{"find and replace", "POST", jobA + "/find-replace", map[string]any{"find": "Entwurf", "replace": "Fremd", "mode": "replace_all"}},
	}
	for _, c := range skipped {
		if code, body := f.as(t, f.ling1, ling, c.method, c.path, c.body); code != http.StatusOK {
			t.Errorf("%s = %d, want 200 with the other tasks' rows skipped: %s", c.name, code, body)
		}
		if c.name == "confirm selection" {
			// The linguist's own row took the confirm.
			var status string
			if err := f.pool.QueryRow(context.Background(), `SELECT status::text FROM translations WHERE id = $1`, f.tr["A0"]).Scan(&status); err != nil {
				t.Fatal(err)
			}
			if status == "needs_review" {
				t.Errorf("ling1's own row A0 after the confirm = %s, want confirmed", status)
			}
		}
	}
	for _, name := range []string{"A1", "A2"} {
		if got := f.text(t, name); got != "Entwurf "+name {
			t.Errorf("%s of another task = %q, want untouched", name, got)
		}
	}
	// The linguist's own row took the replace.
	if got := f.text(t, "A0"); got != "Fremd A0" {
		t.Errorf("ling1's own row A0 after find and replace = %q, want %q", got, "Fremd A0")
	}
	// The manager's lock is a manager's write: allowed anywhere.
	if code, body := f.as(t, f.owner, auth.RoleOwner, "POST", jobA+"/translations/lock", map[string]any{"translation_ids": []int64{f.tr["A1"]}}); code != http.StatusOK {
		t.Errorf("manager lock in a view = %d: %s", code, body)
	}
	// A linguist's unlock of another task's row is refused.
	if code, body := f.as(t, f.ling1, ling, "POST", fmt.Sprintf("%s/translations/%d/unlock", filesA, f.tr["A1"]), nil); code != http.StatusForbidden {
		t.Errorf("unlock of another task's row = %d, want 403: %s", code, body)
	}
}

// Inside their task a linguist edits across files: a draft on B0 (another
// file than A0), and a confirm of A0 propagates to B0, the repeat in the
// other file, because both are in the repetitions task. A propagation never
// reaches a row of another linguist's task. A manager edits anywhere.
func TestIntegrationViewOwnTaskAcrossFiles(t *testing.T) {
	f := newViewFixture(t, "view-own")
	f.standard(t)
	ling := auth.RoleLinguist
	if code, body := f.as(t, f.ling1, ling, "PUT", fmt.Sprintf("/api/files/%d/translations/%d/draft", f.files[1], f.tr["B0"]), map[string]any{"human_text": "Eigen B"}); code != http.StatusOK {
		t.Fatalf("draft on B0 by ling1 = %d: %s", code, body)
	}
	if code, body := f.as(t, f.ling1, ling, "PUT", fmt.Sprintf("/api/files/%d/translations/%d", f.files[0], f.tr["A0"]), map[string]any{"human_text": "Wiederholt"}); code != http.StatusOK {
		t.Fatalf("confirm A0 by ling1 = %d: %s", code, body)
	}
	jobs := fmt.Sprintf("%d,%d,%d", f.jobs[0], f.jobs[1], f.jobs[2])
	code, body := f.as(t, f.ling1, ling, "POST", fmt.Sprintf("/api/projects/%d/editor/propagate?jobs=%s", f.projectID, jobs), map[string]any{
		"source_text": "Repeated line", "target_language": "de", "human_text": "Wiederholt", "exclude_id": f.tr["A0"],
	})
	if code != http.StatusOK {
		t.Fatalf("propagate across files = %d: %s", code, body)
	}
	if got := f.text(t, "B0"); got != "Wiederholt" {
		t.Errorf("B0 after propagating A0 = %q, want the repeat filled", got)
	}
	// ling2 shares no repeat with anyone: a propagation of A1's text to C1's
	// source leaves ling3's rows alone. Here: C0 (ling3) takes no fill from
	// ling2's propagation of its own text.
	if _, err := f.pool.Exec(context.Background(), `UPDATE segments SET source_text = 'Alpha' WHERE id = (SELECT segment_id FROM translations WHERE id = $1)`, f.tr["C0"]); err != nil {
		t.Fatal(err)
	}
	code, body = f.as(t, f.ling2, ling, "POST", fmt.Sprintf("/api/projects/%d/editor/propagate?jobs=%s", f.projectID, jobs), map[string]any{
		"source_text": "Alpha", "target_language": "de", "human_text": "Alpha DE", "exclude_id": f.tr["A1"],
	})
	if code != http.StatusOK {
		t.Fatalf("propagate by ling2 = %d: %s", code, body)
	}
	if got := f.text(t, "C0"); got != "Entwurf C0" {
		t.Errorf("C0 (ling3's) after ling2's propagation = %q, want untouched", got)
	}
	if code, body := f.as(t, f.owner, auth.RoleOwner, "PUT", fmt.Sprintf("/api/files/%d/translations/%d/draft", f.files[2], f.tr["C0"]), map[string]any{"human_text": "Chef"}); code != http.StatusOK {
		t.Errorf("manager draft in the rest task = %d: %s", code, body)
	}
}

// A completed created task is closed to its own linguist too. Holding a
// task of a view opens its jobs; a linguist with no task of it, or with a
// task of another view of the project, does not open them.
func TestIntegrationViewGuardCompletedTask(t *testing.T) {
	f := newViewFixture(t, "view-guard-done")
	v := f.standard(t)
	if _, err := f.pool.Exec(context.Background(), `UPDATE task_view_tasks SET status = 'completed' WHERE task_view_id = $1 AND assigned_to = $2`, v.ID, f.ling1); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/files/%d/translations/%d/draft", f.files[0], f.tr["A0"])
	if code, _ := f.as(t, f.ling1, auth.RoleLinguist, "PUT", path, map[string]any{"human_text": "Spät"}); code != http.StatusForbidden {
		t.Errorf("draft in a completed own task = %d, want 403", code)
	}
	// Holding any task of the view opens every job of it, read-only outside.
	if code, _ := f.as(t, f.ling2, auth.RoleLinguist, "GET", fmt.Sprintf("/api/jobs/%d/translations", f.jobs[2]), nil); code != http.StatusOK {
		t.Errorf("ling2 reading job C = %d, want 200", code)
	}
	// A fourth file of the project in a view of its own, held by ling4.
	ling4 := testutil.SeedUserWithRole(t, f.q, f.tenantID, "view-guard-done-l4@test.com", "pw", auth.RoleLinguist)
	testutil.SeedLanguagePair(t, f.q, f.tenantID, ling4.ID, "en", "de")
	stranger := testutil.SeedUserWithRole(t, f.q, f.tenantID, "view-guard-done-stranger@test.com", "pw", auth.RoleLinguist)
	fileD := testutil.SeedFile(t, f.q, f.projectID, "view-guard-done-D.txt", db.FileFormatTxt)
	jobD := testutil.SeedJob(t, f.q, fileD.ID, "de")
	seg := testutil.SeedSegment(t, f.q, fileD.ID, "Delta again", 0)
	testutil.SeedTranslation(t, f.q, seg.ID, "de", db.TranslationStatusNeedsReview)
	taskD := testutil.AssignStep(t, f.q, jobD.ID, f.stepTranslate, testutil.WorkflowStepSpec{Status: "in_progress"})
	rec := testutil.DoRequestWithRole(t, f.router, "POST", f.viewsPath(), map[string]any{
		"task_ids": []int64{taskD}, "tasks": []map[string]any{{"kind": "tm_match", "min_match": 0, "max_match": 101}},
		"rest": map[string]any{"assigned_to": ling4.ID},
	}, f.owner, f.tenantID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	for _, who := range []int64{stranger.ID, ling4.ID} {
		for _, path := range []string{fmt.Sprintf("/api/jobs/%d", f.jobs[0]), fmt.Sprintf("/api/jobs/%d/translations", f.jobs[0])} {
			if code, _ := f.as(t, who, auth.RoleLinguist, "GET", path, nil); code != http.StatusForbidden && code != http.StatusNotFound {
				t.Errorf("linguist %d outside the view: GET %s = %d, want 403 or 404", who, path, code)
			}
		}
	}
}
