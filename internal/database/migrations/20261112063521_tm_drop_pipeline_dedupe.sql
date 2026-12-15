-- +goose NO TRANSACTION
-- +goose Up
-- The source-only unique index goes last. The rollout runs the migrations
-- while old pods serve, and their TM upsert names this index as its conflict
-- target, so it stays until every other migration is done. The new binary
-- cannot run beside it: a pending entry next to the confirmed one breaks it.
DROP INDEX CONCURRENTLY IF EXISTS translation_memory_pipeline_dedupe;

-- +goose Down
-- The source-only index cannot hold a pending row next to the confirmed one.
DELETE FROM translation_memory WHERE status = 'pending';
DROP INDEX CONCURRENTLY IF EXISTS translation_memory_pipeline_dedupe;
CREATE UNIQUE INDEX CONCURRENTLY translation_memory_pipeline_dedupe
    ON translation_memory (tm_id, source_language, target_language, source_hash)
    WHERE created_by = 'human';
