-- +goose NO TRANSACTION
-- +goose Up
-- The indexes for 20261123125757_comment_thread_shared and
-- 20261123134917_vendor_task_return.
--
-- CONCURRENTLY builds an index with a lock that lets reads and writes go on;
-- it may not run inside a transaction with the ALTER that added the columns,
-- which is why the indexes are a migration of their own. A failed concurrent
-- build leaves an invalid index behind, so each is dropped first: a re-run
-- after a partial failure builds it again.

-- A vendor's open internal comment threads: what a delivery shares, and the
-- count its dialogs show.
DROP INDEX CONCURRENTLY IF EXISTS idx_segment_comments_vendor_internal;
CREATE INDEX CONCURRENTLY idx_segment_comments_vendor_internal ON segment_comments (vendor_tenant_id)
    WHERE vendor_tenant_id IS NOT NULL AND parent_id IS NULL AND shared_at IS NULL AND resolved_at IS NULL;

-- The vendor's Sent back tab and its count.
DROP INDEX CONCURRENTLY IF EXISTS idx_jsa_vendor_returned;
CREATE INDEX CONCURRENTLY idx_jsa_vendor_returned ON job_step_assignments (vendor_tenant_id)
    WHERE vendor_returned_at IS NOT NULL;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_jsa_vendor_returned;
DROP INDEX CONCURRENTLY IF EXISTS idx_segment_comments_vendor_internal;
