package metrics_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/metrics"
	"openloc/internal/testutil"
)

// smallPool is a pool of maxConns connections on the test database.
func smallPool(t *testing.T, maxConns int32) *pgxpool.Pool {
	t.Helper()
	big, _, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	cfg, err := pgxpool.ParseConfig(big.Config().ConnConfig.ConnString())
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	cfg.MaxConns = maxConns
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// holdSlots fills every metric-query slot of pool with a query that keeps
// its connection until release is called. A failing test releases them too,
// before the pool closes, since Close waits for every held connection.
func holdSlots(t *testing.T, pool *pgxpool.Pool) (release func()) {
	t.Helper()
	n := metrics.SlotsForTest(pool)
	started := make(chan struct{}, n)
	done := make(chan struct{})
	errs := make(chan error, n)
	for range n {
		go func() {
			errs <- metrics.WithSlotForTest(context.Background(), pool, func() error {
				conn, err := pool.Acquire(context.Background())
				if err != nil {
					return err
				}
				defer conn.Release()
				if _, err := conn.Exec(context.Background(), "SELECT 1"); err != nil {
					return err
				}
				started <- struct{}{}
				<-done
				return nil
			})
		}()
	}
	for range n {
		select {
		case <-started:
		case err := <-errs:
			t.Fatalf("holding a slot: %v", err)
		case <-time.After(5 * time.Second):
			t.Fatal("the slot holders did not start")
		}
	}
	var once sync.Once
	release = func() {
		once.Do(func() {
			close(done)
			for range n {
				if err := <-errs; err != nil {
					t.Errorf("slot holder: %v", err)
				}
			}
		})
	}
	t.Cleanup(release)
	return release
}

func TestIntegrationMetricSlots_NeverTakeTheWholePool(t *testing.T) {
	pool := smallPool(t, 6)
	defer metrics.SetSlotWaitForTest(100 * time.Millisecond)()
	slots := metrics.SlotsForTest(pool)
	if slots < 1 || slots >= 6 {
		t.Fatalf("slots = %d, want at least 1 and fewer than the pool's 6", slots)
	}
	release := holdSlots(t, pool)

	if got := pool.Stat().AcquiredConns(); got != int32(slots) {
		t.Errorf("acquired connections = %d, want %d", got, slots)
	}

	// One more metric query waits, then gives up without touching the pool.
	ran := false
	err := metrics.WithSlotForTest(context.Background(), pool, func() error { ran = true; return nil })
	if !errors.Is(err, metrics.ErrBusy) || ran {
		t.Fatalf("extra metric query: err = %v, ran = %v; want ErrBusy without running", err, ran)
	}

	// Any other query still gets a connection.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var one int
	if err := pool.QueryRow(ctx, "SELECT 1").Scan(&one); err != nil {
		t.Fatalf("a non-metric query while the slots are full: %v", err)
	}

	// The whole metric path reports the same error.
	from := time.Now().AddDate(0, 0, -7)
	_, err = metrics.Run(context.Background(), pool, 1, metrics.Request{Measure: "words_processed", From: from, To: time.Now()})
	if !errors.Is(err, metrics.ErrBusy) {
		t.Errorf("Run with every slot taken: err = %v, want ErrBusy", err)
	}

	release()
	if err := metrics.WithSlotForTest(context.Background(), pool, func() error { return nil }); err != nil {
		t.Errorf("after the slots free up: %v", err)
	}
}

// A chart whose client goes away stops waiting with the client's error, not
// as a busy server.
func TestIntegrationMetricSlots_WaitEndsWithTheRequest(t *testing.T) {
	pool := smallPool(t, 3)
	holdSlots(t, pool)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := metrics.WithSlotForTest(ctx, pool, func() error { return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// A chart that cannot compile answers with its validation error even when
// every slot is taken: it never needed one.
func TestIntegrationMetricSlots_ValidationNeedsNoSlot(t *testing.T) {
	pool := smallPool(t, 3)
	defer metrics.SetSlotWaitForTest(50 * time.Millisecond)()
	holdSlots(t, pool)
	_, err := metrics.Run(context.Background(), pool, 1, metrics.Request{Measure: "no_such_measure", From: time.Now().AddDate(0, 0, -1), To: time.Now()})
	if !errors.Is(err, metrics.ErrValidation) {
		t.Fatalf("err = %v, want ErrValidation", err)
	}
}
