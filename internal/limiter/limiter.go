// Package limiter bounds how much of a scarce resource (database connections,
// disk spool, parse memory) callers use at once.
package limiter

import (
	"container/list"
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// Limiter hands out units of a fixed capacity. A caller waits a bounded time
// for room; it gets its own context's error when that ends first, else the
// limiter's busy error, which the caller turns into a 503 or a retry.
//
// A request names a key (a tenant id). With a per-key share set, a key holds
// at most that many units, except that a key holding nothing may always take
// one request of any size: a file larger than the share still runs, alone for
// its key. A waiter held back by its own key's share is passed over, and so
// are that key's later waiters: other keys go ahead, the key's own requests
// keep their order, and its holdings drain until the held-back one runs.
// Among the rest, waiters are served in arrival order, so a large request is
// not starved by a stream of small ones. Key 0 has no share.
type Limiter struct {
	size  int64
	share int64
	busy  error
	wait  atomic.Int64

	mu      sync.Mutex
	cur     int64
	held    map[int64]int64
	waiters list.List // of *waiter
}

type waiter struct {
	key, n int64
	ready  chan struct{}
}

// New returns a limiter of size units. share is the most one key may hold
// (0: no share); wait is how long Acquire waits for room before busy.
func New(size, share int64, wait time.Duration, busy error) *Limiter {
	l := &Limiter{size: size, share: share, busy: busy, held: map[int64]int64{}}
	l.wait.Store(int64(wait))
	return l
}

// Size is the limiter's capacity.
func (l *Limiter) Size() int64 { return l.size }

// SetWait changes how long Acquire waits and returns the previous wait.
func (l *Limiter) SetWait(d time.Duration) time.Duration {
	return time.Duration(l.wait.Swap(int64(d)))
}

// Acquire waits for n units for key and returns their release, which may be
// called more than once. n above the capacity takes all of it.
func (l *Limiter) Acquire(ctx context.Context, key, n int64) (release func(), err error) {
	n = min(max(n, 1), l.size)
	w := &waiter{key: key, n: n, ready: make(chan struct{})}
	l.mu.Lock()
	elem := l.waiters.PushBack(w)
	l.grant()
	l.mu.Unlock()
	select {
	case <-w.ready:
		return l.releaser(key, n), nil
	default:
	}

	timer := time.NewTimer(time.Duration(l.wait.Load()))
	defer timer.Stop()
	select {
	case <-w.ready:
		return l.releaser(key, n), nil
	case <-ctx.Done():
		err = ctx.Err()
	case <-timer.C:
		err = l.busy
	}
	l.mu.Lock()
	select {
	case <-w.ready:
		// Granted while giving up: hand the units back.
		l.mu.Unlock()
		l.releaser(key, n)()
		return nil, err
	default:
	}
	l.waiters.Remove(elem)
	l.grant()
	l.mu.Unlock()
	return nil, err
}

// overShare reports whether n more units would put key over its share.
func (l *Limiter) overShare(key, n int64) bool {
	if key == 0 || l.share == 0 {
		return false
	}
	h := l.held[key]
	return h > 0 && h+n > l.share
}

func (l *Limiter) take(key, n int64) {
	l.cur += n
	if key != 0 {
		l.held[key] += n
	}
}

func (l *Limiter) releaser(key, n int64) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			l.cur -= n
			if key != 0 {
				if l.held[key] -= n; l.held[key] <= 0 {
					delete(l.held, key)
				}
			}
			l.grant()
		})
	}
}

// grant wakes waiters in order: one over its key's share is passed over with
// every later waiter of that key, and the first other waiter that does not
// fit the free room stops the pass. Callers hold mu.
func (l *Limiter) grant() {
	var passed map[int64]bool
	for e := l.waiters.Front(); e != nil; {
		next := e.Next()
		w := e.Value.(*waiter)
		if passed[w.key] || l.overShare(w.key, w.n) {
			if passed == nil {
				passed = map[int64]bool{}
			}
			passed[w.key] = true
			e = next
			continue
		}
		if l.cur+w.n > l.size {
			return
		}
		l.take(w.key, w.n)
		l.waiters.Remove(e)
		close(w.ready)
		e = next
	}
}
