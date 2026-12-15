-- ============================================================
-- Notifications
-- ============================================================

-- name: CreateNotification :one
INSERT INTO notifications (tenant_id, user_id, event_type, subject, body_preview, reference_type, reference_id, emailed, link_path)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, sqlc.narg('link_path'))
RETURNING *;

-- name: CreateBellNotifications :exec
-- One bell-only notification for each of several users of one tenant, in one
-- insert (an issue resolved, for every manager of its org).
INSERT INTO notifications (tenant_id, user_id, event_type, subject, body_preview, reference_type, reference_id, emailed)
SELECT @tenant_id, recipient, @event_type, @subject, @body_preview, @reference_type, @reference_id, false
FROM unnest(@user_ids::bigint[]) AS recipient;

-- name: ListNotifications :many
-- A page of the user's notifications, newest first, after the cursor id (0 is
-- the first page). Scoped by tenant too: one user row spans every org the
-- person belongs to. Index: idx_notifications_user_tenant_id.
SELECT * FROM notifications
WHERE user_id = @user_id AND tenant_id = @tenant_id
  AND id < CASE WHEN @cursor::bigint = 0 THEN 9223372036854775807 ELSE @cursor END
ORDER BY id DESC
LIMIT @page_limit;

-- name: ListUnreadNotifications :many
-- ListNotifications for the unread ones alone. A query of its own, not a flag
-- on the one above: with `read = false` in the statement the planner can use
-- the partial index idx_notifications_user_tenant_unread_id.
SELECT * FROM notifications
WHERE user_id = @user_id AND tenant_id = @tenant_id AND read = false
  AND id < CASE WHEN @cursor::bigint = 0 THEN 9223372036854775807 ELSE @cursor END
ORDER BY id DESC
LIMIT @page_limit;

-- name: CountUnreadNotifications :one
SELECT count(*) FROM notifications
WHERE user_id = $1 AND tenant_id = $2 AND read = false;

-- name: MarkNotificationRead :exec
UPDATE notifications SET read = true WHERE id = $1 AND user_id = $2 AND tenant_id = $3;

-- name: MarkAllNotificationsRead :exec
UPDATE notifications SET read = true WHERE user_id = $1 AND tenant_id = $2 AND read = false;

-- name: UpdateNotificationEmailed :exec
-- Flips the emailed flag after a successful SendEmail. Lives separately from
-- CreateNotification so we can write the dedup row BEFORE the email goes out
-- (Service.Send invariant: row exists before email; eliminates the SendEmail-
-- success-then-row-fail → duplicate-email-next-hour race).
UPDATE notifications SET emailed = true WHERE id = $1;

-- name: GetNotificationPreferences :one
SELECT * FROM notification_preferences WHERE user_id = $1;

-- name: UpsertNotificationPreferences :one
INSERT INTO notification_preferences (user_id, email_assignment, email_rejection, email_completion, email_deadline, email_issue_updates, email_comments)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (user_id) DO UPDATE SET
  email_assignment = EXCLUDED.email_assignment,
  email_rejection = EXCLUDED.email_rejection,
  email_completion = EXCLUDED.email_completion,
  email_deadline = EXCLUDED.email_deadline,
  email_issue_updates = EXCLUDED.email_issue_updates,
  email_comments = EXCLUDED.email_comments,
  updated_at = now()
RETURNING *;

-- ============================================================
-- Org-level notification rules (admin master switches)
-- ============================================================

-- name: GetOrgNotificationRules :one
SELECT * FROM org_notification_rules WHERE tenant_id = $1;

-- name: UpsertOrgNotificationRules :one
INSERT INTO org_notification_rules (tenant_id, notify_assignment, notify_rejection, notify_completion, notify_deadline)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (tenant_id) DO UPDATE SET
  notify_assignment = EXCLUDED.notify_assignment,
  notify_rejection = EXCLUDED.notify_rejection,
  notify_completion = EXCLUDED.notify_completion,
  notify_deadline = EXCLUDED.notify_deadline,
  updated_at = now()
RETURNING *;

-- ============================================================
-- Deadline queries
-- ============================================================

-- name: GetJobsApproachingDeadline :many
-- Internal: the hourly cron passes a NULL tenant_id and scans every org; the
-- manual trigger, an org owner/admin route, passes the caller's tenant_id.
-- tenant_id flows out through the projects JOIN so the handler tags
-- downstream notifications without a follow-up GetProjectByID round-trip.
--
-- Deadline semantics: the deadline lives on the ACTIVE step
-- assignment (jobs.current_step_id → job_step_assignments.deadline), and this
-- query reads that column and nothing else — a project's own date is never
-- substituted here. It can still be the value stored there: materialization
-- seeds an unscheduled step's assignment from the project deadline,
-- so such a task reminds like any other. The reminder
-- goes to the active step's assignee. On a vendor's task with the vendor's
-- own due date, that date is the assignee's deadline (the vendor's person
-- works to it); the client's deadline reminds the vendor's managers
-- (ListVendorTasksDueSoon).
--
-- Uses idx_jsa_deadline (migration 046). Dedup is still keyed on the JOB id
-- (reference_type='job'), so the existing idx_notifications_deadline_dedup
-- (migration 027) and the downstream notification shape are unchanged.
--
-- The demo organization (tenants.kind = 'demo') is skipped:
-- its assignees are synthetic users who get no email.
SELECT j.id AS job_id,
       COALESCE(jsa.vendor_deadline, jsa.deadline) AS deadline,
       j.file_id, j.target_language,
       f.name AS file_name, p.id AS project_id, p.name AS project_name,
       p.tenant_id AS tenant_id,
       jsa.assigned_to, jsa.vendor_tenant_id, ws.name AS step_name
FROM jobs j
JOIN job_step_assignments jsa ON jsa.id = j.current_step_id
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
JOIN tenants t ON t.id = p.tenant_id
WHERE t.kind <> 'demo'
  AND (sqlc.narg(tenant_id)::bigint IS NULL OR p.tenant_id = sqlc.narg(tenant_id))
  AND p.deleted_at IS NULL AND p.archived_at IS NULL
  -- Either column in the window, for the indexes; then the date that counts.
  AND (jsa.deadline BETWEEN now() AND now() + interval '24 hours'
       OR jsa.vendor_deadline BETWEEN now() AND now() + interval '24 hours')
  AND COALESCE(jsa.vendor_deadline, jsa.deadline) BETWEEN now() AND now() + interval '24 hours'
  AND NOT EXISTS (
    SELECT 1 FROM notifications n
    WHERE n.reference_id = j.id
      AND n.reference_type = 'job'
      AND n.event_type = 'deadline'
      AND n.created_at > now() - interval '20 hours'
  );

-- name: ListVendorTasksDueSoon :many
-- Internal: the hourly cron scans every vendor org. The vendor's open tasks
-- (handed-in ones too: the client has them only at delivery) whose client
-- deadline falls in the next 24 hours, one row per vendor manager and client
-- project: how many tasks and the soonest deadline. A manager reminded of a
-- project in the last 20 hours is skipped, like the job reminder above.
SELECT jsa.vendor_tenant_id::bigint AS vendor_tenant_id, m.user_id, p.id AS project_id, p.name AS project_name,
       ct.name AS client_name, count(*)::int AS task_count, min(jsa.deadline)::timestamptz AS deadline
FROM job_step_assignments jsa
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
JOIN tenants ct ON ct.id = p.tenant_id
JOIN tenants vt ON vt.id = jsa.vendor_tenant_id AND vt.client_tenant_id = p.tenant_id
JOIN memberships m ON m.tenant_id = vt.id AND m.role IN ('admin', 'project_manager') AND m.disabled_at IS NULL
JOIN users u ON u.id = m.user_id AND u.is_active
WHERE jsa.vendor_tenant_id IS NOT NULL
  AND jsa.status IN ('pending', 'in_progress')
  AND jsa.deadline BETWEEN now() AND now() + interval '24 hours'
  AND p.deleted_at IS NULL AND p.archived_at IS NULL AND ct.kind <> 'demo'
  AND NOT EXISTS (
    SELECT 1 FROM notifications n
    WHERE n.user_id = m.user_id
      AND n.reference_type = 'project'
      AND n.reference_id = p.id
      AND n.event_type = 'vendor_due_soon'
      AND n.created_at > now() - interval '20 hours'
  )
GROUP BY jsa.vendor_tenant_id, m.user_id, p.id, ct.name
ORDER BY jsa.vendor_tenant_id, p.id, m.user_id;

-- UpdateProjectDeadline removed in slice 4b — superseded by deadline field
-- in UpdateProjectMetadata (project/queries.sql). The standalone query was
-- only ever referenced in mock test stubs (never called from production)
-- since Pass 1 backend.
