package limiter

import (
	"context"
	"time"
)

// HoldForTesting takes the whole capacity and makes a request wait at most
// wait for room, until release, which may be called more than once. Tests in
// other packages use it to see how callers answer the busy error.
func (l *Limiter) HoldForTesting(wait time.Duration) (release func()) {
	free, err := l.Acquire(context.Background(), 0, l.size)
	if err != nil {
		panic(err)
	}
	old := l.SetWait(wait)
	return func() {
		l.SetWait(old)
		free()
	}
}
