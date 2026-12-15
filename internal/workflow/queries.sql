-- name: GetWorkflowStep :one
SELECT * FROM workflow_steps WHERE id = $1;

-- ============================================================
-- Job Step Assignments
-- ============================================================

-- name: CreateJobStepAssignment :one
INSERT INTO job_step_assignments (job_id, workflow_step_id, assigned_to, status, deadline, vendor_tenant_id)
VALUES ($1, $2, $3, $4, $5, sqlc.narg('vendor_tenant_id'))
RETURNING *;

-- name: ListJobStepAssignments :many
SELECT jsa.*, ws.name AS step_name, ws.step_order, ws.role_required, ws.step_type, ws.ai_router_id,
       u.name AS assignee_name, u.email AS assignee_email, COALESCE(vt.name, '')::text AS vendor_org_name,
       COALESCE(dv.name, '')::text AS declined_by_vendor_name
FROM job_step_assignments jsa
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
LEFT JOIN users u ON u.id = jsa.assigned_to
LEFT JOIN tenants vt ON vt.id = jsa.vendor_tenant_id
LEFT JOIN tenants dv ON dv.id = jsa.vendor_declined_by
WHERE jsa.job_id = $1
ORDER BY ws.step_order;

-- name: GetCurrentStepForJob :one
SELECT jsa.*, ws.name AS step_name, ws.step_order, ws.role_required, ws.step_type,
       (ws.ai_router_id IS NOT NULL)::bool AS is_ai_step,
       job_first_step_order(jsa.job_id) AS first_step_order,
       job_last_clear_step_order(jsa.job_id) AS last_clear_step_order,
       task_is_shared(jsa.id)::bool AS split,
       COALESCE((SELECT m.task_view_id FROM task_view_members m WHERE m.job_step_assignment_id = jsa.id), 0)::bigint AS task_view_id,
       u.name AS assignee_name, u.email AS assignee_email, COALESCE(vt.name, '')::text AS vendor_org_name,
       COALESCE(dv.name, '')::text AS declined_by_vendor_name
FROM job_step_assignments jsa
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
LEFT JOIN users u ON u.id = jsa.assigned_to
LEFT JOIN tenants vt ON vt.id = jsa.vendor_tenant_id
LEFT JOIN tenants dv ON dv.id = jsa.vendor_declined_by
WHERE jsa.id = @step_assignment_id;

-- name: GetActiveStepForJob :one
SELECT jsa.*, ws.name AS step_name, ws.step_order, ws.role_required, ws.step_type,
       u.name AS assignee_name, u.email AS assignee_email, COALESCE(vt.name, '')::text AS vendor_org_name
FROM job_step_assignments jsa
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
LEFT JOIN users u ON u.id = jsa.assigned_to
LEFT JOIN tenants vt ON vt.id = jsa.vendor_tenant_id
WHERE jsa.job_id = @job_id AND jsa.status = 'in_progress'
LIMIT 1;

-- name: CompleteStepAssignment :exec
UPDATE job_step_assignments
SET status = 'completed', completed_at = now()
WHERE id = $1;

-- name: HandInVendorTask :execrows
-- Internal: the caller checked the task (AdvanceExpecting). The vendor's task
-- in progress waits for the vendor's managers to deliver it; the client's task
-- stays in progress. A task already handed in is left as it is (0 rows).
UPDATE job_step_assignments
SET vendor_ready_at = now(), vendor_ready_by = @user_id, vendor_ready_note = sqlc.narg('note')
WHERE id = @id AND vendor_tenant_id = @vendor_tenant_id
  AND status = 'in_progress' AND vendor_ready_at IS NULL;

-- name: RejectStepAssignment :exec
-- The step that sends the job back drops its hand-off note: its next hand-off
-- writes a new one, and the note in between would be stale.
UPDATE job_step_assignments
SET status = 'rejected', completed_at = now(), rejection_reason = $2, handoff_note = NULL
WHERE id = $1;

-- name: ReopenStepAssignment :exec
UPDATE job_step_assignments
SET status = 'in_progress', started_at = now(), completed_at = NULL
WHERE id = $1;

-- name: ResetJobStepAssignments :exec
-- Reverts every step assignment for a job to the initial 'pending' state,
-- clearing timestamps, any rejection reason and any hand-off note. Used when
-- clearing translations on a job whose workflow already completed
-- (current_step_id is nil): the job is reopened at its first step instead of
-- being stuck read-only. Assignees are preserved so the reopened first step
-- keeps its owner. See job.HandleClearTranslations (feedback row 63).
UPDATE job_step_assignments
SET status = 'pending', started_at = NULL, completed_at = NULL, rejection_reason = '', handoff_note = NULL
WHERE job_id = $1;

-- name: StartStepAssignment :exec
UPDATE job_step_assignments
SET status = 'in_progress', started_at = now()
WHERE id = $1;

-- name: StartNextStep :exec
-- Internal: caller must have tenant-verified the job (AdvanceJob).
-- Starts the step a hand-off moves the job onto. With set_assignee the step
-- gets assigned_to and vendor_tenant_id as given (a person, a vendor's queue,
-- or nobody); without it the step keeps whoever it has.
-- handoff_note is the comment written on completing the step before it; NULL
-- clears a note an earlier hand-off left.
UPDATE job_step_assignments
SET status = 'in_progress', started_at = now(),
    assigned_to = CASE WHEN @set_assignee::bool THEN sqlc.narg('assigned_to') ELSE assigned_to END,
    vendor_tenant_id = CASE WHEN @set_assignee::bool THEN sqlc.narg('vendor_tenant_id') ELSE vendor_tenant_id END,
    handoff_note = sqlc.narg('handoff_note')
WHERE id = @id;

-- name: AssignStepToUser :exec
-- Puts a person of the job's own org on the task; a vendor it was with loses it.
UPDATE job_step_assignments
SET assigned_to = $2, vendor_tenant_id = NULL
WHERE id = $1;

-- name: ClearStepAssignee :exec
-- Internal: caller must have tenant-verified the job (Reject). Takes the
-- person off a task and keeps its vendor, whose queue then holds it.
UPDATE job_step_assignments SET assigned_to = NULL WHERE id = $1;

-- name: ReturnVendorTask :exec
-- Internal: caller must have tenant-verified the job and reopened the task
-- (Reject). Marks a vendor's task as sent back. With @hold the job came back
-- from outside the vendor: the task leaves its member and waits for the
-- vendor's admins and project managers, who read @reason (empty when none was
-- given, never NULL). Without it one of the vendor's own people sent it back:
-- the member keeps the task and reads @note, and @reason is NULL.
UPDATE job_step_assignments
SET vendor_returned_at = now(),
    vendor_returned_from = CASE WHEN @hold::bool THEN assigned_to END,
    assigned_to = CASE WHEN @hold::bool THEN NULL ELSE assigned_to END,
    vendor_return_reason = sqlc.narg('reason'),
    vendor_return_note = sqlc.narg('note')
WHERE id = @id;

-- name: AssignStepToVendor :execrows
-- Puts the task in a vendor's queue: the vendor assigns it to one of its
-- people, so no person is set. sent_by is who sent it, told when the vendor
-- declines or proposes another deadline. Only an open task: a done one keeps
-- who did it, also when it was completed after the caller read it. Only a
-- vendor that takes new work (not turned off, not on hold), also when that
-- changed after the caller checked: the share lock waits for that change and
-- then sees it.
UPDATE job_step_assignments jsa
SET vendor_tenant_id = @vendor_tenant_id, assigned_to = NULL, vendor_sent_by = sqlc.narg('sent_by')
WHERE jsa.id = @id AND jsa.status <> 'completed'
  AND EXISTS (SELECT 1 FROM tenants v WHERE v.id = @vendor_id::bigint AND v.vendor_disabled_at IS NULL
               AND v.vendor_work_status <> 'on_hold' FOR SHARE);

-- name: ClearStepVendor :exec
-- Internal: caller must have tenant-verified the job (Reject). Takes a task
-- off a vendor its client turned off: it stays with the client, nobody on it.
UPDATE job_step_assignments SET vendor_tenant_id = NULL, assigned_to = NULL WHERE id = $1;

-- name: AssignStepsToUser :exec
-- Internal: the caller locked the ids through LockProjectTasks, which is
-- tenant-scoped. AssignStepToUser for several tasks in one statement.
UPDATE job_step_assignments
SET assigned_to = @assigned_to, vendor_tenant_id = NULL
WHERE id = ANY(@ids::bigint[]);

-- name: AssignStepsToVendor :execrows
-- Internal: the caller locked the ids through LockProjectTasks, which is
-- tenant-scoped. AssignStepToVendor for several tasks in one statement, with
-- the same sender and turned-off vendor rules.
UPDATE job_step_assignments jsa
SET vendor_tenant_id = @vendor_tenant_id, assigned_to = NULL, vendor_sent_by = sqlc.narg('sent_by')
WHERE jsa.id = ANY(@ids::bigint[]) AND jsa.status <> 'completed'
  AND EXISTS (SELECT 1 FROM tenants v WHERE v.id = @vendor_id::bigint AND v.vendor_disabled_at IS NULL
               AND v.vendor_work_status <> 'on_hold' FOR SHARE);

-- name: ReassignInFlightStepAssignments :execrows
-- Propagate a workflow step's newly-picked default_assignee onto the job step
-- assignments already materialized from that step, so assigning a step to a
-- linguist surfaces the project's in-flight jobs on their Tasks page.
--
-- Upload (file.HandleUpload) and workflow advance (StartNextStep) apply
-- default_assignee only to the assignments they create. This query covers jobs
-- that already exist, which otherwise stay with whoever uploaded the file.
--
-- Only non-completed assignments are touched: completed steps are history, and
-- rewriting their assignee would falsify who actually did the work. The caller
-- fires this only when the edit CHANGED default_assignee to a non-NULL user, so
-- unrelated edits (rename, deadline) and clearing to "Anyone" leave in-flight
-- assignees alone. @skip_ids are tasks the new default may not take; they stay
-- where they are.
--
-- Structurally tenant-scoped through job → file → project rather than trusting
-- the step id, so an edit can never reach another tenant's assignments.
UPDATE job_step_assignments jsa
SET assigned_to = sqlc.narg(assigned_to), vendor_tenant_id = sqlc.narg(vendor_tenant_id)
FROM jobs j, files f, projects p
WHERE jsa.job_id = j.id
  AND f.id = j.file_id
  AND p.id = f.project_id
  AND jsa.workflow_step_id = @workflow_step_id
  AND jsa.status IN ('pending', 'in_progress')
  AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL
  AND NOT (jsa.id = ANY(COALESCE(@skip_ids::bigint[], '{}')))
  -- A task split into parts or in a filtered view is assigned through them.
  AND NOT task_is_shared(jsa.id);

-- name: ReseedWaitingStepAssignments :execrows
-- A workflow edit put a different step at this position: the tasks still
-- waiting on it take the new step's default assignee, NULL included, except
-- @skip_ids, the tasks the default may not take, which wait with nobody. Only
-- pending tasks are touched; a position with any other task is locked and
-- never changes its step. Tenant-scoped like ReassignInFlightStepAssignments.
UPDATE job_step_assignments jsa
SET assigned_to = CASE WHEN jsa.id = ANY(COALESCE(@skip_ids::bigint[], '{}')) THEN NULL ELSE sqlc.narg(assigned_to)::bigint END,
    vendor_tenant_id = CASE WHEN jsa.id = ANY(COALESCE(@skip_ids::bigint[], '{}')) THEN NULL ELSE sqlc.narg(vendor_tenant_id)::bigint END
FROM jobs j, files f, projects p
WHERE jsa.job_id = j.id
  AND f.id = j.file_id
  AND p.id = f.project_id
  AND jsa.workflow_step_id = @workflow_step_id
  AND jsa.status = 'pending'
  AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL
  -- A task split into parts or in a filtered view is assigned through them.
  AND NOT task_is_shared(jsa.id);

-- name: ListOpenStepTaskIDs :many
-- The tasks of a workflow step that a default change would move: pending ones,
-- and in-progress ones too with @in_progress. Tenant-scoped like
-- ReassignInFlightStepAssignments.
SELECT jsa.id
FROM job_step_assignments jsa
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
WHERE jsa.workflow_step_id = @workflow_step_id
  AND (jsa.status = 'pending' OR (@in_progress::bool AND jsa.status = 'in_progress'))
  AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL
ORDER BY jsa.id;

-- name: SetJobCurrentStep :exec
UPDATE jobs SET current_step_id = $2 WHERE id = $1;

-- name: GetDefaultAssigneeForStep :one
-- The step definition's default for a job step assignment: a person, a
-- vendor, or neither.
SELECT ws.default_assignee, ws.default_vendor_tenant_id
FROM job_step_assignments jsa
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
WHERE jsa.id = $1;

-- name: GetNextStepAssignment :one
-- Gets the next pending step after the current one (by step_order)
-- Handles both template-scoped and project-scoped workflow steps.
SELECT jsa.id, jsa.workflow_step_id, jsa.status, jsa.assigned_to, jsa.vendor_tenant_id, jsa.vendor_answer,
       task_is_shared(jsa.id)::bool AS split
FROM job_step_assignments jsa
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
JOIN job_step_assignments current_jsa ON current_jsa.id = @current_step_id
JOIN workflow_steps current_ws ON current_ws.id = current_jsa.workflow_step_id
WHERE jsa.job_id = current_jsa.job_id
  AND ws.step_order > current_ws.step_order
  AND ws.settings_profile_id = current_ws.settings_profile_id
ORDER BY ws.step_order
LIMIT 1;

-- name: GetPreviousStepAssignment :one
-- Gets the previous step before the current one (by step_order).
-- Skips `ai` steps: a rejection hands work back to a person, and an ai step
-- has none — so the nearest earlier human/hybrid step is reopened instead.
SELECT jsa.id, jsa.workflow_step_id, jsa.status, jsa.assigned_to, jsa.vendor_tenant_id
FROM job_step_assignments jsa
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
JOIN job_step_assignments current_jsa ON current_jsa.id = @current_step_id
JOIN workflow_steps current_ws ON current_ws.id = current_jsa.workflow_step_id
WHERE jsa.job_id = current_jsa.job_id
  AND ws.step_order < current_ws.step_order
  AND ws.settings_profile_id = current_ws.settings_profile_id
  AND ws.step_type NOT IN ('ai', 'pretranslate')
ORDER BY ws.step_order DESC
LIMIT 1;

-- name: CountActiveAssignmentsForStep :one
-- Counts job step assignments that reference a workflow step (to prevent deletion of active steps)
SELECT count(*) FROM job_step_assignments WHERE workflow_step_id = $1;

-- name: ListActiveStepsForProject :many
-- One representative workflow-step row per job in a project (batched, avoids
-- N+1): the job's current task. DISTINCT ON picks the in_progress step when
-- there is one, otherwise the last completed step, otherwise the latest step —
-- the same rule as taskedit's edit guard and the editor's currentTask, so the
-- matrix cell, Open and the job row agree. Completed-workflow jobs
-- (current_step_id NULL) still surface a step assignment to carry/edit a
-- deadline. `is_first_step` backs first-step-only gating (Apply TM/MT);
-- `step_order` with `last_clear_step_order` the clear gate;
-- `step_assignment_id` + `deadline` back the inline deadline editor; `is_ai_step`
-- gates the manager QE+APE re-run button.
-- First, last and the clear window go by the job's own tasks: a job has no
-- task for a step that does not run for its language. They are read once per
-- job, outside the DISTINCT ON.
SELECT a.step_assignment_id, a.job_id, a.step_name, a.step_type, a.step_order, a.status, a.deadline,
       a.assigned_to, a.assignee_name, a.vendor_org_id, a.vendor_org_name,
       a.vendor_answer, a.vendor_sent_at, a.vendor_proposed_deadline, a.vendor_decline_reason,
       a.declined_by_vendor_name, a.is_ai_step,
       NOT EXISTS (SELECT 1 FROM job_step_assignments l
                   JOIN workflow_steps lw ON lw.id = l.workflow_step_id
                   WHERE l.job_id = a.job_id AND lw.step_order > a.step_order) AS is_last_step,
       (a.step_order = job_first_step_order(a.job_id))::bool AS is_first_step,
       job_last_clear_step_order(a.job_id) AS last_clear_step_order
FROM (
    SELECT DISTINCT ON (jsa.job_id)
           jsa.id AS step_assignment_id, jsa.job_id, ws.name AS step_name, ws.step_type,
           ws.step_order AS step_order, jsa.status, jsa.deadline,
           -- A vendor's task shows as the vendor org: its people stay private,
           -- so the person is joined only for a task of the org's own.
           u.id AS assigned_to, u.name AS assignee_name, jsa.vendor_tenant_id AS vendor_org_id, vt.name AS vendor_org_name,
           jsa.vendor_answer, jsa.vendor_sent_at, jsa.vendor_proposed_deadline, jsa.vendor_decline_reason,
           dv.name AS declined_by_vendor_name,
           (ws.ai_router_id IS NOT NULL)::bool AS is_ai_step
    FROM job_step_assignments jsa
    JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
    JOIN jobs j ON j.id = jsa.job_id
    JOIN files f ON f.id = j.file_id
    LEFT JOIN users u ON u.id = jsa.assigned_to AND jsa.vendor_tenant_id IS NULL
    LEFT JOIN tenants vt ON vt.id = jsa.vendor_tenant_id
    LEFT JOIN tenants dv ON dv.id = jsa.vendor_declined_by
    WHERE f.project_id = @project_id
      -- job_ids NULL returns every job; otherwise only those jobs.
      AND (sqlc.narg('job_ids')::bigint[] IS NULL OR jsa.job_id = ANY(sqlc.narg('job_ids')::bigint[]))
    ORDER BY jsa.job_id, (jsa.status = 'in_progress') DESC, (jsa.status = 'completed') DESC, ws.step_order DESC
) a;

-- name: ListProjectTasks :many
-- Every step assignment of every job in a project: one row per (job, step),
-- the cells of the project page's task matrix. Tenant-scoped through the
-- project row, so another tenant's project id returns nothing.
SELECT jsa.id, jsa.job_id, jsa.workflow_step_id, jsa.status, jsa.deadline,
       -- A vendor's task shows as the vendor org: its people stay private,
       -- so the person is joined only for a task of the org's own.
       u.id AS assigned_to, u.name AS assignee_name, jsa.vendor_tenant_id AS vendor_org_id, vt.name AS vendor_org_name, jsa.completed_at,
       jsa.rejection_reason, jsa.handoff_note, ws.name AS step_name, ws.step_order, ws.step_type,
       jsa.vendor_answer, jsa.vendor_sent_at, jsa.vendor_proposed_deadline, jsa.vendor_decline_reason,
       dv.name AS declined_by_vendor_name,
       -- A split task's parts, in file order, one entry each in every
       -- array: the linguist (0 and '' for a part with nobody on it), the
       -- start position, open or completed, and the due date as RFC 3339 in
       -- UTC ('' for none).
       COALESCE(parts.ids, '{}')::bigint[] AS part_assignee_ids,
       COALESCE(parts.names, '{}')::text[] AS part_assignee_names,
       COALESCE(parts.starts, '{}')::int[] AS part_starts,
       COALESCE(parts.statuses, '{}')::text[] AS part_statuses,
       COALESCE(parts.deadlines, '{}')::text[] AS part_deadlines,
       -- The filtered view the task is an initial task of (0 for none) and
       -- the linguists of the tasks it created, in task order ('' for a task
       -- with nobody on it).
       COALESCE(tv.view_id, 0)::bigint AS task_view_id,
       COALESCE(tv.names, '{}')::text[] AS task_view_assignee_names,
       -- The view's state (creating, ready, failed, cancelling) and why it failed.
       COALESCE(tv.state, '')::text AS task_view_state,
       COALESCE(tv.failure_reason, '')::text AS task_view_failure,
       -- How many of the tasks it created are completed.
       COALESCE(tv.done, 0)::int AS task_view_done,
       -- Whether its files have begun to move on (the view is done).
       COALESCE(tv.moved_on, false)::bool AS task_view_moved_on
FROM job_step_assignments jsa
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
LEFT JOIN users u ON u.id = jsa.assigned_to AND jsa.vendor_tenant_id IS NULL
LEFT JOIN tenants vt ON vt.id = jsa.vendor_tenant_id
LEFT JOIN tenants dv ON dv.id = jsa.vendor_declined_by
LEFT JOIN LATERAL (
    SELECT array_agg(COALESCE(sp.assigned_to, 0) ORDER BY sp.start_position) AS ids,
           array_agg(COALESCE(NULLIF(pu.name, ''), pu.email, '') ORDER BY sp.start_position) AS names,
           array_agg(sp.start_position ORDER BY sp.start_position) AS starts,
           array_agg(sp.status ORDER BY sp.start_position) AS statuses,
           array_agg(COALESCE(to_char(sp.deadline AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'), '') ORDER BY sp.start_position) AS deadlines
    FROM job_step_parts sp
    LEFT JOIN users pu ON pu.id = sp.assigned_to
    WHERE sp.job_step_assignment_id = jsa.id
) parts ON true
LEFT JOIN LATERAL (
    SELECT m.task_view_id AS view_id, tvh.state, tvh.failure_reason, tvh.done_at IS NOT NULL AS moved_on,
           array_agg(COALESCE(NULLIF(vu.name, ''), vu.email, '') ORDER BY vt.task_order) AS names,
           count(*) FILTER (WHERE vt.status = 'completed') AS done
    FROM task_view_members m
    JOIN task_views tvh ON tvh.id = m.task_view_id
    JOIN task_view_tasks vt ON vt.task_view_id = m.task_view_id
    LEFT JOIN users vu ON vu.id = vt.assigned_to
    WHERE m.job_step_assignment_id = jsa.id
    GROUP BY m.task_view_id, tvh.state, tvh.failure_reason, tvh.done_at
) tv ON true
WHERE p.id = @project_id AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL
ORDER BY ws.step_order, jsa.job_id;

-- name: ListProjectPartWords :many
-- The words of each part of every split task in a project, for the Tasks
-- tab's part rows. It sums every segment of each split task's file, so it is
-- its own request: the task list refetches while a pipeline runs, this one
-- only when the parts change. A part's words are its rows' words, a row
-- being a segment with a translation in the job's language. The inner JOIN
-- leaves out a shared segment a split or join replaced in that language.
-- Tenant-scoped through the project row.
WITH parts AS (
    SELECT sp.job_step_assignment_id AS task_id, sp.start_position, j.file_id, j.target_language,
           LEAD(sp.start_position) OVER (PARTITION BY sp.job_step_assignment_id ORDER BY sp.start_position) AS next_start
    FROM job_step_parts sp
    JOIN job_step_assignments jsa ON jsa.id = sp.job_step_assignment_id
    JOIN jobs j ON j.id = jsa.job_id
    JOIN files f ON f.id = j.file_id
    JOIN projects p ON p.id = f.project_id
    WHERE p.id = @project_id AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL
)
SELECT parts.task_id, parts.start_position, COALESCE(w.words, 0)::int AS words
FROM parts
LEFT JOIN LATERAL (
    SELECT SUM(s.word_count) AS words
    FROM segments s
    JOIN translations t ON t.segment_id = s.id AND t.target_language = parts.target_language
    WHERE s.file_id = parts.file_id AND s.position >= parts.start_position
      AND (parts.next_start IS NULL OR s.position < parts.next_start)
) w ON true
ORDER BY parts.task_id, parts.start_position;

-- name: AnswerVendorDeadlines :many
-- The client approves the deadlines its vendors proposed for tasks among
-- @ids (each becomes its task's deadline and the task is accepted) or rejects
-- them (the deadlines stay and the tasks wait for the vendor's answer again).
-- Tenant-scoped through the project: another tenant's task, or one with no
-- open proposal, is untouched and not returned. Locks in id order, so two
-- verdicts never deadlock. A task of an archived project is untouched too.
-- vendor_deadline_moved: the new deadline moved the vendor's own due date
-- back to it (the jsa_fit_vendor_deadline trigger), for the vendor's notice.
WITH old AS (
    SELECT o.id, o.vendor_proposed_deadline AS proposed, o.vendor_deadline AS old_vendor_deadline,
           p.id AS project_id, p.name AS project_name, f.id AS file_id, f.name AS file_name,
           j.target_language, ws.name AS step_name, vt.name AS vendor_org_name
    FROM job_step_assignments o
    JOIN tenants vt ON vt.id = o.vendor_tenant_id
    JOIN workflow_steps ws ON ws.id = o.workflow_step_id
    JOIN jobs j ON j.id = o.job_id
    JOIN files f ON f.id = j.file_id
    JOIN projects p ON p.id = f.project_id
    WHERE o.id = ANY(@ids::bigint[]) AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL
      AND p.archived_at IS NULL
    ORDER BY o.id
    FOR UPDATE OF o
)
UPDATE job_step_assignments jsa
SET deadline = CASE WHEN @approve::bool THEN old.proposed ELSE jsa.deadline END,
    vendor_answer = CASE WHEN @approve::bool THEN 'accepted' ELSE 'waiting' END,
    vendor_proposed_deadline = NULL
FROM old
WHERE jsa.id = old.id AND jsa.vendor_answer = 'proposed' AND jsa.status IN ('pending', 'in_progress')
RETURNING jsa.id, jsa.job_id, jsa.vendor_tenant_id::bigint AS vendor_tenant_id, old.proposed::timestamptz AS proposed,
          (old.old_vendor_deadline IS DISTINCT FROM jsa.vendor_deadline)::bool AS vendor_deadline_moved,
          old.project_id, old.project_name, old.file_id, old.file_name, old.target_language, old.step_name, old.vendor_org_name;

-- name: UpdateStepAssignmentDeadline :many
-- Sets or clears (NULL) the deadline on a single step assignment. Tenant +
-- job-ownership are verified in the handler before this runs. Returns the
-- task when the write moved its vendor's own due date back to the new
-- deadline (the jsa_fit_vendor_deadline trigger), for the vendor's notice.
WITH before AS (
    SELECT a.id, a.vendor_deadline FROM job_step_assignments a WHERE a.id = @id FOR UPDATE
), updated AS (
    UPDATE job_step_assignments jsa
    SET deadline = @deadline
    FROM before
    WHERE jsa.id = before.id
    RETURNING jsa.id, jsa.job_id, jsa.vendor_tenant_id, jsa.vendor_deadline, before.vendor_deadline AS old_vendor_deadline
)
SELECT u.vendor_tenant_id::bigint AS vendor_tenant_id, p.id AS project_id, p.name AS project_name, p.tenant_id AS client_tenant_id
FROM updated u
JOIN jobs j ON j.id = u.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
WHERE u.vendor_tenant_id IS NOT NULL
  AND u.old_vendor_deadline IS DISTINCT FROM u.vendor_deadline;

-- name: ListJobsForUserStep :many
-- Jobs where the user is assigned to the current active step
SELECT j.*, jsa.id AS step_assignment_id, ws.name AS step_name
FROM jobs j
JOIN job_step_assignments jsa ON jsa.job_id = j.id
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
WHERE jsa.assigned_to = @user_id
  AND jsa.status = 'in_progress'
  AND j.current_step_id = jsa.id
ORDER BY jsa.started_at DESC;

-- name: ListReachedStepsForProfile :many
-- The steps of a settings profile that a job has reached at least once, with
-- how many jobs reached each. A task counts once it is past pending, or while
-- pending with a round on record: a reject resets the steps it skips back
-- over, and a clear resets a finished workflow, and both keep the rounds.
-- A reached step keeps its place in a workflow edit.
-- Served by idx_jsa_reached (partial, covering job_id), so it reads only the
-- reached tasks; the tenant check is on the profile.
SELECT jsa.workflow_step_id, count(DISTINCT jsa.job_id)::int AS jobs
FROM job_step_assignments jsa
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
JOIN settings_profiles sp ON sp.id = ws.settings_profile_id
WHERE sp.id = @settings_profile_id AND sp.tenant_id = @tenant_id
  AND (jsa.status <> 'pending' OR jsa.round > 0)
GROUP BY jsa.workflow_step_id;

-- name: ListJobsForSettingsProfile :many
-- Jobs whose step assignments hang off a profile's steps — the jobs a
-- workflow edit on that profile must keep in step with (appended steps get
-- assignments on each of them).
SELECT DISTINCT j.id, j.status, j.current_step_id, j.target_language
FROM jobs j
JOIN job_step_assignments jsa ON jsa.job_id = j.id
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
WHERE ws.settings_profile_id = $1
ORDER BY j.id;

-- name: ListOpenJobTasksForProfile :many
-- Internal: the caller tenant-verified the profile. Every task of the jobs
-- still open on a profile's steps, with where its step sits: what a workflow
-- edit needs to see which steps are still ahead of each job and which
-- waiting tasks it may take away. reached is the rule of
-- ListReachedStepsForProfile. in_view: the task joined a filtered view, so
-- its work is in the view's tasks and it stays.
SELECT jsa.id, jsa.job_id, jsa.workflow_step_id, ws.step_order,
       (jsa.status <> 'pending' OR jsa.round > 0)::bool AS reached,
       EXISTS (SELECT 1 FROM task_view_members m WHERE m.job_step_assignment_id = jsa.id)::bool AS in_view
FROM job_step_assignments jsa
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
JOIN jobs j ON j.id = jsa.job_id
WHERE ws.settings_profile_id = @settings_profile_id AND j.status <> 'completed'
ORDER BY jsa.job_id, ws.step_order;

-- name: CreateWaitingJobStepAssignments :exec
-- Internal: the jobs come from ListJobsForSettingsProfile and the steps from
-- ListSettingsWorkflowSteps for a tenant-verified profile. Waiting tasks for
-- many jobs in one statement, so a workflow edit on a project with many jobs
-- is one round trip: row i is job @job_ids[i] on step @workflow_step_ids[i].
-- 0 in @assigned_to or @vendor_tenant_ids means nobody. The arrays have one
-- length, so the unnest calls walk them side by side.
INSERT INTO job_step_assignments (job_id, workflow_step_id, assigned_to, status, deadline, vendor_tenant_id)
SELECT t.job_id, t.workflow_step_id, NULLIF(t.assigned_to, 0), 'pending', t.deadline, NULLIF(t.vendor_tenant_id, 0)
FROM (
    SELECT unnest(@job_ids::bigint[])           AS job_id,
           unnest(@workflow_step_ids::bigint[]) AS workflow_step_id,
           unnest(@assigned_to::bigint[])       AS assigned_to,
           unnest(@deadlines::timestamptz[])    AS deadline,
           unnest(@vendor_tenant_ids::bigint[]) AS vendor_tenant_id
) t;

-- name: DeleteWaitingJobStepAssignments :execrows
-- Internal: the ids come from ListOpenJobTasksForProfile for a tenant-verified
-- profile. Takes away tasks of a step that stopped running for their job's
-- target language. Only a task nobody has started, no round ever opened on
-- and no filtered view joined: it carries no work and no history. A task row
-- is a link between a job and a step, so it is deleted, not marked.
DELETE FROM job_step_assignments
WHERE id = ANY(@ids::bigint[]) AND status = 'pending' AND round = 0
  AND NOT EXISTS (SELECT 1 FROM task_view_members m WHERE m.job_step_assignment_id = job_step_assignments.id);

-- name: ListUnrecordedTextForJob :many
-- Internal: caller must have tenant-verified the job.
--
-- Segments the step is about to hand over whose text history never recorded:
-- a person edited them and never confirmed, so only the draft autosave ran and
-- a draft writes no text row. Without this, the next person to confirm gets an
-- edit distance measured against the pre-edit text and takes credit for work
-- they did not do.
--
-- The LATERAL is the expensive part — one index probe per candidate — so the
-- cheap column filters narrow the set first. On a job where everyone confirmed,
-- `candidates` is empty and no history is read at all.
--
-- `edited_by IS NOT NULL` keeps machine text out: every automation path emits
-- its own row, and APE/QE never set edited_by (UpdateTranslationPredict
-- requires it to be NULL).
WITH candidates AS (
    SELECT t.id, t.active_text, t.active_rich_text, t.edited_by
    FROM translations t
    JOIN segments s ON s.id = t.segment_id
    JOIN jobs j ON j.file_id = s.file_id AND j.target_language = t.target_language
    WHERE j.id = @job_id
      AND t.status = 'needs_review'
      AND t.edited_by IS NOT NULL
      AND t.active_text IS NOT NULL
)
SELECT c.id, c.active_text, c.active_rich_text, c.edited_by, last.text AS baseline
FROM candidates c
LEFT JOIN LATERAL (
    SELECT h.text FROM translation_history h
    WHERE h.translation_id = c.id AND h.text IS NOT NULL
    ORDER BY h.created_at DESC, h.id DESC
    LIMIT 1
) last ON true
WHERE last.text IS DISTINCT FROM c.active_text;

-- name: SetStepAILastRun :exec
-- Internal: caller resolved the step from a tenant-verified job. Records what
-- the step's last AI run sent and left out.
UPDATE job_step_assignments SET ai_last_run = @ai_last_run::jsonb WHERE id = @id;

-- name: BumpStepRound :one
-- Internal: caller must have tenant-verified the job. Opens the next round of
-- a step assignment and returns its number. ai_review_all: the round's AI run
-- reviews every translated, unlocked segment, people's text included.
UPDATE job_step_assignments SET round = round + 1, ai_review_all = @ai_review_all WHERE id = @id RETURNING round;

-- name: OpenStepRound :exec
-- Internal: caller must have tenant-verified the job. One row per translation
-- of the step's job for the assignment's current round, recording the
-- predict_outcome the round starts with.
INSERT INTO translation_step_statuses (
    tenant_id, translation_id, job_step_assignment_id, round, start_predict_outcome
)
SELECT p.tenant_id, t.id, jsa.id, jsa.round, t.predict_outcome
FROM job_step_assignments jsa
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
JOIN segments s ON s.file_id = j.file_id
JOIN translations t ON t.segment_id = s.id AND t.target_language = j.target_language
WHERE jsa.id = @assignment_id
ON CONFLICT (translation_id, job_step_assignment_id, round) DO NOTHING;

-- name: CloseStepRound :exec
-- Internal: caller must have tenant-verified the job. Records how the
-- assignment's current round ends for every translation of the job. Upserts:
-- a translation added mid-round, or a round opened before rounds were
-- recorded, has no start row. For those the AI outcome counts as this round's
-- only when the step runs AI. A round that started with a verdict records the
-- one it ends with only when its own AI wrote a different one
-- (ai_sent_step_id): a score-only write leaves the verdict it started with.
INSERT INTO translation_step_statuses (
    tenant_id, translation_id, job_step_assignment_id, round,
    ended_at, end_reason, status, confirmed_via, predict_outcome, human_edited, end_text_md5
)
SELECT p.tenant_id, t.id, jsa.id, jsa.round,
       now(), @end_reason::text, t.status, t.confirmed_via,
       CASE WHEN ws.ai_router_id IS NOT NULL THEN t.predict_outcome END,
       t.step_edited,
       md5(coalesce(t.active_text, '') || chr(31) || coalesce(t.active_rich_text, ''))
FROM job_step_assignments jsa
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
JOIN segments s ON s.file_id = j.file_id
JOIN translations t ON t.segment_id = s.id AND t.target_language = j.target_language
WHERE jsa.id = @assignment_id
ON CONFLICT (translation_id, job_step_assignment_id, round) DO UPDATE SET
    ended_at        = EXCLUDED.ended_at,
    end_reason      = EXCLUDED.end_reason,
    status          = EXCLUDED.status,
    confirmed_via   = EXCLUDED.confirmed_via,
    predict_outcome = (
        SELECT CASE WHEN translation_step_statuses.start_predict_outcome IS NULL
                      OR (t2.ai_sent_step_id = EXCLUDED.job_step_assignment_id
                          AND t2.predict_outcome IS DISTINCT FROM translation_step_statuses.start_predict_outcome)
                    THEN t2.predict_outcome END
        FROM translations t2 WHERE t2.id = EXCLUDED.translation_id),
    human_edited    = EXCLUDED.human_edited,
    end_text_md5    = EXCLUDED.end_text_md5;

-- name: ResetStepStatuses :exec
-- Internal: caller must have tenant-verified the job. A new step takes away
-- the previous step's work: approved and auto-approved segments go back to
-- needs_review and every edit mark is cleared, so nothing reads as approved
-- or draft. The AI verdict stays, so the next step sees it came from an
-- earlier step. Locked segments keep their status: a locked row cannot be
-- confirmed. updated_at — the editor's version check — moves only where the
-- status does: the edit mark is display state, so clearing it alone must not
-- fail an open editor's next save.
UPDATE translations t
SET status        = CASE WHEN NOT t.locked AND t.status IN ('approved', 'auto_approved') THEN 'needs_review' ELSE t.status END,
    confirmed_via = CASE WHEN NOT t.locked AND t.status IN ('approved', 'auto_approved') THEN 'user' ELSE t.confirmed_via END,
    step_edited   = false,
    updated_at    = CASE WHEN NOT t.locked AND t.status IN ('approved', 'auto_approved') THEN now() ELSE t.updated_at END
FROM segments s, jobs j
WHERE j.id = @job_id
  AND s.file_id = j.file_id
  AND t.segment_id = s.id
  AND t.target_language = j.target_language
  AND (t.step_edited OR (NOT t.locked AND t.status IN ('approved', 'auto_approved')));

-- name: ApplyStepScopeAtStart :exec
-- Internal: caller must have tenant-verified the job. A starting step approves
-- or locks the segments its scope names: an unlocked row with text whose type
-- (step_scope_type) is in lock_types is locked, else one in approve_types is
-- approved. A lock approves as LockApproveTranslations does: an auto-approved
-- or machine-approved row stays auto-approved, an approved row keeps its
-- confirmed_via. A row the step itself approves records 'step', so it is not
-- written to the TM: the step's approval is not a person's confirm, even of
-- text a person wrote. Rows the scope names neither way are left as they are.
WITH step AS (
    SELECT ws.scope
    FROM job_step_assignments jsa
    JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
    WHERE jsa.id = @assignment_id AND jsa.job_id = @job_id
), picked AS (
    SELECT t.id, t.status, t.confirmed_via,
           COALESCE(step.scope -> 'lock_types'
                    ? step_scope_type(t.origin::text, t.tm_match_percent, t.origin_edited, t.edited_by, t.active_text, t.match_from_file), false) AS lock_it,
           COALESCE(t.edited_by IS NULL AND t.predict_outcome IN ('approved', 'ape_approved'), false) AS machine_approved
    FROM step, translations t
    JOIN segments s ON s.id = t.segment_id
    JOIN jobs j ON j.file_id = s.file_id AND j.target_language = t.target_language
    WHERE j.id = @job_id
      AND NOT t.locked
      AND t.active_text IS NOT NULL
      AND (COALESCE(step.scope -> 'lock_types'
                    ? step_scope_type(t.origin::text, t.tm_match_percent, t.origin_edited, t.edited_by, t.active_text, t.match_from_file), false)
           OR (t.status = 'needs_review'
               AND COALESCE(step.scope -> 'approve_types'
                            ? step_scope_type(t.origin::text, t.tm_match_percent, t.origin_edited, t.edited_by, t.active_text, t.match_from_file), false)))
    FOR UPDATE OF t
)
UPDATE translations t
SET locked = p.lock_it,
    status = (CASE WHEN p.status = 'auto_approved' OR p.machine_approved THEN 'auto_approved' ELSE 'approved' END)::translation_status,
    confirmed_via = CASE
        WHEN p.status IN ('approved', 'auto_approved') OR p.machine_approved THEN p.confirmed_via
        ELSE 'step'
    END,
    updated_at = now()
FROM picked p
WHERE t.id = p.id;

-- name: RestoreStepStatuses :exec
-- Internal: caller must have tenant-verified the job. A reopened step looks as
-- its last closed round left it: status, confirmed_via and the edit mark come
-- back. Text a later step rewrote comes back unconfirmed and marked edited, so
-- it reads as a draft to look at again; with @only_unchanged it is left as it
-- is (a step the job moves forward into again). Locked segments, segments
-- without a recorded round, and an auto-approval whose verdict is gone keep
-- their status.
-- Only rows whose values change are written, and updated_at — the editor's
-- version check — moves only where status or confirmed_via does. The edit
-- that reopens a task carries the version the editor read; a reopen that
-- touched every row would fail that edit, and every other open editor's next
-- save, as a conflict nobody caused.
UPDATE translations t
SET status        = v.status,
    confirmed_via = v.confirmed_via,
    step_edited   = v.step_edited,
    updated_at    = CASE
        WHEN (t.status, t.confirmed_via) IS DISTINCT FROM (v.status, v.confirmed_via) THEN now()
        ELSE t.updated_at
    END
FROM (
    SELECT t2.id,
           CASE WHEN same.text THEN last.status ELSE 'needs_review' END AS status,
           CASE WHEN same.text THEN coalesce(last.confirmed_via, 'user') ELSE 'user' END AS confirmed_via,
           CASE WHEN same.text THEN coalesce(last.human_edited, false) ELSE true END AS step_edited
    FROM translations t2
    JOIN (
        SELECT DISTINCT ON (tss.translation_id)
               tss.translation_id, tss.status, tss.confirmed_via, tss.human_edited, tss.end_text_md5
        FROM translation_step_statuses tss
        WHERE tss.job_step_assignment_id = @assignment_id
          AND tss.ended_at IS NOT NULL
        ORDER BY tss.translation_id, tss.round DESC
    ) last ON last.translation_id = t2.id
    CROSS JOIN LATERAL (
        SELECT md5(coalesce(t2.active_text, '') || chr(31) || coalesce(t2.active_rich_text, '')) = last.end_text_md5 AS text
    ) same
    WHERE NOT t2.locked
      AND last.status IS NOT NULL
      AND (same.text OR NOT @only_unchanged::bool)
      AND (last.status <> 'auto_approved' OR t2.predict_outcome IN ('approved', 'ape_approved'))
) v
WHERE t.id = v.id
  AND (t.status, t.confirmed_via, t.step_edited) IS DISTINCT FROM (v.status, v.confirmed_via, v.step_edited);

-- name: CarryStepPredictions :exec
-- Internal: caller must have tenant-verified the job. An AI verdict the
-- step's last closed round produced still belongs to the step when it is
-- reopened: the new round counts it as its own, not as an earlier step's.
UPDATE translation_step_statuses cur
SET start_predict_outcome = NULL
FROM job_step_assignments jsa, (
    SELECT DISTINCT ON (tss.translation_id) tss.translation_id, tss.predict_outcome
    FROM translation_step_statuses tss
    WHERE tss.job_step_assignment_id = @assignment_id
      AND tss.ended_at IS NOT NULL
    ORDER BY tss.translation_id, tss.round DESC
) last
WHERE jsa.id = @assignment_id
  AND cur.job_step_assignment_id = jsa.id
  AND cur.round = jsa.round
  AND cur.translation_id = last.translation_id
  AND last.predict_outcome IS NOT NULL;

-- name: ClearStepEdited :exec
-- Internal: caller must have tenant-verified the job.
UPDATE translations t
SET step_edited = false
FROM segments s, jobs j
WHERE j.id = @job_id
  AND s.file_id = j.file_id
  AND t.segment_id = s.id
  AND t.target_language = j.target_language
  AND t.step_edited;

-- name: GetJobCurrentStepID :one
-- Internal: the job's step in progress, read inside the step advance's
-- transaction after LockJobForTaskEdit, so the advance sees the step a
-- concurrent advance may just have moved. The caller resolved the job
-- tenant-scoped.
SELECT current_step_id FROM jobs WHERE id = @job_id;

-- name: ListVendorManagerIDs :many
-- The people of a vendor org who assign its tasks: its active admins and
-- project managers whose membership is not disabled.
SELECT m.user_id
FROM memberships m
JOIN users u ON u.id = m.user_id
WHERE m.tenant_id = @vendor_tenant_id
  AND m.role IN ('admin', 'project_manager')
  AND m.disabled_at IS NULL
  AND u.is_active
ORDER BY m.user_id;

-- name: CountVendorTasksForJobs :many
-- Internal: the caller just created these jobs in its own tenant. How many of
-- their tasks each vendor received, for the vendor's notice.
SELECT vendor_tenant_id::bigint AS vendor_tenant_id, count(*)::int AS tasks
FROM job_step_assignments
WHERE job_id = ANY(@job_ids::bigint[]) AND vendor_tenant_id IS NOT NULL
GROUP BY vendor_tenant_id;

-- name: ListAssignableVendorOrgs :many
-- The vendor orgs a client may hand tasks to (approved, its own, not turned
-- off, not on hold), each with the language pairs its active people with an
-- enabled membership who are not on hold cover. For the assign pickers: a
-- short list, one row per vendor.
SELECT t.id, t.name,
  COALESCE((SELECT jsonb_agg(DISTINCT jsonb_build_object('source_lang', ulp.source_lang, 'target_lang', ulp.target_lang))
    FROM memberships m
    JOIN users u ON u.id = m.user_id AND u.is_active
    JOIN user_language_pairs ulp ON ulp.user_id = m.user_id AND ulp.tenant_id = m.tenant_id
    WHERE m.tenant_id = t.id AND m.disabled_at IS NULL AND m.work_status <> 'on_hold'), '[]')::jsonb AS language_pairs
FROM tenants t
WHERE t.client_tenant_id = @client_tenant_id AND t.kind = 'vendor' AND t.status = 'approved'
  AND t.vendor_disabled_at IS NULL AND t.vendor_work_status <> 'on_hold'
ORDER BY t.name, t.id;

-- name: ListTaskNotices :many
-- Internal: the caller checked the tasks' tenant. What an assignment notice
-- about each task names: file, project, language, step, deadline and state,
-- plus the step right before it ('' for the first step). The deadline is the
-- one the person works to: the vendor's own due date on a vendor's task when
-- it set one, since its members never see the client's.
SELECT jsa.id, jsa.job_id, jsa.status, COALESCE(jsa.vendor_deadline, jsa.deadline) AS deadline, ws.name AS step_name,
       j.target_language, f.name AS file_name, p.id AS project_id, p.name AS project_name,
       COALESCE((SELECT pws.name FROM job_step_assignments pjsa
                 JOIN workflow_steps pws ON pws.id = pjsa.workflow_step_id
                 WHERE pjsa.job_id = jsa.job_id AND pws.step_order < ws.step_order
                 ORDER BY pws.step_order DESC LIMIT 1), '')::text AS previous_step_name
FROM job_step_assignments jsa
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
WHERE jsa.id = ANY(@ids::bigint[])
ORDER BY ws.step_order, jsa.job_id;

-- name: LockProjectTasks :many
-- The tasks among ids that belong to the project, locked for one assignment
-- write. Tenant-scoped through the project row: a task of another project or
-- org is left out, so the caller compares the count with the ids it asked for.
SELECT jsa.id, jsa.job_id, jsa.status, jsa.assigned_to, jsa.vendor_tenant_id,
       ws.name AS step_name, ws.step_type, j.file_id, j.target_language, f.name AS file_name,
       task_is_shared(jsa.id)::bool AS split
FROM job_step_assignments jsa
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
WHERE jsa.id = ANY(@ids::bigint[]) AND p.id = @project_id AND p.tenant_id = @tenant_id
  AND p.deleted_at IS NULL
ORDER BY jsa.id
FOR UPDATE OF jsa;
