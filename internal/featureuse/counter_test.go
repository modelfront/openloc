package featureuse

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack/errtracktest"
)

// fakeWriter keeps what was written, summed, and refuses while fail > 0.
type fakeWriter struct {
	mu    sync.Mutex
	fail  int
	uses  map[string]int64
	users map[int64]bool
}

func newFakeWriter() *fakeWriter {
	return &fakeWriter{uses: map[string]int64{}, users: map[int64]bool{}}
}

func (w *fakeWriter) AddFeatureUses(_ context.Context, p db.AddFeatureUsesParams) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.fail > 0 {
		w.fail--
		return errors.New("database gone")
	}
	for i, f := range p.Features {
		w.uses[f] += p.Uses[i]
	}
	return nil
}

func (w *fakeWriter) AddFeatureActiveUsers(_ context.Context, p db.AddFeatureActiveUsersParams) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, u := range p.UserIds {
		w.users[u] = true
	}
	return nil
}

func alwaysCounts(context.Context, int64) (bool, error) { return true, nil }

func alwaysShared(context.Context) (bool, error) { return true, nil }

// A flush that fails keeps its counts: the next flush writes them with the
// calls counted since.
func TestFlush_KeepsCountsAFailedWriteLost(t *testing.T) {
	w := newFakeWriter()
	w.fail = 1
	c := New(w, alwaysCounts, alwaysShared)
	c.Add(1, 10, Editor)
	c.Add(1, 10, Editor)
	if err := c.Flush(context.Background()); err == nil {
		t.Fatal("a failed write returned no error")
	}
	c.Add(1, 11, Editor)
	if err := c.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if w.uses[Editor] != 3 || !w.users[10] || !w.users[11] {
		t.Fatalf("written uses %v and users %v, want editor 3 and users 10 and 11", w.uses, w.users)
	}
}

// A flush whose shared check fails writes nothing and keeps its counts for
// the next flush.
func TestFlush_KeepsCountsAFailedSharedCheckLost(t *testing.T) {
	w := newFakeWriter()
	failOnce := true
	shared := func(context.Context) (bool, error) {
		if failOnce {
			failOnce = false
			return false, errors.New("database gone")
		}
		return false, nil
	}
	c := New(w, alwaysCounts, shared)
	c.Add(1, 10, Editor)
	c.Add(1, 10, Editor)
	if err := c.Flush(context.Background()); err == nil {
		t.Fatal("a failed shared check returned no error")
	}
	if len(w.uses) != 0 || len(w.users) != 0 {
		t.Fatalf("a failed shared check wrote uses %v and users %v, want nothing", w.uses, w.users)
	}
	if err := c.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if w.uses[Editor] != 2 || len(w.users) != 1 || !w.users[10] {
		t.Fatalf("written uses %v and users %v, want editor 2 and user 10", w.uses, w.users)
	}
}

// Close writes what was counted since the last flush, started or not.
func TestClose_WritesWhatIsLeft(t *testing.T) {
	for _, started := range []bool{true, false} {
		w := newFakeWriter()
		c := New(w, alwaysCounts, alwaysShared)
		if started {
			c.Start()
		}
		c.Add(1, 10, TM)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		c.Close(ctx)
		cancel()
		if w.uses[TM] != 1 || !w.users[10] {
			t.Errorf("started %v: Close wrote uses %v and users %v, want tm 1 and user 10", started, w.uses, w.users)
		}
	}
}

// Flushes that keep failing reach errtrack once, at the third in a row; a
// success starts the count again.
func TestFlushLogged_ReportsFailuresInARow(t *testing.T) {
	notices := errtracktest.Install(t)
	w := newFakeWriter()
	w.fail = 5
	c := New(w, alwaysCounts, alwaysShared)
	c.Add(1, 10, QA)
	for range 2 {
		c.flushLogged(context.Background())
	}
	if notices.Len() != 0 {
		t.Fatalf("%d notices after 2 failures, want none", notices.Len())
	}
	for range 3 {
		c.flushLogged(context.Background())
	}
	if n := notices.One(t); n.ErrorClass != "StateWriteFailed" {
		t.Fatalf("notice class %q, want StateWriteFailed", n.ErrorClass)
	}
	c.flushLogged(context.Background())
	if w.uses[QA] != 1 {
		t.Fatalf("written uses %v after the database came back, want qa 1", w.uses)
	}
	w.fail = 3
	c.Add(1, 10, QA)
	for range 3 {
		c.flushLogged(context.Background())
	}
	if notices.Len() != 2 {
		t.Fatalf("%d notices after a second run of 3 failures, want 2", notices.Len())
	}
}
