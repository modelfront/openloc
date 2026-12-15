package promexport_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/hibiken/asynq"

	"openloc/internal/database"
	"openloc/internal/promexport"
	"openloc/internal/testutil"
)

// openloc_jobs_stuck follows the database: a job whose pipeline is queued or
// running and has not moved for over an hour counts; a fresh run, a finished
// one, a run whose step reads "complete" and a job of a deleted project do not.
func TestIntegrationStuckJobsGaugeFollowsTheDatabase(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	ctx := context.Background()

	tenant := testutil.SeedTenant(t, q, "Ops Metrics")
	project := testutil.SeedProject(t, q, tenant.ID, "Ops", "en", []string{"de"})
	gone := testutil.SeedProject(t, q, tenant.ID, "Gone", "en", []string{"de"})

	collector := promexport.NewStateCollector(promexport.StateConfig{
		Jobs:   q,
		Queues: fakeQueues{infos: map[string]*asynq.QueueInfo{}},
		Probes: []promexport.Probe{{Name: "postgres", Check: func(ctx context.Context) error {
			return database.DeepHealthCheck(ctx, pool)
		}}},
	})
	stuck := func() float64 {
		t.Helper()
		got := collect(t, collector)
		expect(t, got, map[string]float64{
			`openloc_collector_up{collector="jobs_stuck"}`: 1,
			`openloc_dependency_up{dependency="postgres"}`: 1,
		})
		return got["openloc_jobs_stuck"]
	}
	files := 0
	setJob := func(projectID int64, status, step, age string) {
		t.Helper()
		files++
		file := testutil.SeedFile(t, q, projectID, fmt.Sprintf("f%d.txt", files), "txt")
		job := testutil.SeedJob(t, q, file.ID, "de")
		if _, err := pool.Exec(ctx,
			`UPDATE jobs SET status = $2, current_step = $3, updated_at = now() - $4::interval WHERE id = $1`,
			job.ID, status, step, age); err != nil {
			t.Fatalf("set job: %v", err)
		}
	}

	if n := stuck(); n != 0 {
		t.Fatalf("stuck before any job = %v, want 0", n)
	}

	setJob(project.ID, "in_progress", "Machine translation", "10 minutes")
	setJob(project.ID, "completed", "Machine translation", "3 hours")
	setJob(project.ID, "in_progress", "Pre-translation complete", "3 hours")
	setJob(gone.ID, "in_progress", "Machine translation", "3 hours")
	if _, err := pool.Exec(ctx, `UPDATE projects SET deleted_at = now() WHERE id = $1`, gone.ID); err != nil {
		t.Fatalf("delete project: %v", err)
	}
	if n := stuck(); n != 0 {
		t.Fatalf("stuck with only live, finished and deleted jobs = %v, want 0", n)
	}

	setJob(project.ID, "in_progress", "Machine translation", "2 hours")
	if n := stuck(); n != 1 {
		t.Fatalf("stuck with one running job idle for 2h = %v, want 1", n)
	}
	setJob(project.ID, "queued", "Queued", "90 minutes")
	if n := stuck(); n != 2 {
		t.Fatalf("stuck with a job queued for 90 min too = %v, want 2", n)
	}
}

// The count reads only the jobs whose pipeline runs, however many others the
// table holds: finished jobs, and the many whose pipeline is complete and
// that wait on a person, still in_progress. It runs on every scrape of every
// replica.
func TestIntegrationCountStuckJobsSkipsFinishedJobs(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	ctx := context.Background()

	tenant := testutil.SeedTenant(t, q, "Ops Metrics Scan")
	project := testutil.SeedProject(t, q, tenant.ID, "Ops", "en", []string{"de"})
	file := testutil.SeedFile(t, q, project.ID, "a.txt", "txt")
	if _, err := pool.Exec(ctx, `
		INSERT INTO jobs (file_id, target_language, status, current_step, updated_at)
		SELECT $1, 'x-' || g,
		       CASE WHEN g % 2 = 0 THEN 'completed' ELSE 'in_progress' END,
		       CASE WHEN g % 2 = 0 THEN 'Done' ELSE 'Pipeline complete' END,
		       now() - interval '3 hours'
		FROM generate_series(1, 5000) g`,
		file.ID); err != nil {
		t.Fatalf("seed finished and waiting jobs: %v", err)
	}
	// Every table, so the join order rests on real statistics.
	if _, err := pool.Exec(ctx, `ANALYZE`); err != nil {
		t.Fatal(err)
	}

	plan := testutil.ExplainAnalyze(t, pool, testutil.GeneratedSQL(t, "CountStuckJobs"))
	if read := plan.RowsScanned("jobs"); read > 50 {
		t.Errorf("CountStuckJobs touched %v job rows of 5000 finished or waiting ones, want the running ones only", read)
	}
}
