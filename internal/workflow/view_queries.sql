-- name: ListViewCandidateTasks :many
-- The tasks a filtered view would join, with what the join checks.
-- Tenant-scoped through the project: a task of another org is left out, so
-- the caller compares the count with the ids. No lock: the preview reads it,
-- and the creation runs it again after LockViewTasks.
SELECT jsa.id, jsa.job_id, jsa.status, jsa.assigned_to, jsa.vendor_tenant_id, jsa.workflow_step_id,
       ws.step_type, j.target_language, f.project_id,
       EXISTS (SELECT 1 FROM job_step_parts sp WHERE sp.job_step_assignment_id = jsa.id)::bool AS split,
       EXISTS (SELECT 1 FROM task_view_members m WHERE m.job_step_assignment_id = jsa.id)::bool AS in_view
FROM job_step_assignments jsa
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
WHERE jsa.id = ANY(@task_ids::bigint[]) AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL
ORDER BY jsa.id;

-- name: LockViewTasks :exec
-- Locks the tenant's tasks among @task_ids, in id order, so two creations
-- (or a creation and a split or Complete step) queue; another org's task is
-- neither locked nor waited on. The caller checks them with
-- ListViewCandidateTasks after the lock, which refuses an id left out.
SELECT jsa.id
FROM job_step_assignments jsa
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
WHERE jsa.id = ANY(@task_ids::bigint[]) AND p.tenant_id = @tenant_id
ORDER BY jsa.id
FOR UPDATE OF jsa;

-- name: PreviewViewMatch :many
-- Internal: the caller checked the tasks. The segments and words each filter
-- would take (filter_index; -1 is the rest).
SELECT m.filter_index::int AS filter_index, COALESCE(SUM(m.segments), 0)::int AS segments,
       COALESCE(SUM(m.words), 0)::int AS words
FROM task_view_match(@task_ids::bigint[], @kinds::text[], @mins::int[], @maxs::int[]) m
GROUP BY m.filter_index
ORDER BY m.filter_index;

-- name: PreviewViewMatchSpread :many
-- Internal: the caller checked the tasks. For the dialog's bar: the
-- repeated segments (the same rule as task_view_match: a non-empty source
-- text seen more than once in the tasks; the caller adds up their rows),
-- then the other segments and words at each TM match percent, highest
-- first, then those with no match (match_percent NULL).
WITH pool AS (
    SELECT s.source_text, t.tm_match_percent, s.word_count
    FROM job_step_assignments jsa
    JOIN jobs j ON j.id = jsa.job_id
    JOIN segments s ON s.file_id = j.file_id
    JOIN translations t ON t.segment_id = s.id AND t.target_language = j.target_language
    WHERE jsa.id = ANY(@task_ids::bigint[])
),
repeated AS (
    SELECT pool.source_text FROM pool WHERE pool.source_text <> ''
    GROUP BY pool.source_text HAVING count(*) > 1
)
SELECT (r.source_text IS NOT NULL)::bool AS repeated,
       pool.tm_match_percent AS match_percent,
       count(*)::int AS segments, COALESCE(SUM(pool.word_count), 0)::int AS words
FROM pool
LEFT JOIN repeated r ON r.source_text = pool.source_text
GROUP BY 1, pool.tm_match_percent
ORDER BY 1 DESC, pool.tm_match_percent DESC NULLS LAST;

-- name: InsertTaskView :one
-- Internal: the caller checked the project is the tenant's.
INSERT INTO task_views (tenant_id, project_id, target_language, workflow_step_id, created_by)
VALUES (@tenant_id, @project_id, @target_language, @workflow_step_id, sqlc.narg('created_by'))
RETURNING id;

-- name: InsertTaskViewMembers :exec
-- Internal: the caller locked and checked the tasks.
INSERT INTO task_view_members (task_view_id, job_step_assignment_id)
SELECT @view_id, unnest(@task_ids::bigint[]);

-- name: ClearViewMemberAssignees :exec
-- Internal: an initial task of a view has no assignee of its own; the
-- created tasks have.
UPDATE job_step_assignments SET assigned_to = NULL
WHERE id = ANY(@task_ids::bigint[]) AND assigned_to IS NOT NULL;

-- name: InsertTaskViewTask :one
-- Internal: one created task of a view, with its segments and words when
-- they are known (the rest task); a filtered task gets them from
-- SetTaskViewTaskCounts once its rows are in.
INSERT INTO task_view_tasks (task_view_id, task_order, kind, min_match, max_match, assigned_to, deadline, segments, words)
VALUES (@view_id, @task_order, @kind, sqlc.narg('min_match'), sqlc.narg('max_match'), sqlc.narg('assigned_to'), sqlc.narg('deadline'), @segments, @words)
RETURNING id;

-- name: MatchTaskViewRows :many
-- Internal: runs the filters over the view's tasks once: stores which
-- created task holds each position (the first match wins; a position no
-- filter takes gets no row and is in the rest task) and returns the
-- segments and words per joined task and filter (filter_index -1: the rest).
WITH matched AS MATERIALIZED (
    SELECT mt.member_task_id, mt.seg_position, mt.filter_index, mt.segments, mt.words
    FROM task_view_match(@task_ids::bigint[], @kinds::text[], @mins::int[], @maxs::int[]) AS mt(member_task_id, seg_position, filter_index, segments, words)
), stored AS (
    INSERT INTO task_view_rows (job_step_assignment_id, position, task_view_task_id)
    SELECT m.member_task_id, m.seg_position, vt.id
    FROM matched m
    JOIN task_view_tasks vt ON vt.task_view_id = @view_id AND vt.task_order = m.filter_index
    WHERE m.filter_index >= 0
)
SELECT m.member_task_id::bigint AS member_task_id, m.filter_index::int AS filter_index,
       COALESCE(SUM(m.segments), 0)::int AS segments, COALESCE(SUM(m.words), 0)::int AS words
FROM matched m
GROUP BY m.member_task_id, m.filter_index;

-- name: SetTaskViewTaskCounts :exec
-- Internal: a filtered task's segments and words, counted at creation.
UPDATE task_view_tasks SET segments = @segments, words = @words
WHERE task_view_id = @view_id AND task_order = @task_order;

-- name: SetTaskViewMemberRest :exec
-- Internal: how many segments of each joined task are in the rest task.
UPDATE task_view_members m
SET rest_segments = (@rest::int[])[array_position(@task_ids::bigint[], m.job_step_assignment_id)]
WHERE m.task_view_id = @view_id AND m.job_step_assignment_id = ANY(@task_ids::bigint[]);

-- name: GetTaskView :one
-- One view of the tenant, with its step's name.
SELECT tv.*, ws.name AS step_name
FROM task_views tv
JOIN workflow_steps ws ON ws.id = tv.workflow_step_id
JOIN projects p ON p.id = tv.project_id
WHERE tv.id = @id AND tv.tenant_id = @tenant_id AND p.deleted_at IS NULL;

-- name: LockTaskView :one
-- One view of the tenant, locked, so its creation, a completion, a change
-- and a cancel queue.
SELECT tv.id, tv.project_id, tv.state, tv.ready_at, tv.done_at, tv.segments_changed_at, tv.cancelled_by
FROM task_views tv
WHERE tv.id = @id AND tv.tenant_id = @tenant_id
FOR UPDATE;

-- name: ListProjectTaskViews :many
-- The views of a project of the tenant, newest first.
SELECT tv.*, ws.name AS step_name
FROM task_views tv
JOIN workflow_steps ws ON ws.id = tv.workflow_step_id
JOIN projects p ON p.id = tv.project_id
WHERE tv.project_id = @project_id AND tv.tenant_id = @tenant_id AND p.deleted_at IS NULL
ORDER BY tv.id DESC;

-- name: ListTaskViewTasks :many
-- Internal: the created tasks of the views, in task order, with their linguist.
SELECT vt.*, u.name AS assignee_name, u.email AS assignee_email
FROM task_view_tasks vt
LEFT JOIN users u ON u.id = vt.assigned_to
WHERE vt.task_view_id = ANY(@view_ids::bigint[])
ORDER BY vt.task_view_id, vt.task_order;

-- name: ListTaskViewMembers :many
-- Internal: the initial tasks of the views, with their job and file, by file name.
SELECT m.task_view_id, jsa.id AS task_id, jsa.job_id, jsa.status, j.file_id, f.name AS file_name
FROM task_view_members m
JOIN job_step_assignments jsa ON jsa.id = m.job_step_assignment_id
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
WHERE m.task_view_id = ANY(@view_ids::bigint[])
ORDER BY m.task_view_id, f.name, jsa.job_id;

-- name: ListTaskViewConfirmed :many
-- Internal: the confirmed segments of each created task of the views, from
-- the stored counters (task_view_progress), never from the rows.
SELECT p.task_view_task_id AS view_task_id, COALESCE(SUM(p.confirmed), 0)::int AS confirmed
FROM task_view_progress p
JOIN task_view_tasks vt ON vt.id = p.task_view_task_id
WHERE vt.task_view_id = ANY(@view_ids::bigint[])
GROUP BY p.task_view_task_id;

-- name: LockTaskViewMemberProgress :exec
-- Internal: locks one joined task's confirmed counts before they are counted
-- again; the rest of the view's counts stay free.
SELECT p.task_view_task_id FROM task_view_progress p
WHERE p.job_step_assignment_id = @task_id
ORDER BY p.task_view_task_id
FOR UPDATE;

-- name: CountTaskViewMemberProgress :exec
-- Internal: counts the confirmed segments of each created task in one joined
-- task, and stores the absolute counts (the build, then the recounts once
-- the view is ready); the translations triggers keep them in between. A
-- position with no row is in the view's rest task.
INSERT INTO task_view_progress (job_step_assignment_id, task_view_task_id, confirmed)
SELECT m.job_step_assignment_id, COALESCE(r.task_view_task_id, rest.id),
       COUNT(*) FILTER (WHERE t.status <> 'needs_review')::int
FROM task_view_members m
JOIN job_step_assignments jsa ON jsa.id = m.job_step_assignment_id
JOIN jobs j ON j.id = jsa.job_id
JOIN segments s ON s.file_id = j.file_id
JOIN translations t ON t.segment_id = s.id AND t.target_language = j.target_language
LEFT JOIN task_view_rows r ON r.job_step_assignment_id = m.job_step_assignment_id AND r.position = s.position
LEFT JOIN task_view_tasks rest ON rest.task_view_id = m.task_view_id AND rest.kind = 'rest'
WHERE m.job_step_assignment_id = @task_id AND COALESCE(r.task_view_task_id, rest.id) IS NOT NULL
GROUP BY 1, 2
ON CONFLICT (job_step_assignment_id, task_view_task_id) DO UPDATE SET confirmed = EXCLUDED.confirmed;

-- name: ListRecentReadyViews :many
-- Internal: the sweep of every tenant: the views that became ready after
-- @since, whose confirmed counts it counts again.
SELECT id, tenant_id FROM task_views
WHERE state = 'ready' AND ready_at > @since
ORDER BY id;

-- name: FailStaleCreatingViews :many
-- Internal: the sweep of every tenant: a view still being created after the
-- build's whole retry window will not be built; it fails with @reason, for
-- a manager to cancel.
UPDATE task_views SET state = 'failed', failure_reason = @reason::text, updated_at = now()
WHERE state = 'creating' AND created_at < @before
RETURNING id, tenant_id;

-- name: ListStaleCancellingViews :many
-- Internal: the sweep of every tenant: the views still being cancelled since
-- before @before, whose cancel it queues again.
SELECT id, tenant_id FROM task_views
WHERE state = 'cancelling' AND updated_at < @before
ORDER BY id;

-- name: UserMayReadTaskView :one
-- Internal: whether a user holds a created task of the view, or a task of
-- the org's own on a job of the view.
SELECT (EXISTS (SELECT 1 FROM task_view_tasks vt WHERE vt.task_view_id = @view_id AND vt.assigned_to = @user_id)
     OR EXISTS (SELECT 1 FROM task_view_members m
                JOIN job_step_assignments mt ON mt.id = m.job_step_assignment_id
                JOIN job_step_assignments x ON x.job_id = mt.job_id
                WHERE m.task_view_id = @view_id AND x.assigned_to = @user_id AND x.vendor_tenant_id IS NULL))::bool;

-- name: GetTaskViewTask :one
-- Internal: one created task of the view, locked.
SELECT * FROM task_view_tasks
WHERE id = @id AND task_view_id = @view_id
FOR UPDATE;

-- name: UpdateTaskViewTask :exec
-- Internal: a created task gets another linguist or due date.
UPDATE task_view_tasks
SET assigned_to = sqlc.narg('assigned_to'), deadline = sqlc.narg('deadline'), updated_at = now()
WHERE id = @id AND task_view_id = @view_id;

-- name: SetTaskViewTaskStatus :exec
-- Internal: a created task is completed (by @by) or reopened (status open,
-- @by NULL).
UPDATE task_view_tasks
SET status = @status,
    completed_at = CASE WHEN @status = 'completed' THEN now() END,
    completed_by = sqlc.narg('by'),
    updated_at = now()
WHERE id = @id AND task_view_id = @view_id;

-- name: ListTaskViewTaskMembers :many
-- Internal: the initial tasks that hold at least one segment of the created
-- task @view_task_id, with their state: a filtered task's through its rows
-- (idx_task_view_rows_task), the rest task's through rest_segments.
SELECT jsa.id AS task_id, jsa.job_id, jsa.status
FROM task_view_members m
JOIN job_step_assignments jsa ON jsa.id = m.job_step_assignment_id
WHERE m.task_view_id = @view_id
  AND (m.job_step_assignment_id IN (SELECT r.job_step_assignment_id FROM task_view_rows r WHERE r.task_view_task_id = @view_task_id::bigint)
       OR (m.rest_segments > 0 AND EXISTS (SELECT 1 FROM task_view_tasks vt
                                            WHERE vt.id = @view_task_id::bigint AND vt.task_view_id = m.task_view_id AND vt.kind = 'rest')))
ORDER BY jsa.id;

-- name: ListTaskViewMembersDone :many
-- Internal: the initial tasks of the view in progress, once every task the
-- view created is completed: the view's files move on together, never one
-- before the others. Each completes through the step's advance.
SELECT jsa.id AS task_id, jsa.job_id
FROM task_view_members m
JOIN job_step_assignments jsa ON jsa.id = m.job_step_assignment_id
JOIN jobs j ON j.id = jsa.job_id
WHERE m.task_view_id = @view_id AND jsa.status = 'in_progress' AND j.current_step_id = jsa.id
  AND NOT EXISTS (SELECT 1 FROM task_view_tasks vt WHERE vt.task_view_id = m.task_view_id AND vt.status = 'open')
ORDER BY jsa.id;

-- name: ListTaskViewJobsToClose :many
-- Internal: the view's jobs whose workflow has finished but that are not
-- completed yet: a completion of the view's task closes them, and a retry
-- closes what a failed try left.
SELECT j.id AS job_id
FROM task_view_members m
JOIN job_step_assignments jsa ON jsa.id = m.job_step_assignment_id
JOIN jobs j ON j.id = jsa.job_id
WHERE m.task_view_id = @view_id AND jsa.status = 'completed' AND j.current_step_id IS NULL AND j.status <> 'completed'
ORDER BY j.id;

-- name: SetTaskViewState :exec
-- Internal: the caller locked the view. Its creation finished (ready) or
-- failed, with a reason a manager reads.
UPDATE task_views SET state = @state, failure_reason = sqlc.narg('failure_reason'), updated_at = now(),
    ready_at = CASE WHEN @state = 'ready' THEN now() ELSE ready_at END
WHERE id = @id;

-- name: DeleteTaskViewRest :exec
-- Internal: the filters took every segment, so the view has no rest task.
DELETE FROM task_view_tasks WHERE task_view_id = @view_id AND kind = 'rest';

-- name: SetTaskViewCancelling :exec
-- Internal: the caller locked the view and checked it may be cancelled. The
-- worker puts its segments back, then removes it; @cancelled_by is who the
-- History line names.
UPDATE task_views SET state = 'cancelling', failure_reason = NULL, cancelled_by = sqlc.narg('cancelled_by'), updated_at = now()
WHERE id = @id;

-- name: MarkTaskViewDone :one
-- Internal: the caller locked a joined job and moves it on. Locks the view
-- and marks it done, once, while it is ready: a cancel that came first has
-- taken the view out of ready (or removed it) and the job stays; a cancel
-- that comes after is refused.
UPDATE task_views SET done_at = COALESCE(done_at, now()), updated_at = now()
WHERE id = @id AND state = 'ready'
RETURNING id;

-- name: DeleteTaskView :exec
-- Internal: the caller locked the view and put its segments back. Cancelling
-- a view removes it, its created tasks, its rows and its copies; these are
-- assignment rows, so they are deleted, not marked.
DELETE FROM task_views WHERE id = @id;

-- name: IsTaskInView :one
-- Internal: whether the task is an initial task of a filtered view.
SELECT EXISTS (SELECT 1 FROM task_view_members WHERE job_step_assignment_id = @task_id)::bool;

-- name: ReopenTaskViewTasksOfJob :exec
-- Internal: the caller locked the job. A step sent back reopens, and so do
-- the steps between: the created tasks that hold segments of an unfinished
-- initial task of the job open again.
UPDATE task_view_tasks vt
SET status = 'open', completed_at = NULL, completed_by = NULL, updated_at = now()
FROM task_view_members m
JOIN job_step_assignments jsa ON jsa.id = m.job_step_assignment_id
WHERE jsa.job_id = @job_id AND jsa.status <> 'completed'
  AND vt.task_view_id = m.task_view_id AND vt.status = 'completed'
  AND (vt.id IN (SELECT r.task_view_task_id FROM task_view_rows r WHERE r.job_step_assignment_id = m.job_step_assignment_id)
       OR (vt.kind = 'rest' AND m.rest_segments > 0));

-- name: ListReadyViewHolders :many
-- Internal: the linguists of the open created tasks of the view the task is
-- in, each once, when no initial task of that view is still waiting for an
-- earlier step: the whole view is ready then.
SELECT DISTINCT vt.assigned_to::bigint
FROM task_view_members m
JOIN task_view_tasks vt ON vt.task_view_id = m.task_view_id
JOIN task_views tv ON tv.id = m.task_view_id AND tv.state = 'ready'
WHERE m.job_step_assignment_id = @task_id AND vt.status = 'open' AND vt.assigned_to IS NOT NULL
  AND NOT EXISTS (
      SELECT 1 FROM task_view_members m2
      JOIN job_step_assignments x ON x.id = m2.job_step_assignment_id
      WHERE m2.task_view_id = m.task_view_id AND x.status = 'pending')
ORDER BY 1;

-- name: InsertTaskViewSnapshot :exec
-- Internal: the caller builds the view. A copy of every translation of the
-- view's files as it is now, for a cancel to put back; a retried build keeps
-- the first copy. The columns are the ones task_view_snapshots names.
INSERT INTO task_view_snapshots (task_view_id, translation_id, status, predict_outcome, active_text, active_rich_text, edited_by, locked, origin, tm_match_percent, qe_note, confirmed_via, step_edited, status_from_file, origin_edited, match_from_file, tm_placeables_replaced, edit_distance, editing_time_ms, ai_sent_step_id)
SELECT m.task_view_id, t.id, t.status, t.predict_outcome, t.active_text, t.active_rich_text, t.edited_by, t.locked, t.origin, t.tm_match_percent, t.qe_note, t.confirmed_via, t.step_edited, t.status_from_file, t.origin_edited, t.match_from_file, t.tm_placeables_replaced, t.edit_distance, t.editing_time_ms, t.ai_sent_step_id
FROM task_view_members m
JOIN job_step_assignments jsa ON jsa.id = m.job_step_assignment_id
JOIN jobs j ON j.id = jsa.job_id
JOIN segments s ON s.file_id = j.file_id
JOIN translations t ON t.segment_id = s.id AND t.target_language = j.target_language
WHERE m.task_view_id = @view_id
ON CONFLICT (task_view_id, translation_id) DO NOTHING;

-- name: RestoreTaskViewSnapshotBatch :one
-- Internal: the worker cancels the view and locked it. Puts up to
-- @batch_size translations of the view's files after @after back as their
-- copies have them, writes a history row for each one that changed
-- (`cleared` when the copy has no text) by the cancelling manager, and
-- removes those copies, in one statement: a batch run again finds only the
-- copies left. Returns the copies it took, how many translations changed and
-- the last translation id it took (the next batch's @after).
-- ai_sent_step_id goes back with the rest but does not count as a change on
-- its own: an AI write that sets it also sets the verdict or the score.
WITH batch AS (
    SELECT c.* FROM task_view_snapshots c
    WHERE c.task_view_id = @view_id AND c.translation_id > @after::bigint
    ORDER BY c.translation_id
    LIMIT @batch_size::int
), restored AS (
    UPDATE translations t SET
    status = c.status,
    predict_outcome = c.predict_outcome,
    active_text = c.active_text,
    active_rich_text = c.active_rich_text,
    edited_by = c.edited_by,
    locked = c.locked,
    origin = c.origin,
    tm_match_percent = c.tm_match_percent,
    qe_note = c.qe_note,
    confirmed_via = c.confirmed_via,
    step_edited = c.step_edited,
    status_from_file = c.status_from_file,
    origin_edited = c.origin_edited,
    match_from_file = c.match_from_file,
    tm_placeables_replaced = c.tm_placeables_replaced,
    edit_distance = c.edit_distance,
    editing_time_ms = c.editing_time_ms,
    ai_sent_step_id = c.ai_sent_step_id,
    in_flight_phase = NULL,
    updated_at = now()
    FROM batch c
    WHERE t.id = c.translation_id
      AND (t.status, t.predict_outcome, t.active_text, t.active_rich_text, t.edited_by, t.locked, t.origin, t.tm_match_percent, t.qe_note, t.confirmed_via, t.step_edited, t.status_from_file, t.origin_edited, t.match_from_file, t.tm_placeables_replaced, t.edit_distance, t.editing_time_ms) IS DISTINCT FROM (c.status, c.predict_outcome, c.active_text, c.active_rich_text, c.edited_by, c.locked, c.origin, c.tm_match_percent, c.qe_note, c.confirmed_via, c.step_edited, c.status_from_file, c.origin_edited, c.match_from_file, c.tm_placeables_replaced, c.edit_distance, c.editing_time_ms)
    RETURNING t.id, t.active_text, t.active_rich_text
), history AS (
    INSERT INTO translation_history (translation_id, kind, text, rich_text, created_by, details)
    SELECT r.id,
           CASE WHEN COALESCE(r.active_text, '') = '' THEN 'cleared'::translation_history_kind ELSE 'human'::translation_history_kind END,
           NULLIF(r.active_text, ''), CASE WHEN COALESCE(r.active_text, '') = '' THEN NULL ELSE r.active_rich_text END,
           sqlc.narg('actor_id')::bigint, '{"source": "filtered_view_cancel"}'::jsonb
    FROM restored r
    RETURNING 1
), gone AS (
    DELETE FROM task_view_snapshots s USING batch b
    WHERE s.task_view_id = b.task_view_id AND s.translation_id = b.translation_id
    RETURNING 1
)
SELECT (SELECT count(*) FROM gone)::int AS copies, (SELECT count(*) FROM restored)::int AS restored,
       COALESCE((SELECT max(b.translation_id) FROM batch b), 0)::bigint AS last_id;

-- name: DeleteTaskViewSnapshotBatch :one
-- Internal: the view is done, so no cancel reads its copies again: removes
-- up to @batch_size of them after @after. Returns how many it removed and
-- the last translation id (the next batch's @after).
WITH gone AS (
    DELETE FROM task_view_snapshots s
    WHERE s.task_view_id = @view_id AND s.translation_id IN (
        SELECT c.translation_id FROM task_view_snapshots c
        WHERE c.task_view_id = @view_id AND c.translation_id > @after::bigint
        ORDER BY c.translation_id
        LIMIT @batch_size::int)
    RETURNING s.translation_id
)
SELECT count(*)::int AS removed, COALESCE(max(translation_id), 0)::bigint AS last_id FROM gone;

-- name: LockJobTaskViewsInProgress :many
-- The views not done that a task of the job is joined in, locked, for a
-- delete of the job to cancel them first. The caller locked the job.
-- Tenant-scoped through the view.
SELECT tv.id, tv.state, tv.segments_changed_at
FROM task_views tv
WHERE tv.tenant_id = @tenant_id AND tv.done_at IS NULL
  AND tv.id IN (
      SELECT m.task_view_id
      FROM job_step_assignments jsa
      JOIN task_view_members m ON m.job_step_assignment_id = jsa.id
      WHERE jsa.job_id = @job_id)
ORDER BY tv.id
FOR UPDATE OF tv;

-- name: LockFileTaskViewsInProgress :many
-- The views not done that a task of a job of the file is joined in, locked,
-- for a delete of the file to cancel them first. The caller locked the
-- file's jobs. Tenant-scoped through the view.
SELECT tv.id, tv.state, tv.segments_changed_at
FROM task_views tv
WHERE tv.tenant_id = @tenant_id AND tv.done_at IS NULL
  AND tv.id IN (
      SELECT m.task_view_id
      FROM jobs j
      JOIN job_step_assignments jsa ON jsa.job_id = j.id
      JOIN task_view_members m ON m.job_step_assignment_id = jsa.id
      WHERE j.file_id = @file_id)
ORDER BY tv.id
FOR UPDATE OF tv;

-- name: MarkJobViewsSegmentsChanged :many
-- Internal: the caller locked the job and splits or joins its segments, or
-- undoes a join. Every view in progress a task of the job is joined in is
-- locked; a ready one is marked: its copy no longer matches the file, so it
-- is never cancelled. A view being created or failed is not marked: the
-- build copies the rows under the same lock, after this edit, and a failed
-- view has no copy, and cancelling is its way out. A cancel that flips one
-- waits for this edit and then refuses; an edit that comes after a flip sees
-- the cancelling state and refuses.
UPDATE task_views tv
SET segments_changed_at = CASE WHEN tv.state = 'ready' THEN COALESCE(tv.segments_changed_at, now()) ELSE tv.segments_changed_at END,
    updated_at = now()
WHERE tv.done_at IS NULL AND tv.id IN (
    SELECT m.task_view_id
    FROM job_step_assignments jsa
    JOIN task_view_members m ON m.job_step_assignment_id = jsa.id
    WHERE jsa.job_id = @job_id)
RETURNING tv.id, tv.state;

-- name: CountTaskViewSnapshots :one
-- Internal: the copies a view still keeps.
SELECT count(*)::int FROM task_view_snapshots WHERE task_view_id = @view_id;

-- name: ListDoneViewsWithCopies :many
-- Internal: the sweep of every tenant: the done views that still keep
-- copies, whose drop it queues.
SELECT tv.id, tv.tenant_id FROM task_views tv
WHERE tv.done_at IS NOT NULL
  AND EXISTS (SELECT 1 FROM task_view_snapshots c WHERE c.task_view_id = tv.id)
ORDER BY tv.id;

-- name: TouchTaskView :exec
-- Internal: the caller locked the view; a cancel's batch shows it is alive,
-- so the sweep does not queue it again.
UPDATE task_views SET updated_at = now() WHERE id = @id;

-- name: ListViewTaskFiles :many
-- The files a created task of a ready view holds segments of, one per joined
-- job, with the project's languages: what its XLIFF download carries and its
-- upload may change. Empty while the view is not ready and once its jobs
-- moved on.
SELECT f.id AS file_id, f.name AS file_name, j.id AS job_id, j.target_language,
       p.id AS project_id, p.name AS project_name, p.source_language, vt.task_order
FROM task_view_tasks vt
JOIN task_views v ON v.id = vt.task_view_id
JOIN projects p ON p.id = v.project_id AND p.deleted_at IS NULL
JOIN task_view_members m ON m.task_view_id = v.id
JOIN job_step_assignments jsa ON jsa.id = m.job_step_assignment_id
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
WHERE vt.id = @view_task_id AND v.id = @view_id AND v.tenant_id = @tenant_id
  AND EXISTS (SELECT 1 FROM segment_view_task x
              WHERE x.file_id = f.id AND x.target_language = j.target_language AND x.view_task_id = vt.id)
ORDER BY f.name, f.id;

-- name: ListViewTaskSegmentIDs :many
-- Internal: the segments of one file a created task holds in one language.
-- The caller checked the task is the tenant's (ListViewTaskFiles).
SELECT segment_id FROM segment_view_task
WHERE file_id = @file_id AND target_language = @target_language AND view_task_id = @view_task_id;
