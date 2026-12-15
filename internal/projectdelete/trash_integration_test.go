package projectdelete_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/label"
	"openloc/internal/pipeline"
	"openloc/internal/project"
	"openloc/internal/projectdelete"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// trashRow is one row of GET /api/projects/trash.
type trashRow struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Status     string    `json:"status"`
	DeletedAt  time.Time `json:"deleted_at"`
	PurgeAfter time.Time `json:"purge_after"`
}

func listTrash(t *testing.T, router http.Handler, userID, tenantID int64, query string) []trashRow {
	t.Helper()
	resp := testutil.DoRequest(t, router, "GET", "/api/projects/trash"+query, nil, userID, tenantID)
	testutil.AssertStatus(t, resp, http.StatusOK)
	var out struct {
		Data []trashRow `json:"data"`
	}
	testutil.DecodeJSON(t, resp, &out)
	return out.Data
}

func trashIDs(rows []trashRow) []int64 {
	ids := []int64{}
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return ids
}

// trashEvents lists the project's trash and restore events, oldest first.
func trashEvents(t *testing.T, pool *pgxpool.Pool, projectID int64) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT event_type || ':' || coalesce(details->>'status', '') FROM project_events
		WHERE project_id = $1 AND event_type IN ('project.trashed', 'project.restored') ORDER BY id`, projectID)
	if err != nil {
		t.Fatalf("read events of project %d: %v", projectID, err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// expireTrash moves the project's time in Trash into the past.
func expireTrash(t *testing.T, pool *pgxpool.Pool, projectID int64) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`UPDATE projects SET purge_after = now() - interval '1 second' WHERE id = $1 AND purge_after IS NOT NULL`, projectID); err != nil {
		t.Fatalf("expire trash of project %d: %v", projectID, err)
	}
}

// Deleting a published project puts it in Trash for 30 days: hidden from
// every read, nothing purged and no purge queued. Restoring it gives back the
// project with everything it had, in the status it had.
func TestIntegrationProjectTrash_DeleteThenRestore(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	rec := &taskRecorder{}
	router := apptest.NewTestRouterWithEnqueuer(pool, rec)
	userID, tenantID := testutil.RegisterUser(t, q, "trash")
	s := seedProject(t, pool, q, tenantID, "Trashed", 10, "de", "fr")
	if _, err := pool.Exec(context.Background(), `UPDATE projects SET status = 'in_progress' WHERE id = $1`, s.project.ID); err != nil {
		t.Fatal(err)
	}
	before := projectRows(t, pool, s)
	path := fmt.Sprintf("/api/projects/%d", s.project.ID)

	resp := testutil.DoRequest(t, router, "DELETE", path, nil, userID, tenantID)
	testutil.AssertStatus(t, resp, http.StatusNoContent)
	if got := projectRows(t, pool, s); got != before {
		t.Errorf("rows after delete = %d, want %d: Trash keeps everything", got, before)
	}
	if p := rec.purges(t); len(p) != 0 {
		t.Errorf("queued purges = %v, want none for a project in Trash", p)
	}
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "GET", path, nil, userID, tenantID), http.StatusNotFound)

	rows := listTrash(t, router, userID, tenantID, "")
	if len(rows) != 1 || rows[0].ID != s.project.ID || rows[0].Name != "Trashed" || rows[0].Status != "in_progress" {
		t.Fatalf("trash = %+v, want project %d in_progress", rows, s.project.ID)
	}
	if kept := rows[0].PurgeAfter.Sub(rows[0].DeletedAt); kept != project.TrashDays*24*time.Hour {
		t.Errorf("time in Trash = %v, want %d days", kept, project.TrashDays)
	}
	if got := listTrash(t, router, userID, tenantID, "?q=trash"); len(got) != 1 {
		t.Errorf("trash search by name = %v, want the project", trashIDs(got))
	}
	if got := listTrash(t, router, userID, tenantID, "?q=nothing"); len(got) != 0 {
		t.Errorf("trash search for another name = %v, want none", trashIDs(got))
	}

	resp = testutil.DoRequest(t, router, "POST", path+"/restore", nil, userID, tenantID)
	testutil.AssertStatus(t, resp, http.StatusOK)
	var restored struct {
		Data struct {
			ID     int64  `json:"id"`
			Status string `json:"status"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, resp, &restored)
	if restored.Data.ID != s.project.ID || restored.Data.Status != "in_progress" {
		t.Errorf("restored = %+v, want project %d in_progress", restored.Data, s.project.ID)
	}
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "GET", path, nil, userID, tenantID), http.StatusOK)
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "GET", fmt.Sprintf("/api/jobs/%d", s.jobs[1].ID), nil, userID, tenantID), http.StatusOK)
	if got := projectRows(t, pool, s); got != before {
		t.Errorf("rows after restore = %d, want %d", got, before)
	}
	if got := listTrash(t, router, userID, tenantID, ""); len(got) != 0 {
		t.Errorf("trash after restore = %v, want empty", trashIDs(got))
	}
	if got, want := trashEvents(t, pool, s.project.ID), []string{"project.trashed:in_progress", "project.restored:in_progress"}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("events = %v, want %v", got, want)
	}
	// Restoring twice finds nothing in Trash.
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "POST", path+"/restore", nil, userID, tenantID), http.StatusNotFound)
}

// A project in Trash is purged only once its time there is over, and from
// then on it can no longer be restored.
func TestIntegrationProjectTrash_PurgedOnlyAfterItsTime(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouterWithEnqueuer(pool, &taskRecorder{})
	userID, tenantID := testutil.RegisterUser(t, q, "expiry")
	s := seedProject(t, pool, q, tenantID, "Expiring", 5, "de")
	before := projectRows(t, pool, s)
	path := fmt.Sprintf("/api/projects/%d", s.project.ID)
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "DELETE", path, nil, userID, tenantID), http.StatusNoContent)

	store := file.NewMemoryStore()
	prefix := fmt.Sprintf("projects/%d/", s.project.ID)
	putBlob(t, store, prefix+"source.txt")
	rec := &taskRecorder{}
	purger := projectdelete.New(pool, rec).WithStore(store)
	if err := purger.HandleSweep(ctx, projectdelete.NewSweepTask()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if p := rec.purges(t); len(p) != 0 {
		t.Errorf("sweep queued %v for a project still in Trash", p)
	}
	// A purge task that reaches it anyway leaves it alone.
	if err := purger.Purge(ctx, tenantID, s.project.ID); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if got := projectRows(t, pool, s); got != before {
		t.Fatalf("rows after an early purge = %d, want %d", got, before)
	}
	if got := storedKeys(t, store, prefix); len(got) != 1 {
		t.Fatalf("stored files after an early purge = %v, want the project's file kept", got)
	}

	expireTrash(t, pool, s.project.ID)
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "POST", path+"/restore", nil, userID, tenantID), http.StatusNotFound)
	if got := listTrash(t, router, userID, tenantID, ""); len(got) != 0 {
		t.Errorf("trash lists %v past its time", trashIDs(got))
	}
	if err := purger.HandleSweep(ctx, projectdelete.NewSweepTask()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if p := rec.purges(t); len(p) != 1 || p[0]["project_id"] != s.project.ID {
		t.Fatalf("sweep queued %v, want the expired project %d", p, s.project.ID)
	}
	if err := purger.Purge(ctx, tenantID, s.project.ID); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if got := projectRows(t, pool, s); got != 0 {
		t.Errorf("rows after the purge = %d, want 0", got)
	}
	if got := storedKeys(t, store, prefix); len(got) != 0 {
		t.Errorf("stored files after the purge = %v, want none", got)
	}
}

// A deleted draft skips Trash: it is purged at once and cannot be restored.
func TestIntegrationProjectTrash_DraftSkipsTrash(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	rec := &taskRecorder{}
	router := apptest.NewTestRouterWithEnqueuer(pool, rec)
	userID, tenantID := testutil.RegisterUser(t, q, "drafttrash")
	s := seedProject(t, pool, q, tenantID, "Draft", 1, "de")
	testutil.MakeDraft(t, pool, s.project.ID)
	path := fmt.Sprintf("/api/projects/%d", s.project.ID)

	testutil.AssertStatus(t, testutil.DoRequest(t, router, "DELETE", path, nil, userID, tenantID), http.StatusNoContent)
	if p := rec.purges(t); len(p) != 1 {
		t.Errorf("queued purges = %v, want one for the draft", p)
	}
	if got := listTrash(t, router, userID, tenantID, ""); len(got) != 0 {
		t.Errorf("trash = %v, want no draft", trashIDs(got))
	}
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "POST", path+"/restore", nil, userID, tenantID), http.StatusNotFound)
	if got := trashEvents(t, pool, s.project.ID); len(got) != 0 {
		t.Errorf("events = %v, want none for a draft", got)
	}
}

// Only owners and admins see Trash and restore from it; a project manager
// still deletes only drafts.
func TestIntegrationProjectTrash_OwnerAndAdminOnly(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithEnqueuer(pool, &taskRecorder{})
	tenant := testutil.SeedTenant(t, q, "Roles Corp")
	admin := testutil.SeedUserWithRole(t, q, tenant.ID, "admin@roles.test", "pass", "admin")
	pm := testutil.SeedUserWithRole(t, q, tenant.ID, "pm@roles.test", "pass", "project_manager")
	ling := testutil.SeedUserWithRole(t, q, tenant.ID, "ling@roles.test", "pass", "linguist")
	s := seedProject(t, pool, q, tenant.ID, "Guarded", 1, "de")
	path := fmt.Sprintf("/api/projects/%d", s.project.ID)

	testutil.AssertStatus(t, testutil.DoRequest(t, router, "DELETE", path, nil, pm.ID, tenant.ID), http.StatusForbidden)
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "DELETE", path, nil, admin.ID, tenant.ID), http.StatusNoContent)

	for _, u := range []struct {
		name string
		id   int64
	}{{"project manager", pm.ID}, {"linguist", ling.ID}} {
		if resp := testutil.DoRequest(t, router, "GET", "/api/projects/trash", nil, u.id, tenant.ID); resp.Code != http.StatusForbidden {
			t.Errorf("%s lists trash: %d, want 403", u.name, resp.Code)
		}
		if resp := testutil.DoRequest(t, router, "POST", path+"/restore", nil, u.id, tenant.ID); resp.Code != http.StatusForbidden {
			t.Errorf("%s restores: %d, want 403", u.name, resp.Code)
		}
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM projects WHERE id = $1 AND deleted_at IS NOT NULL`, s.project.ID); n != 1 {
		t.Fatalf("a refused restore brought the project back")
	}
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "POST", path+"/restore", nil, admin.ID, tenant.ID), http.StatusOK)
}

// Another organization neither sees a project in Trash nor restores it.
func TestIntegrationProjectTrash_TenantIsolation(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithEnqueuer(pool, &taskRecorder{})
	userA, tenantA := testutil.RegisterUser(t, q, "trashowner")
	userB, tenantB := testutil.RegisterUser(t, q, "trashintruder")
	s := seedProject(t, pool, q, tenantA, "Private", 1, "de")
	path := fmt.Sprintf("/api/projects/%d", s.project.ID)
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "DELETE", path, nil, userA, tenantA), http.StatusNoContent)

	if got := listTrash(t, router, userB, tenantB, ""); len(got) != 0 {
		t.Errorf("another tenant's trash = %v, want empty", trashIDs(got))
	}
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "POST", path+"/restore", nil, userB, tenantB), http.StatusNotFound)
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM projects WHERE id = $1 AND deleted_at IS NOT NULL`, s.project.ID); n != 1 {
		t.Errorf("another tenant restored the project")
	}
	if got := listTrash(t, router, userA, tenantA, ""); len(got) != 1 {
		t.Errorf("owner's trash = %v, want the project", trashIDs(got))
	}
}

// The Trash list pages by cursor, newest first, without losing a row between
// pages.
func TestIntegrationProjectTrash_ListPages(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithEnqueuer(pool, &taskRecorder{})
	userID, tenantID := testutil.RegisterUser(t, q, "trashpages")
	var ids []int64
	for _, name := range []string{"First", "Second", "Third"} {
		s := seedProject(t, pool, q, tenantID, name, 1, "de")
		testutil.AssertStatus(t, testutil.DoRequest(t, router, "DELETE", fmt.Sprintf("/api/projects/%d", s.project.ID), nil, userID, tenantID), http.StatusNoContent)
		ids = append(ids, s.project.ID)
	}

	page := func(query string) (rows []trashRow, cursor int64, hasMore bool) {
		t.Helper()
		resp := testutil.DoRequest(t, router, "GET", "/api/projects/trash"+query, nil, userID, tenantID)
		testutil.AssertStatus(t, resp, http.StatusOK)
		var out struct {
			Data    []trashRow `json:"data"`
			Cursor  int64      `json:"cursor"`
			HasMore bool       `json:"has_more"`
		}
		testutil.DecodeJSON(t, resp, &out)
		return out.Data, out.Cursor, out.HasMore
	}
	first, cursor, more := page("?limit=2")
	if got, want := fmt.Sprint(trashIDs(first)), fmt.Sprint([]int64{ids[2], ids[1]}); got != want || !more {
		t.Fatalf("first page = %s (has_more %v), want %s with more", got, more, want)
	}
	second, _, more := page(fmt.Sprintf("?limit=2&cursor=%d", cursor))
	if got, want := fmt.Sprint(trashIDs(second)), fmt.Sprint([]int64{ids[0]}); got != want || more {
		t.Errorf("second page = %s (has_more %v), want %s and no more", got, more, want)
	}
}

// Automation on a project stops when it goes to Trash: a run in progress gets
// the stop flag, a queued one is stopped at once. After a restore a new run
// can be claimed.
func TestIntegrationProjectTrash_StopsAutomation(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouterWithEnqueuer(pool, &taskRecorder{})
	userID, tenantID := testutil.RegisterUser(t, q, "trashruns")
	s := seedProject(t, pool, q, tenantID, "Running", 1, "de", "fr")
	running, queued := s.jobs[0].ID, s.jobs[1].ID
	for id, status := range map[int64]string{running: "in_progress", queued: "queued"} {
		if _, err := pool.Exec(ctx, `UPDATE jobs SET status = $2, current_step = 'mt', updated_at = now() WHERE id = $1`, id, status); err != nil {
			t.Fatal(err)
		}
	}
	// A run whose pod died: in progress, untouched for an hour.
	deadFile := testutil.SeedFile(t, q, s.project.ID, "dead.txt", db.FileFormatTxt)
	dead := testutil.SeedJob(t, q, deadFile.ID, "de").ID
	if _, err := pool.Exec(ctx, `UPDATE jobs SET status = 'in_progress', current_step = 'Queued for AI step', updated_at = now() - interval '1 hour' WHERE id = $1`, dead); err != nil {
		t.Fatal(err)
	}
	other := seedProject(t, pool, q, tenantID, "Other", 1, "de")
	if _, err := pool.Exec(ctx, `UPDATE jobs SET status = 'in_progress', current_step = 'mt' WHERE id = $1`, other.jobs[0].ID); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/projects/%d", s.project.ID)

	// Another organization's id stops nothing.
	_, otherTenant := testutil.RegisterUser(t, q, "trashruns-other")
	if err := q.StopProjectJobsForTrash(ctx, db.StopProjectJobsForTrashParams{TenantID: otherTenant, ProjectID: s.project.ID, AiLabel: "x", MtLabel: "x"}); err != nil {
		t.Fatal(err)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM jobs WHERE id = ANY($1) AND stop_requested_at IS NOT NULL`, []int64{running, queued}); n != 0 {
		t.Fatalf("another tenant's call flagged %d jobs", n)
	}

	testutil.AssertStatus(t, testutil.DoRequest(t, router, "DELETE", path, nil, userID, tenantID), http.StatusNoContent)

	state := func(jobID int64) string {
		t.Helper()
		var status string
		var stop bool
		if err := pool.QueryRow(ctx, `SELECT status, stop_requested_at IS NOT NULL FROM jobs WHERE id = $1`, jobID).Scan(&status, &stop); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%s stop=%v", status, stop)
	}
	if got := state(running); got != "in_progress stop=true" {
		t.Errorf("running job after trash = %s, want the stop flag", got)
	}
	if got := state(queued); got != "stopped stop=true" {
		t.Errorf("queued job after trash = %s, want stopped", got)
	}
	step := func(jobID int64) string {
		t.Helper()
		var s string
		if err := pool.QueryRow(ctx, `SELECT current_step FROM jobs WHERE id = $1`, jobID).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if got, want := step(queued), pipeline.StoppedStepLabel("", pipeline.RunState{}); got != want {
		t.Errorf("queued job's step after trash = %q, want %q", got, want)
	}
	// Nothing would take the flag of a dead run, so it is closed out at once.
	if got := state(dead); got != "stopped stop=false" {
		t.Errorf("dead run after trash = %s, want stopped without the flag", got)
	}
	if got, want := step(dead), pipeline.StoppedStepLabel(pipeline.PhaseQEAPE, pipeline.RunState{}); got != want {
		t.Errorf("dead AI run's step after trash = %q, want %q", got, want)
	}
	if got := state(other.jobs[0].ID); got != "in_progress stop=false" {
		t.Errorf("another project's job = %s, want untouched", got)
	}

	testutil.AssertStatus(t, testutil.DoRequest(t, router, "POST", path+"/restore", nil, userID, tenantID), http.StatusOK)
	for _, id := range []int64{queued, dead} {
		if _, err := q.ClaimJobPipeline(ctx, db.ClaimJobPipelineParams{ID: id, TenantID: tenantID, CurrentStep: "mt"}); err != nil {
			t.Fatalf("claim a new run of job %d after restore: %v", id, err)
		}
	}
	if got := state(queued); got != "in_progress stop=false" {
		t.Errorf("claimed job = %s, want a fresh run", got)
	}
}

// A label one of whose values a project in Trash carries stays in use: its
// delete is refused until the project is restored or due for its purge.
func TestIntegrationProjectTrash_KeepsLabelsInUse(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouterWithEnqueuer(pool, &taskRecorder{})
	userID, tenantID := testutil.RegisterUser(t, q, "trashlabels")
	s := seedProject(t, pool, q, tenantID, "Labelled", 1, "de")
	l, err := label.Create(ctx, pool, tenantID, "Region", []string{"EMEA"})
	if err != nil {
		t.Fatal(err)
	}
	if err := label.ReplaceProjectPicks(ctx, q, tenantID, s.project.ID, []int64{l.Values[0].ID}); err != nil {
		t.Fatal(err)
	}
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "DELETE", fmt.Sprintf("/api/projects/%d", s.project.ID), nil, userID, tenantID), http.StatusNoContent)

	// The value's use counts keep the project in Trash, as the label's do.
	valueUse := func() (listed, forDelete int64) {
		t.Helper()
		rows, err := q.ListLabelValueUsage(ctx, tenantID)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.LabelValueID == l.Values[0].ID {
				listed = r.ProjectCount
			}
		}
		if _, forDelete, err = label.ValueForDelete(ctx, q, tenantID, l.Values[0].ID); err != nil {
			t.Fatal(err)
		}
		return listed, forDelete
	}
	if listed, forDelete := valueUse(); listed != 1 || forDelete != 1 {
		t.Errorf("value use while in Trash = %d listed, %d before delete; want 1 and 1", listed, forDelete)
	}

	if err := label.Delete(ctx, q, tenantID, l.ID); err == nil {
		t.Fatal("deleted a label a project in Trash uses")
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM label_definitions WHERE id = $1 AND deleted_at IS NULL`, l.ID); n != 1 {
		t.Fatal("the label is gone while its project is in Trash")
	}
	expireTrash(t, pool, s.project.ID)
	if listed, forDelete := valueUse(); listed != 0 || forDelete != 0 {
		t.Errorf("value use once due for its purge = %d listed, %d before delete; want 0 and 0", listed, forDelete)
	}
	if err := label.Delete(ctx, q, tenantID, l.ID); err != nil {
		t.Fatalf("delete once the project is due for its purge: %v", err)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM label_definitions WHERE id = $1 AND deleted_at IS NULL`, l.ID); n != 0 {
		t.Error("the label was not deleted")
	}
}

// Delete forever purges a project in Trash at once: it can no longer be
// restored, and what it used is free to delete. Owners and admins only, and
// only a project of their own organization that is in Trash.
func TestIntegrationProjectTrash_DeleteForever(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	rec := &taskRecorder{}
	router := apptest.NewTestRouterWithEnqueuer(pool, rec)
	tenant := testutil.SeedTenant(t, q, "Forever Corp")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@forever.test", "pass", "owner")
	pm := testutil.SeedUserWithRole(t, q, tenant.ID, "pm@forever.test", "pass", "project_manager")
	otherUser, otherTenant := testutil.RegisterUser(t, q, "forever-other")
	s := seedProject(t, pool, q, tenant.ID, "Gone", 1, "de")
	live := seedProject(t, pool, q, tenant.ID, "Live", 1, "de")
	tm := testutil.SeedTM(t, q, tenant.ID, "Forever TM")
	if _, err := pool.Exec(ctx, `INSERT INTO settings_tm_assignments (settings_profile_id, tm_id, mode, priority, penalty_pct)
		VALUES ($1, $2, 'read', 1, 0)`, s.project.SettingsProfileID, tm.ID); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/api/projects/%d", s.project.ID)
	forever := fmt.Sprintf("/api/projects/trash/%d", s.project.ID)
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "DELETE", path, nil, owner.ID, tenant.ID), http.StatusNoContent)

	testutil.AssertStatus(t, testutil.DoRequest(t, router, "DELETE", forever, nil, pm.ID, tenant.ID), http.StatusForbidden)
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "DELETE", forever, nil, otherUser, otherTenant), http.StatusNotFound)
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "DELETE", fmt.Sprintf("/api/projects/trash/%d", live.project.ID), nil, owner.ID, tenant.ID), http.StatusNotFound)
	if p := rec.purges(t); len(p) != 0 {
		t.Fatalf("purges queued by refused calls: %v", p)
	}
	if n, err := q.CountTMReferences(ctx, tm.ID); err != nil || n != 1 {
		t.Fatalf("TM uses while in Trash = %d (err %v), want 1", n, err)
	}

	testutil.AssertStatus(t, testutil.DoRequest(t, router, "DELETE", forever, nil, owner.ID, tenant.ID), http.StatusNoContent)
	if p := rec.purges(t); len(p) != 1 || p[0]["project_id"] != s.project.ID || p[0]["tenant_id"] != tenant.ID {
		t.Fatalf("queued purges = %v, want one for project %d", p, s.project.ID)
	}
	if got := listTrash(t, router, owner.ID, tenant.ID, ""); len(got) != 0 {
		t.Errorf("trash after delete forever = %v, want empty", trashIDs(got))
	}
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "POST", path+"/restore", nil, owner.ID, tenant.ID), http.StatusNotFound)
	testutil.AssertStatus(t, testutil.DoRequest(t, router, "DELETE", forever, nil, owner.ID, tenant.ID), http.StatusNotFound)
	// What it used is free at once, before the purge has run.
	if n, err := q.CountTMReferences(ctx, tm.ID); err != nil || n != 0 {
		t.Errorf("TM uses after delete forever = %d (err %v), want 0", n, err)
	}
	if err := projectdelete.New(pool, nil).Purge(ctx, tenant.ID, s.project.ID); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if got := projectRows(t, pool, s); got != 0 {
		t.Errorf("rows after the purge = %d, want 0", got)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM projects WHERE id = $1 AND deleted_at IS NULL`, live.project.ID); n != 1 {
		t.Error("the live project was touched")
	}
}
