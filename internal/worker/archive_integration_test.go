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

// A run still queued when its project is archived does not start: the
// worker closes the job out as stopped, so the pipeline writes nothing to
// the read-only project. Unarchived, the next run goes ahead.
func TestIntegrationWorkerArchivedProjectRunDoesNotStart(t *testing.T) {
	f := newRetryFixture(t)
	job, task := f.job(t, "queued.txt", worker.TaskTranslate)
	if _, err := f.pool.Exec(context.Background(),
		`UPDATE jobs SET status = 'queued', current_step = 'Queued for pre-translation' WHERE id = $1`, job.ID); err != nil {
		t.Fatalf("queue job: %v", err)
	}
	fake := &scriptedPipeline{results: []scriptedResult{{outcome: pipeline.TranslateOutcome{MTTranslated: 1}}}}
	h := worker.NewHandler(fake, f.q)

	testutil.SetProjectArchived(t, f.pool, f.project.ID, true)
	if err := deliver(t, h.HandleTranslate, task, false, true); err != nil {
		t.Fatalf("run on an archived project: %v, want nil (not retried)", err)
	}
	if len(fake.calls) != 0 {
		t.Errorf("the pipeline ran %d times on an archived project, want none", len(fake.calls))
	}
	got, err := f.q.GetJob(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	if got.Status != "stopped" {
		t.Errorf("job status = %q, want stopped", got.Status)
	}

	testutil.SetProjectArchived(t, f.pool, f.project.ID, false)
	if err := deliver(t, h.HandleTranslate, task, false, true); err != nil {
		t.Fatalf("run after unarchive: %v", err)
	}
	if len(fake.calls) != 1 {
		t.Errorf("the pipeline ran %d times after unarchive, want once", len(fake.calls))
	}
}

// An archive in progress holds the project row, so a run that starts
// meanwhile waits for it, then sees the project archived and does not start.
func TestIntegrationStartJobRunWaitsForAnArchiveInProgress(t *testing.T) {
	f := newRetryFixture(t)
	ctx := context.Background()
	job, _ := f.job(t, "racing.txt", worker.TaskTranslate)

	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() {
		if err := tx.Rollback(ctx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
			t.Errorf("rollback: %v", err)
		}
	}()
	if _, err := tx.Exec(ctx, `UPDATE projects SET archived_at = now() WHERE id = $1`, f.project.ID); err != nil {
		t.Fatalf("archive in a transaction: %v", err)
	}

	type started struct {
		rows int64
		err  error
	}
	done := make(chan started, 1)
	go func() {
		n, err := f.q.StartJobRun(ctx, db.StartJobRunParams{ID: job.ID, CurrentStep: "Pre-translating"})
		done <- started{n, err}
	}()
	waitUntilBlocked(t, f.pool, done)

	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit the archive: %v", err)
	}
	got := <-done
	if got.err != nil {
		t.Fatalf("StartJobRun: %v", got.err)
	}
	if got.rows != 0 {
		t.Errorf("StartJobRun started the run (%d rows) on a project archived while it waited, want 0", got.rows)
	}
}

// waitUntilBlocked polls until StartJobRun waits on a row lock. A result on
// done before that means it went ahead without waiting for the archive.
func waitUntilBlocked[T any](t *testing.T, pool *pgxpool.Pool, done <-chan T) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		select {
		case r := <-done:
			t.Fatalf("StartJobRun returned %+v while the archive was still open: it did not wait for the project row", r)
		default:
		}
		var blocked bool
		if err := pool.QueryRow(context.Background(), `SELECT EXISTS (
			SELECT 1 FROM pg_stat_activity
			WHERE wait_event_type = 'Lock' AND query LIKE '-- name: StartJobRun %')`).Scan(&blocked); err != nil {
			t.Fatalf("read pg_stat_activity: %v", err)
		}
		if blocked {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("StartJobRun neither returned nor waited on a lock within 10s")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
