-- name: ListTaskParts :many
-- Internal: the caller resolved the job tenant-scoped and checked the task is
-- its own (Service.taskOfJob), as for every query in this file. The parts of
-- one task in file order, with their assignee.
SELECT sp.*, u.name AS assignee_name, u.email AS assignee_email
FROM job_step_parts sp
LEFT JOIN users u ON u.id = sp.assigned_to
WHERE sp.job_step_assignment_id = @task_id
ORDER BY sp.start_position;

-- name: ListTaskPartProgress :many
-- Internal: the rows, words and confirmed rows of each part of a task. A
-- job's rows are the segments with a translation in its language, so a
-- shared segment a split or join replaced in this language is left out.
WITH parts AS (
    SELECT sp.id, sp.start_position,
           LEAD(sp.start_position) OVER (ORDER BY sp.start_position) AS next_start
    FROM job_step_parts sp
    WHERE sp.job_step_assignment_id = @task_id
)
SELECT parts.id AS part_id,
       COUNT(t.id)::int AS segments,
       COALESCE(SUM(s.word_count) FILTER (WHERE t.id IS NOT NULL), 0)::int AS words,
       COUNT(t.id) FILTER (WHERE t.status <> 'needs_review')::int AS confirmed
FROM parts
LEFT JOIN segments s ON s.file_id = @file_id AND s.position >= parts.start_position
     AND (parts.next_start IS NULL OR s.position < parts.next_start)
LEFT JOIN translations t ON t.segment_id = s.id AND t.target_language = @target_language
GROUP BY parts.id;

-- name: ListJobPositionWords :many
-- Internal: the words of each segment position of a job, in file order: what
-- a split into parts is measured on.
SELECT s.position, COALESCE(SUM(s.word_count), 0)::int AS words
FROM segments s
JOIN translations t ON t.segment_id = s.id AND t.target_language = @target_language
WHERE s.file_id = @file_id
GROUP BY s.position
ORDER BY s.position;

-- name: LockTaskForParts :one
-- Internal: the task row, locked, so two writes of its parts queue.
SELECT id, status, assigned_to, vendor_tenant_id
FROM job_step_assignments
WHERE id = @task_id
FOR UPDATE;

-- name: DeleteTaskPartsExcept :exec
-- Internal: the task's parts that are not among @keep_ids. A part is an
-- assignment row, so it is deleted, not marked.
DELETE FROM job_step_parts
WHERE job_step_assignment_id = @task_id AND NOT (id = ANY(@keep_ids::bigint[]));

-- name: UpdateTaskPart :exec
-- Internal: a part of the task gets a new start, assignee or deadline.
UPDATE job_step_parts
SET start_position = @start_position, assigned_to = sqlc.narg('assigned_to'),
    deadline = sqlc.narg('deadline'), updated_at = now()
WHERE id = @id AND job_step_assignment_id = @task_id;

-- name: InsertTaskPart :exec
-- Internal: a new part of the task.
INSERT INTO job_step_parts (job_step_assignment_id, start_position, assigned_to, deadline)
VALUES (@task_id, @start_position, sqlc.narg('assigned_to'), sqlc.narg('deadline'));

-- name: ClearTaskAssignee :exec
-- Internal: a split task has no assignee of its own; its parts have.
UPDATE job_step_assignments SET assigned_to = NULL WHERE id = @task_id;

-- name: GetTaskPart :one
-- Internal: one part of the task, locked, so a completion and a split
-- change queue.
SELECT * FROM job_step_parts
WHERE id = @id AND job_step_assignment_id = @task_id
FOR UPDATE;

-- name: SetTaskPartStatus :exec
-- Internal: a part is completed (by @by) or reopened (status open, @by NULL).
UPDATE job_step_parts
SET status = @status,
    completed_at = CASE WHEN @status = 'completed' THEN now() END,
    completed_by = sqlc.narg('by'),
    updated_at = now()
WHERE id = @id AND job_step_assignment_id = @task_id;

-- name: CountOpenTaskParts :one
-- Internal: how many parts of the task are still open.
SELECT count(*)::int FROM job_step_parts
WHERE job_step_assignment_id = @task_id AND status = 'open';

-- name: CompleteOpenTaskParts :exec
-- Internal: a manager completes the whole split task: its open parts are
-- completed with it.
UPDATE job_step_parts
SET status = 'completed', completed_at = now(), completed_by = sqlc.narg('by'), updated_at = now()
WHERE job_step_assignment_id = @task_id AND status = 'open';

-- name: ReopenUnfinishedTaskParts :exec
-- Internal: the caller locked the job. A step sent back reopens, and so do
-- the steps between: the parts of every task of the job that is not
-- completed open again.
UPDATE job_step_parts sp
SET status = 'open', completed_at = NULL, completed_by = NULL, updated_at = now()
FROM job_step_assignments jsa
WHERE jsa.id = sp.job_step_assignment_id AND jsa.job_id = @job_id
  AND jsa.status <> 'completed' AND sp.status = 'completed';

-- name: ListOpenPartHolders :many
-- Internal: the people who hold an open part of the task, each once.
SELECT DISTINCT assigned_to::bigint FROM job_step_parts
WHERE job_step_assignment_id = @task_id AND status = 'open' AND assigned_to IS NOT NULL
ORDER BY 1;
