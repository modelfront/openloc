package testutil_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/testutil"
)

// plannedRows is how many rows the planner expects a full read of table to
// return.
func plannedRows(t *testing.T, pool *pgxpool.Pool, table string) float64 {
	t.Helper()
	var raw []byte
	if err := pool.QueryRow(context.Background(), "EXPLAIN (FORMAT JSON) SELECT 1 FROM "+table).Scan(&raw); err != nil {
		t.Fatalf("explain %s: %v", table, err)
	}
	var out []struct {
		Plan struct {
			PlanRows float64 `json:"Plan Rows"`
		} `json:"Plan"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out) == 0 {
		t.Fatalf("parse explain output for %s: %v", table, err)
	}
	return out[0].Plan.PlanRows
}

// The wipe between tests deletes rows and keeps the pages. An ANALYZE that
// lands on the emptied tables (autovacuum runs one whenever it likes) records
// "0 rows in N pages", and the planner then takes each table for one row
// however many are loaded next. A per-row trigger that joins them, as the
// one on translation_history does, then reads every segment for every row
// written. The bulk seed has to leave the planner knowing what it loaded.
func TestIntegrationSeedSegmentsBulk_PlannerSeesTheLoadedRows(t *testing.T) {
	const n = 2000
	ctx := context.Background()
	seed := func() *pgxpool.Pool {
		pool, q, cleanup := testutil.SetupTestDB(t)
		t.Cleanup(cleanup)
		tenant := testutil.SeedTenant(t, q, "BulkSeedTenant")
		project := testutil.SeedProject(t, q, tenant.ID, "Bulk seed", "en", []string{"de"})
		file := testutil.SeedFile(t, q, project.ID, "bulk.txt", "txt")
		testutil.SeedSegmentsBulk(t, pool, file.ID, "de", 0, n, "Ziel")
		return pool
	}

	// Fill the tables, wipe them, and analyze while they are empty.
	seed()
	pool, _, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	if _, err := pool.Exec(ctx, `ANALYZE segments, translations`); err != nil {
		t.Fatalf("analyze: %v", err)
	}

	pool = seed()
	for _, table := range []string{"segments", "translations"} {
		if got := plannedRows(t, pool, table); got < n/2 {
			t.Errorf("planner expects %.0f rows in %s after a bulk seed of %d", got, table, n)
		}
	}
}
