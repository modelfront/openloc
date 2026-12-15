-- Vendor work: what a vendor organization sees of the tasks its client sent
-- it. Every query is scoped twice: by the vendor (job_step_assignments.
-- vendor_tenant_id) and by the vendor's own client (projects.tenant_id), so a
-- vendor never reaches another client's projects or another vendor's tasks.

-- name: ListVendorProjects :many
-- The client's projects that sent the vendor tasks, newest first, with how
-- many of the vendor's tasks are open, waiting to be assigned and done.
-- The vendor learns a project's name and the languages of its own tasks,
-- nothing else of the project. Keyset paging on the project id.
SELECT p.id, p.name, p.source_language,
       array_agg(DISTINCT j.target_language ORDER BY j.target_language)::text[] AS target_languages,
       count(*) FILTER (WHERE jsa.status IN ('pending', 'in_progress'))::int AS open_tasks,
       count(*) FILTER (WHERE jsa.status IN ('pending', 'in_progress') AND jsa.assigned_to IS NULL)::int AS queued_tasks,
       count(*) FILTER (WHERE jsa.status = 'completed')::int AS done_tasks
FROM projects p
JOIN files f ON f.project_id = p.id
JOIN jobs j ON j.file_id = f.id
JOIN job_step_assignments jsa ON jsa.job_id = j.id AND jsa.vendor_tenant_id = @vendor_tenant_id
WHERE p.tenant_id = @client_tenant_id AND p.deleted_at IS NULL AND p.archived_at IS NULL
  AND (NOT @after::bool OR p.id < @cursor_id::bigint)
GROUP BY p.id
ORDER BY p.id DESC
LIMIT @lim;

-- name: GetVendorProject :one
-- One project of the client, only when it sent the vendor a task: its name
-- and the languages of the vendor's tasks, nothing else.
SELECT p.id, p.name, p.source_language,
       array_agg(DISTINCT j.target_language ORDER BY j.target_language)::text[] AS target_languages
FROM projects p
JOIN files f ON f.project_id = p.id
JOIN jobs j ON j.file_id = f.id
JOIN job_step_assignments jsa ON jsa.job_id = j.id AND jsa.vendor_tenant_id = @vendor_tenant_id
WHERE p.id = @project_id AND p.tenant_id = @client_tenant_id AND p.deleted_at IS NULL
GROUP BY p.id;

-- name: ListVendorProjectTasks :many
-- The vendor's own tasks on the project, in the shape of the client's task
-- matrix rows. The client's steps stay out, and every person named is one of
-- the vendor's own members. A reason one of the vendor's own people gave on
-- sending the job back is kept on the task the job went back to (a return
-- with a NULL reason), not on the step that sent it: that step shows it from
-- there.
SELECT jsa.id, jsa.job_id, jsa.workflow_step_id, jsa.status, jsa.deadline, jsa.vendor_deadline,
       u.id AS assigned_to, u.name AS assignee_name, jsa.completed_at,
       CASE WHEN jsa.status = 'rejected' AND jsa.rejection_reason = '' THEN COALESCE((
              SELECT back.vendor_return_note FROM job_step_assignments back
              WHERE back.job_id = jsa.job_id AND back.vendor_tenant_id = jsa.vendor_tenant_id
                AND back.vendor_returned_at IS NOT NULL AND back.vendor_return_reason IS NULL
              ORDER BY back.vendor_returned_at DESC LIMIT 1), '')
            ELSE jsa.rejection_reason END::text AS rejection_reason,
       jsa.handoff_note, ws.name AS step_name, ws.step_order, ws.step_type,
       jsa.vendor_ready_at, jsa.vendor_answer, jsa.vendor_proposed_deadline,
       jsa.vendor_returned_at, jsa.vendor_returned_from, jsa.vendor_return_reason, jsa.vendor_return_note
FROM job_step_assignments jsa
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
LEFT JOIN users u ON u.id = jsa.assigned_to
WHERE jsa.vendor_tenant_id = @vendor_tenant_id
  AND p.id = @project_id AND p.tenant_id = @client_tenant_id AND p.deleted_at IS NULL
ORDER BY ws.step_order, jsa.job_id;

-- name: ListVendorProjectTaskPage :many
-- One page of the vendor's own tasks on the project, each with its job, for
-- the AI tools. Keyset paging on the task id. The client's steps stay out,
-- and every person named is one of the vendor's own members.
SELECT jsa.id, jsa.job_id, jsa.status, jsa.deadline, jsa.vendor_deadline, jsa.completed_at, jsa.vendor_ready_at,
       jsa.vendor_answer, jsa.vendor_proposed_deadline, jsa.assigned_to, COALESCE(NULLIF(u.name, ''), u.email, '')::text AS assignee_name,
       ws.name AS step_name, j.target_language, j.word_count, f.id AS file_id, f.name AS file_name
FROM job_step_assignments jsa
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
LEFT JOIN users u ON u.id = jsa.assigned_to
WHERE jsa.vendor_tenant_id = @vendor_tenant_id
  AND p.id = @project_id AND p.tenant_id = @client_tenant_id AND p.deleted_at IS NULL
  AND (NOT @after::bool OR jsa.id > @cursor_id::bigint)
ORDER BY jsa.id
LIMIT @lim;

-- name: ListVendorTasks :many
-- The vendor's open tasks for its Tasks page. assigned_to NULL lists every
-- task (a manager's view); otherwise only that member's. queued keeps the
-- tasks nobody has yet. ready NULL lists every task, true only the tasks
-- handed in and waiting for delivery, false only the others. answered NULL
-- lists every task, true only the accepted ones, false only the ones waiting
-- for the vendor's answer or the client's verdict on a deadline. returned NULL
-- lists every task, true only the tasks a later step sent back that nobody
-- holds (they wait for an admin or project manager to pass them on), false
-- only the others. Sorted by
-- due date, the vendor's own or else the client's (none last), then newest;
-- keyset paging on that pair, like the client's Tasks page.
SELECT jsa.id AS step_assignment_id, jsa.status AS step_status, jsa.deadline, jsa.vendor_deadline,
       (j.current_step_id IS NOT DISTINCT FROM jsa.id)::bool AS is_current,
       j.id AS job_id, j.target_language, j.word_count, j.translated_count, j.total_count,
       f.id AS file_id, f.name AS file_name,
       p.id AS project_id, p.name AS project_name, p.source_language,
       ws.name AS step_name,
       -- The job's last step has no next assignee, so its delivery takes no comment.
       -- It is the last of the job's own tasks: a later step of the project that
       -- does not run for the job's language is no step of the job.
       NOT EXISTS (SELECT 1 FROM job_step_assignments later
                   JOIN workflow_steps lws ON lws.id = later.workflow_step_id
                   WHERE later.job_id = jsa.job_id
                     AND lws.step_order > ws.step_order) AS is_last_step,
       jsa.assigned_to, COALESCE(NULLIF(u.name, ''), u.email, '')::text AS assignee_name,
       jsa.vendor_ready_at, COALESCE(NULLIF(rb.name, ''), rb.email, '')::text AS ready_by_name,
       jsa.vendor_ready_note, jsa.vendor_answer::text AS vendor_answer, jsa.vendor_proposed_deadline, jsa.vendor_sent_at,
       jsa.vendor_returned_at, jsa.vendor_returned_from,
       COALESCE(NULLIF(rf.name, ''), rf.email, '')::text AS returned_from_name,
       jsa.vendor_return_reason, jsa.vendor_return_note
FROM job_step_assignments jsa
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
LEFT JOIN users u ON u.id = jsa.assigned_to
LEFT JOIN users rb ON rb.id = jsa.vendor_ready_by
LEFT JOIN users rf ON rf.id = jsa.vendor_returned_from
WHERE jsa.vendor_tenant_id = @vendor_tenant_id
  AND p.tenant_id = @client_tenant_id AND p.deleted_at IS NULL AND p.archived_at IS NULL
  AND jsa.status IN ('pending', 'in_progress')
  AND (sqlc.narg('returned')::bool IS NULL
       OR (jsa.vendor_returned_at IS NOT NULL AND jsa.assigned_to IS NULL) = sqlc.narg('returned')::bool)
  AND (sqlc.narg('assigned_to')::bigint IS NULL OR jsa.assigned_to = sqlc.narg('assigned_to')::bigint)
  AND (NOT @queued::bool OR jsa.assigned_to IS NULL)
  AND (sqlc.narg('ready')::bool IS NULL OR (jsa.vendor_ready_at IS NOT NULL) = sqlc.narg('ready')::bool)
  AND (sqlc.narg('answered')::bool IS NULL OR (jsa.vendor_answer = 'accepted') = sqlc.narg('answered')::bool)
  AND (NOT @after::boolean
       OR COALESCE(jsa.vendor_deadline, jsa.deadline, 'infinity'::timestamptz) > @cursor_deadline::timestamptz
       OR (COALESCE(jsa.vendor_deadline, jsa.deadline, 'infinity'::timestamptz) = @cursor_deadline::timestamptz
           AND jsa.id < @cursor_id::bigint))
ORDER BY COALESCE(jsa.vendor_deadline, jsa.deadline, 'infinity'::timestamptz) ASC, jsa.id DESC
LIMIT @lim;

-- name: CountVendorReturnedTasks :one
-- How many of the vendor's tasks a later step sent back and nobody holds:
-- they wait for an admin or project manager to pass them on.
SELECT count(*)::int
FROM job_step_assignments jsa
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
WHERE jsa.vendor_tenant_id = @vendor_tenant_id AND jsa.vendor_returned_at IS NOT NULL
  AND jsa.assigned_to IS NULL AND jsa.status = 'in_progress'
  AND p.tenant_id = @client_tenant_id AND p.deleted_at IS NULL AND p.archived_at IS NULL;

-- name: CountVendorReadyTasks :one
-- How many of the vendor's tasks wait for delivery: handed in, still in
-- progress at the client.
SELECT count(*)::int
FROM job_step_assignments jsa
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
WHERE jsa.vendor_tenant_id = @vendor_tenant_id AND jsa.vendor_ready_at IS NOT NULL
  AND jsa.status = 'in_progress'
  AND p.tenant_id = @client_tenant_id AND p.deleted_at IS NULL AND p.archived_at IS NULL;

-- name: CountVendorUnansweredTasks :one
-- How many of the vendor's open tasks wait for its answer: sent, not yet
-- accepted, declined or proposed another deadline for.
SELECT count(*)::int
FROM job_step_assignments jsa
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
WHERE jsa.vendor_tenant_id = @vendor_tenant_id AND jsa.vendor_answer = 'waiting'
  AND jsa.status IN ('pending', 'in_progress')
  AND p.tenant_id = @client_tenant_id AND p.deleted_at IS NULL AND p.archived_at IS NULL;

-- name: AnswerVendorTasks :many
-- The vendor answers its tasks among @ids that wait for its answer:
-- 'accepted' (a deadline it proposed is dropped), 'proposed' with
-- proposed_deadline for the client to approve, or 'declined' with reason,
-- which takes the task out of its queue and back to the client. Scoped by
-- the vendor and its client; a task answered meanwhile is untouched. Returns
-- what History and the client's notice name: whoever sent the task and the
-- project's creator, each with whether they are still an active user with an
-- enabled membership of the client.
UPDATE job_step_assignments jsa
SET vendor_answer = @answer::text,
    vendor_tenant_id = CASE WHEN @answer::text = 'declined' THEN NULL ELSE jsa.vendor_tenant_id END,
    vendor_proposed_deadline = sqlc.narg('proposed_deadline')::timestamptz,
    vendor_declined_by = CASE WHEN @answer::text = 'declined' THEN @vendor_tenant_id::bigint END,
    vendor_decline_reason = sqlc.narg('reason')::text
FROM jobs j, files f, projects p, workflow_steps ws
WHERE jsa.id = ANY(@ids::bigint[]) AND jsa.vendor_tenant_id = @vendor_tenant_id::bigint
  AND jsa.vendor_answer IN ('waiting', 'proposed') AND jsa.status IN ('pending', 'in_progress')
  AND j.id = jsa.job_id AND f.id = j.file_id AND p.id = f.project_id AND ws.id = jsa.workflow_step_id
  AND p.tenant_id = @client_tenant_id AND p.deleted_at IS NULL AND p.archived_at IS NULL
RETURNING jsa.id, jsa.job_id, j.target_language, f.id AS file_id, f.name AS file_name,
          p.id AS project_id, p.name AS project_name, ws.name AS step_name,
          jsa.vendor_sent_by, EXISTS (
            SELECT 1 FROM memberships m JOIN users u ON u.id = m.user_id AND u.is_active
            WHERE m.tenant_id = p.tenant_id AND m.user_id = jsa.vendor_sent_by AND m.disabled_at IS NULL
          )::bool AS sender_is_member,
          p.created_by AS project_created_by, EXISTS (
            SELECT 1 FROM memberships m JOIN users u ON u.id = m.user_id AND u.is_active
            WHERE m.tenant_id = p.tenant_id AND m.user_id = p.created_by AND m.disabled_at IS NULL
          )::bool AS creator_is_member;

-- name: SendBackVendorTasks :many
-- The vendor's managers send handed-in tasks among @ids back to whoever has
-- them: the hand-in ends and the task is theirs to work again. A task whose
-- person can no longer use the vendor org (removed, disabled, deactivated)
-- or is on hold goes to the vendor's queue instead, and assigned_to comes back NULL. Scoped
-- by the vendor and its client; a task not waiting for delivery is untouched.
-- Returns what the notices name.
UPDATE job_step_assignments jsa
SET vendor_ready_at = NULL, vendor_ready_by = NULL, vendor_ready_note = NULL,
    assigned_to = CASE WHEN EXISTS (
      SELECT 1 FROM memberships m JOIN users u ON u.id = m.user_id AND u.is_active
      WHERE m.tenant_id = jsa.vendor_tenant_id AND m.user_id = jsa.assigned_to AND m.disabled_at IS NULL
        AND m.work_status <> 'on_hold'
    ) THEN jsa.assigned_to END
FROM jobs j, files f, projects p, workflow_steps ws
WHERE jsa.id = ANY(@ids::bigint[]) AND jsa.vendor_tenant_id = @vendor_tenant_id
  AND jsa.vendor_ready_at IS NOT NULL AND jsa.status = 'in_progress'
  AND j.id = jsa.job_id AND f.id = j.file_id AND p.id = f.project_id AND ws.id = jsa.workflow_step_id
  AND p.tenant_id = @client_tenant_id AND p.deleted_at IS NULL AND p.archived_at IS NULL
RETURNING jsa.id, jsa.assigned_to, j.id AS job_id, j.target_language, f.name AS file_name,
          p.id AS project_id, p.name AS project_name, ws.name AS step_name;

-- name: ListVendorAssignCandidates :many
-- The vendor members tasks may go to: active people with an enabled
-- membership who are not on hold, by name. Whether each may take the tasks (language pair, steps,
-- domains) is assignlimit's rule.
SELECT u.id, COALESCE(NULLIF(u.name, ''), u.email)::text AS name, u.email, m.role
FROM memberships m
JOIN users u ON u.id = m.user_id AND u.is_active
WHERE m.tenant_id = @vendor_tenant_id AND m.disabled_at IS NULL AND m.work_status <> 'on_hold'
ORDER BY name, u.id;

-- name: CountVendorGrantJobs :one
-- The acting-vendor gate: how many distinct jobs of the vendor's client the
-- member holds an open, accepted task of for this vendor (its admins and project
-- managers: any open task of the vendor; a member's own never once they
-- handed it in), among those the request names. A
-- write needs the task to be the job's current step. Each filter is
-- optional; the caller compares the count with what it asked for.
SELECT count(DISTINCT j.id)::int
FROM job_step_assignments jsa
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
WHERE jsa.vendor_tenant_id = @vendor_tenant_id AND (jsa.assigned_to = @user_id OR @manager::bool)
  AND jsa.status IN ('pending', 'in_progress') AND jsa.vendor_answer = 'accepted'
  AND (@manager::bool OR jsa.vendor_ready_at IS NULL)
  AND p.tenant_id = @client_tenant_id AND p.deleted_at IS NULL
  AND (NOT @write::bool OR (jsa.status = 'in_progress' AND j.current_step_id = jsa.id))
  AND (sqlc.narg('job_ids')::bigint[] IS NULL OR j.id = ANY(sqlc.narg('job_ids')::bigint[]))
  AND (sqlc.narg('project_id')::bigint IS NULL OR p.id = sqlc.narg('project_id')::bigint)
  AND (sqlc.narg('file_id')::bigint IS NULL OR f.id = sqlc.narg('file_id')::bigint)
  AND (sqlc.narg('translation_id')::bigint IS NULL OR EXISTS (
        SELECT 1 FROM translations t JOIN segments s ON s.id = t.segment_id
        WHERE t.id = sqlc.narg('translation_id')::bigint
          AND s.file_id = j.file_id AND t.target_language = j.target_language));

-- name: ListVendorTasksByIDs :many
-- The vendor's tasks among @ids, with the job's language pair and project,
-- for an assignment or its picker. Scoped by the vendor and its client.
SELECT jsa.id, jsa.status, jsa.assigned_to, j.target_language, p.source_language, p.id AS project_id, p.name AS project_name,
       j.id AS job_id, jsa.deadline, jsa.vendor_answer::text AS vendor_answer, f.id AS file_id, f.name AS file_name, ws.name AS step_name,
       (jsa.vendor_returned_at IS NOT NULL)::bool AS returned
FROM job_step_assignments jsa
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
WHERE jsa.id = ANY(@ids::bigint[]) AND jsa.vendor_tenant_id = @vendor_tenant_id
  AND p.tenant_id = @client_tenant_id AND p.deleted_at IS NULL AND p.archived_at IS NULL;

-- name: LockVendorTasks :exec
-- Locks the vendor's tasks among @ids, in id order, so an assignment's check and
-- write see the same rows and two assignments never deadlock.
SELECT jsa.id FROM job_step_assignments jsa
WHERE jsa.id = ANY(@ids::bigint[]) AND jsa.vendor_tenant_id = @vendor_tenant_id
ORDER BY jsa.id
FOR UPDATE;

-- name: AssignVendorTasks :execrows
-- Gives the vendor's open tasks among @ids to a member, or back to the queue
-- with NULL. Giving a task to a member accepts it. Scoped by the vendor, so
-- another vendor's task is untouched.
UPDATE job_step_assignments
SET assigned_to = sqlc.narg('assigned_to'),
    vendor_answer = CASE WHEN sqlc.narg('assigned_to')::bigint IS NULL THEN vendor_answer ELSE 'accepted' END
WHERE id = ANY(@ids::bigint[]) AND vendor_tenant_id = @vendor_tenant_id
  AND status IN ('pending', 'in_progress');

-- name: SetVendorReturnNotes :execrows
-- The comment a manager passes on with the tasks a later step sent back,
-- among @ids: all their member reads about why. NULL clears it. A task that
-- was not sent back takes none. Scoped by the vendor.
UPDATE job_step_assignments
SET vendor_return_note = sqlc.narg('note')
WHERE id = ANY(@ids::bigint[]) AND vendor_tenant_id = @vendor_tenant_id
  AND vendor_returned_at IS NOT NULL AND status IN ('pending', 'in_progress');

-- name: SetVendorTaskDeadlines :execrows
-- Sets the vendor's own due date on its open tasks among @ids, or clears it
-- with NULL. Scoped by the vendor; the caller checked the client's deadlines
-- under the lock.
UPDATE job_step_assignments
SET vendor_deadline = sqlc.narg('vendor_deadline')
WHERE id = ANY(@ids::bigint[]) AND vendor_tenant_id = @vendor_tenant_id
  AND status IN ('pending', 'in_progress');

-- name: ListVendorAnalyses :many
-- The analyses of a project the vendor may read, newest first: its own, and
-- the finished ones of the client and of other vendors that cover one of its
-- jobs, each cut to the vendor's jobs (job_ids). A vendor's analysis names
-- the vendor (vendor_name), never who ran it.
WITH mine AS (
  SELECT DISTINCT jsa.job_id
  FROM job_step_assignments jsa
  JOIN jobs j ON j.id = jsa.job_id
  JOIN files f ON f.id = j.file_id
  WHERE f.project_id = @project_id AND jsa.vendor_tenant_id = @vendor_tenant_id
)
SELECT a.id, a.project_id, a.name, a.status, a.error_message, a.source_language, a.created_at, a.completed_at,
       COALESCE(a.vendor_tenant_id = @vendor_tenant_id, false)::bool AS own, v.name AS vendor_name,
       ARRAY(SELECT DISTINCT ja.job_id FROM job_analysis ja
             WHERE ja.analysis_id = a.id AND ja.job_id IN (SELECT job_id FROM mine)
             ORDER BY 1)::bigint[] AS job_ids
FROM analyses a
JOIN projects p ON p.id = a.project_id
LEFT JOIN tenants v ON v.id = a.vendor_tenant_id
WHERE a.project_id = @project_id AND a.tenant_id = @client_tenant_id
  AND p.tenant_id = @client_tenant_id AND p.deleted_at IS NULL AND a.deleted_at IS NULL
  AND (a.vendor_tenant_id = @vendor_tenant_id
       OR (a.status = 'completed'
           AND EXISTS (SELECT 1 FROM job_analysis ja WHERE ja.analysis_id = a.id AND ja.job_id IN (SELECT job_id FROM mine))))
ORDER BY a.created_at DESC;

-- name: GetVendorAnalysis :one
-- One analysis the vendor may read, on the terms of ListVendorAnalyses.
WITH mine AS (
  SELECT DISTINCT jsa.job_id
  FROM job_step_assignments jsa
  JOIN jobs j ON j.id = jsa.job_id
  JOIN files f ON f.id = j.file_id
  JOIN analyses a0 ON a0.id = @id AND a0.project_id = f.project_id
  WHERE jsa.vendor_tenant_id = @vendor_tenant_id
)
SELECT a.id, a.project_id, a.name, a.status, a.error_message, a.source_language, a.created_at, a.completed_at,
       COALESCE(a.vendor_tenant_id = @vendor_tenant_id, false)::bool AS own, v.name AS vendor_name,
       ARRAY(SELECT DISTINCT ja.job_id FROM job_analysis ja
             WHERE ja.analysis_id = a.id AND ja.job_id IN (SELECT job_id FROM mine)
             ORDER BY 1)::bigint[] AS job_ids
FROM analyses a
JOIN projects p ON p.id = a.project_id
LEFT JOIN tenants v ON v.id = a.vendor_tenant_id
WHERE a.id = @id AND a.tenant_id = @client_tenant_id
  AND p.tenant_id = @client_tenant_id AND p.deleted_at IS NULL AND a.deleted_at IS NULL
  AND (a.vendor_tenant_id = @vendor_tenant_id
       OR (a.status = 'completed'
           AND EXISTS (SELECT 1 FROM job_analysis ja WHERE ja.analysis_id = a.id AND ja.job_id IN (SELECT job_id FROM mine))));

-- name: ListVendorJobAnalysis :many
-- An analysis's breakdown rows for the vendor's jobs only. The caller has
-- read the analysis with GetVendorAnalysis.
SELECT ja.*
FROM job_analysis ja
WHERE ja.analysis_id = @analysis_id
  AND EXISTS (SELECT 1 FROM job_step_assignments jsa WHERE jsa.job_id = ja.job_id AND jsa.vendor_tenant_id = @vendor_tenant_id)
ORDER BY ja.target_language ASC, ja.job_id ASC;

-- name: ListVendorProjectJobIDs :many
-- The jobs of a project with a task of the vendor's, for the vendor's own
-- analyses.
SELECT DISTINCT jsa.job_id
FROM job_step_assignments jsa
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
WHERE f.project_id = @project_id AND p.tenant_id = @client_tenant_id AND p.deleted_at IS NULL
  AND jsa.vendor_tenant_id = @vendor_tenant_id
ORDER BY 1;
