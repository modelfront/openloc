package worker_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
	"openloc/internal/worker"
)

// holdingPipeline runs the first translation until finish is closed and every
// other one at once.
type holdingPipeline struct {
	fakePipeline
	holdFile        int64
	started, finish chan struct{}
	others          int // runs of other files
}

func (h *holdingPipeline) TranslateFile(_ context.Context, _, fileID int64, _, _ string, _ pipeline.ProgressFunc, _ pipeline.TranslatePhases) (pipeline.TranslateOutcome, error) {
	if fileID == h.holdFile {
		close(h.started)
		<-h.finish
	} else {
		h.others++
	}
	return pipeline.TranslateOutcome{}, nil
}

// queuedJob seeds a job whose row says queued and was last written idle ago.
func queuedJob(t *testing.T, pool *pgxpool.Pool, q db.Querier, tenantID int64, idle string) (db.File, db.Job) {
	t.Helper()
	project := testutil.SeedProject(t, q, tenantID, "Limit", "en", []string{"de"})
	file := testutil.SeedFile(t, q, project.ID, "a.txt", db.FileFormatTxt)
	job := testutil.SeedJob(t, q, file.ID, "de")
	if _, err := pool.Exec(context.Background(),
		`UPDATE jobs SET status = 'queued', current_step = 'Queued', updated_at = now() - $2::interval WHERE id = $1`, job.ID, idle); err != nil {
		t.Fatal(err)
	}
	return file, getJob(t, q, job.ID)
}

// A tenant at its limit has its next run held back: the job stays queued, and
// a row idle for long is refreshed so nothing takes it for a dead run. Another
// tenant's run goes ahead meanwhile.
func TestIntegrationWorker_TenantLimitHoldsBackOneTenantOnly(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	defer worker.SetLastAttemptForTest(false)()
	ctx := context.Background()
	heavy := testutil.SeedTenant(t, q, "HeavyCorp")
	other := testutil.SeedTenant(t, q, "LightCorp")
	runningFile, running := queuedJob(t, pool, q, heavy.ID, "0 minutes")
	oldFile, old := queuedJob(t, pool, q, heavy.ID, "25 minutes")
	freshFile, fresh := queuedJob(t, pool, q, heavy.ID, "5 minutes")
	otherFile, otherJob := queuedJob(t, pool, q, other.ID, "0 minutes")

	hp := &holdingPipeline{holdFile: runningFile.ID, started: make(chan struct{}), finish: make(chan struct{})}
	h := worker.NewHandler(hp, q).WithTenantLimit(2, 1)
	run := func(tenantID int64, file db.File, job db.Job) error {
		return h.HandlePipeline(ctx, pipelineTask(t, worker.TaskPipeline, worker.PipelinePayload{
			FileID: file.ID, SourceLanguage: "en", TargetLanguage: "de", TenantID: tenantID, JobID: job.ID,
		}))
	}
	first := make(chan error, 1)
	go func() { first <- run(heavy.ID, runningFile, running) }()
	select {
	case <-hp.started:
	case err := <-first:
		t.Fatalf("the first run ended early: %v", err)
	}

	for _, held := range []struct {
		file db.File
		job  db.Job
	}{{oldFile, old}, {freshFile, fresh}} {
		if err := run(heavy.ID, held.file, held.job); !errors.Is(err, worker.ErrTenantLimit) {
			t.Fatalf("run over the limit = %v, want ErrTenantLimit", err)
		}
		if got := getJob(t, q, held.job.ID); got.Status != "queued" || got.CurrentStep != "Queued" {
			t.Errorf("held back job = %q %q, want it still queued", got.Status, got.CurrentStep)
		}
	}
	if got := getJob(t, q, old.ID).UpdatedAt.Time; !got.After(old.UpdatedAt.Time.Add(20 * time.Minute)) {
		t.Errorf("updated_at of the job idle for 25 minutes = %v, want it refreshed (was %v)", got, old.UpdatedAt.Time)
	}
	if got := getJob(t, q, fresh.ID).UpdatedAt.Time; !got.Equal(fresh.UpdatedAt.Time) {
		t.Errorf("updated_at of the job idle for 5 minutes changed to %v, want no write", got)
	}

	if err := run(other.ID, otherFile, otherJob); err != nil {
		t.Errorf("the other tenant's run: %v", err)
	}
	if got := getJob(t, q, otherJob.ID).CurrentStep; got != "Pipeline complete" {
		t.Errorf("the other tenant's job = %q, want Pipeline complete", got)
	}

	close(hp.finish)
	if err := <-first; err != nil {
		t.Fatalf("first run: %v", err)
	}
	if err := run(heavy.ID, oldFile, old); err != nil {
		t.Errorf("the held back run after the first ended: %v", err)
	}
}

// A stop on a held back job ends it when its task comes back, while the
// tenant's other run still holds the limit.
func TestIntegrationWorker_StopEndsAHeldBackJob(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	defer worker.SetLastAttemptForTest(false)()
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, q, "StopCorp")
	runningFile, running := queuedJob(t, pool, q, tenant.ID, "0 minutes")
	heldFile, held := queuedJob(t, pool, q, tenant.ID, "0 minutes")

	hp := &holdingPipeline{holdFile: runningFile.ID, started: make(chan struct{}), finish: make(chan struct{})}
	h := worker.NewHandler(hp, q).WithTenantLimit(2, 1)
	run := func(file db.File, job db.Job) error {
		return h.HandlePipeline(ctx, pipelineTask(t, worker.TaskPipeline, worker.PipelinePayload{
			FileID: file.ID, SourceLanguage: "en", TargetLanguage: "de", TenantID: tenant.ID, JobID: job.ID,
		}))
	}
	first := make(chan error, 1)
	go func() { first <- run(runningFile, running) }()
	select {
	case <-hp.started:
	case err := <-first:
		t.Fatalf("the first run ended early: %v", err)
	}
	if err := run(heldFile, held); !errors.Is(err, worker.ErrTenantLimit) {
		t.Fatalf("run over the limit = %v, want ErrTenantLimit", err)
	}
	if _, err := q.RequestJobStop(ctx, held.ID); err != nil {
		t.Fatal(err)
	}
	if err := run(heldFile, held); err != nil {
		t.Errorf("the task of a stopped job = %v, want it done", err)
	}
	if got := getJob(t, q, held.ID); got.Status != "stopped" || got.StopRequestedAt.Valid {
		t.Errorf("job = %q, want stopped with the request consumed", got.Status)
	}
	if hp.others != 0 {
		t.Error("the stopped job's run reached the pipeline")
	}
	close(hp.finish)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
}

// Holding a run back refreshes the row of the tenant's own job when it reads
// as running and is old: queued, or in_progress after its pod gave the task
// back. Any other row keeps its time.
func TestIntegrationWorker_HoldBackRefreshesOnlyRunningJobs(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	owner := testutil.SeedTenant(t, q, "HoldOwner")
	other := testutil.SeedTenant(t, q, "HoldOther")
	for _, tc := range []struct {
		name, status, step, idle string
		tenantID                 int64
		noRow, refreshed         bool
	}{
		{name: "queued", status: "queued", step: "Queued", idle: "1 hour", tenantID: owner.ID, refreshed: true},
		{name: "given back by its pod", status: "in_progress", step: "MT: 30 / 90 segments", idle: "25 minutes", tenantID: owner.ID, refreshed: true},
		{name: "fresh", status: "in_progress", step: "MT: 30 / 90 segments", idle: "5 minutes", tenantID: owner.ID},
		{name: "at rest", status: "in_progress", step: "Pipeline complete", idle: "1 hour", tenantID: owner.ID},
		{name: "stopped", status: "stopped", step: "Stopped", idle: "1 hour", tenantID: owner.ID},
		{name: "another tenant's", status: "queued", step: "Queued", idle: "1 hour", tenantID: other.ID, noRow: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, job := queuedJob(t, pool, q, owner.ID, tc.idle)
			if _, err := pool.Exec(ctx, `UPDATE jobs SET status = $2, current_step = $3 WHERE id = $1`, job.ID, tc.status, tc.step); err != nil {
				t.Fatal(err)
			}
			_, err := q.HoldBackJobRun(ctx, db.HoldBackJobRunParams{ID: job.ID, TenantID: tc.tenantID})
			if got := errors.Is(err, pgx.ErrNoRows); got != tc.noRow || err != nil && !got {
				t.Fatalf("HoldBackJobRun = %v, want no row: %v", err, tc.noRow)
			}
			if got := getJob(t, q, job.ID).UpdatedAt.Time.After(job.UpdatedAt.Time); got != tc.refreshed {
				t.Errorf("refreshed = %v, want %v", got, tc.refreshed)
			}
		})
	}
}
