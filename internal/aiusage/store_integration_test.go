package aiusage_test

import (
	"context"
	"testing"

	"openloc/internal/aiusage"
	"openloc/internal/testutil"
)

// A call's cache tokens land in their own columns beside the totals, so spend
// reports can tell cached input from the rest.
func TestIntegrationStore_RecordsCacheTokens(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	tenant := testutil.SeedTenant(t, q, "UsageCache")
	ctx := aiusage.WithMeta(context.Background(), aiusage.Meta{TenantID: tenant.ID, Purpose: "mt"})

	aiusage.NewStore(q).Record(ctx, "claude", "claude-sonnet-5", aiusage.Usage{
		InputTokens: 3050, OutputTokens: 7, CacheReadTokens: 2000, CacheWriteTokens: 1000,
	})

	var input, output, read, write int64
	if err := pool.QueryRow(context.Background(),
		`SELECT input_tokens, output_tokens, cache_read_tokens, cache_write_tokens
		   FROM ai_usage_events WHERE tenant_id = $1`, tenant.ID,
	).Scan(&input, &output, &read, &write); err != nil {
		t.Fatalf("read usage row: %v", err)
	}
	if input != 3050 || output != 7 || read != 2000 || write != 1000 {
		t.Errorf("stored %d/%d/%d/%d, want 3050/7/2000/1000", input, output, read, write)
	}
}
