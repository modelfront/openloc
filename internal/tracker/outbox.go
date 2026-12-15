package tracker

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/pkg/trackerapi"
)

const (
	// outboxBatch is how many changes a run sends; the next minute sends the
	// rest.
	outboxBatch = 100
	// maxOutboxAttempts is how often the tracker may refuse a change (a 4xx
	// other than a key refusal). Then a role change is dropped: the next call
	// by that member carries their role anyway. A removal or an org delete is
	// parked instead, never dropped, since only it makes the tracker forget
	// them: the alert on openloc_tracker_outbox_parked asks a person to look.
	maxOutboxAttempts = 5
)

// pushOutbox sends the changes in id order and stops at the first one the
// tracker does not take, so a later change never overtakes it; a parked one
// is skipped.
func (s *Syncer) pushOutbox(ctx context.Context) error {
	q := s.svc.q
	if err := q.CollapseTrackerOutbox(ctx); err != nil {
		return fmt.Errorf("collapse tracker outbox: %w", err)
	}
	rows, err := q.ListTrackerOutbox(ctx, db.ListTrackerOutboxParams{ParkedAfter: maxOutboxAttempts, MaxRows: outboxBatch})
	if err != nil {
		return fmt.Errorf("list tracker outbox: %w", err)
	}
	for _, row := range rows {
		err := s.push(ctx, row)
		var te *Error
		if err != nil && errors.As(err, &te) && te.Status/100 == 4 {
			return s.refused(ctx, row, err)
		}
		if err != nil {
			return err
		}
		if err := q.DeleteTrackerOutbox(ctx, row.ID); err != nil {
			return fmt.Errorf("delete tracker outbox: %w", err)
		}
	}
	return nil
}

// refused counts the tracker's refusal of a change. The fifth drops a role
// change and parks a removal or an org delete.
func (s *Syncer) refused(ctx context.Context, row db.ListTrackerOutboxRow, cause error) error {
	q := s.svc.q
	attempts, err := q.BumpTrackerOutboxAttempts(ctx, row.ID)
	if err != nil {
		return fmt.Errorf("bump tracker outbox: %w", err)
	}
	kind := logging.Label("tracker.outbox.kind", row.Kind)
	switch {
	case attempts < maxOutboxAttempts:
	case row.Kind == "member_role":
		logging.Error(ctx, cause, "the issue tracker refused a role change for good; dropped", "tracker-outbox-dropped", kind)
		if err := q.DeleteTrackerOutbox(ctx, row.ID); err != nil {
			return fmt.Errorf("delete tracker outbox: %w", err)
		}
	default:
		logging.Error(ctx, cause, "the issue tracker refused a removal for good; parked", "tracker-outbox-parked", kind)
	}
	return fmt.Errorf("tracker outbox %s: %w", row.Kind, cause)
}

func (s *Syncer) push(ctx context.Context, row db.ListTrackerOutboxRow) error {
	req := request{retry: true}
	switch row.Kind {
	case "org_deleted":
		req.method, req.path = http.MethodDelete, trackerapi.OrgPath(row.TenantID)
	case "member_removed":
		req.method, req.path = http.MethodDelete, trackerapi.MemberPath(row.TenantID, *row.UserID)
	case "member_role":
		body, err := jsonBody(trackerapi.MemberRole{Role: *row.Role})
		if err != nil {
			return err
		}
		req.method, req.path = http.MethodPut, trackerapi.MemberPath(row.TenantID, *row.UserID)
		req.contentType, req.newBody = "application/json", body
	default:
		return &Error{Status: http.StatusBadRequest, Code: "unknown_kind", Message: "unknown outbox kind"}
	}
	return s.svc.callWith(ctx, req, nil, true)
}
