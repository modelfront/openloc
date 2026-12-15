package tmsearch_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"openloc/internal/tmsearch"
)

// A backfill frees its lock before it returns even while its session is still
// open, as a server that has not yet ended a closed connection keeps it, so
// the next backfill (a restart, the next queued task) starts at once.
func TestIntegrationBackfill_FreesItsLockWhileItsSessionStaysOpen(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	// Keep each backfill's session open, as a slow server would, until the
	// test ends.
	var open []*pgx.Conn
	tmsearch.SetCloseBackfillConn(t, func(c *pgx.Conn) error {
		open = append(open, c)
		return nil
	})
	t.Cleanup(func() {
		for _, c := range open {
			_ = c.Close(context.Background())
		}
	})

	if err := f.ix.Backfill(ctx); err != nil {
		t.Fatalf("first backfill: %v", err)
	}
	var held int
	// A bigint advisory key shows as classid (high 32 bits) and objid (low).
	// Advisory locks are per database, and pg_locks lists every database of
	// the server: other packages' backfills hold the same key in theirs.
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM pg_locks
		WHERE locktype = 'advisory' AND (classid::bigint << 32 | objid::bigint) = $1
		  AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`, tmsearch.BackfillLockKeyForTest).Scan(&held); err != nil {
		t.Fatal(err)
	}
	if held != 0 {
		t.Fatalf("the backfill returned with its lock still held by its open session")
	}
	if err := f.ix.Backfill(ctx); err != nil {
		t.Fatalf("backfill right after the first: %v", err)
	}
}
