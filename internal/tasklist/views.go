package tasklist

// views.go — the list's second arm: the open tasks filtered views created,
// one row per task for its linguist, once one of the view's joined tasks is
// in progress. The view's joined tasks have no assignee of their own, so the
// first arm leaves them out.

import (
	"context"
	"fmt"

	db "openloc/internal/database/sqlcgen"
)

// viewTasks lines up with jobTasks' columns. A created task's segments and
// words are stored at creation; its confirmed segments are read after the
// page is cut (viewTaskCounts).
const viewTasks = `
SELECT 0::bigint AS id, tv.target_language, 'in_progress'::text AS status, ws.name AS current_step,
       vt.deadline, vt.words AS word_count, 0::int AS translated_count, vt.segments AS total_count,
       0::bigint AS file_id, ''::text AS file_name,
       p.id AS project_id, p.name AS project_name, p.source_language,
       cv.value AS customer_name,
       ws.name AS step_name,
       COALESCE(NULLIF(u.name, ''), u.email, '')::text AS assignee_name,
       NULL::bigint AS vendor_org_id, NULL::text AS vendor_answer, NULL::timestamptz AS vendor_proposed_deadline,
       vt.id AS view_task_id, tv.id AS view_id, vt.kind AS view_task_kind,
       vt.min_match AS view_min_match, vt.max_match AS view_max_match, mj.job_ids AS view_job_ids
FROM task_view_tasks vt
JOIN task_views tv ON tv.id = vt.task_view_id AND tv.state = 'ready'
JOIN workflow_steps ws ON ws.id = tv.workflow_step_id
JOIN projects p ON p.id = tv.project_id
LEFT JOIN users u ON u.id = vt.assigned_to
LEFT JOIN label_definitions cd ON cd.tenant_id = p.tenant_id
                              AND cd.system_key = 'customer' AND cd.deleted_at IS NULL
LEFT JOIN project_labels cpl ON cpl.project_id = p.id AND cpl.label_definition_id = cd.id
LEFT JOIN label_values cv ON cv.id = cpl.label_value_id AND cv.deleted_at IS NULL
-- The view's jobs in file-name order, and whether one of its joined tasks
-- is in progress (the work can start).
JOIN LATERAL (
    SELECT array_agg(j.id ORDER BY f.name, j.id) AS job_ids,
           bool_or(jsa.status = 'in_progress') AS ready,
           bool_or(@q::text IS NOT NULL AND f.name ILIKE '%' || @q::text || '%') AS file_match
    FROM task_view_members m
    JOIN job_step_assignments jsa ON jsa.id = m.job_step_assignment_id
    JOIN jobs j ON j.id = jsa.job_id
    JOIN files f ON f.id = j.file_id
    WHERE m.task_view_id = tv.id
) mj ON mj.ready
WHERE tv.tenant_id = @tenant_id AND p.tenant_id = @tenant_id AND p.deleted_at IS NULL AND p.archived_at IS NULL
  AND vt.status = 'open' AND vt.assigned_to IS NOT NULL
  AND (@assigned_to::bigint IS NULL OR vt.assigned_to = @assigned_to::bigint)
  AND (@portal_owner::bigint IS NULL
       OR (p.created_via = 'portal' AND p.created_by = @portal_owner::bigint))
  AND (@q::text IS NULL OR mj.file_match OR p.name ILIKE '%' || @q::text || '%')
  AND (@step_name::text IS NULL OR ws.name = @step_name::text)
  AND (@deadline::text IS NULL
       OR (@deadline::text = 'overdue' AND vt.deadline < now())
       OR (@deadline::text = '24h' AND vt.deadline >= now() AND vt.deadline < now() + interval '24 hours')
       OR (@deadline::text = 'week' AND vt.deadline >= now() AND vt.deadline < now() + interval '7 days')
       OR (@deadline::text = 'none' AND vt.deadline IS NULL))`

// viewTaskCounts puts on each row of a created task its confirmed
// segments, read from the task's rows (ListTaskViewConfirmed), never from
// every segment of the view.
func viewTaskCounts(ctx context.Context, q db.DBTX, rows []Row) error {
	var views []int64
	seen := map[int64]bool{}
	for _, r := range rows {
		if r.ViewID != nil && !seen[*r.ViewID] {
			seen[*r.ViewID] = true
			views = append(views, *r.ViewID)
		}
	}
	if len(views) == 0 {
		return nil
	}
	confirmed, err := db.New(q).ListTaskViewConfirmed(ctx, views)
	if err != nil {
		return fmt.Errorf("view task counts: %w", err)
	}
	byTask := map[int64]int32{}
	for _, c := range confirmed {
		byTask[c.ViewTaskID] = c.Confirmed
	}
	for i := range rows {
		if rows[i].ViewTaskID != 0 {
			done := byTask[rows[i].ViewTaskID]
			rows[i].TranslatedCount = &done
		}
	}
	return nil
}
