-- name: CountStuckJobs :one
-- Internal: a count across every tenant, for the operators' metrics; no row
-- leaves this query. A job is stuck when its pipeline is queued or running
-- (the predicate of pipeline.IsPipelineRunning) and the row has not changed
-- for an hour: a live run bumps updated_at at least once per 30-segment
-- chunk. Jobs of deleted projects are left out, since nobody waits on them.
SELECT count(*)::bigint FROM jobs j
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
WHERE j.status IN ('queued', 'in_progress')
  AND lower(coalesce(j.current_step, '')) NOT LIKE '%complete'
  AND j.updated_at < now() - interval '1 hour'
  AND p.deleted_at IS NULL;
