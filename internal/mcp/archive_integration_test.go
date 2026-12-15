package mcp_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/projectarchive"
	"openloc/internal/ptr"
	"openloc/internal/testutil"
)

// archiveView is the part of a project detail or list row these tests read.
type archiveView struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Status   string `json:"status"`
	Archived bool   `json:"archived"`
}

func storedProject(t *testing.T, f *fixture, tenantID, id int64) db.Project {
	t.Helper()
	p, err := f.q.GetProject(context.Background(), db.GetProjectParams{ID: id, TenantID: tenantID})
	if err != nil {
		t.Fatalf("read project %d: %v", id, err)
	}
	return p
}

// projectEvents returns the project's events of one type, newest first.
func projectEvents(t *testing.T, f *fixture, projectID int64, eventType string) []db.ListProjectEventsRow {
	t.Helper()
	rows, err := f.q.ListProjectEvents(context.Background(), db.ListProjectEventsParams{
		ProjectID: projectID, TenantID: f.tenantA.ID, Limit: 50, EventPrefix: eventType,
	})
	if err != nil {
		t.Fatalf("list project events: %v", err)
	}
	return rows
}

// A manager archives and unarchives a project: archived_at follows, the
// status stays, and each change is one event by that manager. A linguist
// neither sees nor runs either tool; a draft and another tenant's project
// are refused.
func TestIntegrationMCPArchiveTools(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	pid := f.projectA.ID
	pm := testutil.SeedUserWithRole(t, f.q, f.tenantA.ID, "pm-archive@test.com", "pass", "project_manager")
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, pm.ID))

	ling := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.linguistA.ID))
	lingTools := listToolNames(t, ling)
	for _, tool := range []string{"openloc_archive_project", "openloc_unarchive_project"} {
		if slices.Contains(lingTools, tool) {
			t.Errorf("%s is listed for a linguist", tool)
		}
		res, err := ling.CallTool(ctx, &sdk.CallToolParams{Name: tool, Arguments: map[string]any{"project_id": pid}})
		if err == nil && !res.IsError {
			t.Errorf("a linguist ran %s", tool)
		}
	}
	if p := storedProject(t, f, f.tenantA.ID, pid); p.ArchivedAt.Valid {
		t.Fatal("a linguist's call archived the project")
	}

	var out archiveView
	if isErr, text := callTool(t, s, "openloc_archive_project", map[string]any{"project_id": pid}, &out); isErr {
		t.Fatalf("archive_project: %s", text)
	}
	if out.ID != pid || !out.Archived || out.Status != "in_progress" {
		t.Errorf("archive_project returned %+v, want project %d archived and still in_progress", out, pid)
	}
	p := storedProject(t, f, f.tenantA.ID, pid)
	if !p.ArchivedAt.Valid || p.Status != db.ProjectStatusInProgress {
		t.Fatalf("stored project: archived_at valid=%v status=%s, want archived and in_progress", p.ArchivedAt.Valid, p.Status)
	}
	archivedAt := p.ArchivedAt.Time

	// Archiving again changes nothing and records nothing.
	if isErr, text := callTool(t, s, "openloc_archive_project", map[string]any{"project_id": pid}, &out); isErr || !out.Archived {
		t.Fatalf("second archive_project: isErr=%v %s %+v", isErr, text, out)
	}
	if p := storedProject(t, f, f.tenantA.ID, pid); !p.ArchivedAt.Time.Equal(archivedAt) {
		t.Errorf("a second archive moved archived_at from %v to %v", archivedAt, p.ArchivedAt.Time)
	}
	archived := projectEvents(t, f, pid, "project.archived")
	if len(archived) != 1 {
		t.Fatalf("project.archived events = %d, want 1", len(archived))
	}
	assertArchiveEvent(t, archived[0], pm.ID)

	if isErr, text := callTool(t, s, "openloc_unarchive_project", map[string]any{"project_id": pid}, &out); isErr {
		t.Fatalf("unarchive_project: %s", text)
	}
	if out.ID != pid || out.Archived || out.Status != "in_progress" {
		t.Errorf("unarchive_project returned %+v, want project %d not archived and in_progress", out, pid)
	}
	p = storedProject(t, f, f.tenantA.ID, pid)
	if p.ArchivedAt.Valid || p.Status != db.ProjectStatusInProgress {
		t.Fatalf("stored project after unarchive: archived_at valid=%v status=%s", p.ArchivedAt.Valid, p.Status)
	}
	unarchived := projectEvents(t, f, pid, "project.unarchived")
	if len(unarchived) != 1 {
		t.Fatalf("project.unarchived events = %d, want 1", len(unarchived))
	}
	assertArchiveEvent(t, unarchived[0], pm.ID)

	// A draft is discarded, not archived.
	draft := testutil.SeedProject(t, f.q, f.tenantA.ID, "Draft Project", "en", []string{"de"})
	execSQL(t, f, `UPDATE projects SET status = 'draft' WHERE id = $1`, draft.ID)
	if isErr, text := callTool(t, s, "openloc_archive_project", map[string]any{"project_id": draft.ID}, nil); !isErr || !strings.Contains(text, "draft") {
		t.Errorf("archiving a draft: isErr=%v %q, want the draft refusal", isErr, text)
	}
	if p := storedProject(t, f, f.tenantA.ID, draft.ID); p.ArchivedAt.Valid {
		t.Error("the draft was archived")
	}

	// Another tenant's project: the same opaque not-found, and it stays as it is.
	for _, tool := range []string{"openloc_archive_project", "openloc_unarchive_project"} {
		isErr, text := callTool(t, s, tool, map[string]any{"project_id": f.projectB.ID}, nil)
		if !isErr {
			t.Errorf("%s reached tenant B's project", tool)
		}
		assertOpaqueNotFound(t, text)
	}
	if p := storedProject(t, f, f.tenantB.ID, f.projectB.ID); p.ArchivedAt.Valid {
		t.Error("tenant B's project was archived from tenant A")
	}
}

func assertArchiveEvent(t *testing.T, e db.ListProjectEventsRow, actorID int64) {
	t.Helper()
	if e.ActorID == nil || *e.ActorID != actorID {
		t.Errorf("%s actor = %v, want %d", e.EventType, e.ActorID, actorID)
	}
	var details struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(e.Details, &details); err != nil {
		t.Fatalf("decode %s details %s: %v", e.EventType, e.Details, err)
	}
	if details.Status != "in_progress" {
		t.Errorf("%s details.status = %q, want in_progress", e.EventType, details.Status)
	}
}

// Every write tool whose input names the archived project, one of its files,
// jobs or segments is refused before it runs, with the archived message and
// the project_archived audit code, and changes nothing. Reads and saving an
// analysis stay open. After unarchiving, the same calls go through.
func TestIntegrationMCPArchivedProjectRefusesWrites(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	pid := f.projectA.ID
	stepID := testutil.SeedJobStep(t, f.q, f.projectA.SettingsProfileID, f.jobA.ID, nil)
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	translationID, _ := firstTranslation(t, s, f.jobA.ID)

	if isErr, text := callTool(t, s, "openloc_archive_project", map[string]any{"project_id": pid}, nil); isErr {
		t.Fatalf("archive_project: %s", text)
	}
	before, err := f.q.GetTranslation(ctx, translationID)
	if err != nil {
		t.Fatal(err)
	}

	writes := []struct {
		tool string
		args map[string]any
	}{
		{"openloc_update_project", map[string]any{"project_id": pid, "name": "Renamed while archived"}},
		{"openloc_rename_file", map[string]any{"file_id": f.jobA.FileID, "name": "renamed-while-archived.txt"}},
		{"openloc_assign_job", map[string]any{"job_id": f.jobA.ID, "user_id": f.linguistA.ID}},
		{"openloc_save_draft", map[string]any{"translation_id": translationID, "text": "Hallo while archived"}},
	}
	for _, w := range writes {
		isErr, text := callTool(t, s, w.tool, w.args, nil)
		if !isErr || text != projectarchive.Message {
			t.Errorf("%s on an archived project: isErr=%v %q, want %q", w.tool, isErr, text, projectarchive.Message)
		}
	}

	codes := auditErrorCodes(t, f, len(writes))
	for _, w := range writes {
		if got := codes[w.tool]; got != projectarchive.Code {
			t.Errorf("%s audit error_code = %q, want %q", w.tool, got, projectarchive.Code)
		}
	}

	if p := storedProject(t, f, f.tenantA.ID, pid); p.Name != f.projectA.Name {
		t.Errorf("project name = %q after a refused update, want %q", p.Name, f.projectA.Name)
	}
	fileRow, err := f.q.GetFileTenant(ctx, db.GetFileTenantParams{ID: f.jobA.FileID, TenantID: f.tenantA.ID})
	if err != nil {
		t.Fatal(err)
	}
	if fileRow.Name != "alpha.txt" {
		t.Errorf("file name = %q after a refused rename, want alpha.txt", fileRow.Name)
	}
	if got := stepAssignee(t, f, stepID); got != nil {
		t.Errorf("step assignee = %d after a refused assign, want none", *got)
	}
	after, err := f.q.GetTranslation(ctx, translationID)
	if err != nil {
		t.Fatal(err)
	}
	if !after.UpdatedAt.Time.Equal(before.UpdatedAt.Time) || !ptr.Equal(after.ActiveText, before.ActiveText) {
		t.Errorf("translation changed by a refused draft: %v -> %v", before.ActiveText, after.ActiveText)
	}

	// Reads stay open and say the project is archived.
	var detail archiveView
	if isErr, text := callTool(t, s, "openloc_get_project", map[string]any{"project_id": pid}, &detail); isErr || !detail.Archived {
		t.Errorf("get_project on an archived project: isErr=%v %s %+v", isErr, text, detail)
	}
	if isErr, text := callTool(t, s, "openloc_list_segments", map[string]any{"job_id": f.jobA.ID}, nil); isErr {
		t.Errorf("list_segments on an archived project: %s", text)
	}

	// Saving an analysis is a report, not a change to the project.
	var saved struct {
		ID int64 `json:"id"`
	}
	if isErr, text := callTool(t, s, "openloc_save_analysis", map[string]any{
		"project_id": pid, "job_ids": []int64{f.jobA.ID}, "name": "Archived check",
	}, &saved); isErr {
		t.Fatalf("save_analysis on an archived project: %s", text)
	}
	if _, err := f.q.GetAnalysis(ctx, db.GetAnalysisParams{ID: saved.ID, TenantID: f.tenantA.ID}); err != nil {
		t.Errorf("saved analysis not stored: %v", err)
	}

	if isErr, text := callTool(t, s, "openloc_unarchive_project", map[string]any{"project_id": pid}, nil); isErr {
		t.Fatalf("unarchive_project: %s", text)
	}
	for _, w := range writes {
		if isErr, text := callTool(t, s, w.tool, w.args, nil); isErr {
			t.Errorf("%s after unarchive: %s", w.tool, text)
		}
	}
	if p := storedProject(t, f, f.tenantA.ID, pid); p.Name != "Renamed while archived" {
		t.Errorf("project name = %q after unarchive and update", p.Name)
	}
	if got := stepAssignee(t, f, stepID); got == nil || *got != f.linguistA.ID {
		t.Errorf("step assignee = %v after unarchive and assign, want %d", got, f.linguistA.ID)
	}
}

// An archived project of another tenant gives the same not-found as any
// foreign id: the archive check reveals nothing across tenants.
func TestIntegrationMCPArchiveCheckIsTenantScoped(t *testing.T) {
	f := newFixture(t)
	sB := connect(t, f.url, writeToken(t, f, f.tenantB.ID, f.ownerB.ID))
	if isErr, text := callTool(t, sB, "openloc_archive_project", map[string]any{"project_id": f.projectB.ID}, nil); isErr {
		t.Fatalf("tenant B archive_project: %s", text)
	}
	sA := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	isErr, text := callTool(t, sA, "openloc_update_project", map[string]any{"project_id": f.projectB.ID, "name": "Hijacked"}, nil)
	if !isErr || text == projectarchive.Message {
		t.Errorf("tenant A updating tenant B's archived project: isErr=%v %q, want not-found", isErr, text)
	}
	assertOpaqueNotFound(t, text)
	if p := storedProject(t, f, f.tenantB.ID, f.projectB.ID); p.Name != f.projectB.Name {
		t.Errorf("tenant B's project renamed to %q", p.Name)
	}
}

// An unassigned linguist gets the same not-found on an archived project as on
// any other job they hold no step of: the archive state is no oracle.
func TestIntegrationMCPArchiveCheckHidesFromUnassignedLinguist(t *testing.T) {
	f := newFixture(t)
	owner := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	translationID, _ := firstTranslation(t, owner, f.jobA.ID)
	if isErr, text := callTool(t, owner, "openloc_archive_project", map[string]any{"project_id": f.projectA.ID}, nil); isErr {
		t.Fatalf("archive_project: %s", text)
	}
	ling := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.linguistA.ID))
	calls := []struct {
		tool string
		args map[string]any
	}{
		{"openloc_save_draft", map[string]any{"translation_id": translationID, "text": "should not land"}},
		{"openloc_add_comment", map[string]any{"translation_id": translationID, "content": "should not land"}},
		{"openloc_run_qa", map[string]any{"job_id": f.jobA.ID}},
	}
	for _, c := range calls {
		isErr, text := callTool(t, ling, c.tool, c.args, nil)
		if !isErr || text == projectarchive.Message {
			t.Errorf("%s by an unassigned linguist: isErr=%v %q, want not-found", c.tool, isErr, text)
		}
		assertOpaqueNotFound(t, text)
	}

	// Once assigned, the same linguist is told the project is archived.
	testutil.SeedJobStep(t, f.q, f.projectA.SettingsProfileID, f.jobA.ID, &f.linguistA.ID)
	for _, c := range calls {
		if isErr, text := callTool(t, ling, c.tool, c.args, nil); !isErr || text != projectarchive.Message {
			t.Errorf("%s by an assigned linguist: isErr=%v %q, want %q", c.tool, isErr, text, projectarchive.Message)
		}
	}
}

// An archived project's steps leave both halves of the caller's task list:
// the active tasks and the upcoming ones.
func TestIntegrationMCPListMyTasksLeavesOutArchived(t *testing.T) {
	f := newFixture(t)
	testutil.SeedWorkflow(t, f.q, settingsProfile(t, f, f.tenantA.ID, f.projectA.ID), f.jobA.ID,
		testutil.WorkflowStepSpec{Name: "Translation", Assignee: &f.ownerA.ID, Status: "in_progress"},
		testutil.WorkflowStepSpec{Name: "Review", Assignee: &f.ownerA.ID},
	)
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	var before myTasks
	if isErr, text := callTool(t, s, "openloc_list_my_tasks", nil, &before); isErr {
		t.Fatalf("list_my_tasks: %s", text)
	}
	if len(before.Tasks) != 1 || len(before.Upcoming) != 1 {
		t.Fatalf("before archive: tasks %+v, upcoming %+v, want one of each", before.Tasks, before.Upcoming)
	}

	if isErr, text := callTool(t, s, "openloc_archive_project", map[string]any{"project_id": f.projectA.ID}, nil); isErr {
		t.Fatalf("archive_project: %s", text)
	}
	var after myTasks
	if isErr, text := callTool(t, s, "openloc_list_my_tasks", nil, &after); isErr {
		t.Fatalf("list_my_tasks: %s", text)
	}
	if len(after.Tasks) != 0 || len(after.Upcoming) != 0 {
		t.Errorf("after archive: tasks %+v, upcoming %+v, want none", after.Tasks, after.Upcoming)
	}
}

// The project list leaves an archived project out unless asked for
// status "archived", which lists it whatever its status and marks it.
func TestIntegrationMCPListProjectsArchived(t *testing.T) {
	f := newFixture(t)
	other := testutil.SeedProject(t, f.q, f.tenantA.ID, "Still Active", "en", []string{"de"})
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	if isErr, text := callTool(t, s, "openloc_archive_project", map[string]any{"project_id": f.projectA.ID}, nil); isErr {
		t.Fatalf("archive_project: %s", text)
	}

	list := func(args map[string]any) []archiveView {
		t.Helper()
		var out struct {
			Projects []archiveView `json:"projects"`
		}
		if isErr, text := callTool(t, s, "openloc_list_projects", args, &out); isErr {
			t.Fatalf("list_projects %v: %s", args, text)
		}
		return out.Projects
	}

	for _, args := range []map[string]any{nil, {"status": "in_progress"}} {
		got := list(args)
		if len(got) != 1 || got[0].ID != other.ID || got[0].Archived {
			t.Errorf("list_projects %v = %+v, want only %q, not archived", args, got, other.Name)
		}
	}
	got := list(map[string]any{"status": "archived"})
	if len(got) != 1 || got[0].ID != f.projectA.ID || !got[0].Archived || got[0].Status != "in_progress" {
		t.Errorf("list_projects archived = %+v, want only project %d, archived and in_progress", got, f.projectA.ID)
	}
}

// auditErrorCodes waits for at least n audit rows with an error code and
// returns the code by tool. The audit write is asynchronous.
func auditErrorCodes(t *testing.T, f *fixture, n int) map[string]string {
	t.Helper()
	codes := map[string]string{}
	for deadline := time.Now().Add(3 * time.Second); len(codes) < n && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		rows, err := f.q.ListMCPToolCalls(context.Background(), db.ListMCPToolCallsParams{TenantID: f.tenantA.ID, RowLimit: 100})
		if err != nil {
			t.Fatalf("list audit rows: %v", err)
		}
		for _, r := range rows {
			if r.ErrorCode != nil {
				codes[r.Tool] = *r.ErrorCode
			}
		}
	}
	return codes
}

func stepAssignee(t *testing.T, f *fixture, stepID int64) *int64 {
	t.Helper()
	var assignee *int64
	if err := f.pool.QueryRow(context.Background(),
		`SELECT assigned_to FROM job_step_assignments WHERE id = $1`, stepID).Scan(&assignee); err != nil {
		t.Fatalf("read step assignee: %v", err)
	}
	return assignee
}
