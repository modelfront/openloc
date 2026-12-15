package metrics

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// HistoryKindsForTest returns every history kind the registry places.
func HistoryKindsForTest() []string {
	return append(append([]string{}, originKinds...), statusKinds...)
}

// HistoryMeasuresForTest lists the measures read from translation_history.
func HistoryMeasuresForTest() []string {
	var out []string
	for name, m := range measures {
		if m.from == historyGraph {
			out = append(out, name)
		}
	}
	return out
}

// CompileForTest returns the SQL and arguments Run would execute.
func CompileForTest(tenantID int64, req Request) (string, []any, error) {
	c, err := compile(Scope{TenantID: tenantID}, req)
	if err != nil {
		return "", nil, err
	}
	return c.sql, c.args, nil
}

// WithSlotForTest runs fn holding one of pool's metric-query slots.
func WithSlotForTest(ctx context.Context, pool *pgxpool.Pool, fn func() error) error {
	return withSlot(ctx, pool, fn)
}

// SlotsForTest is how many metric queries pool runs at once.
func SlotsForTest(pool *pgxpool.Pool) int { return slotsFor(pool) }

// SetSlotWaitForTest shortens how long a query waits for a slot.
func SetSlotWaitForTest(d time.Duration) (restore func()) {
	slotsMu.Lock()
	defer slotsMu.Unlock()
	old := slotWait
	slotWait = d
	for _, s := range slots {
		s.SetWait(d)
	}
	return func() {
		slotsMu.Lock()
		defer slotsMu.Unlock()
		slotWait = old
		for _, s := range slots {
			s.SetWait(old)
		}
	}
}
