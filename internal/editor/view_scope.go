package editor

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/workflow"
)

// errViewTaskNotYours refuses a linguist a created task someone else holds.
var errViewTaskNotYours = &scopeError{http.StatusForbidden, "forbidden", "this task of the view is not yours"}

// errViewTaskNotFound answers a view task outside the caller's project.
var errViewTaskNotFound = &scopeError{http.StatusNotFound, "not_found", "task of the view not found"}

// Holds reports whether the scope lists a row held by viewTaskID (0 for a
// row in no ready filtered view): every row when the scope names no view
// task.
func (s Scope) Holds(viewTaskID int64) bool {
	return s.ViewTasks == nil || slices.Contains(s.ViewTasks, viewTaskID)
}

// MaxNamedViewTasks caps the filtered view tasks one request names: more
// than a linguist holds open in one view.
const MaxNamedViewTasks = 50

// errTooManyViewTasks refuses a request that names more tasks than the cap.
var errTooManyViewTasks = &scopeError{http.StatusBadRequest, "bad_request",
	fmt.Sprintf("view_task may name at most %d tasks", MaxNamedViewTasks)}

// NamedViewTasks is the created tasks a request on the project's files
// names with `?view_task=` (a comma list, or the parameter repeated; each id
// once), checked in one query: each must be a task of a ready view in the
// project, its linguist's or any task for a manager. Nil when the request
// names none.
func NamedViewTasks(ctx context.Context, r *http.Request, q db.Querier, tenantID, projectID int64) ([]int64, error) {
	var ids []int64
	for _, param := range r.URL.Query()["view_task"] {
		for _, part := range strings.Split(param, ",") {
			id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
			if err != nil || id <= 0 {
				return nil, errViewTaskNotFound
			}
			if slices.Contains(ids, id) {
				continue
			}
			// Refused as soon as it passes the cap, so the check above never
			// scans more than the cap.
			if len(ids) == MaxNamedViewTasks {
				return nil, errTooManyViewTasks
			}
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	tasks, err := q.ListEditorViewTasks(ctx, db.ListEditorViewTasksParams{Ids: ids, TenantID: tenantID, ProjectID: projectID})
	if err != nil {
		return nil, fmt.Errorf("list view tasks: %w", err)
	}
	if len(tasks) != len(ids) {
		return nil, errViewTaskNotFound
	}
	userID := auth.UserIDFromContext(ctx)
	for _, task := range tasks {
		if !auth.IsManager(r) && (task.AssignedTo == nil || *task.AssignedTo != userID) {
			return nil, errViewTaskNotYours
		}
	}
	// A task's rows are matched in the background: until its view is ready
	// it holds no row yet.
	for _, task := range tasks {
		if task.State != "ready" {
			return nil, workflow.ErrViewNotReady
		}
	}
	return ids, nil
}

// scopeViewTasks narrows a multi-file scope to created tasks of a filtered
// view (ViewTasksFor).
func scopeViewTasks(ctx context.Context, r *http.Request, q db.Querier, scope *Scope) error {
	tasks, err := ViewTasksFor(ctx, r, q, scope.TenantID, scope.ProjectID, scope.JobIDs())
	scope.ViewTasks = tasks
	return err
}

// ViewTasksFor is the created tasks of a filtered view a request on these
// jobs of a project keeps to: those `?view_task=` names (NamedViewTasks).
// With none, a linguist who holds open tasks of the view the jobs are joined
// in keeps to those tasks; anyone else to none (nil: every row).
func ViewTasksFor(ctx context.Context, r *http.Request, q db.Querier, tenantID, projectID int64, jobIDs []int64) ([]int64, error) {
	named, err := NamedViewTasks(ctx, r, q, tenantID, projectID)
	if err != nil || named != nil {
		return named, err
	}
	if auth.RoleFromContext(ctx) != auth.RoleLinguist {
		return nil, nil
	}
	userID := auth.UserIDFromContext(ctx)
	mine, err := q.ListUserOpenViewTasks(ctx, db.ListUserOpenViewTasksParams{
		JobIds: jobIDs, TenantID: tenantID, UserID: &userID,
	})
	if err != nil {
		return nil, fmt.Errorf("list the user's view tasks: %w", err)
	}
	if len(mine) == 0 {
		return nil, nil
	}
	return mine, nil
}

// scopeViewRows keeps the index rows the scope's view tasks hold, and the
// files that keep a row; a scope with no view task keeps them all.
func scopeViewRows(rows []db.ListEditorIndexRow, scope Scope) ([]db.ListEditorIndexRow, Scope) {
	if scope.ViewTasks == nil {
		return rows, scope
	}
	kept := rows[:0:0]
	files := map[int64]bool{}
	for _, r := range rows {
		if scope.Holds(r.ViewTaskID) {
			kept = append(kept, r)
			files[r.FileID] = true
		}
	}
	jobs := make([]ScopeJob, 0, len(scope.Jobs))
	for _, j := range scope.Jobs {
		if files[j.FileID] {
			jobs = append(jobs, j)
		}
	}
	scope.Jobs = jobs
	return kept, scope
}
