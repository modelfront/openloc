-- name: ListProjects :many
-- Internal: unfiltered, no pagination (seed tooling and tests). UI uses
-- ListProjectsFiltered.
SELECT * FROM projects WHERE tenant_id = $1 AND deleted_at IS NULL ORDER BY created_at DESC;

-- name: ListProjectsFiltered :many
-- Paginated + filtered project list for the UI.
-- All filters are optional (NULL → no filter); tenant_id is always applied.
-- Sort by id DESC for stable cursor pagination (newest-created first).
-- Caller passes limit+1 to detect has_more in the handler.
-- created_by_name is the creator's display name, resolved here so a list row
-- arrives ready to render (same denormalize-a-name-into-the-payload
-- pattern as customer_name in ListTMCollections). Precedence:
--   1. users.name
--   2. users.email  — when the name is blank (the column defaults to an empty
--                     string and signup/SSO paths don't always set one)
--   3. blank        — when there is no user at all: created_by is NULL (row
--                     predates attribution) or the user was deleted
SELECT p.*,
  COALESCE(NULLIF(u.name, ''), u.email, '')::text AS created_by_name,
  COALESCE(cv.value, '')::text AS customer_name,
  cv.id AS customer_value_id,
  -- Jobs that failed: the list marks the project, whatever its status.
  (SELECT count(*) FROM jobs j JOIN files f ON f.id = j.file_id
    WHERE f.project_id = p.id AND j.status = 'failed')::int AS failed_job_count
FROM projects p
LEFT JOIN users u ON u.id = p.created_by
-- Customer is a built-in label, so the row's customer is
-- the value it picked. Denormalized here for the same reason created_by_name
-- is: a list row should arrive ready to render.
LEFT JOIN label_definitions cd ON cd.tenant_id = p.tenant_id
                              AND cd.system_key = 'customer' AND cd.deleted_at IS NULL
LEFT JOIN project_labels cpl ON cpl.project_id = p.id AND cpl.label_definition_id = cd.id
LEFT JOIN label_values cv ON cv.id = cpl.label_value_id AND cv.deleted_at IS NULL
WHERE p.tenant_id = @tenant_id AND p.deleted_at IS NULL
  AND (@cursor::bigint = 0 OR p.id < @cursor)
  -- archived keeps the archived projects, whatever their status; otherwise
  -- only projects not archived are kept (the list's Active). status stays
  -- typed so idx_projects_tenant_status serves it.
  AND CASE WHEN @archived::bool THEN p.archived_at IS NOT NULL ELSE p.archived_at IS NULL END
  AND (sqlc.narg('status')::project_status IS NULL OR p.status = sqlc.narg('status')::project_status)
  -- customer_id filters by the Customer label's value id.
  AND (sqlc.narg('customer_id')::bigint IS NULL OR cpl.label_value_id = sqlc.narg('customer_id')::bigint)
  AND (sqlc.narg('source_lang')::text IS NULL OR p.source_language = sqlc.narg('source_lang')::text)
  AND (sqlc.narg('target_lang')::text IS NULL OR p.target_languages @> ARRAY[sqlc.narg('target_lang')::text])
  AND (sqlc.narg('created_by')::bigint IS NULL OR p.created_by = sqlc.narg('created_by')::bigint)
  -- creator_group: 'customers' are the projects a requester (a portal user)
  -- made, 'team' the ones any other member made.
  AND (sqlc.narg('creator_group')::text IS NULL
       OR (p.created_by IS NOT NULL AND (sqlc.narg('creator_group')::text = 'customers') = EXISTS (
            SELECT 1 FROM memberships m
            WHERE m.user_id = p.created_by AND m.tenant_id = p.tenant_id AND m.role = 'requester')))
  AND (sqlc.narg('created_via')::text IS NULL OR p.created_via = sqlc.narg('created_via')::text)
  -- workflow_kind: 'ai' keeps the projects whose steps all run by themselves
  -- (AI and pre-translation: raw MT or AI only), 'human' the ones with a
  -- human or hybrid step.
  AND (sqlc.narg('workflow_kind')::text IS NULL OR (
       EXISTS (SELECT 1 FROM workflow_steps ws WHERE ws.settings_profile_id = p.settings_profile_id)
       AND (sqlc.narg('workflow_kind')::text = 'human') = EXISTS (
            SELECT 1 FROM workflow_steps ws
            WHERE ws.settings_profile_id = p.settings_profile_id AND ws.step_type IN ('human', 'hybrid'))))
  -- workflow_id is the library workflow the project's steps came from.
  AND (sqlc.narg('workflow_id')::bigint IS NULL OR EXISTS (
       SELECT 1 FROM settings_profiles sp
       WHERE sp.id = p.settings_profile_id AND sp.workflow_id = sqlc.narg('workflow_id')::bigint))
  -- label_value_ids keeps the projects that picked every one of these label
  -- values (Domain and custom labels; a project picks one value per label).
  AND (sqlc.narg('label_value_ids')::bigint[] IS NULL OR (
       SELECT count(DISTINCT pl.label_value_id) FROM project_labels pl
       WHERE pl.project_id = p.id AND pl.label_value_id = ANY(sqlc.narg('label_value_ids')::bigint[]))
       = cardinality(sqlc.narg('label_value_ids')::bigint[]))
  AND (sqlc.narg('q')::text IS NULL OR p.name ILIKE '%' || sqlc.narg('q')::text || '%')
  -- deadline_bands keeps the projects in any of the named bands. Bands and
  -- their edges are the deadline chip's (web/src/lib/deadline.ts): overdue,
  -- approaching (due within 24h), soon (1-7 days), far (later), none (no
  -- deadline). A completed project is never overdue or due, so it lands only
  -- in none, and only when it has no deadline.
  AND (sqlc.narg('deadline_bands')::text[] IS NULL
       OR ('none' = ANY(sqlc.narg('deadline_bands')::text[]) AND p.deadline IS NULL)
       OR (p.status <> 'completed' AND (
            ('overdue' = ANY(sqlc.narg('deadline_bands')::text[]) AND p.deadline < now())
         OR ('approaching' = ANY(sqlc.narg('deadline_bands')::text[])
             AND p.deadline >= now() AND p.deadline <= now() + interval '24 hours')
         OR ('soon' = ANY(sqlc.narg('deadline_bands')::text[])
             AND p.deadline > now() + interval '24 hours' AND p.deadline <= now() + interval '7 days')
         OR ('far' = ANY(sqlc.narg('deadline_bands')::text[]) AND p.deadline > now() + interval '7 days'))))
ORDER BY p.id DESC
LIMIT @lim;

-- name: GetProjectListRow :one
-- One project as ListProjectsFiltered returns it (creator and customer names
-- included), for GET /api/projects/{id}. Its own statement, so the lookup
-- always plans on the primary key.
SELECT p.*,
  COALESCE(NULLIF(u.name, ''), u.email, '')::text AS created_by_name,
  COALESCE(cv.value, '')::text AS customer_name,
  cv.id AS customer_value_id,
  -- Jobs that failed: the list marks the project, whatever its status.
  (SELECT count(*) FROM jobs j JOIN files f ON f.id = j.file_id
    WHERE f.project_id = p.id AND j.status = 'failed')::int AS failed_job_count
FROM projects p
LEFT JOIN users u ON u.id = p.created_by
LEFT JOIN label_definitions cd ON cd.tenant_id = p.tenant_id
                              AND cd.system_key = 'customer' AND cd.deleted_at IS NULL
LEFT JOIN project_labels cpl ON cpl.project_id = p.id AND cpl.label_definition_id = cd.id
LEFT JOIN label_values cv ON cv.id = cpl.label_value_id AND cv.deleted_at IS NULL
WHERE p.id = @id AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL;

-- name: ListProjectCreators :many
-- Creators of the tenant's projects — the option set for the list's
-- "Created by" filter, one capped page at a time.
--
-- Why a dedicated query rather than reusing /api/members: a member who never
-- created a project is a dead filter option (it can only produce "no results"),
-- and the member list is full of them — including leftover test accounts. The
-- TM and term-base lists derive their options from the rows on screen, but this
-- list is cursor-paginated, so its rows can't see creators on later pages. This
-- is authoritative across every page.
--
-- Every customer who sends a portal request is a creator, so the set grows
-- without bound: q matches name or email as plain text, lim caps the page.
-- pinned holds the creator the filter is set to and the caller (the "Me"
-- shortcut); they come first even when q does not match them, so neither
-- drops out of the list while the user types.
--
-- Unattributed projects contribute nothing — there's no id to filter by.
-- Deactivated users are included on purpose: their projects still show their
-- name, so the filter must be able to reach them.
SELECT u.id,
  COALESCE(NULLIF(u.name, ''), u.email, '')::text AS name
FROM users u
WHERE EXISTS (SELECT 1 FROM projects p
              WHERE p.created_by = u.id AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL)
  AND (sqlc.narg('q')::text IS NULL
       OR strpos(lower(u.name), lower(sqlc.narg('q')::text)) > 0
       OR strpos(lower(u.email), lower(sqlc.narg('q')::text)) > 0
       OR u.id = ANY(@pinned::bigint[]))
ORDER BY u.id = ANY(@pinned::bigint[]) DESC,
  COALESCE(NULLIF(u.name, ''), u.email, '')::text, u.id
LIMIT @lim;

-- name: GetProject :one
SELECT * FROM projects WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL;

-- name: CreateProject :one
-- Customer_id, status, created_by are nullable / have a DEFAULT.
-- Caller passes nil/zero for customer_id and created_by when not set, and
-- the literal default for status if the request didn't specify one — sqlc
-- can't elide columns from an INSERT, so we list them all explicitly.
-- deadline is nullable and settable at create: whoever can create a project
-- can set its initial deadline; modifying it later is admin-only via
-- UpdateProjectMetadata.
INSERT INTO projects (
  name, description, source_language, target_languages,
  tenant_id, settings_profile_id,
  customer_id, status, created_by, deadline
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING *;

-- name: SetProjectCreatedVia :one
-- Marks where a project was made, in its create transaction ('app' is the
-- column default).
UPDATE projects SET created_via = @created_via
WHERE id = @id AND tenant_id = @tenant_id
RETURNING *;

-- name: UpdateProjectMetadata :one
-- Partial PATCH. Each sqlc.narg field is "absent → keep" via the
-- COALESCE-with-NULL-sentinel pattern. customer_id and deadline have their
-- own clear-flags because COALESCE can't distinguish "absent" from "set to
-- NULL" — the handler passes clear_customer/clear_deadline=true to clear
-- (sets the column to NULL), otherwise the column keeps its current value
-- OR is set to the new one.
UPDATE projects
SET
  name         = COALESCE(sqlc.narg('name')::text, name),
  description  = COALESCE(sqlc.narg('description')::text, description),
  status       = COALESCE(sqlc.narg('status')::project_status, status),
  customer_id  = CASE
                   WHEN @clear_customer::bool THEN NULL
                   ELSE COALESCE(sqlc.narg('customer_id')::bigint, customer_id)
                 END,
  deadline     = CASE
                   WHEN @clear_deadline::bool THEN NULL
                   ELSE COALESCE(sqlc.narg('deadline')::timestamptz, deadline)
                 END,
  updated_at   = now()
WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL
RETURNING *;

-- name: UpdateProjectDraft :one
-- Full replace of a draft's metadata — the wizard autosaves its whole form, so
-- unlike UpdateProjectMetadata there is no absent-keeps. The status predicate
-- is what keeps this off live projects: a non-draft row is ErrNoRows → 404.
UPDATE projects
SET
  name             = $3,
  source_language  = $4,
  target_languages = $5,
  customer_id      = $6,
  deadline         = $7,
  updated_at       = now()
WHERE id = $1 AND tenant_id = $2 AND status = 'draft' AND deleted_at IS NULL
RETURNING *;

-- name: PublishProjectDraft :one
-- draft → in_progress. The handler validates the required fields first;
-- projects_complete_unless_draft is the constraint behind it.
UPDATE projects
SET status = 'in_progress', updated_at = now()
WHERE id = $1 AND tenant_id = $2 AND status = 'draft' AND deleted_at IS NULL
RETURNING *;

-- name: ReevaluateProjectAutoComplete :many
-- Auto-complete rule. Returns the new status, or no row
-- when nothing should change — the common case, hence :many rather than :one
-- (which would report "no change" as pgx.ErrNoRows).
--
-- The `done < total` branch reopens a completed project that has unfinished
-- work again: pipeline re-runs un-complete jobs and API uploads add new ones,
-- neither of which re-evaluates.
--
-- TODO(soft-delete): add `AND j.deleted_at IS NULL` once jobs carry a
-- tombstone. File soft-delete must propagate to jobs.
WITH counts AS (
  SELECT count(*) AS total,
         count(*) FILTER (WHERE j.status = 'completed') AS done
  FROM jobs j
  JOIN files f ON f.id = j.file_id
  WHERE f.project_id = @project_id
)
UPDATE projects p
SET status = CASE WHEN c.total > 0 AND c.done = c.total
                  THEN 'completed'::project_status
                  ELSE 'in_progress'::project_status END,
    updated_at = now()
FROM counts c, settings_profiles sp
WHERE p.id = @project_id AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL
  AND sp.id = p.settings_profile_id AND sp.auto_complete
  AND p.status <> 'draft'
  -- Unarchiving gives a project back the status it had.
  AND p.archived_at IS NULL
  AND ((c.total > 0 AND c.done = c.total
        AND p.status <> 'completed' AND p.status <> 'on_hold')
    OR ((c.total = 0 OR c.done < c.total) AND p.status = 'completed'))
RETURNING p.status;

-- name: LockLiveProject :one
-- The project, locked for an archive, unarchive or delete in the same transaction.
SELECT * FROM projects
WHERE id = @id AND tenant_id = @tenant_id AND deleted_at IS NULL
FOR UPDATE;

-- name: CountRunningProjectJobs :one
-- Internal: the caller locked the project tenant-scoped. The jobs of the
-- project whose automation is queued or running, by the running predicate of
-- ClaimJobPipeline; a run untouched for 30 minutes belongs to a dead pod and
-- does not count. A queued run let through here does not start: StartJobRun
-- refuses a job of an archived project.
SELECT count(*)::int FROM jobs j
JOIN files f ON f.id = j.file_id
WHERE f.project_id = @project_id
  AND j.status IN ('queued', 'in_progress')
  AND lower(coalesce(j.current_step, '')) NOT LIKE '%complete'
  AND j.updated_at >= now() - interval '30 minutes';

-- name: SetProjectArchived :one
-- The caller locked the project with LockLiveProject.
-- archived true stamps archived_at, false clears it; status is never touched.
UPDATE projects
SET archived_at = CASE WHEN @archived::bool THEN now() END, updated_at = now()
WHERE id = @id AND tenant_id = @tenant_id AND deleted_at IS NULL
RETURNING *;

-- name: SetProjectTemplate :one
UPDATE projects SET template_id = $2, updated_at = now() WHERE id = $1 AND tenant_id = $3 AND deleted_at IS NULL RETURNING *;

-- name: MarkProjectDeleted :execrows
-- Soft-deletes a project; every read leaves it out from here on and
-- projectdelete purges it. draft_only refuses a live project in the same
-- statement, so a draft published since the caller read it stays. A
-- trash_days above 0 puts a project that is not a draft in Trash for that
-- many days before the purge; a draft is purged at once.
UPDATE projects SET deleted_at = now(), updated_at = now(),
    purge_after = CASE WHEN @trash_days::int > 0 AND status <> 'draft'
                       THEN now() + make_interval(days => @trash_days::int) END
WHERE id = @id AND tenant_id = @tenant_id AND deleted_at IS NULL
  AND (NOT @draft_only::bool OR status = 'draft');

-- name: RestoreProject :one
-- Takes a project out of Trash with everything it had. Only before its
-- purge_after: from then on the purge may be running.
UPDATE projects SET deleted_at = NULL, purge_after = NULL, updated_at = now()
WHERE id = @id AND tenant_id = @tenant_id AND purge_after > now()
RETURNING *;

-- name: DueTrashedProject :execrows
-- Delete forever: a project in Trash becomes due for its purge now, so the
-- purge takes it and a restore no longer can.
UPDATE projects SET purge_after = now(), updated_at = now()
WHERE id = @id AND tenant_id = @tenant_id AND purge_after > now();

-- name: StopProjectJobsForTrash :exec
-- The project's automation stops when it goes to Trash, so no paid MT or AI
-- call runs for it there. A run in progress takes the stop flag and ends at
-- its next chunk (the cooperative stop of RequestJobStop), which writes its
-- stopped label. A queued run that has not started yet is stopped at once
-- with the stopped label, and keeps the flag so StartJobRun refuses it should
-- its task still arrive; a later claim clears the flag. A run untouched for
-- 30 minutes belongs to a pod that died and would never take the flag, so it
-- is stopped at once without one, as the Stop handler closes it out. The
-- labels come from pipeline.StoppedStepLabel: @ai_label for an AI step or
-- QE+APE run, @mt_label for the rest.
UPDATE jobs SET updated_at = now(),
    status = CASE WHEN jobs.status = 'queued' OR jobs.updated_at < now() - interval '30 minutes'
                  THEN 'stopped' ELSE jobs.status END,
    stop_requested_at = CASE WHEN jobs.status = 'in_progress' AND jobs.updated_at < now() - interval '30 minutes'
                             THEN NULL ELSE now() END,
    current_step = CASE
        WHEN jobs.status = 'in_progress' AND jobs.updated_at >= now() - interval '30 minutes' THEN jobs.current_step
        WHEN jobs.current_step LIKE '%AI step%' OR jobs.current_step LIKE '%QE+APE%' THEN @ai_label::text
        ELSE @mt_label::text END
FROM files f
JOIN projects p ON p.id = f.project_id AND p.tenant_id = @tenant_id
WHERE f.id = jobs.file_id AND f.project_id = @project_id
  AND jobs.status IN ('queued', 'in_progress')
  AND lower(coalesce(jobs.current_step, '')) NOT LIKE '%complete'
  AND jobs.stop_requested_at IS NULL;

-- name: RearmProjectCMSDeliveries :exec
-- A project restored from Trash retries its failed connector deliveries: the
-- delivery worker fails them while the project is hidden. Reached through the
-- project's jobs, so the unique job_id index serves it.
UPDATE cms_deliveries
SET status = 'pending', attempts = 0, next_attempt_at = now(), error = '', updated_at = now()
WHERE tenant_id = @tenant_id AND status = 'failed'
  AND job_id IN (SELECT j.id FROM jobs j JOIN files f ON f.id = j.file_id
                 WHERE f.project_id = @project_id);

-- name: ListTrashedProjects :many
-- The Trash: deleted projects of the tenant that can still be restored,
-- newest first. Caller passes limit+1 to detect has_more.
SELECT p.id, p.name, p.status, p.source_language, p.target_languages,
       p.deleted_at::timestamptz AS deleted_at, p.purge_after::timestamptz AS purge_after
FROM projects p
WHERE p.tenant_id = @tenant_id AND p.purge_after > now()
  AND (@cursor::bigint = 0 OR p.id < @cursor)
  AND (sqlc.narg('q')::text IS NULL OR strpos(lower(p.name), lower(sqlc.narg('q')::text)) > 0)
ORDER BY p.id DESC
LIMIT @lim;

-- Internal: get project by ID without tenant filter (for pipeline/job use)
-- name: GetProjectByID :one
SELECT * FROM projects WHERE id = $1;

-- name: ListDeletedProjects :many
-- Internal: projectdelete sweep. Every deleted project due for its purge:
-- not in Trash, or past its time there.
SELECT id, tenant_id FROM projects
WHERE deleted_at IS NOT NULL AND (purge_after IS NULL OR purge_after <= now())
ORDER BY id;

-- name: GetDeletedProject :one
-- Internal: projectdelete. The project only while it is marked deleted and
-- due for its purge, so a project in Trash is never purged early.
SELECT id, tenant_id, settings_profile_id FROM projects
WHERE id = @id AND tenant_id = @tenant_id AND deleted_at IS NOT NULL
  AND (purge_after IS NULL OR purge_after <= now());

-- name: PurgeDeletedProjectSegmentBatch :execrows
-- Internal: projectdelete. Up to @lim segments of a deleted project, with
-- their translations, history, holds, comments and QA results by cascade.
DELETE FROM segments
WHERE id = ANY(ARRAY(
    SELECT s.id FROM files f
    JOIN projects p ON p.id = f.project_id AND p.deleted_at IS NOT NULL
    JOIN segments s ON s.file_id = f.id
    WHERE f.project_id = @project_id
    LIMIT @lim
));

-- name: PurgeDeletedProjectFileBatch :execrows
-- Internal: projectdelete. Up to @lim files of a deleted project, run after its
-- segments are gone, with their jobs and the jobs' rows by cascade.
DELETE FROM files
WHERE id = ANY(ARRAY(
    SELECT f.id FROM files f
    JOIN projects p ON p.id = f.project_id AND p.deleted_at IS NOT NULL
    WHERE f.project_id = @project_id
    LIMIT @lim
));

-- name: DetachDeletedProjectKeyUsageBatch :execrows
-- Internal: projectdelete. Up to @lim AI usage events of a deleted project
-- that name a key lose their project and job and stay: a key's monthly token
-- total, which its limit reads, is what the provider billed.
UPDATE ai_usage_events SET project_id = NULL, job_id = NULL
WHERE id = ANY(ARRAY(
    SELECT e.id FROM ai_usage_events e
    JOIN projects p ON p.id = e.project_id AND p.deleted_at IS NOT NULL
    WHERE e.project_id = @project_id::bigint AND e.token_id IS NOT NULL
    LIMIT @lim
));

-- name: PurgeDeletedProjectUsageBatch :execrows
-- Internal: projectdelete. Up to @lim AI usage events of a deleted project
-- that name no key.
DELETE FROM ai_usage_events
WHERE id = ANY(ARRAY(
    SELECT e.id FROM ai_usage_events e
    JOIN projects p ON p.id = e.project_id AND p.deleted_at IS NOT NULL
    WHERE e.project_id = @project_id::bigint AND e.token_id IS NULL
    LIMIT @lim
));

-- name: PurgeDeletedProjectPendingTMBatch :execrows
-- Internal: projectdelete. Up to @lim pending TM entries of a deleted project.
-- Confirmed entries stay; PurgeDeletedProjectTMLinkBatch clears their link.
DELETE FROM translation_memory
WHERE id = ANY(ARRAY(
    SELECT tm.id FROM translation_memory tm
    JOIN projects p ON p.id = tm.project_id AND p.deleted_at IS NOT NULL
    WHERE tm.project_id = @project_id::bigint AND tm.status = 'pending'
    LIMIT @lim
));

-- name: PurgeDeletedProjectTMLinkBatch :execrows
-- Internal: projectdelete. Clears the project link of up to @lim TM entries
-- of a deleted project (its pending entries are gone by then), so the row
-- delete's ON DELETE SET NULL has nothing left to update in one statement.
UPDATE translation_memory SET project_id = NULL
WHERE id = ANY(ARRAY(
    SELECT tm.id FROM translation_memory tm
    JOIN projects p ON p.id = tm.project_id AND p.deleted_at IS NOT NULL
    WHERE tm.project_id = @project_id::bigint
    LIMIT @lim
));

-- name: PurgeDeletedProjectEventBatch :execrows
-- Internal: projectdelete. Up to @lim activity events of a deleted project.
DELETE FROM project_events
WHERE id = ANY(ARRAY(
    SELECT e.id FROM project_events e
    JOIN projects p ON p.id = e.project_id AND p.deleted_at IS NOT NULL
    WHERE e.project_id = @project_id::bigint
    LIMIT @lim
));

-- name: PurgeDeletedProject :one
-- Internal: projectdelete. The project row, once its large children are gone;
-- the rest goes by cascade. Returns the settings profile to delete with it.
DELETE FROM projects WHERE id = @id AND deleted_at IS NOT NULL
RETURNING settings_profile_id;

-- name: TryLockProjectDelete :one
-- Internal: projectdelete. The project's purge lock, held by the connection
-- for the whole run, so two purges of one project never run together.
SELECT pg_try_advisory_lock(hashtextextended('project-delete:' || @project_id::bigint, 0))::bool AS locked;

-- name: UnlockProjectDelete :one
-- Internal: projectdelete. Releases TryLockProjectDelete on the same connection.
SELECT pg_advisory_unlock(hashtextextended('project-delete:' || @project_id::bigint, 0))::bool AS unlocked;

-- name: ListProjectSettingsNames :many
-- The display names of what one project's settings point at (kind, id,
-- name), so a read-only view needs no org-wide list. Every row is held to the
-- tenant: a user only when they are a member of it, a vendor only when it is
-- one of its vendor orgs. Retired rows keep their names.
SELECT 'tm'::text AS kind, c.id, c.name FROM tm_collections c
WHERE c.tenant_id = @tenant_id AND c.id = ANY(@tm_ids::bigint[])
UNION ALL
SELECT 'term_base'::text, tb.id, tb.name FROM term_bases tb
WHERE tb.tenant_id = @tenant_id AND tb.id = ANY(@term_base_ids::bigint[])
UNION ALL
SELECT 'qa_profile'::text, qp.id, qp.name FROM qa_profiles qp
WHERE qp.tenant_id = @tenant_id AND qp.id = ANY(@qa_profile_ids::bigint[])
UNION ALL
SELECT 'template'::text, tp.id, tp.name FROM templates tp
WHERE tp.tenant_id = @tenant_id AND tp.id = ANY(@template_ids::bigint[])
UNION ALL
SELECT 'user'::text, u.id, u.name FROM users u
WHERE u.id = ANY(@user_ids::bigint[])
  AND EXISTS (SELECT 1 FROM memberships m WHERE m.user_id = u.id AND m.tenant_id = @tenant_id)
UNION ALL
SELECT 'ai_router'::text, ar.id, ar.name FROM ai_routers ar
WHERE ar.tenant_id = @tenant_id AND ar.id = ANY(@ai_router_ids::bigint[])
UNION ALL
SELECT 'vendor'::text, v.id, v.name FROM tenants v
WHERE v.client_tenant_id = @tenant_id AND v.kind = 'vendor' AND v.id = ANY(@vendor_ids::bigint[]);
