package workflow

// view_status.go — the life of a filtered view's tasks after it is created: a
// created task's linguist (or a manager) completes it, a manager reopens it,
// gives it to someone else or changes its due date. Once every created task
// is completed, every initial task completes through the step's normal
// advance, all of them together. Cancelling a view is in view_cancel.go.

import (
	"context"
	"fmt"

	"openloc/internal/assignlimit"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/projectevents"
)

// ViewTaskResult is what completing a created task did. Once every task of
// the view is completed, its joined files move on in the background
// (AdvanceView).
type ViewTaskResult struct {
	Completed bool `json:"completed"`
}

var (
	errViewTaskNotReady  = httputil.NewConflictError("Some files of this task are still at an earlier workflow step. Complete it once they reach this step.")
	errViewTaskCompleted = httputil.NewConflictError("A completed task keeps its linguist. Reopen it first.")
	errViewTaskMovedOn   = httputil.NewConflictError("Every file of this task has moved on to its next step: there is nothing to reopen.")
	ErrViewNotReady      = httputil.NewConflictError("The view is still being created, its creation failed, or it is being cancelled.")
)

// lockViewTask locks the view and one of its created tasks. A view still
// being created (or whose creation failed) takes no change to its tasks.
func lockViewTask(ctx context.Context, q db.Querier, tenantID, viewID, taskID int64) (db.TaskViewTask, error) {
	view, err := q.LockTaskView(ctx, db.LockTaskViewParams{ID: viewID, TenantID: tenantID})
	if err != nil {
		return db.TaskViewTask{}, err
	}
	if view.State != viewStateReady {
		return db.TaskViewTask{}, ErrViewNotReady
	}
	return q.GetTaskViewTask(ctx, db.GetTaskViewTaskParams{ID: taskID, ViewID: viewID})
}

// CompleteViewTask completes a created task: its linguist or a manager may,
// once every file it holds segments of has reached the view's step. The
// joined files whose segments are then all done move on in the background
// (AdvanceView). Completing a completed task again queues that again, so a
// failed advance is not stuck.
func (s *Service) CompleteViewTask(ctx context.Context, tenantID, viewID, taskID int64, actor Actor) (ViewTaskResult, error) {
	view, err := s.viewOfTenant(ctx, tenantID, viewID)
	if err != nil {
		return ViewTaskResult{}, err
	}
	var changed bool
	err = s.tx.InTx(ctx, func(q db.Querier) error {
		task, err := lockViewTask(ctx, q, tenantID, viewID, taskID)
		if err != nil {
			return err
		}
		mine := task.AssignedTo != nil && *task.AssignedTo == actor.UserID
		if !mine && !auth.IsManagerRole(actor.Role) {
			return httputil.NewForbiddenError("only the task's linguist or a manager can complete this task")
		}
		members, err := q.ListTaskViewTaskMembers(ctx, db.ListTaskViewTaskMembersParams{ViewID: viewID, ViewTaskID: taskID})
		if err != nil {
			return fmt.Errorf("list the task's files: %w", err)
		}
		for _, m := range members {
			if m.Status == "pending" {
				return errViewTaskNotReady
			}
		}
		if task.Status == "open" {
			changed = true
			return q.SetTaskViewTaskStatus(ctx, db.SetTaskViewTaskStatusParams{ID: taskID, ViewID: viewID, Status: "completed", By: &actor.UserID})
		}
		return nil
	})
	if err != nil {
		return ViewTaskResult{}, err
	}
	if changed {
		s.viewEvent(ctx, tenantID, view.ProjectID, projectevents.TypeFilteredViewTaskDone, map[string]any{"view_id": viewID, "task_id": taskID, "step": view.StepName})
	}
	if err := s.enqueueView(ctx, taskViewAdvance, tenantID, viewID, actor.UserID); err != nil {
		return ViewTaskResult{}, err
	}
	return ViewTaskResult{Completed: true}, nil
}

// ReopenViewTask puts a completed created task back in work while a file it
// holds segments of is still at the view's step. Manager-only, gated at the
// route.
func (s *Service) ReopenViewTask(ctx context.Context, tenantID, viewID, taskID int64) error {
	view, err := s.viewOfTenant(ctx, tenantID, viewID)
	if err != nil {
		return err
	}
	var changed bool
	err = s.tx.InTx(ctx, func(q db.Querier) error {
		task, err := lockViewTask(ctx, q, tenantID, viewID, taskID)
		if err != nil {
			return err
		}
		if task.Status == "open" {
			return nil
		}
		members, err := q.ListTaskViewTaskMembers(ctx, db.ListTaskViewTaskMembersParams{ViewID: viewID, ViewTaskID: taskID})
		if err != nil {
			return fmt.Errorf("list the task's files: %w", err)
		}
		open := false
		for _, m := range members {
			open = open || m.Status != "completed"
		}
		if !open {
			return errViewTaskMovedOn
		}
		changed = true
		return q.SetTaskViewTaskStatus(ctx, db.SetTaskViewTaskStatusParams{ID: taskID, ViewID: viewID, Status: "open"})
	})
	if err != nil {
		return err
	}
	if changed {
		s.viewEvent(ctx, tenantID, view.ProjectID, projectevents.TypeFilteredViewTaskReopened, map[string]any{"view_id": viewID, "task_id": taskID, "step": view.StepName})
	}
	return nil
}

// UpdateViewTask gives a created task another linguist (nil for nobody)
// and due date. A completed task keeps its linguist. A new linguist passes
// the checks of any assignee and is told. Manager-only, gated at the route.
func (s *Service) UpdateViewTask(ctx context.Context, tenantID, viewID, taskID int64, in ViewHolderInput) error {
	if _, err := s.viewOfTenant(ctx, tenantID, viewID); err != nil {
		return err
	}
	h, err := s.checkHolder(ctx, tenantID, in, map[int64]bool{})
	if err != nil {
		return err
	}
	var told bool
	var memberIDs []int64
	err = s.tx.InTx(ctx, func(q db.Querier) error {
		task, err := lockViewTask(ctx, q, tenantID, viewID, taskID)
		if err != nil {
			return err
		}
		same := sameUser(task.AssignedTo, h.assignee)
		if task.Status == "completed" && !same {
			return errViewTaskCompleted
		}
		members, err := q.ListTaskViewMembers(ctx, []int64{viewID})
		if err != nil {
			return fmt.Errorf("list view tasks: %w", err)
		}
		for _, m := range members {
			memberIDs = append(memberIDs, m.TaskID)
		}
		if !same && h.assignee != nil {
			if err := assignlimit.Enforce(ctx, q, tenantID, assignlimit.Target{UserID: *h.assignee}, memberIDs); err != nil {
				return err
			}
			told = true
		}
		return q.UpdateTaskViewTask(ctx, db.UpdateTaskViewTaskParams{ID: taskID, ViewID: viewID, AssignedTo: h.assignee, Deadline: h.deadline})
	})
	if err != nil {
		return err
	}
	if told {
		s.NotifyViewAssigned(ctx, tenantID, *h.assignee, memberIDs, 1)
	}
	return nil
}

// viewEvent records a project event of a view after its write: best effort.
func (s *Service) viewEvent(ctx context.Context, tenantID, projectID int64, eventType string, details map[string]any) {
	projectevents.Emit(ctx, s.queries, viewEventOf(ctx, tenantID, projectID, eventType, details))
}
