-- +goose NO TRANSACTION
-- +goose Up
-- Indexes over the pending entries alone, a small share of a TM. Built
-- without stopping TM writes; a failed build leaves an invalid index, so
-- each is dropped first and a re-run builds it again.

-- A TM's pending entries in id order: the TM browser's Pending filter, the
-- pending count beside a TM's size and the pending-only TMX export.
DROP INDEX CONCURRENTLY IF EXISTS idx_tm_pending;
CREATE INDEX CONCURRENTLY idx_tm_pending
    ON translation_memory (tm_id, id) WHERE status = 'pending';

-- The pending entries' projects: the sweep finds those of completed projects
-- without reading the rows.
DROP INDEX CONCURRENTLY IF EXISTS idx_tm_pending_project;
CREATE INDEX CONCURRENTLY idx_tm_pending_project
    ON translation_memory (project_id) WHERE status = 'pending';

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_tm_pending_project;
DROP INDEX CONCURRENTLY IF EXISTS idx_tm_pending;
