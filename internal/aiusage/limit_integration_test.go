package aiusage_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"openloc/internal/aiusage"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
	"openloc/internal/testutil"
)

// countingQuerier counts how often the limiter reads a key's month totals.
type countingQuerier struct {
	db.Querier
	reads atomic.Int32
}

func (c *countingQuerier) GetAIKeyLimitState(ctx context.Context, arg db.GetAIKeyLimitStateParams) (db.GetAIKeyLimitStateRow, error) {
	c.reads.Add(1)
	return c.Querier.GetAIKeyLimitState(ctx, arg)
}

// A long run checks the limit before every call from the cached totals; the
// calls it records count in them at once, so the run stops at the limit
// without reading the totals again.
func TestIntegrationLimiter_RecordedCallsCountBeforeTheNextRead(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	tenant := testutil.SeedTenant(t, q, "LimitRun")
	key := testutil.SeedAIVendorToken(t, q, tenant.ID, "claude", "prod", "ENC(x)")
	if err := q.UpsertAIKeyLimit(context.Background(), db.UpsertAIKeyLimitParams{
		TokenID: key.ID, TenantID: tenant.ID, TokensLimit: ptr.To(int64(100)),
	}); err != nil {
		t.Fatalf("UpsertAIKeyLimit: %v", err)
	}
	cq := &countingQuerier{Querier: q}
	limits := aiusage.NewLimiter(cq, nil)
	store := aiusage.NewStore(q).WithLimiter(limits)
	ctx := aiusage.WithMeta(context.Background(), aiusage.Meta{TenantID: tenant.ID, Purpose: "mt", TokenID: key.ID})

	sent := 0
	for range 5 {
		if err := limits.Check(ctx, tenant.ID, key.ID, ""); err != nil {
			var le *aiusage.LimitError
			if !errors.As(err, &le) {
				t.Fatalf("Check = %v, want a LimitError", err)
			}
			break
		}
		sent++
		store.Record(ctx, "claude", "claude-opus-5-5", aiusage.Usage{InputTokens: 30, OutputTokens: 20})
	}
	// 50 tokens a call, input and output together: the second reaches 100.
	// Input alone would let four through.
	if sent != 2 {
		t.Errorf("sent %d calls of 50 tokens under a limit of 100, want 2", sent)
	}
	if n := cq.reads.Load(); n != 1 {
		t.Errorf("read the totals %d times, want 1: the cache counts the recorded calls", n)
	}
}
