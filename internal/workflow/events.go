package workflow

// events.go — project_events emission for workflow-step actions

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
)

// emitStepEvent records a project_events row for a workflow-step action,
// attributed to the request's tenant.
func (h *Handler) emitStepEvent(ctx context.Context, eventType string, jobID int64, details map[string]any) {
	h.svc.emitStepEvent(ctx, auth.TenantIDFromContext(ctx), eventType, jobID, details)
}

// tsOrNil renders a pgtype timestamp as RFC 3339 or nil for event details.
func tsOrNil(t pgtype.Timestamptz) any {
	if !t.Valid {
		return nil
	}
	return t.Time.UTC().Format(time.RFC3339)
}

// notifyStepReady tells the people a started step is ready for: its
// assignee, the linguists of its open parts when it is split, or, in a
// filtered view, the linguists of the view's open tasks once the last of its
// joined tasks starts. actor nil is an automated step.
func (s *Service) notifyStepReady(ctx context.Context, tenantID, jobID int64, active db.GetActiveStepForJobRow,
	next db.GetNextStepAssignmentRow, stepName string, assignee, vendor, actor *int64, handoff *string) {
	var ready []int64
	if assignee != nil {
		ready = []int64{*assignee}
	} else if next.Split {
		holders, err := s.queries.ListOpenPartHolders(ctx, next.ID)
		if err != nil {
			logging.Warn(ctx, err, "ready notice: part holders not found", "workflow-ready-parts-lookup-failed", logging.JobID(jobID))
		}
		viewHolders, err := s.queries.ListReadyViewHolders(ctx, next.ID)
		if err != nil {
			logging.Warn(ctx, err, "ready notice: view holders not found", "workflow-ready-view-lookup-failed", logging.JobID(jobID))
		}
		ready = append(holders, viewHolders...)
	}
	for _, u := range ready {
		ev := s.readyEvent(ctx, noticeTenant(tenantID, vendor), u, jobID, next.ID, stepName)
		ev.PreviousStep = active.StepName
		if handoff != nil {
			ev.Comment = *handoff
		}
		if actor != nil {
			ev.ActorID = *actor
			ev.ActorName = s.actorName(ctx, *actor)
		} else {
			ev.ActorName = "Automated step"
		}
		s.onEvent(ctx, ev)
	}
}
