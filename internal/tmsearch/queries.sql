-- Queries of the TM search index's sync (outbox drain, backfill, check). The
-- outbox and the index state hold no tenant data of their own; every read of
-- translation_memory here feeds the index, which carries the tenant of each
-- entry, so these are deliberately unscoped.

-- name: GetTMIndexDBID :one
-- Internal: the database's identity, stamped on the index it builds.
SELECT db_id FROM tm_index_state;

-- name: ListTMIndexOutboxBatch :many
-- Internal: the next queued rows to drain, oldest first; parked rows
-- (attempts at the limit) are skipped.
SELECT seq, entry_id, tm_id, op, attempts, created_at, written_at
FROM tm_index_outbox
WHERE written_at IS NULL AND attempts < @max_attempts::int
ORDER BY seq
LIMIT @batch_limit::int;

-- name: ListTMIndexOutboxBatchForTMs :many
-- Internal: the next queued rows of the TMs tm_ids up to through_seq, oldest
-- first, parked rows skipped. Each TM is read through
-- idx_tm_index_outbox_tm_queued, so other TMs' backlog costs nothing. Callers pass
-- TM ids they resolved tenant-scoped.
SELECT o.seq, o.entry_id, o.tm_id, o.op, o.attempts, o.created_at, o.written_at
FROM unnest(@tm_ids::bigint[]) AS t(id)
CROSS JOIN LATERAL (
    SELECT seq, entry_id, tm_id, op, attempts, created_at, written_at
    FROM tm_index_outbox
    WHERE tm_id = t.id AND seq <= @through_seq::bigint AND written_at IS NULL AND attempts < @max_attempts::int
    ORDER BY seq
    LIMIT @batch_limit::int
) o
ORDER BY o.seq
LIMIT @batch_limit::int;

-- name: ListTMIndexOutboxQueued :many
-- Internal: which of these rows are still queued.
SELECT seq FROM tm_index_outbox WHERE seq = ANY(@seqs::bigint[]) AND written_at IS NULL;

-- name: GetTMIndexOutboxCatchUpState :one
-- Internal: how many rows of the TMs tm_ids are queued and not parked,
-- counting no further than up_to, and whether any is written but not yet
-- searchable. Callers pass TM ids they resolved tenant-scoped.
SELECT
    (SELECT count(*) FROM (
        SELECT 1 FROM tm_index_outbox
        WHERE tm_id = ANY(@tm_ids::bigint[]) AND written_at IS NULL AND attempts < @max_attempts::int
        LIMIT @up_to::int
    ) queued)::bigint AS queued,
    EXISTS (
        SELECT 1 FROM tm_index_outbox
        WHERE tm_id = ANY(@tm_ids::bigint[]) AND written_at IS NOT NULL
    ) AS written;

-- name: HasTMIndexOutboxPending :one
-- Internal: whether a row queued after after_seq waits to be drained, parked
-- rows aside.
SELECT EXISTS (SELECT 1 FROM tm_index_outbox WHERE seq > @after_seq::bigint AND written_at IS NULL AND attempts < @max_attempts::int);

-- name: GetTMIndexBackfillProgress :one
-- Internal: the Elasticsearch id of the index a backfill is filling and the
-- last entry it copied.
SELECT backfill_index, backfill_after FROM tm_index_state;

-- name: SetTMIndexBackfillProgress :exec
-- Internal: records the backfill's position after each batch.
UPDATE tm_index_state SET backfill_index = @backfill_index, backfill_after = @backfill_after;

-- name: MarkTMIndexOutboxWritten :exec
-- Internal: rows the index has taken, stamped after the write returned; they
-- stay until a refresh makes them searchable.
UPDATE tm_index_outbox SET written_at = clock_timestamp() WHERE seq = ANY(@seqs::bigint[]);

-- name: TMIndexOutboxClock :one
-- Internal: the database's clock, the time written_at is measured in.
SELECT clock_timestamp()::timestamptz;

-- name: DeleteTMIndexOutboxWrittenBefore :execrows
-- Internal: up to batch_limit rows written before a refresh that has since
-- run, so searchable. Rows another session is deleting are skipped, never
-- waited for. ARRAY(...) picks the batch once; as IN (SELECT ...) Postgres may
-- pick it again for every row of the table, which takes seconds on a large
-- queue and deletes past the limit.
DELETE FROM tm_index_outbox WHERE seq = ANY(ARRAY(
    SELECT seq FROM tm_index_outbox
    WHERE written_at < @before::timestamptz
    LIMIT @batch_limit::int
    FOR UPDATE SKIP LOCKED
));

-- name: DeleteTMIndexOutboxWrittenBeforeForTMs :execrows
-- Internal: the same for the TMs tm_ids only. Callers pass TM ids they
-- resolved tenant-scoped.
DELETE FROM tm_index_outbox WHERE seq = ANY(ARRAY(
    SELECT seq FROM tm_index_outbox
    WHERE tm_id = ANY(@tm_ids::bigint[]) AND written_at < @before::timestamptz
    LIMIT @batch_limit::int
    FOR UPDATE SKIP LOCKED
));

-- name: HasTMIndexOutboxWritten :one
-- Internal: whether any row waits for a refresh.
SELECT EXISTS (SELECT 1 FROM tm_index_outbox WHERE written_at IS NOT NULL);

-- name: BumpTMIndexOutboxAttempts :exec
-- Internal: rows the index rejected.
UPDATE tm_index_outbox SET attempts = attempts + 1 WHERE seq = ANY(@seqs::bigint[]);

-- name: ListTMIndexDocs :many
-- Internal: what the index holds for these entries. The tenant comes from the
-- entry's TM; an entry that is gone is simply not returned.
SELECT tm.id, tm.tm_id, tc.tenant_id, tm.source_language, tm.target_language, tm.source_text,
       tm.target_text, tm.status, tm.project_id
FROM translation_memory tm
JOIN tm_collections tc ON tc.id = tm.tm_id
WHERE tm.id = ANY(@ids::bigint[]);

-- name: StreamTMIndexDocs :many
-- Internal: the backfill's keyset page over every entry up to up_to_id.
SELECT tm.id, tm.tm_id, tc.tenant_id, tm.source_language, tm.target_language, tm.source_text,
       tm.target_text, tm.status, tm.project_id
FROM translation_memory tm
JOIN tm_collections tc ON tc.id = tm.tm_id
WHERE tm.id > @after_id::bigint AND tm.id <= @up_to_id::bigint
ORDER BY tm.id
LIMIT @batch_limit::int;

-- name: MaxTMEntryID :one
-- Internal: the newest entry when a backfill starts.
SELECT COALESCE(max(id), 0)::bigint FROM translation_memory;

-- name: TMIndexOutboxStats :one
-- Internal: the queue's health, for metrics and /health/complete.
SELECT
    count(*) FILTER (WHERE written_at IS NULL AND attempts < @max_attempts::int)::bigint AS pending,
    COALESCE(EXTRACT(EPOCH FROM now() - min(created_at) FILTER (WHERE written_at IS NULL AND attempts < @max_attempts::int)), 0)::float8 AS oldest_seconds,
    count(*) FILTER (WHERE attempts >= @max_attempts::int)::bigint AS parked
FROM tm_index_outbox;

-- name: MaxTMIndexOutboxSeq :one
-- Internal: the newest queued change.
SELECT COALESCE(max(seq), 0)::bigint FROM tm_index_outbox;

-- name: CountTMIndexOutboxPending :one
-- Internal: rows of these TMs queued up to through_seq and not parked. Callers
-- pass TM ids they resolved tenant-scoped.
SELECT count(*)::bigint FROM tm_index_outbox
WHERE tm_id = ANY(@tm_ids::bigint[])
  AND seq <= @through_seq::bigint
  AND written_at IS NULL
  AND attempts < @max_attempts::int;

-- name: CountTMEntriesPerTM :many
-- Internal: the consistency check's side of Postgres.
SELECT tm_id, count(*)::bigint AS entries FROM translation_memory GROUP BY tm_id ORDER BY tm_id;

-- name: SampleTMEntryIDs :many
-- Internal: a random sample of one TM's entries, for the consistency check.
SELECT id FROM translation_memory WHERE tm_id = @tm_id::bigint ORDER BY random() LIMIT @sample_size::int;

-- name: ListTMEntryIDsPage :many
-- Internal: one TM's entry ids in order, for the repair's comparison.
SELECT id FROM translation_memory
WHERE tm_id = @tm_id::bigint AND id > @after_id::bigint
ORDER BY id
LIMIT @page_size::int;

-- name: EnqueueTMIndexUpsertsForTMs :execrows
-- Internal: the repair queues every entry of these TMs again.
INSERT INTO tm_index_outbox (entry_id, tm_id, op)
SELECT id, tm_id, 'upsert' FROM translation_memory WHERE tm_id = ANY(@tm_ids::bigint[]) ORDER BY id;

-- name: EnqueueTMIndexDeletes :execrows
-- Internal: the repair removes documents whose entries are gone.
INSERT INTO tm_index_outbox (entry_id, tm_id, op)
SELECT unnest(@entry_ids::bigint[]), @tm_id::bigint, 'delete';

-- name: UnparkTMIndexOutbox :execrows
-- Internal: the repair gives parked rows one more round.
UPDATE tm_index_outbox SET attempts = 0 WHERE attempts >= @max_attempts::int;
