package workflow_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/auth"
)

// An archived project is read-only: every write on its views is refused with
// project_archived, and nothing changes; reading a view stays open.
func TestIntegrationViewWritesRefusedOnArchivedProject(t *testing.T) {
	f := newViewFixture(t, "view-archived")
	v := f.standard(t)
	if _, err := f.pool.Exec(context.Background(), `UPDATE projects SET archived_at = now() WHERE id = $1`, f.projectID); err != nil {
		t.Fatal(err)
	}
	task := v.Tasks[0]
	writes := []struct {
		name, method, path string
		body               any
	}{
		{"create", "POST", f.viewsPath(), map[string]any{"task_ids": []int64{f.translate[2]}, "tasks": []map[string]any{{"kind": "repetitions"}}}},
		{"cancel", "POST", fmt.Sprintf("/api/views/%d/rollback", v.ID), nil},
		{"change task", "PATCH", f.taskPath(v.ID, task.ID, ""), map[string]any{"assigned_to": f.ling2}},
		{"complete task", "POST", f.taskPath(v.ID, task.ID, "complete"), nil},
		{"reopen task", "POST", f.taskPath(v.ID, task.ID, "reopen"), nil},
		{"update task from file", "POST", f.taskPath(v.ID, task.ID, "reimport"), nil},
	}
	for _, w := range writes {
		code, body := f.as(t, f.owner, auth.RoleOwner, w.method, w.path, w.body)
		if code != http.StatusConflict || !strings.Contains(body, "project_archived") {
			t.Errorf("%s on an archived project = %d %s, want 409 project_archived", w.name, code, body)
		}
	}
	if n := f.viewCount(t); n != 1 {
		t.Errorf("views after the refused writes = %d, want 1", n)
	}
	if s := f.taskStatus(t, f.translate[0]); s != "in_progress" {
		t.Errorf("A's Translate = %s, want in_progress", s)
	}
	if code, body := f.as(t, f.owner, auth.RoleOwner, "GET", fmt.Sprintf("/api/views/%d", v.ID), nil); code != http.StatusOK {
		t.Errorf("read the view of an archived project = %d %s, want 200", code, body)
	}
}
