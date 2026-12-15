package file_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/project"
	"openloc/internal/testutil"
)

// An upload racing auto-complete. Either the project completes first and the
// upload is refused, or the upload lands first and auto-complete counts its
// new jobs and leaves the project open. Never both: a 201 into a project that
// ends up completed. Each order is forced with a hook, not with timing.

// raceDeadline bounds every wait below; reaching it is a failure.
const raceDeadline = 15 * time.Second

// autoCompleteRace is a live project with auto-complete on whose only job is
// completed: re-evaluating it on its own completes it.
type autoCompleteRace struct {
	draftUploadFixture
	live db.Project
	ctx  context.Context
}

func newAutoCompleteRace(t *testing.T, name string) autoCompleteRace {
	t.Helper()
	f := newDraftUploadFixture(t, name)
	ctx := context.Background()
	f.upload(t, "first.txt", "Already done\n")
	for _, stmt := range []string{
		`UPDATE projects SET status = 'in_progress' WHERE id = $1`,
		`UPDATE settings_profiles SET auto_complete = true WHERE id = (SELECT settings_profile_id FROM projects WHERE id = $1)`,
	} {
		if _, err := f.pool.Exec(ctx, stmt, f.draftID); err != nil {
			t.Fatal(err)
		}
	}
	existing := testutil.SeedJob(t, f.q, f.firstFileID(t), "fr")
	if _, err := f.pool.Exec(ctx, `UPDATE jobs SET status = 'completed' WHERE id = $1`, existing.ID); err != nil {
		t.Fatal(err)
	}
	live, err := f.q.GetProject(ctx, db.GetProjectParams{ID: f.draftID, TenantID: f.tenant.ID})
	if err != nil {
		t.Fatal(err)
	}
	if live.Status != db.ProjectStatusInProgress {
		t.Fatalf("fixture project status = %q, want in_progress", live.Status)
	}
	ctx = auth.WithClaims(ctx, &auth.Claims{TenantID: f.tenant.ID, UserID: f.pm.ID, Role: "project_manager"})
	return autoCompleteRace{draftUploadFixture: f, live: live, ctx: ctx}
}

func (f draftUploadFixture) firstFileID(t *testing.T) int64 {
	t.Helper()
	var id int64
	if err := f.pool.QueryRow(context.Background(), `SELECT id FROM files WHERE project_id = $1 ORDER BY id LIMIT 1`, f.draftID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// reevaluate runs auto-complete in the background; the channel closes when
// it returns.
func (r autoCompleteRace) reevaluate() <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		project.Reevaluate(r.ctx, r.pool, r.tenant.ID, r.live.ID)
	}()
	return done
}

func (r autoCompleteRace) status(t *testing.T) db.ProjectStatus {
	t.Helper()
	p, err := r.q.GetProject(context.Background(), db.GetProjectParams{ID: r.live.ID, TenantID: r.tenant.ID})
	if err != nil {
		t.Fatal(err)
	}
	return p.Status
}

func waitDone(t *testing.T, done <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(raceDeadline):
		t.Fatalf("%s did not return", what)
	}
}

// Auto-complete runs while the upload is still writing its file and jobs. It
// must not wait for the upload, and the upload's final check then sees the
// completed project and refuses.
func TestIntegrationUploadRace_AutoCompleteFirst(t *testing.T) {
	r := newAutoCompleteRace(t, "RaceAutoFirst")
	h := file.NewHandler(r.q, r.pool, r.store, r.enqueuer)

	var reevaluated <-chan struct{}
	_, err := h.Ingest(r.ctx, r.live, "late.txt", []byte("Too late\n"), file.IngestOptions{
		InTx: func(context.Context, *db.Queries, db.File) error {
			reevaluated = r.reevaluate()
			select {
			case <-reevaluated:
			case <-time.After(raceDeadline):
				t.Error("auto-complete waited for the upload's transaction")
			}
			return nil
		},
	})
	waitDone(t, reevaluated, "auto-complete")

	if !errors.Is(err, file.ErrProjectCompleted) {
		t.Errorf("upload after auto-complete = %v, want ErrProjectCompleted", err)
	}
	if got := r.status(t); got != db.ProjectStatusCompleted {
		t.Errorf("project status = %q, want completed", got)
	}
	if n := r.count(t, `SELECT count(*) FROM files WHERE project_id = $1 AND name = 'late.txt'`, r.live.ID); n != 0 {
		t.Errorf("a refused upload left %d file row(s)", n)
	}
}

// The upload passes its final check first. Auto-complete then waits for its
// commit and counts the new jobs, so the project stays open.
func TestIntegrationUploadRace_UploadFirst(t *testing.T) {
	r := newAutoCompleteRace(t, "RaceUploadFirst")
	h := file.NewHandler(r.q, r.pool, r.store, r.enqueuer)

	var reevaluated <-chan struct{}
	file.SetAfterIngestLockForTest(t, func(context.Context) {
		reevaluated = r.reevaluate()
		waitForLockWaiter(t, r)
	})
	_, err := h.Ingest(r.ctx, r.live, "on-time.txt", []byte("Just in time\n"), file.IngestOptions{})
	waitDone(t, reevaluated, "auto-complete")

	if err != nil {
		t.Fatalf("upload before auto-complete: %v", err)
	}
	if got := r.status(t); got != db.ProjectStatusInProgress {
		t.Errorf("project status = %q after an upload that added open jobs, want in_progress", got)
	}
	if n := r.count(t, `SELECT count(*) FROM jobs j JOIN files f ON f.id = j.file_id WHERE f.project_id = $1 AND f.name = 'on-time.txt'`, r.live.ID); n == 0 {
		t.Error("the accepted upload has no jobs")
	}
}

// waitForLockWaiter returns once some session of this test's database waits
// on a row lock: the auto-complete started by the hook, queued behind the
// upload's transaction.
func waitForLockWaiter(t *testing.T, r autoCompleteRace) {
	t.Helper()
	deadline := time.Now().Add(raceDeadline)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for range tick.C {
		var n int
		if err := r.pool.QueryRow(context.Background(), `
			SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n); err != nil {
			t.Errorf("read lock waiters: %v", err)
			return
		}
		if n > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Error("auto-complete never waited for the upload's transaction")
			return
		}
	}
}

// A draft published while a file is being added to it: the upload wrote a
// draft file without jobs, so it is refused rather than left in a live
// project with no jobs.
func TestIntegrationUploadRace_DraftPublishedMidUpload(t *testing.T) {
	f := newDraftUploadFixture(t, "RaceDraftPublished")
	ctx := context.Background()
	draft, err := f.q.GetProject(ctx, db.GetProjectParams{ID: f.draftID, TenantID: f.tenant.ID})
	if err != nil {
		t.Fatal(err)
	}
	ctx = auth.WithClaims(ctx, &auth.Claims{TenantID: f.tenant.ID, UserID: f.pm.ID, Role: "project_manager"})
	h := file.NewHandler(f.q, f.pool, f.store, f.enqueuer)

	_, err = h.Ingest(ctx, draft, "mid.txt", []byte("Mid publish\n"), file.IngestOptions{
		InTx: func(context.Context, *db.Queries, db.File) error {
			_, err := f.pool.Exec(context.Background(), `UPDATE projects SET status = 'in_progress' WHERE id = $1`, f.draftID)
			return err
		},
	})
	if !errors.Is(err, file.ErrProjectChanged) {
		t.Fatalf("upload into a draft published mid-upload = %v, want ErrProjectChanged", err)
	}
	if n := f.count(t, `SELECT count(*) FROM files WHERE project_id = $1 AND name = 'mid.txt'`, f.draftID); n != 0 {
		t.Errorf("a refused upload left %d file row(s)", n)
	}
}
