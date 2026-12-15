package vendorwork

import (
	"context"
	"fmt"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/workflow"
)

// TaskView is which of the vendor's open tasks a list shows.
type TaskView string

const (
	// TasksMine: the caller's own tasks they have not handed in. The only
	// view a vendor linguist gets, whatever they ask for.
	TasksMine TaskView = "mine"
	// TasksQueued: the accepted tasks nobody holds yet, except the ones a
	// later step sent back.
	TasksQueued TaskView = "queued"
	// TasksReturned: the tasks a later step sent back that nobody holds:
	// they wait for an admin or project manager to pass them on.
	TasksReturned TaskView = "returned"
	// TasksAnswer: the tasks waiting for the vendor's answer, or for the
	// client's verdict on a deadline the vendor proposed.
	TasksAnswer TaskView = "answer"
	// TasksReady: the tasks handed in, ready to deliver.
	TasksReady TaskView = "ready"
	// TasksAll: every open task of the vendor.
	TasksAll TaskView = "all"
)

// TaskPage is one page of the vendor's open tasks; Cursor is empty on the
// last page.
type TaskPage struct {
	Tasks  []db.ListVendorTasksRow
	Cursor string
}

// ListTasks lists one page of the open tasks of the vendor org on ctx,
// soonest deadline first, after cursor (a previous page's Cursor, or empty).
// The vendor's admins and project managers may ask for any view; everyone
// else gets their own tasks. An empty view is TasksMine.
func ListTasks(ctx context.Context, q db.Querier, view TaskView, limit int32, cursor string) (TaskPage, error) {
	sc, err := loadScope(ctx, q)
	if err != nil {
		return TaskPage{}, err
	}
	limit = min(max(limit, 1), maxLimit)
	params := db.ListVendorTasksParams{VendorTenantID: &sc.vendorID, ClientTenantID: sc.clientID, Lim: limit + 1}
	waiting, ready, accepted, unanswered := false, true, true, false
	returned, fresh := true, false
	manager := auth.IsManagerRole(auth.RoleFromContext(ctx))
	switch {
	case !manager || view == "" || view == TasksMine:
		// A task the member handed in is no longer theirs to work.
		me := auth.UserIDFromContext(ctx)
		params.AssignedTo, params.Ready = &me, &waiting
	case view == TasksQueued:
		params.Queued, params.Ready, params.Answered, params.Returned = true, &waiting, &accepted, &fresh
	case view == TasksReturned:
		params.Returned = &returned
	case view == TasksAnswer:
		params.Answered = &unanswered
	case view == TasksReady:
		params.Ready = &ready
	case view == TasksAll:
	default:
		return TaskPage{}, httputil.NewClientError("view must be mine, answer, queued, returned, ready or all")
	}
	if cursor != "" {
		d, id, err := parseTaskCursor(cursor)
		if err != nil {
			return TaskPage{}, httputil.NewClientError("invalid cursor")
		}
		params.After, params.CursorDeadline, params.CursorID = true, d, id
	}
	rows, err := q.ListVendorTasks(ctx, params)
	if err != nil {
		return TaskPage{}, fmt.Errorf("list vendor tasks: %w", err)
	}
	page := TaskPage{Tasks: rows}
	if len(rows) > int(limit) {
		page.Tasks = rows[:limit]
		last := page.Tasks[len(page.Tasks)-1]
		// The list is sorted by the date a vendor's linguist works to.
		due, _ := workflow.DueDateViewer{VendorID: sc.vendorID}.DueDates(&sc.vendorID, last.Deadline, last.VendorDeadline)
		page.Cursor = taskCursor(due, last.StepAssignmentID)
	}
	viewer := workflow.DueDateViewer{VendorID: sc.vendorID, Manager: manager}
	for i := range page.Tasks {
		t := &page.Tasks[i]
		t.Deadline, t.VendorDeadline = viewer.DueDates(&sc.vendorID, t.Deadline, t.VendorDeadline)
		// Why a job came back and who had the task are for the managers; the
		// member reads what was passed on to them.
		if !manager {
			t.VendorReturnedFrom, t.ReturnedFromName, t.VendorReturnReason = nil, "", nil
		}
	}
	return page, nil
}
