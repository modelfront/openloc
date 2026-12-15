package limiter

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"
)

var errBusy = errors.New("busy")

func mustAcquire(t *testing.T, l *Limiter, key, n int64) func() {
	t.Helper()
	release, err := l.Acquire(context.Background(), key, n)
	if err != nil {
		t.Fatalf("Acquire(key %d, %d): %v", key, n, err)
	}
	return release
}

// waitQueued waits until l holds n waiters. A waiter is pushed and granted
// under one lock, so a request still queued here has been refused room.
func waitQueued(t *testing.T, l *Limiter, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		l.mu.Lock()
		got := l.waiters.Len()
		l.mu.Unlock()
		if got == n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("waiters = %d, want %d", got, n)
		}
		runtime.Gosched()
	}
}

// acquireAsync starts Acquire in a goroutine; the channel gets its result.
// A granted request holds its units until the test ends.
func acquireAsync(t *testing.T, ctx context.Context, l *Limiter, key, n int64) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	end := make(chan struct{})
	t.Cleanup(func() { close(end) })
	go func() {
		r, err := l.Acquire(ctx, key, n)
		done <- err
		if err == nil {
			<-end
			r()
		}
	}()
	return done
}

// result waits for an acquire started by acquireAsync.
func result(t *testing.T, done <-chan error, what string) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: still waiting", what)
		return nil
	}
}

func TestAcquire_BusyAfterTheWait(t *testing.T) {
	l := New(2, 0, 20*time.Millisecond, errBusy)
	mustAcquire(t, l, 0, 2)
	if _, err := l.Acquire(context.Background(), 0, 1); !errors.Is(err, errBusy) {
		t.Fatalf("full limiter: err = %v, want busy", err)
	}
}

func TestAcquire_ContextErrorFirst(t *testing.T) {
	l := New(1, 0, time.Minute, errBusy)
	mustAcquire(t, l, 0, 1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := l.Acquire(ctx, 0, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestAcquire_ReleaseWakesAWaiterAndIsIdempotent(t *testing.T) {
	l := New(1, 0, time.Second, errBusy)
	release := mustAcquire(t, l, 0, 1)
	done := make(chan error, 1)
	go func() {
		r, err := l.Acquire(context.Background(), 0, 1)
		if err == nil {
			r()
		}
		done <- err
	}()
	waitQueued(t, l, 1)
	release()
	release()
	if err := result(t, done, "waiter"); err != nil {
		t.Fatalf("waiter: %v", err)
	}
	// A double release must not leave extra room.
	mustAcquire(t, l, 0, 1)
	if _, err := l.Acquire(context.Background(), 0, 1); !errors.Is(err, errBusy) {
		t.Fatalf("after one acquire of a size-1 limiter: err = %v, want busy", err)
	}
}

// A key at its share is busy while another key still gets in.
func TestAcquire_KeyAtItsShareWaitsOthersGetIn(t *testing.T) {
	l := New(3, 2, 20*time.Millisecond, errBusy)
	mustAcquire(t, l, 7, 1)
	mustAcquire(t, l, 7, 1)
	if _, err := l.Acquire(context.Background(), 7, 1); !errors.Is(err, errBusy) {
		t.Fatalf("third unit for one key: err = %v, want busy", err)
	}
	mustAcquire(t, l, 8, 1)
}

// A key holding nothing may take more than its share, so a large request
// runs; its second large request waits, and other keys go ahead of it.
func TestAcquire_LargeRequestRunsAloneForItsKey(t *testing.T) {
	l := New(10, 5, time.Minute, errBusy)
	big := mustAcquire(t, l, 1, 8)
	second := acquireAsync(t, context.Background(), l, 1, 8)
	waitQueued(t, l, 1)
	// Key 2 queues behind key 1's waiter in time, yet is served first.
	if err := result(t, acquireAsync(t, context.Background(), l, 2, 2), "other key"); err != nil {
		t.Fatalf("other key behind a waiter over its share: %v", err)
	}
	// Key 1's second large request is still queued.
	waitQueued(t, l, 1)
	big()
	if err := result(t, second, "second large request"); err != nil {
		t.Fatalf("second large request after the first: %v", err)
	}
}

// A key's waiter held back by its share keeps its place among the key's own
// requests: the key's later small requests wait behind it, so its holdings
// drain and it runs, while another key is served meanwhile.
func TestAcquire_KeyOverItsShareKeepsItsOrder(t *testing.T) {
	l := New(10, 5, time.Minute, errBusy)
	held := mustAcquire(t, l, 1, 2)
	large := acquireAsync(t, context.Background(), l, 1, 8)
	waitQueued(t, l, 1)
	acquireAsync(t, context.Background(), l, 1, 1)
	waitQueued(t, l, 2)

	if err := result(t, acquireAsync(t, context.Background(), l, 2, 2), "other key"); err != nil {
		t.Fatalf("other key: %v", err)
	}
	// Both of key 1's requests are still queued.
	waitQueued(t, l, 2)

	held()
	if err := result(t, large, "large request"); err != nil {
		t.Fatalf("large request once its key drained: %v", err)
	}
	// The large request now holds 8, so the small one is over the share.
	waitQueued(t, l, 1)
}

// A waiter that gives up while queued lets the waiters behind it through.
func TestAcquire_CancelledWaiterLetsTheNextOneIn(t *testing.T) {
	l := New(4, 0, time.Minute, errBusy)
	mustAcquire(t, l, 0, 3)
	ctx, cancel := context.WithCancel(context.Background())
	large := acquireAsync(t, ctx, l, 1, 4)
	waitQueued(t, l, 1)
	small := acquireAsync(t, context.Background(), l, 2, 1)
	waitQueued(t, l, 2)

	cancel()
	if err := result(t, large, "cancelled request"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled request: err = %v, want context.Canceled", err)
	}
	if err := result(t, small, "small request"); err != nil {
		t.Fatalf("small request behind a cancelled one: %v", err)
	}
}

// Waiters that fit their share are served in arrival order: a large request
// is not passed by later small ones.
func TestAcquire_ArrivalOrderAmongFittingWaiters(t *testing.T) {
	l := New(4, 0, time.Minute, errBusy)
	held := mustAcquire(t, l, 0, 1)
	large := acquireAsync(t, context.Background(), l, 1, 4)
	waitQueued(t, l, 1)
	acquireAsync(t, context.Background(), l, 2, 1)
	// The small request fits the free room, yet stays queued.
	waitQueued(t, l, 2)

	held()
	if err := result(t, large, "large request"); err != nil {
		t.Fatalf("large request: %v", err)
	}
	// The large request takes all 4 units; the small one waits.
	waitQueued(t, l, 1)
}

func TestHoldForTesting(t *testing.T) {
	l := New(3, 0, time.Second, errBusy)
	release := l.HoldForTesting(10 * time.Millisecond)
	if _, err := l.Acquire(context.Background(), 0, 1); !errors.Is(err, errBusy) {
		t.Fatalf("while held: err = %v, want busy", err)
	}
	release()
	release()
	mustAcquire(t, l, 0, 3)
}
