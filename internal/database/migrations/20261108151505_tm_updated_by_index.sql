-- +goose NO TRANSACTION
-- +goose Up
-- TM entries by last editor: the TM browser's "Edited by" filter pages one
-- editor's entries by id, and its picker reads a TM's distinct editors.
--
-- CONCURRENTLY keeps writes flowing while the index builds, and cannot run
-- inside a transaction. A failed concurrent build leaves an invalid index
-- behind, so it is dropped first: a re-run after a partial failure builds it
-- again.
DROP INDEX CONCURRENTLY IF EXISTS idx_tm_updated_by;
CREATE INDEX CONCURRENTLY idx_tm_updated_by ON translation_memory (tm_id, updated_by, id);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_tm_updated_by;
