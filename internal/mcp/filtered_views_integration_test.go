package mcp_test

import (
	"context"
	"strings"
	"testing"

	"openloc/internal/testutil"
)

// The filtered view tools over the real protocol: a manager joins job A's one
// task in a view whose one task is the linguist's; the linguist finds it in
// their tasks and completes it, which finishes the job's workflow and
// completes the job on the server.
func TestIntegrationMCPFilteredViewTools(t *testing.T) {
	f := newFixture(t)
	task := testutil.SeedJobStep(t, f.q, f.projectA.SettingsProfileID, f.jobA.ID, &f.ownerA.ID)
	if _, err := f.pool.Exec(context.Background(), `
		UPDATE translations t SET tm_match_percent = 100 FROM segments s
		WHERE s.id = t.segment_id AND s.file_id = $1`, f.jobA.FileID); err != nil {
		t.Fatal(err)
	}
	owner := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	ling := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.linguistA.ID))

	var view struct {
		ID    int64  `json:"id"`
		State string `json:"state"`
		Tasks []struct {
			ID   int64  `json:"id"`
			Kind string `json:"kind"`
		} `json:"tasks"`
	}
	if isErr, text := callTool(t, owner, "openloc_create_view", map[string]any{
		"project_id": f.projectA.ID, "task_ids": []int64{task},
		"tasks": []map[string]any{{"kind": "tm_match", "min_match": 99, "max_match": 101, "assigned_to": f.linguistA.ID}},
	}, &view); isErr {
		t.Fatalf("create_filtered_view: %s", text)
	}
	if view.State != "ready" || len(view.Tasks) != 1 {
		t.Fatalf("view = %+v, want ready with one task (no rest)", view)
	}

	var mine struct {
		Tasks []struct {
			JobID              int64   `json:"job_id"`
			FilteredViewID     int64   `json:"view_id"`
			FilteredViewTaskID int64   `json:"view_task_id"`
			FilteredViewJobIDs []int64 `json:"view_job_ids"`
		} `json:"tasks"`
	}
	if isErr, text := callTool(t, ling, "openloc_list_my_tasks", map[string]any{}, &mine); isErr {
		t.Fatalf("list_my_tasks: %s", text)
	}
	var found bool
	for _, row := range mine.Tasks {
		if row.FilteredViewTaskID == view.Tasks[0].ID {
			found = row.FilteredViewID == view.ID && row.JobID == 0 && len(row.FilteredViewJobIDs) == 1 && row.FilteredViewJobIDs[0] == f.jobA.ID
		}
	}
	if !found {
		t.Fatalf("the linguist's tasks lack the view's task: %+v", mine.Tasks)
	}

	var done struct {
		Status string `json:"status"`
	}
	// An archived project takes no write on its views.
	if _, err := f.pool.Exec(context.Background(), `UPDATE projects SET archived_at = now() WHERE id = $1`, f.projectA.ID); err != nil {
		t.Fatal(err)
	}
	if isErr, text := callTool(t, ling, "openloc_complete_view_task", map[string]any{
		"view_id": view.ID, "task_id": view.Tasks[0].ID,
	}, &done); !isErr || !strings.Contains(text, "archived") {
		t.Fatalf("complete_view_task on an archived project = %v %s, want refused as archived", isErr, text)
	}
	if _, err := f.pool.Exec(context.Background(), `UPDATE projects SET archived_at = NULL WHERE id = $1`, f.projectA.ID); err != nil {
		t.Fatal(err)
	}
	if isErr, text := callTool(t, ling, "openloc_complete_view_task", map[string]any{
		"view_id": view.ID, "task_id": view.Tasks[0].ID,
	}, &done); isErr || done.Status != "completed" {
		t.Fatalf("complete_filtered_view_task = %v %s", done, text)
	}
	if j := readJob(t, f); j.Status != "completed" {
		t.Errorf("job A after the view's last task = %q, want completed", j.Status)
	}
}
