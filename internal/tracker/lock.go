package tracker

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/logging"
)

// Locker keeps two sync runs apart, across replicas: a second run that starts
// while one is going does nothing, so changes never go out of order.
type Locker interface {
	// TryLock takes the lock when it is free; unlock gives it back.
	TryLock(ctx context.Context) (unlock func(), ok bool, err error)
}

// syncLockKey is the Postgres advisory lock of the sync run.
const syncLockKey = 7_412_003_119

// PoolLocker is a Postgres session advisory lock, held on one connection for
// the run.
type PoolLocker struct{ pool *pgxpool.Pool }

// NewPoolLocker returns the run lock over pool.
func NewPoolLocker(pool *pgxpool.Pool) *PoolLocker { return &PoolLocker{pool: pool} }

func (l *PoolLocker) TryLock(ctx context.Context) (func(), bool, error) {
	conn, err := l.pool.Acquire(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("tracker sync lock: %w", err)
	}
	var ok bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", int64(syncLockKey)).Scan(&ok); err != nil {
		conn.Release()
		return nil, false, fmt.Errorf("tracker sync lock: %w", err)
	}
	if !ok {
		conn.Release()
		return nil, false, nil
	}
	return func() {
		// Detached: the run's context may be done, and the lock must go.
		if _, err := conn.Exec(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", int64(syncLockKey)); err != nil {
			logging.Warn(ctx, err, "releasing the tracker sync lock failed", "tracker-sync-unlock-failed")
			// A connection still holding the lock must not go back to the pool.
			_ = conn.Conn().Close(context.WithoutCancel(ctx)) //nolint:errcheck // closing a broken connection
		}
		conn.Release()
	}, true, nil
}
