-- +goose NO TRANSACTION
-- +goose Up
-- The portal send sweep looks for the few requests with a send still open.
-- Partial, with the sweep's own predicate, so it holds only those rows and
-- stays nearly empty.
--
-- CONCURRENTLY keeps writes flowing while the index builds, and cannot run
-- inside a transaction. A failed concurrent build leaves an invalid index
-- behind, so it is dropped first: a re-run after a partial failure builds it
-- again.
DROP INDEX CONCURRENTLY IF EXISTS projects_portal_sends_open;
CREATE INDEX CONCURRENTLY projects_portal_sends_open
    ON projects (portal_send_opened_at) WHERE portal_sends_open > 0;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS projects_portal_sends_open;
