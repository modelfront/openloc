// Package tasklist is the Tasks list: the jobs whose current step is assigned
// to someone (or, split into parts, has a part assigned to someone), and the
// open tasks filtered views created, filtered, sorted by a key the caller
// picks and paged by an opaque cursor. The Tasks page and the assistant's
// task list both read it.
package tasklist

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/listsort"
)

// Row is one task, in the base query's column order.
type Row struct {
	ID              int64
	TargetLanguage  string
	Status          string
	CurrentStep     string
	Deadline        pgtype.Timestamptz
	WordCount       int32
	TranslatedCount *int32
	TotalCount      *int32
	FileID          int64
	FileName        string
	ProjectID       int64
	ProjectName     string
	SourceLanguage  string
	CustomerName    *string
	StepName        string
	AssigneeName    string
	VendorOrgID     *int64
	// VendorAnswer and VendorProposedDeadline: where a task with a vendor
	// stands (waiting, proposed or accepted).
	VendorAnswer           *string
	VendorProposedDeadline pgtype.Timestamptz
	// A task a filtered view created: ID and FileID are 0, ViewTaskID its id,
	// and ViewJobIDs the jobs of the view, which the editor opens together.
	ViewTaskID   int64
	ViewID       *int64
	ViewTaskKind *string
	ViewMinMatch *int16
	ViewMaxMatch *int16
	ViewJobIDs   []int64
}

// Params picks one page of the list. TenantID is required. AssignedTo nil is
// every assignee (owner/admin view), with tasks at a vendor organization
// under the vendor's name (its people stay private); otherwise only that
// user's own tasks. PortalOwner, when set, keeps a customer to tasks on
// their own portal requests. The caller picks both from the caller's role,
// never from the client. Q (file or project name), StepName and Deadline
// (overdue|24h|week|none, see DeadlineFilters) are optional. Sort comes from
// ParseSort; nil is the default order. Cursor "" is the first page.
type Params struct {
	TenantID    int64
	AssignedTo  *int64
	PortalOwner *int64
	Q           *string
	StepName    *string
	Deadline    *string
	Sort        []listsort.Level
	Cursor      string
	Limit       int32
}

// DeadlineFilters are the Deadline buckets the list knows. They are measured
// against now() and line up with the deadline chip bands.
var DeadlineFilters = map[string]bool{"overdue": true, "24h": true, "week": true, "none": true}

// taskDeadline is a row's due date: for a linguist listing their own tasks,
// a split task's is the earliest of their open parts (mp, below). The
// deadline column and the Deadline filter read the same expression, and the
// order and the cursor read that column, so a page never mixes the two. A
// part's words are counted after the page is cut (partWords): counting them
// is a scan of the part's segments, too costly for every matching task, so
// the Words sort reads the file's words.
const taskDeadline = "COALESCE(mp.deadline, jsa.deadline)"

// jobTasks is the list's first arm: one row per job whose current task is
// someone's. Its columns line up with viewTasks' and with Row.
const jobTasks = `
SELECT j.id, j.target_language, j.status, j.current_step, ` + taskDeadline + ` AS deadline, j.word_count,
       j.translated_count, j.total_count,
       f.id AS file_id, f.name AS file_name,
       p.id AS project_id, p.name AS project_name, p.source_language,
       cv.value AS customer_name,
       ws.name AS step_name,
       COALESCE(vt.name, NULLIF(u.name, ''), u.email,
                (SELECT string_agg(COALESCE(NULLIF(pu.name, ''), pu.email), ', ' ORDER BY sp.start_position)
                 FROM job_step_parts sp JOIN users pu ON pu.id = sp.assigned_to
                 WHERE sp.job_step_assignment_id = jsa.id), '')::text AS assignee_name,
       jsa.vendor_tenant_id AS vendor_org_id, jsa.vendor_answer, jsa.vendor_proposed_deadline,
       0::bigint AS view_task_id, NULL::bigint AS view_id, NULL::text AS view_task_kind,
       NULL::smallint AS view_min_match, NULL::smallint AS view_max_match, NULL::bigint[] AS view_job_ids
FROM jobs j
JOIN job_step_assignments jsa ON jsa.id = j.current_step_id
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
-- Customer is a built-in label, so the row's customer is
-- whichever value the project picked.
LEFT JOIN label_definitions cd ON cd.tenant_id = p.tenant_id
                              AND cd.system_key = 'customer' AND cd.deleted_at IS NULL
LEFT JOIN project_labels cpl ON cpl.project_id = p.id AND cpl.label_definition_id = cd.id
LEFT JOIN label_values cv ON cv.id = cpl.label_value_id AND cv.deleted_at IS NULL
LEFT JOIN users u ON u.id = jsa.assigned_to AND jsa.vendor_tenant_id IS NULL
LEFT JOIN tenants vt ON vt.id = jsa.vendor_tenant_id
-- The open parts @assigned_to holds of a split task, by their earliest due
-- date. No row for a task that is not split, or for a list of every task
-- (@assigned_to NULL).
LEFT JOIN LATERAL (
    SELECT MIN(sp.deadline) AS deadline
    FROM job_step_parts sp
    WHERE sp.job_step_assignment_id = jsa.id
      AND sp.assigned_to = @assigned_to::bigint AND sp.status = 'open'
    HAVING COUNT(*) > 0
) mp ON true
WHERE p.tenant_id = @tenant_id AND p.deleted_at IS NULL AND p.archived_at IS NULL
  AND jsa.status = 'in_progress'
  AND (jsa.assigned_to IS NOT NULL OR jsa.vendor_tenant_id IS NOT NULL
       OR EXISTS (SELECT 1 FROM job_step_parts sp WHERE sp.job_step_assignment_id = jsa.id AND sp.assigned_to IS NOT NULL))
  -- A split task is the task of each linguist with an open part of it. Two
  -- lists of ids, so each side reads its own (assigned_to, status) index.
  AND (@assigned_to::bigint IS NULL OR jsa.id IN (
       SELECT x.id FROM job_step_assignments x
       WHERE x.assigned_to = @assigned_to::bigint AND x.vendor_tenant_id IS NULL AND x.status = 'in_progress'
       UNION ALL
       SELECT sp.job_step_assignment_id FROM job_step_parts sp
       WHERE sp.assigned_to = @assigned_to::bigint AND sp.status = 'open'))
  AND (@portal_owner::bigint IS NULL
       OR (p.created_via = 'portal' AND p.created_by = @portal_owner::bigint))
  AND (@q::text IS NULL
       OR f.name ILIKE '%' || @q::text || '%'
       OR p.name ILIKE '%' || @q::text || '%')
  AND (@step_name::text IS NULL OR ws.name = @step_name::text)
  AND (@deadline::text IS NULL
       OR (@deadline::text = 'overdue' AND ` + taskDeadline + ` < now())
       OR (@deadline::text = '24h' AND ` + taskDeadline + ` >= now() AND ` + taskDeadline + ` < now() + interval '24 hours')
       OR (@deadline::text = 'week' AND ` + taskDeadline + ` >= now() AND ` + taskDeadline + ` < now() + interval '7 days')
       OR (@deadline::text = 'none' AND ` + taskDeadline + ` IS NULL))`

// base is the list without its order: both arms, so the cursor condition,
// the order and the limit (added from the sort registry, which holds constant
// SQL only) read the arms' shared columns.
const base = `
SELECT * FROM (` + jobTasks + `
UNION ALL` + viewTasks + `
) t
WHERE true`

// List is one page of tasks and the cursor of the next page ("" when there is
// none). A bad cursor is a client error.
func List(ctx context.Context, q db.DBTX, p Params) ([]Row, string, error) {
	args := pgx.NamedArgs{
		"tenant_id": p.TenantID, "assigned_to": p.AssignedTo, "portal_owner": p.PortalOwner,
		"q": p.Q, "step_name": p.StepName, "deadline": p.Deadline,
	}
	rows, next, err := listsort.Page(ctx, q, base, args, fullOrder(p.Sort), signature(p.Sort), p.Cursor, p.Limit, pgx.RowToStructByPos[Row])
	if err != nil {
		return nil, "", fmt.Errorf("list tasks: %w", err)
	}
	if p.AssignedTo != nil && len(rows) > 0 {
		if err := partWords(ctx, q, rows, *p.AssignedTo); err != nil {
			return nil, "", err
		}
	}
	if err := viewTaskCounts(ctx, q, rows); err != nil {
		return nil, "", err
	}
	return rows, next, nil
}

// partWordsSQL is the words of the open parts @user holds of each job's
// current task, for the jobs of one page. A job's rows are the segments with
// a translation in its language, as the parts' progress counts them.
// Internal: @job_ids are the page List already scoped to the tenant.
const partWordsSQL = `
WITH parts AS (
    SELECT j.id AS job_id, j.file_id, j.target_language, sp.assigned_to, sp.status, sp.start_position,
           LEAD(sp.start_position) OVER (PARTITION BY sp.job_step_assignment_id ORDER BY sp.start_position) AS next_start
    FROM jobs j
    JOIN job_step_parts sp ON sp.job_step_assignment_id = j.current_step_id
    WHERE j.id = ANY(@job_ids::bigint[])
)
SELECT parts.job_id, COALESCE(SUM(s.word_count), 0)::int AS words
FROM parts
JOIN segments s ON s.file_id = parts.file_id AND s.position >= parts.start_position
     AND (parts.next_start IS NULL OR s.position < parts.next_start)
JOIN translations t ON t.segment_id = s.id AND t.target_language = parts.target_language
WHERE parts.assigned_to = @user_id::bigint AND parts.status = 'open'
GROUP BY parts.job_id`

// partWords puts on each row of a split task the words of the user's open
// parts in place of the whole file's.
func partWords(ctx context.Context, q listsort.Querier, rows []Row, userID int64) error {
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		if r.ViewTaskID == 0 {
			ids = append(ids, r.ID)
		}
	}
	res, err := q.Query(ctx, partWordsSQL, pgx.NamedArgs{"job_ids": ids, "user_id": userID})
	if err != nil {
		return fmt.Errorf("part words: %w", err)
	}
	words := map[int64]int32{}
	var id int64
	var w int32
	if _, err := pgx.ForEachRow(res, []any{&id, &w}, func() error { words[id] = w; return nil }); err != nil {
		return fmt.Errorf("part words: %w", err)
	}
	for i := range rows {
		if n, ok := words[rows[i].ID]; ok && rows[i].ViewTaskID == 0 {
			rows[i].WordCount = n
		}
	}
	return nil
}
