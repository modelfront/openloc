package metrics

import (
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// HoldSlotsForTesting takes every metric-query slot of pool, without using a
// connection, and makes a query wait at most wait for one, until release,
// which may be called more than once. Tests in other packages use it to see
// how their callers answer ErrBusy.
func HoldSlotsForTesting(pool *pgxpool.Pool, wait time.Duration) (release func()) {
	return slotsOf(pool).HoldForTesting(wait)
}
