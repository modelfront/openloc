package metrics

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/limiter"
	"openloc/internal/promexport"
)

// ErrBusy is a metric query that found every slot taken for slotWait. The
// dashboard answers it with a 503: the chart can be loaded again.
var ErrBusy = errors.New("metrics: too many charts are loading")

// BusyMessage is what a person or the assistant is told on ErrBusy.
const BusyMessage = "Too many charts are loading right now. Try again in a moment."

// slotWait is how long a metric query waits for a slot before ErrBusy.
var slotWait = queryTimeout

// slots holds, per pool, the metric queries running on it. A dashboard page
// loads many charts at once, and a slow chart query holds its connection up
// to queryTimeout; the slots keep two thirds of the pool for the editor, the
// API and the workers.
var (
	slotsMu sync.Mutex
	slots   = map[*pgxpool.Pool]*limiter.Limiter{}
)

// slotsFor is how many metric queries pool runs at once: a third of its
// connections, at least one.
func slotsFor(pool *pgxpool.Pool) int {
	return max(1, int(pool.Config().MaxConns)/3)
}

func slotsOf(pool *pgxpool.Pool) *limiter.Limiter {
	slotsMu.Lock()
	defer slotsMu.Unlock()
	s, ok := slots[pool]
	if !ok {
		s = limiter.New(int64(slotsFor(pool)), 0, slotWait, ErrBusy)
		slots[pool] = s
	}
	return s
}

var (
	slotWaitSeconds = promexport.NewHistogram("metric_query_slot_wait_seconds",
		"Time a dashboard or chat metric query waited for a slot.", nil)
	slotRejections = promexport.NewCounter("metric_query_slot_rejections_total",
		"Metric queries refused because every slot stayed taken.")
	queryDuration = promexport.NewHistogramVec("metric_query_duration_seconds",
		"Time a metric query held its database connection, by measure.", nil, "measure")
)

// withSlot runs fn while holding one of pool's metric-query slots. A caller
// that goes away while waiting gets its context's error; one that waits
// slotWait gets ErrBusy.
func withSlot(ctx context.Context, pool *pgxpool.Pool, fn func() error) error {
	start := time.Now()
	release, err := slotsOf(pool).Acquire(ctx, 0, 1)
	if errors.Is(err, ErrBusy) {
		slotRejections.Inc()
	}
	if err != nil {
		return err
	}
	defer release()
	slotWaitSeconds.Observe(time.Since(start).Seconds())
	return fn()
}

// observeQuery records how long a query of measure ran since start.
func observeQuery(measure string, start time.Time) {
	queryDuration.WithLabelValues(measure).Observe(time.Since(start).Seconds())
}
