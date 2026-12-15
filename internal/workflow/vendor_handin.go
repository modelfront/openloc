package workflow

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/notification"
)

// actsForStepVendor reports whether the request acts for the vendor that
// holds the active step. Completing it is then that vendor's: a hand-in for
// its linguist, and for its admin or project manager who asks to hand in; a
// delivery otherwise.
func actsForStepVendor(ctx context.Context, active db.GetActiveStepForJobRow) (auth.ActingVendor, bool) {
	a, _ := auth.ActingVendorFromContext(ctx)
	return a, active.VendorTenantID != nil && actsForVendor(ctx, *active.VendorTenantID)
}

// handIn marks the vendor's step ready to deliver and tells the vendor's
// managers. The client's step stays in progress. Handing in a step already
// handed in changes nothing and sends no notice; a step that moved on
// meanwhile is ErrStepChanged.
func (s *Service) handIn(ctx context.Context, jobID int64, active db.GetActiveStepForJobRow, a auth.ActingVendor, actor Actor, note *string) (AdvanceResult, error) {
	n, err := s.queries.HandInVendorTask(ctx, db.HandInVendorTaskParams{
		UserID: &actor.UserID, Note: note, ID: active.ID, VendorTenantID: &a.VendorTenantID,
	})
	if err != nil {
		return AdvanceResult{}, fmt.Errorf("hand in step: %w", err)
	}
	if n == 0 {
		now, err := s.queries.GetActiveStepForJob(ctx, jobID)
		if errors.Is(err, pgx.ErrNoRows) {
			return AdvanceResult{}, ErrStepChanged
		}
		if err != nil {
			return AdvanceResult{}, fmt.Errorf("re-read active step: %w", err)
		}
		if now.ID != active.ID || !now.VendorReadyAt.Valid {
			return AdvanceResult{}, ErrStepChanged
		}
		return AdvanceResult{HandedIn: true}, nil
	}
	projectID, projectName, fileName, targetLang := s.resolveJobContext(ctx, jobID)
	e := notification.Event{
		ActorID: actor.UserID, JobID: jobID, ProjectID: projectID, ProjectName: projectName,
		FileName: fileName, TargetLang: targetLang, StepName: active.StepName,
	}
	// The vendor's people see each other by name.
	if u, err := s.queries.GetUser(ctx, actor.UserID); err == nil {
		e.ActorName = u.Name
	}
	if note != nil {
		e.Comment = *note
	}
	notification.NotifyVendorHandIn(ctx, s.queries, s.onEvent, a.VendorTenantID, e)
	return AdvanceResult{HandedIn: true}, nil
}
