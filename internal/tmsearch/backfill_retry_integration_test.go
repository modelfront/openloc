package tmsearch_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	"openloc/internal/errtrack/errtracktest"
	"openloc/internal/testutil"
	"openloc/internal/tmsearch"
)

// uniqueQueue is a TaskEnqueuer that keeps asynq's rule for a unique task: a
// second one is refused as a duplicate until the first has succeeded, so also
// while the first waits for its retry after a failure.
type uniqueQueue struct {
	mux     *asynq.ServeMux
	ready   []*asynq.Task
	waiting map[string]bool // types queued, running or waiting for a retry
}

func (q *uniqueQueue) EnqueueTask(task *asynq.Task, _ ...asynq.Option) error {
	if q.waiting[task.Type()] {
		return asynq.ErrDuplicateTask
	}
	q.waiting[task.Type()] = true
	q.ready = append(q.ready, task)
	return nil
}

func (q *uniqueQueue) EnqueueLongTask(task *asynq.Task, opts ...asynq.Option) error {
	return q.EnqueueTask(task, opts...)
}

// run runs every task that is ready, as the worker would before any retry
// delay has passed.
func (q *uniqueQueue) run(ctx context.Context) {
	for len(q.ready) > 0 {
		task := q.ready[0]
		q.ready = q.ready[1:]
		if err := q.mux.ProcessTask(ctx, task); err == nil {
			delete(q.waiting, task.Type())
		}
	}
}

// queued is an indexer on f whose tasks go through a uniqueQueue.
func (f *fixture) queued() (*tmsearch.Indexer, *uniqueQueue) {
	q := &uniqueQueue{mux: asynq.NewServeMux(), waiting: map[string]bool{}}
	ix := tmsearch.NewIndexer(f.pool, f.es, q)
	ix.RegisterHandlers(q.mux)
	return ix, q
}

// A first build that loses its database connection is started again by the
// next drain, which the listener queues as soon as it has reconnected: search
// does not stay unavailable for a task's retry delay.
func TestIntegrationBackfill_ACutConnectionIsRetriedByTheNextDrain(t *testing.T) {
	f := newBareFixture(t)
	ctx := context.Background()
	ix, q := f.queued()
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	f.entry(t, tm.ID, "en", "de", "The invoice is due today")

	cuts := 0
	tmsearch.SetAfterBackfillBatch(t, func() error {
		if cuts > 0 {
			return nil
		}
		// The session that holds the backfill's lock is the one it reads on.
		tag, err := f.pool.Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_locks
			WHERE locktype = 'advisory' AND (classid::bigint << 32 | objid::bigint) = $1
			  AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`, tmsearch.BackfillLockKeyForTest)
		cuts += int(tag.RowsAffected())
		return err
	})
	if err := ix.EnsureAndBackfill(ctx); err != nil {
		t.Fatal(err)
	}
	q.run(ctx)
	if cuts != 1 {
		t.Fatalf("fixture: %d connections cut during the first build, want 1", cuts)
	}
	if ready, err := ix.ReadyForTest(ctx); err != nil || ready {
		t.Fatalf("fixture: ready = %v, %v after the cut build, want not ready", ready, err)
	}

	if err := q.EnqueueTask(tmsearch.NewDrainTask()); err != nil {
		t.Fatal(err)
	}
	q.run(ctx)
	if ready, err := ix.ReadyForTest(ctx); err != nil || !ready {
		t.Fatalf("ready = %v, %v after the next drain, want the index built", ready, err)
	}
}

// failingBuilds is an indexer whose builds fail after their first batch until
// works is set.
type failingBuilds struct {
	*fixture
	ix    *tmsearch.Indexer
	q     *uniqueQueue
	tm    int64
	ran   int
	works bool
}

func newFailingBuilds(t *testing.T) *failingBuilds {
	t.Helper()
	b := &failingBuilds{fixture: newBareFixture(t)}
	b.ix, b.q = b.queued()
	tenant := testutil.SeedTenant(t, b.fixture.q, "acme")
	b.tm = testutil.SeedTM(t, b.fixture.q, tenant.ID, "Main").ID
	tmsearch.SetAfterBackfillBatch(t, func() error {
		b.ran++
		if b.works {
			return nil
		}
		return errors.New("the build fails")
	})
	return b
}

// try asks for a build, as a drain does, and returns how many ran.
func (b *failingBuilds) try(t *testing.T) int {
	t.Helper()
	ctx := context.Background()
	// A batch is recorded before the hook fails the run, so each build needs
	// an entry the last one did not reach.
	b.entry(t, b.tm, "en", "de", "The invoice is due today")
	before := b.ran
	if err := b.ix.EnsureAndBackfill(ctx); err != nil {
		t.Fatal(err)
	}
	b.q.run(ctx)
	return b.ran - before
}

// Drains run back to back while TMs are written. The first failure is tried
// again at once; a build that keeps failing pauses between tries, less than a
// minute, so it does not press an overloaded index.
func TestIntegrationBackfill_ABuildThatKeepsFailingPauses(t *testing.T) {
	b := newFailingBuilds(t)
	if first, second := b.try(t), b.try(t); first != 1 || second != 1 {
		t.Fatalf("%d and %d builds for the first two drains, want the first failure tried again at once", first, second)
	}
	if n := b.try(t); n != 0 {
		t.Fatalf("%d builds right after the second failure, want a pause", n)
	}
	for minute := 1; minute <= 8; minute++ {
		tmsearch.SetBuildClockAhead(t, time.Duration(minute)*time.Minute)
		if n := b.try(t); n != 1 {
			t.Fatalf("minute %d: %d builds, want one try a minute however long it fails", minute, n)
		}
		if n := b.try(t); n != 0 {
			t.Fatalf("minute %d: %d builds right after a failure, want a pause", minute, n)
		}
	}
	// The pause has grown from its first 5 s, to 30 s at most.
	tmsearch.SetBuildClockAhead(t, 8*time.Minute+10*time.Second)
	if n := b.try(t); n != 0 {
		t.Fatalf("%d builds 10 s after the last of many failures, want a longer pause", n)
	}
	tmsearch.SetBuildClockAhead(t, 8*time.Minute+31*time.Second)
	if n := b.try(t); n != 1 {
		t.Fatalf("%d builds 31 s after the last failure, want the pause over", n)
	}
}

// A build that succeeds ends the row of failures: the next build's first
// failure is tried again at once.
func TestIntegrationBackfill_ASuccessEndsThePauses(t *testing.T) {
	b := newFailingBuilds(t)
	if first, second := b.try(t), b.try(t); first != 1 || second != 1 {
		t.Fatalf("fixture: %d and %d builds, want two failures", first, second)
	}
	tmsearch.SetBuildClockAhead(t, time.Minute)
	b.works = true
	b.try(t)
	if ready, err := b.ix.ReadyForTest(context.Background()); err != nil || !ready {
		t.Fatalf("fixture: ready = %v, %v, want a finished build", ready, err)
	}

	b.works = false
	if _, err := b.ix.CreateBuildingForTest(context.Background()); err != nil {
		t.Fatal(err)
	}
	if first, second := b.try(t), b.try(t); first != 1 || second != 1 {
		t.Fatalf("%d and %d builds after a success, want the first failure tried again at once", first, second)
	}
}

// A build that still fails long after its index was created sends a notice an
// hour, not one for each try: while an older index answers searches, no alert
// sees it. A young build's failure sends none, since the next drain may well
// fix it.
func TestIntegrationBackfill_ABuildThatKeepsFailingSendsANoticeAnHour(t *testing.T) {
	rec := errtracktest.Install(t)
	b := newFailingBuilds(t)
	for _, step := range []struct {
		after   time.Duration
		notices int
	}{{0, 0}, {61 * time.Minute, 1}, {63 * time.Minute, 1}, {122 * time.Minute, 2}} {
		tmsearch.SetBuildClockAhead(t, step.after)
		if n := b.try(t); n != 1 {
			t.Fatalf("fixture: %d builds after %s, want 1", n, step.after)
		}
		if n := rec.Len(); n != step.notices {
			t.Fatalf("%d notices after a failed try %s in, want %d", n, step.after, step.notices)
		}
	}
}
