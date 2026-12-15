package analytics_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// The attention lists of the assistant's insight tools (unassigned tasks,
// stale jobs, failed jobs, QA error hotspots) skip an archived project: its
// open work is not expected to move. Two projects carry the same work, so
// each list proves the filter, not an empty table.
func TestIntegrationAttentionLists_SkipArchivedProjects(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}

	tenant := testutil.SeedTenant(t, q, "AttentionCorp")

	// seed gives a project an open job whose current task has nobody, with
	// an unresolved QA error, and a second job that failed.
	seed := func(name string) db.Project {
		t.Helper()
		p := testutil.SeedProject(t, q, tenant.ID, name, "en", []string{"de"})
		open := testutil.SeedFile(t, q, p.ID, name+"-open.txt", db.FileFormatTxt)
		job := testutil.SeedJob(t, q, open.ID, "de")
		testutil.SeedWorkflow(t, q, p.SettingsProfileID, job.ID,
			testutil.WorkflowStepSpec{Name: "Translation", StepType: "human", Status: "in_progress"})
		tr := testutil.SeedTranslation(t, q, testutil.SeedSegment(t, q, open.ID, "Hello", 1).ID, "de", db.TranslationStatusNeedsReview)
		exec(`INSERT INTO qa_results (translation_id, check_type, severity, message) VALUES ($1, 'number_consistency', 'error', 'x')`, tr.ID)

		failed := testutil.SeedJob(t, q, testutil.SeedFile(t, q, p.ID, name+"-failed.txt", db.FileFormatTxt).ID, "de")
		exec(`UPDATE jobs SET status = 'failed', error_message = 'boom' WHERE id = $1`, failed.ID)
		return p
	}
	live := seed("live")
	archived := seed("archived")
	testutil.SetProjectArchived(t, pool, archived.ID, true)

	const limit = 50
	lists := map[string]func() ([]int64, error){
		"unassigned": func() ([]int64, error) {
			rows, err := q.ListUnassignedCurrentSteps(ctx, db.ListUnassignedCurrentStepsParams{TenantID: tenant.ID, RowLimit: limit})
			ids := make([]int64, len(rows))
			for i, r := range rows {
				ids[i] = r.ProjectID
			}
			return ids, err
		},
		"stale": func() ([]int64, error) {
			rows, err := q.ListStaleJobs(ctx, db.ListStaleJobsParams{
				TenantID: tenant.ID, Before: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true}, RowLimit: limit,
			})
			ids := make([]int64, len(rows))
			for i, r := range rows {
				ids[i] = r.ProjectID
			}
			return ids, err
		},
		"failed": func() ([]int64, error) {
			rows, err := q.ListFailedJobs(ctx, db.ListFailedJobsParams{TenantID: tenant.ID, RowLimit: limit})
			ids := make([]int64, len(rows))
			for i, r := range rows {
				ids[i] = r.ProjectID
			}
			return ids, err
		},
		"QA hotspots": func() ([]int64, error) {
			rows, err := q.ListQAErrorHotspots(ctx, db.ListQAErrorHotspotsParams{TenantID: tenant.ID, RowLimit: limit})
			ids := make([]int64, len(rows))
			for i, r := range rows {
				ids[i] = r.ProjectID
			}
			return ids, err
		},
	}
	for name, list := range lists {
		t.Run(name, func(t *testing.T) {
			got, err := list()
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, []int64{live.ID}) {
				t.Errorf("projects listed = %v, want only the live project %d (archived: %d)", got, live.ID, archived.ID)
			}
		})
	}
}
