package tmsearch_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// statisticsOfAnEmptyQueue leaves the outbox as a new database's autovacuum
// does when it analyzes the table just after a small queue was drained: no
// rows, yet pages on disk, and no column statistics. Postgres then plans for
// one row however many an import queues next.
func statisticsOfAnEmptyQueue(t *testing.T, f *fixture) {
	t.Helper()
	t.Cleanup(func() { mustExec(t, f, "ALTER TABLE tm_index_outbox RESET (autovacuum_enabled)") })
	mustExec(t, f, "ALTER TABLE tm_index_outbox SET (autovacuum_enabled = false)")
	mustExec(t, f, "TRUNCATE tm_index_outbox")
	mustExec(t, f, "DELETE FROM pg_statistic WHERE starelid = 'tm_index_outbox'::regclass")
	mustExec(t, f, "INSERT INTO tm_index_outbox (entry_id, tm_id, op) SELECT i, 1, 'upsert' FROM generate_series(1, 60) i")
	mustExec(t, f, "DELETE FROM tm_index_outbox")
	mustExec(t, f, "ANALYZE tm_index_outbox")
	if n := testutil.CountRows(t, f.pool, "SELECT count(*) FROM pg_class WHERE oid = 'tm_index_outbox'::regclass AND reltuples = 0 AND relpages > 0"); n != 1 {
		t.Fatal("the outbox does not have the statistics of an empty table with pages")
	}
}

// Deleting a batch of searchable rows picks the batch once, not again for each
// row of the queue, and deletes no more than the batch, whatever the table's
// statistics say. The rows read are counted, not the time.
func TestIntegrationSettle_DeletePicksItsBatchOnce(t *testing.T) {
	const queued, batch = 3000, 1000
	ctx := context.Background()
	before := pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true}
	for name, del := range map[string]func(q *db.Queries) (int64, error){
		"every TM": func(q *db.Queries) (int64, error) {
			return q.DeleteTMIndexOutboxWrittenBefore(ctx, db.DeleteTMIndexOutboxWrittenBeforeParams{Before: before, BatchLimit: batch})
		},
		"one TM": func(q *db.Queries) (int64, error) {
			return q.DeleteTMIndexOutboxWrittenBeforeForTMs(ctx, db.DeleteTMIndexOutboxWrittenBeforeForTMsParams{TmIds: []int64{1}, Before: before, BatchLimit: batch})
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newDBFixture(t)
			statisticsOfAnEmptyQueue(t, f)
			mustExec(t, f, "INSERT INTO tm_index_outbox (entry_id, tm_id, op, written_at) SELECT i, 1, 'upsert', now() FROM generate_series(1, $1::int) i", queued)

			var deleted, read int64
			err := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
				start := testutil.TableRowsRead(t, tx, "tm_index_outbox")
				var err error
				deleted, err = del(db.New(tx))
				if err != nil {
					return err
				}
				read = testutil.TableRowsRead(t, tx, "tm_index_outbox") - start
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if deleted != batch {
				t.Errorf("deleted %d rows, want the batch of %d", deleted, batch)
			}
			// A few reads of the whole table are fine; one per row reads millions.
			if read < batch || read > 10*queued {
				t.Errorf("read %d rows to delete %d of %d, want at most %d", read, batch, queued, 10*queued)
			}
		})
	}
}
