-- +goose NO TRANSACTION
-- +goose Up
-- The editor upsert's conflict target: one confirmed editor entry per
-- source, plus one pending entry per source in each project. An editor entry
-- is one with origin 'editor', or one written with the marker created_by =
-- 'human' before the origin column. Code that names only the marker
-- (translation_memory_human_dedupe) infers this index as well, so the two
-- serve side by side. The rows of both are the same today, so the build
-- cannot meet a duplicate. A failed concurrent build leaves an invalid index,
-- so it is dropped first and a re-run builds it again.
DROP INDEX CONCURRENTLY IF EXISTS translation_memory_editor_dedupe;
-- deploy-safe: every origin 'editor' row has created_by 'human', so this index holds the same rows and key as translation_memory_human_dedupe, and the upserts that name only the marker infer it too.
CREATE UNIQUE INDEX CONCURRENTLY translation_memory_editor_dedupe
    ON translation_memory (tm_id, source_language, target_language, source_hash,
                           (CASE WHEN status = 'pending' THEN project_id ELSE 0 END))
    WHERE created_by = 'human' OR origin = 'editor';

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS translation_memory_editor_dedupe;
