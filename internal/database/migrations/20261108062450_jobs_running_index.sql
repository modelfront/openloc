-- +goose NO TRANSACTION
-- +goose Up
-- The jobs whose pipeline is queued or running, by last update: what
-- CountStuckJobs reads on every metrics scrape. Partial, with the query's own
-- predicate, so the finished jobs and the many whose pipeline is complete but
-- that stay in_progress while they wait on a person are out of it.
--
-- CONCURRENTLY keeps writes flowing while the index builds, and cannot run
-- inside a transaction. A failed concurrent build leaves an invalid index
-- behind, so it is dropped first: a re-run after a partial failure builds it
-- again.
DROP INDEX CONCURRENTLY IF EXISTS idx_jobs_running_updated;
CREATE INDEX CONCURRENTLY idx_jobs_running_updated ON jobs (updated_at)
    WHERE status IN ('queued', 'in_progress')
      AND lower(coalesce(current_step, '')) NOT LIKE '%complete';

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_jobs_running_updated;
