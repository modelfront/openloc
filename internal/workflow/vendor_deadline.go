package workflow

import (
	"context"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
)

// DueDateViewer is who reads a task's dates and its vendor's answer: the
// vendor org they act for or work in (0 for none), whether they manage its
// tasks, and whether they are outside the client's staff (a portal customer).
type DueDateViewer struct {
	VendorID int64
	Manager  bool
	Outsider bool
}

// DueDateViewerFrom is the viewer of a request in the client's org: a vendor
// member acting for their vendor, or someone of the client (no vendor).
func DueDateViewerFrom(ctx context.Context) DueDateViewer {
	a, ok := auth.ActingVendorFromContext(ctx)
	if !ok {
		return DueDateViewer{Outsider: !auth.IsClientStaff(ctx)}
	}
	return DueDateViewer{VendorID: a.VendorTenantID, Manager: a.Manager}
}

// DueDates is what the viewer sees of one task's two dates: the client's
// deadline and the vendor's own due date (taskVendor holds the task).
//
//   - The task's vendor's admins and project managers see both.
//   - Its other members see one date, the one they work to: the vendor's own
//     when it set one, else the client's, as the deadline.
//   - Anyone else, the client included, sees the client's deadline alone.
func (v DueDateViewer) DueDates(taskVendor *int64, deadline, vendorDeadline pgtype.Timestamptz) (pgtype.Timestamptz, pgtype.Timestamptz) {
	if taskVendor == nil || v.VendorID == 0 || *taskVendor != v.VendorID {
		return deadline, pgtype.Timestamptz{}
	}
	if v.Manager {
		return deadline, vendorDeadline
	}
	if vendorDeadline.Valid {
		return vendorDeadline, pgtype.Timestamptz{}
	}
	return deadline, pgtype.Timestamptz{}
}

// SeesVendorAnswer reports whether the viewer sees how a task's vendor
// answered it (and when it was sent): the client's staff always, a vendor
// only on its own task, a portal customer never. A declined task has no
// vendor, so no vendor sees its decline.
func (v DueDateViewer) SeesVendorAnswer(taskVendor *int64) bool {
	if v.Outsider {
		return false
	}
	return v.VendorID == 0 || (taskVendor != nil && *taskVendor == v.VendorID)
}
