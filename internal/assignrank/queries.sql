-- What the ordering of assign candidates reads beyond their limits.

-- name: CountActiveJobsByAssignee :many
-- How many jobs each of the people @user_ids works on now in the projects of
-- @tenant_id: the job's current step is theirs and in progress. Without
-- @vendor_tenant_id, only the client's own tasks: a task a vendor org holds
-- says who the vendor chose, which the client never learns. With it, only the
-- tasks that vendor org holds. A person with none has no row.
SELECT jsa.assigned_to::bigint AS user_id, count(*)::int AS active_jobs
FROM job_step_assignments jsa
JOIN jobs j ON j.current_step_id = jsa.id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
WHERE jsa.assigned_to = ANY(@user_ids::bigint[])
  AND jsa.status = 'in_progress'
  AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL
  AND jsa.vendor_tenant_id IS NOT DISTINCT FROM sqlc.narg('vendor_tenant_id')::bigint
GROUP BY jsa.assigned_to;
