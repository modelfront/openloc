package testutil

import (
	"context"
	"testing"
	"time"
)

// A row a late writer commits while the wipe runs is wiped with its tenant,
// not left behind pointing at a tenant that is gone.
func TestIntegrationWipe_RowCommittedDuringTheWipe(t *testing.T) {
	pool, q, _ := SetupTestDB(t)
	ctx := context.Background()
	tenant := SeedTenant(t, q, "Late Writer")

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after Commit
	if _, err := tx.Exec(ctx, `INSERT INTO mcp_tool_calls (tenant_id, tool, outcome) VALUES ($1, 'late', 'ok')`, tenant.ID); err != nil {
		t.Fatal(err)
	}

	wiped := make(chan struct{})
	go func() {
		defer close(wiped)
		truncateAll(t, pool)
	}()
	WaitForWithin(t, 10*time.Second, func() bool {
		return CountRows(t, pool, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`) == 1
	}, "the wipe to wait on the open insert")
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	<-wiped

	if n := CountRows(t, pool, `SELECT count(*) FROM mcp_tool_calls`); n != 0 {
		t.Errorf("%d row(s) left in mcp_tool_calls after the wipe, want 0", n)
	}
}
