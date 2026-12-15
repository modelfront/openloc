package workflow

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"openloc/internal/assignlimit"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/notification"
	"openloc/internal/projectevents"
	"openloc/internal/stepdef"
)

// MaxAssignTasks bounds one bulk assignment; the Tasks tab sends a larger
// selection in several requests.
const MaxAssignTasks = 1000

// NotifyAssigned tells a member of the job's org about tasks just given to
// them: per project, one notice for a single task (an assignment, or a
// heads-up when its step waits for an earlier one) and one grouped notice for
// several. Nobody is told about tasks they gave themself. Best effort, like
// every notice.
func (s *Service) NotifyAssigned(ctx context.Context, tenantID, recipientID int64, taskIDs []int64) {
	s.notifyTasks(ctx, tenantID, recipientID, taskIDs, notification.TasksAssigned)
}

// NotifyViewAssigned tells recipientID they were given count tasks of a
// filtered view whose joined file tasks are taskIDs: one notice that counts
// the created tasks, not the files.
func (s *Service) NotifyViewAssigned(ctx context.Context, tenantID, recipientID int64, taskIDs []int64, count int) {
	s.notifyTasks(ctx, tenantID, recipientID, taskIDs, func(rows []db.ListTaskNoticesRow, tenantID, recipientID, actorID int64, actorName string) []notification.Event {
		return notification.ViewTasksAssigned(rows, count, tenantID, recipientID, actorID, actorName)
	})
}

// notifyTasks reads the tasks' notices and sends what build makes of them,
// unless the recipient gave the tasks to themselves.
func (s *Service) notifyTasks(ctx context.Context, tenantID, recipientID int64, taskIDs []int64,
	build func(rows []db.ListTaskNoticesRow, tenantID, recipientID, actorID int64, actorName string) []notification.Event) {
	if s.onEvent == nil || len(taskIDs) == 0 {
		return
	}
	var actor int64
	if claims, ok := auth.ClaimsFromContext(ctx); ok {
		actor = claims.UserID
	}
	if actor == recipientID {
		return
	}
	rows, err := s.queries.ListTaskNotices(ctx, taskIDs)
	if err != nil {
		logging.Warn(ctx, err, "assignment notice: tasks not found", "workflow-assign-notice-lookup-failed", logging.UserID(recipientID))
		return
	}
	var actorName string
	if actor != 0 {
		actorName = s.actorName(ctx, actor)
	}
	for _, e := range build(rows, tenantID, recipientID, actor, actorName) {
		s.onEvent(ctx, e)
	}
}

// AssignTasks gives tasks of one project to a member or to a vendor's queue
// in one write: every task must be an open, human task of the project, or
// nothing changes. The person (or vendor) hears about it once per project.
// Returns how many tasks changed hands.
func (s *Service) AssignTasks(ctx context.Context, tenantID, projectID int64, ids []int64, to Target) (int, error) {
	var assignee db.User
	var vendor db.Tenant
	var err error
	if to.UserID != 0 {
		if assignee, err = CheckAssignee(ctx, s.queries, tenantID, to.UserID); err != nil {
			return 0, err
		}
	}

	var changed []db.LockProjectTasksRow
	err = s.tx.InTx(ctx, func(q db.Querier) error {
		// The vendor is checked and share-locked before any task row, the
		// order a vendor disable takes them in, so the two never deadlock.
		if to.VendorID != 0 {
			var err error
			if vendor, err = auth.CheckClientVendor(ctx, q, tenantID, to.VendorID); err != nil {
				return err
			}
		}
		tasks, err := q.LockProjectTasks(ctx, db.LockProjectTasksParams{Ids: ids, ProjectID: projectID, TenantID: tenantID})
		if err != nil {
			return fmt.Errorf("lock tasks: %w", err)
		}
		if len(tasks) != len(ids) {
			return pgx.ErrNoRows
		}
		for _, t := range tasks {
			switch {
			case stepdef.IsAutomated(t.StepType):
				return httputil.NewClientError("an automated step runs by itself and cannot be assigned")
			case t.Status == "completed":
				return errStepDone
			case t.Split:
				return ErrTaskIsSplit
			}
		}
		changed = nil
		for _, t := range tasks {
			if !heldByTarget(t, to) {
				changed = append(changed, t)
			}
		}
		if len(changed) == 0 {
			return nil
		}
		changedIDs := taskIDs(changed)
		// Only the tasks that change hands: limits apply to new assignments.
		if err := assignlimit.Enforce(ctx, q, tenantID, to.Limit(), changedIDs); err != nil {
			return err
		}
		if to.UserID != 0 {
			if err := q.AssignStepsToUser(ctx, db.AssignStepsToUserParams{Ids: changedIDs, AssignedTo: &to.UserID}); err != nil {
				return fmt.Errorf("assign tasks: %w", err)
			}
			return nil
		}
		n, err := q.AssignStepsToVendor(ctx, db.AssignStepsToVendorParams{
			Ids: changedIDs, VendorTenantID: &to.VendorID, VendorID: to.VendorID, SentBy: vendorSender(ctx),
		})
		if err != nil {
			return fmt.Errorf("assign tasks to vendor: %w", err)
		}
		if n != int64(len(changedIDs)) {
			return vendorWriteRefused(ctx, q, to.VendorID)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if len(changed) == 0 {
		return 0, nil
	}

	details := map[string]any{"vendor_org_id": vendor.ID, "vendor_org_name": vendor.Name}
	if to.UserID != 0 {
		details = map[string]any{
			"assignee_id": assignee.ID, "assignee_email": assignee.Email, "assignee_name": projectevents.PersonName(assignee),
		}
	}
	rows := make([]projectevents.BatchRow, 0, len(changed))
	for _, t := range changed {
		d := map[string]any{"step": t.StepName, "file_name": t.FileName, "target_language": t.TargetLanguage}
		for k, v := range details {
			d[k] = v
		}
		rows = append(rows, projectevents.BatchRow{FileID: t.FileID, JobID: t.JobID, Details: d})
	}
	actorID, actorName := projectevents.ActorFromContext(ctx)
	projectevents.EmitBatch(ctx, s.queries, projectevents.Event{
		ProjectID: projectID, TenantID: tenantID, Type: projectevents.TypeStepAssigned, ActorID: actorID, ActorName: actorName,
	}, rows)

	if to.UserID != 0 {
		s.NotifyAssigned(ctx, tenantID, to.UserID, taskIDs(changed))
	} else {
		s.NotifyVendorTasks(ctx, tenantID, to.VendorID, changed[0].JobID, len(changed))
	}
	return len(changed), nil
}

// heldByTarget reports whether the task already sits with the target: with
// the person, or with the vendor, whichever of the vendor's people has it.
func heldByTarget(t db.LockProjectTasksRow, to Target) bool {
	if to.UserID != 0 {
		return HeldBy(t.AssignedTo, t.VendorTenantID, to.UserID)
	}
	return t.VendorTenantID != nil && *t.VendorTenantID == to.VendorID
}

func taskIDs(tasks []db.LockProjectTasksRow) []int64 {
	ids := make([]int64, len(tasks))
	for i, t := range tasks {
		ids[i] = t.ID
	}
	return ids
}
