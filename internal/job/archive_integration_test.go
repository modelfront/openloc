package job_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/project"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// An archived project's open tasks leave the Tasks page, for the owner's
// view of everyone's tasks and for the assignee's own list; the tasks of a
// project that is not archived stay.
func TestIntegrationTasks_ArchivedProjectLeavesTheList(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	tenant := testutil.SeedTenant(t, q, "ArchiveTasksCorp")
	owner := testutil.SeedUser(t, q, tenant.ID, "owner@test.com", "pass")
	ling := testutil.SeedUserWithRole(t, q, tenant.ID, "ling@test.com", "pass", "linguist")

	live := testutil.SeedProject(t, q, tenant.ID, "Live", "en", []string{"de"})
	liveFile := testutil.SeedFile(t, q, live.ID, "live.txt", db.FileFormatTxt)
	liveTask := seedTask(t, pool, q, live.SettingsProfileID, liveFile.ID, "de", ling.ID, "Translation", nil)

	archived := testutil.SeedProject(t, q, tenant.ID, "Archived", "en", []string{"de"})
	archivedFile := testutil.SeedFile(t, q, archived.ID, "archived.txt", db.FileFormatTxt)
	archivedTask := seedTask(t, pool, q, archived.SettingsProfileID, archivedFile.ID, "de", ling.ID, "Translation", nil)

	// Both tasks are listed before the archive, so the filter is what removes one.
	if got := getTasks(t, router, owner.ID, tenant.ID, "owner", url.Values{}).jobIDs(); !slices.Contains(got, archivedTask) || !slices.Contains(got, liveTask) {
		t.Fatalf("owner before the archive: got %v, want both %d and %d", got, liveTask, archivedTask)
	}

	testutil.SetProjectArchived(t, pool, archived.ID, true)

	for _, as := range []struct {
		name   string
		userID int64
		role   string
	}{{"owner", owner.ID, "owner"}, {"linguist", ling.ID, "linguist"}} {
		if got := getTasks(t, router, as.userID, tenant.ID, as.role, url.Values{}).jobIDs(); !slices.Equal(got, []int64{liveTask}) {
			t.Errorf("%s: got %v, want only the live project's task %d", as.name, got, liveTask)
		}
	}
}

// The Tasks page's Step filter offers only the steps of tasks it lists: an
// archived project's step names leave it with its tasks.
func TestIntegrationTaskSteps_ArchivedProjectLeavesTheStepFilter(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	tenant := testutil.SeedTenant(t, q, "ArchiveStepsCorp")
	owner := testutil.SeedUser(t, q, tenant.ID, "owner@test.com", "pass")
	ling := testutil.SeedUserWithRole(t, q, tenant.ID, "ling@test.com", "pass", "linguist")

	live := testutil.SeedProject(t, q, tenant.ID, "Live", "en", []string{"de"})
	liveFile := testutil.SeedFile(t, q, live.ID, "live.txt", db.FileFormatTxt)
	seedTask(t, pool, q, live.SettingsProfileID, liveFile.ID, "de", ling.ID, "Translation", nil)

	archived := testutil.SeedProject(t, q, tenant.ID, "Archived", "en", []string{"de"})
	archivedFile := testutil.SeedFile(t, q, archived.ID, "archived.txt", db.FileFormatTxt)
	seedTask(t, pool, q, archived.SettingsProfileID, archivedFile.ID, "de", ling.ID, "Proofread", nil)

	if got, want := getTaskSteps(t, router, owner.ID, tenant.ID, "owner"), []string{"Proofread", "Translation"}; !slices.Equal(got, want) {
		t.Fatalf("owner steps before the archive = %v, want %v", got, want)
	}

	testutil.SetProjectArchived(t, pool, archived.ID, true)

	if got, want := getTaskSteps(t, router, owner.ID, tenant.ID, "owner"), []string{"Translation"}; !slices.Equal(got, want) {
		t.Errorf("owner steps = %v, want %v", got, want)
	}
	if got, want := getTaskSteps(t, router, ling.ID, tenant.ID, "linguist"), []string{"Translation"}; !slices.Equal(got, want) {
		t.Errorf("linguist steps = %v, want %v", got, want)
	}
}

// A job says whether its project is archived, so the editor opens it
// read-only: on the job itself and on the project's job list.
func TestIntegrationJobView_ProjectArchived(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	tenant := testutil.SeedTenant(t, q, "ArchiveJobCorp")
	owner := testutil.SeedUser(t, q, tenant.ID, "owner@test.com", "pass")

	live := testutil.SeedProject(t, q, tenant.ID, "Live", "en", []string{"de"})
	liveJob := testutil.SeedJob(t, q, testutil.SeedFile(t, q, live.ID, "live.txt", db.FileFormatTxt).ID, "de")
	archived := testutil.SeedProject(t, q, tenant.ID, "Archived", "en", []string{"de"})
	archivedJob := testutil.SeedJob(t, q, testutil.SeedFile(t, q, archived.ID, "archived.txt", db.FileFormatTxt).ID, "de")
	testutil.SetProjectArchived(t, pool, archived.ID, true)

	type view struct {
		ID              int64 `json:"id"`
		ProjectArchived *bool `json:"project_archived"`
	}
	for _, c := range []struct {
		name      string
		projectID int64
		jobID     int64
		want      bool
	}{
		{"live project", live.ID, liveJob.ID, false},
		{"archived project", archived.ID, archivedJob.ID, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			rec := testutil.DoRequestWithRole(t, router, "GET", fmt.Sprintf("/api/jobs/%d", c.jobID), nil, owner.ID, tenant.ID, "owner")
			testutil.AssertStatus(t, rec, http.StatusOK)
			var detail struct {
				Data view `json:"data"`
			}
			testutil.DecodeJSON(t, rec, &detail)
			if detail.Data.ProjectArchived == nil || *detail.Data.ProjectArchived != c.want {
				t.Errorf("GET /api/jobs/%d project_archived = %v, want %v", c.jobID, detail.Data.ProjectArchived, c.want)
			}

			rec = testutil.DoRequestWithRole(t, router, "GET", fmt.Sprintf("/api/projects/%d/jobs", c.projectID), nil, owner.ID, tenant.ID, "owner")
			testutil.AssertStatus(t, rec, http.StatusOK)
			var list struct {
				Data []view `json:"data"`
			}
			testutil.DecodeJSON(t, rec, &list)
			if len(list.Data) != 1 || list.Data[0].ID != c.jobID {
				t.Fatalf("project %d jobs = %+v, want only job %d", c.projectID, list.Data, c.jobID)
			}
			if got := list.Data[0].ProjectArchived; got == nil || *got != c.want {
				t.Errorf("project %d job list project_archived = %v, want %v", c.projectID, got, c.want)
			}
		})
	}
}

// Auto-complete leaves an archived project's status alone in both
// directions, so unarchiving gives it back the status it had; the same
// change on a project that is not archived still completes or reopens it.
func TestIntegrationAutoComplete_ArchivedProjectKeepsItsStatus(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	tenant := testutil.SeedTenant(t, q, "ArchiveAutoCorp")
	owner := testutil.SeedUser(t, q, tenant.ID, "owner@test.com", "pass")
	ctx := auth.WithClaims(context.Background(), &auth.Claims{TenantID: tenant.ID, UserID: owner.ID, Role: "owner"})

	// seed is a project with auto-complete on, the given status and one job
	// of the given status.
	seed := func(name string, status db.ProjectStatus, jobStatus string) db.Project {
		t.Helper()
		p := testutil.SeedProject(t, q, tenant.ID, name, "en", []string{"de"})
		job := testutil.SeedJob(t, q, testutil.SeedFile(t, q, p.ID, name+".txt", db.FileFormatTxt).ID, "de")
		for _, stmt := range []struct {
			sql string
			arg any
		}{
			{`UPDATE settings_profiles SET auto_complete = true WHERE id = $1`, p.SettingsProfileID},
			{`UPDATE projects SET status = '` + string(status) + `' WHERE id = $1`, p.ID},
			{`UPDATE jobs SET status = '` + jobStatus + `' WHERE id = $1`, job.ID},
		} {
			if _, err := pool.Exec(context.Background(), stmt.sql, stmt.arg); err != nil {
				t.Fatalf("seed %s: %v", name, err)
			}
		}
		return p
	}
	status := func(p db.Project) db.ProjectStatus {
		t.Helper()
		got, err := q.GetProject(context.Background(), db.GetProjectParams{ID: p.ID, TenantID: tenant.ID})
		if err != nil {
			t.Fatal(err)
		}
		return got.Status
	}

	doneLive := seed("done-live", db.ProjectStatusInProgress, "completed")
	doneArchived := seed("done-archived", db.ProjectStatusInProgress, "completed")
	openLive := seed("open-live", db.ProjectStatusCompleted, "in_progress")
	openArchived := seed("open-archived", db.ProjectStatusCompleted, "in_progress")
	testutil.SetProjectArchived(t, pool, doneArchived.ID, true)
	testutil.SetProjectArchived(t, pool, openArchived.ID, true)

	for _, p := range []db.Project{doneLive, doneArchived, openLive, openArchived} {
		project.Reevaluate(ctx, pool, tenant.ID, p.ID)
	}

	for _, c := range []struct {
		name string
		p    db.Project
		want db.ProjectStatus
	}{
		{"every job done, not archived: completes", doneLive, db.ProjectStatusCompleted},
		{"every job done, archived: stays in progress", doneArchived, db.ProjectStatusInProgress},
		{"a job open again, not archived: reopens", openLive, db.ProjectStatusInProgress},
		{"a job open again, archived: stays completed", openArchived, db.ProjectStatusCompleted},
	} {
		if got := status(c.p); got != c.want {
			t.Errorf("%s: status %q, want %q", c.name, got, c.want)
		}
	}
}
