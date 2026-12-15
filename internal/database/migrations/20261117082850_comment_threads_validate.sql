-- +goose NO TRANSACTION
-- +goose Up
-- The second half of 20261116120537_comment_threads: validate the thread
-- constraints it added NOT VALID, and index replies by their thread.
--
-- VALIDATE CONSTRAINT scans with a lock that lets reads and writes go on, and
-- CONCURRENTLY builds the index the same way; neither may run inside a
-- transaction with the ALTER that added the columns, which is why they are a
-- migration of their own. A failed concurrent build leaves an invalid index
-- behind, so it is dropped first: a re-run after a partial failure builds it
-- again.
ALTER TABLE segment_comments VALIDATE CONSTRAINT segment_comments_parent_fk;
ALTER TABLE segment_comments VALIDATE CONSTRAINT segment_comments_resolved_by_fk;
ALTER TABLE segment_comments VALIDATE CONSTRAINT segment_comments_resolved_on_thread;
ALTER TABLE segment_comments VALIDATE CONSTRAINT segment_comments_anchor;
DROP INDEX CONCURRENTLY IF EXISTS idx_segment_comments_parent;
CREATE INDEX CONCURRENTLY idx_segment_comments_parent ON segment_comments (parent_id)
    WHERE parent_id IS NOT NULL;

-- +goose Down
-- A validated constraint stays valid; only the index goes.
DROP INDEX CONCURRENTLY IF EXISTS idx_segment_comments_parent;
