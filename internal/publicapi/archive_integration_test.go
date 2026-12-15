package publicapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/projectarchive"
	"openloc/internal/publicapi"
	"openloc/internal/testutil"
)

// listedProjects returns the projects one list call answers, by id.
func listedProjects(t *testing.T, f *fixture, query, key string) map[int64]publicapi.Project {
	t.Helper()
	rec := f.client.do(http.MethodGet, "/api/v1/projects?limit=100"+query, nil, key)
	wantStatus(t, rec, http.StatusOK)
	out := map[int64]publicapi.Project{}
	for _, p := range testutil.DecodeData[[]publicapi.Project](t, rec) {
		out[p.ID] = p
	}
	return out
}

func stepAssignee(t *testing.T, pool *pgxpool.Pool, stepID int64) *int64 {
	t.Helper()
	var assignee *int64
	if err := pool.QueryRow(context.Background(),
		`SELECT assigned_to FROM job_step_assignments WHERE id = $1`, stepID).Scan(&assignee); err != nil {
		t.Fatalf("read step assignee: %v", err)
	}
	return assignee
}

// v1 archive and unarchive: a manager's key archives with the status kept,
// a key below manager is refused, the list leaves the project out unless
// asked for status=archived, every write under the project, its files and
// its jobs answers 409 project_archived and changes nothing, reads stay
// open, and after unarchiving the same writes go through.
func TestIntegrationV1_ArchiveProject(t *testing.T) {
	pool, q, router, cleanup := newRouterWithPool(t)
	defer cleanup()
	f := newFixture(t, q, router, "Archive")
	ctx := context.Background()
	pm, owner, linguist := f.key(t, "project_manager"), f.key(t, "owner"), f.key(t, "linguist")
	projectPath := f.path("/projects/{projectID}")
	for _, query := range []string{"", "&status=in_progress"} {
		if _, ok := listedProjects(t, f, query, pm)[f.project.ID]; !ok {
			t.Fatalf("list %q leaves out the live project", query)
		}
	}

	for _, role := range []string{"linguist", "customer"} {
		rec := f.client.do(http.MethodPost, projectPath+"/archive", nil, f.key(t, role))
		wantStatus(t, rec, http.StatusForbidden)
	}
	if p := storedProject(t, q, f); p.ArchivedAt.Valid {
		t.Fatal("a key below manager archived the project")
	}

	rec := f.client.do(http.MethodPost, projectPath+"/archive", nil, pm)
	wantStatus(t, rec, http.StatusOK)
	got := testutil.DecodeData[publicapi.Project](t, rec)
	if got.ID != f.project.ID || got.ArchivedAt == nil || got.Status != "in_progress" {
		t.Fatalf("archive answered %+v, want the project with archived_at set and status in_progress", got)
	}
	if p := storedProject(t, q, f); !p.ArchivedAt.Valid || p.Status != db.ProjectStatusInProgress {
		t.Fatalf("stored project: archived_at valid=%v status=%s", p.ArchivedAt.Valid, p.Status)
	}

	// The list.
	if _, ok := listedProjects(t, f, "", pm)[f.project.ID]; ok {
		t.Error("the default list shows the archived project")
	}
	if _, ok := listedProjects(t, f, "&status=in_progress", pm)[f.project.ID]; ok {
		t.Error("status=in_progress shows the archived project")
	}
	if p, ok := listedProjects(t, f, "&status=archived", pm)[f.project.ID]; !ok || p.ArchivedAt == nil || p.Status != "in_progress" {
		t.Errorf("status=archived: listed=%v %+v, want the project with archived_at set and status in_progress", ok, p)
	}

	// Writes are refused.
	labelsBefore := projectLabelCount(t, f, pm)
	draftPath := f.path("/jobs/{jobID}/segments/{translationID}/draft")
	for _, w := range []struct {
		what string
		rec  *httptest.ResponseRecorder
	}{
		{"PATCH project", f.client.do(http.MethodPatch, projectPath, map[string]any{"name": "Renamed while archived"}, pm)},
		{"PUT labels", f.client.do(http.MethodPut, projectPath+"/labels", map[string]any{"value_ids": []int64{f.ids["valueID"]}}, pm)},
		{"POST files", f.client.upload(projectPath+"/files", "added.txt", "Added.\n", pm)},
		{"DELETE project file", f.client.do(http.MethodDelete, f.path("/projects/{projectID}/files/{fileID}"), nil, owner)},
		{"POST file save-to-tm", f.client.do(http.MethodPost, f.path("/files/{fileID}/save-to-tm"), map[string]any{}, pm)},
		{"POST job assign", f.client.do(http.MethodPost, f.path("/jobs/{jobID}/assign"), map[string]any{"user_id": f.users["project_manager"].ID}, pm)},
		{"PUT segment draft", f.client.do(http.MethodPut, draftPath, map[string]any{"text": "Hallo while archived."}, linguist)},
	} {
		if code := errorCode(t, w.rec); w.rec.Code != http.StatusConflict || code != projectarchive.Code {
			t.Errorf("%s on an archived project: %d %q, want 409 %q", w.what, w.rec.Code, code, projectarchive.Code)
		}
	}

	if p := storedProject(t, q, f); p.Name != f.project.Name {
		t.Errorf("project name = %q after a refused PATCH", p.Name)
	}
	if n := projectLabelCount(t, f, pm); n != labelsBefore {
		t.Errorf("project labels = %d after a refused PUT, want %d", n, labelsBefore)
	}
	files, err := q.ListFilesByProject(ctx, f.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].ID != f.file.ID {
		t.Errorf("project files after a refused upload and delete = %d, want only the fixture's", len(files))
	}
	if a := stepAssignee(t, pool, f.ids["stepID"]); a == nil || *a != f.users["linguist"].ID {
		t.Errorf("step assignee = %v after a refused assign, want the linguist", a)
	}
	tr, err := q.GetTranslation(ctx, f.ids["translationID"])
	if err != nil {
		t.Fatal(err)
	}
	if tr.ActiveText != nil {
		t.Errorf("translation text = %q after a refused draft", *tr.ActiveText)
	}

	// Reads stay open.
	for _, path := range []string{
		projectPath, f.path("/projects/{projectID}/files/{fileID}"), f.path("/files/{fileID}/source"),
		f.path("/jobs/{jobID}"), f.path("/jobs/{jobID}/segments"),
	} {
		wantStatus(t, f.client.do(http.MethodGet, path, nil, owner), http.StatusOK)
	}
	rec = f.client.do(http.MethodGet, projectPath, nil, pm)
	if p := testutil.DecodeData[publicapi.Project](t, rec); p.ArchivedAt == nil {
		t.Error("GET project of an archived project has no archived_at")
	}

	// Unarchive.
	wantStatus(t, f.client.do(http.MethodPost, projectPath+"/unarchive", nil, linguist), http.StatusForbidden)
	rec = f.client.do(http.MethodPost, projectPath+"/unarchive", nil, pm)
	wantStatus(t, rec, http.StatusOK)
	if got := testutil.DecodeData[publicapi.Project](t, rec); got.ArchivedAt != nil || got.Status != "in_progress" {
		t.Fatalf("unarchive answered %+v, want archived_at null and status in_progress", got)
	}
	if p := storedProject(t, q, f); p.ArchivedAt.Valid {
		t.Fatal("the project is still archived after unarchive")
	}
	if _, ok := listedProjects(t, f, "", pm)[f.project.ID]; !ok {
		t.Error("the default list leaves out the unarchived project")
	}

	rec = f.client.do(http.MethodPatch, projectPath, map[string]any{"name": "Renamed after unarchive"}, pm)
	wantStatus(t, rec, http.StatusOK)
	if p := storedProject(t, q, f); p.Name != "Renamed after unarchive" {
		t.Errorf("project name = %q after unarchive and PATCH", p.Name)
	}
	wantStatus(t, f.client.do(http.MethodPut, projectPath+"/labels", map[string]any{"value_ids": []int64{f.ids["valueID"]}}, pm), http.StatusOK)
	if n := projectLabelCount(t, f, pm); n != labelsBefore+1 {
		t.Errorf("project labels = %d after unarchive and PUT, want %d", n, labelsBefore+1)
	}
	wantStatus(t, f.client.do(http.MethodPut, draftPath, map[string]any{"text": "Hallo Welt."}, linguist), http.StatusOK)
	wantStatus(t, f.client.do(http.MethodPost, f.path("/jobs/{jobID}/assign"), map[string]any{"user_id": f.users["project_manager"].ID}, pm), http.StatusOK)
	if a := stepAssignee(t, pool, f.ids["stepID"]); a == nil || *a != f.users["project_manager"].ID {
		t.Errorf("step assignee = %v after unarchive and assign, want the project manager", a)
	}
}

// An archived project can still be deleted, and a draft can't be archived.
func TestIntegrationV1_ArchiveDeleteAndDraft(t *testing.T) {
	pool, q, router, cleanup := newRouterWithPool(t)
	defer cleanup()
	f := newFixture(t, q, router, "ArchiveDelete")
	owner := f.key(t, "owner")
	projectPath := f.path("/projects/{projectID}")

	wantStatus(t, f.client.do(http.MethodPost, projectPath+"/archive", nil, owner), http.StatusOK)
	wantStatus(t, f.client.do(http.MethodDelete, projectPath, nil, owner), http.StatusNoContent)
	if _, err := q.GetProject(context.Background(), db.GetProjectParams{ID: f.project.ID, TenantID: f.tenant.ID}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("read of the deleted archived project: %v, want no rows", err)
	}

	draft := testutil.SeedProject(t, q, f.tenant.ID, "Draft to archive", "en", []string{"de"})
	if _, err := pool.Exec(context.Background(), `UPDATE projects SET status = 'draft' WHERE id = $1`, draft.ID); err != nil {
		t.Fatal(err)
	}
	rec := f.client.do(http.MethodPost, fmt.Sprintf("/api/v1/projects/%d/archive", draft.ID), nil, owner)
	wantStatus(t, rec, http.StatusConflict)
	if p, err := q.GetProject(context.Background(), db.GetProjectParams{ID: draft.ID, TenantID: f.tenant.ID}); err != nil || p.ArchivedAt.Valid {
		t.Errorf("draft after a refused archive: archived=%v err=%v", p.ArchivedAt.Valid, err)
	}
}

func storedProject(t *testing.T, q db.Querier, f *fixture) db.Project {
	t.Helper()
	p, err := q.GetProject(context.Background(), db.GetProjectParams{ID: f.project.ID, TenantID: f.tenant.ID})
	if err != nil {
		t.Fatalf("read project: %v", err)
	}
	return p
}

func projectLabelCount(t *testing.T, f *fixture, key string) int {
	t.Helper()
	rec := f.client.do(http.MethodGet, f.path("/projects/{projectID}/labels"), nil, key)
	wantStatus(t, rec, http.StatusOK)
	return len(testutil.DecodeData[[]json.RawMessage](t, rec))
}
