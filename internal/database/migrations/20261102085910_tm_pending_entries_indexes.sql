-- +goose NO TRANSACTION
-- +goose Up
-- Each statement commits on its own and none stops TM writes while it runs.
-- A failed concurrent build leaves an invalid index, so each is dropped
-- first and a re-run builds it again.
ALTER TABLE translation_memory VALIDATE CONSTRAINT translation_memory_project_id_fkey;

-- The pipeline upsert's conflict target: one confirmed human entry per
-- source, plus one pending entry per source in each project. The last key
-- part is 0 for a confirmed entry and the project for a pending one.
DROP INDEX CONCURRENTLY IF EXISTS translation_memory_human_dedupe;
CREATE UNIQUE INDEX CONCURRENTLY translation_memory_human_dedupe
    ON translation_memory (tm_id, source_language, target_language, source_hash,
                           (CASE WHEN status = 'pending' THEN project_id ELSE 0 END))
    WHERE created_by = 'human';

-- Serves the pending cleanup of a project and ON DELETE SET NULL on a purge.
DROP INDEX CONCURRENTLY IF EXISTS idx_tm_project;
CREATE INDEX CONCURRENTLY idx_tm_project
    ON translation_memory (project_id) WHERE project_id IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_tm_project;
DROP INDEX CONCURRENTLY IF EXISTS translation_memory_human_dedupe;
