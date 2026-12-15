package notification

import (
	"context"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
)

// NotifyVendorQueue sends EventVendorTaskReceived to every manager of the
// vendor. Shared by every path that puts tasks in a vendor's queue: the
// per-task assign, a step's vendor default and the jobs of an upload.
func NotifyVendorQueue(ctx context.Context, q db.Querier, send func(context.Context, Event), clientTenantID, vendorID, projectID int64, projectName string, count int) {
	if count <= 0 {
		return
	}
	ids, err := q.ListVendorManagerIDs(ctx, vendorID)
	if err != nil {
		logging.Warn(ctx, err, "vendor managers not listed", "vendor-task-notice-failed", logging.TenantID(vendorID))
		return
	}
	client := ""
	if t, err := q.GetTenant(ctx, clientTenantID); err == nil {
		client = t.Name
	}
	for _, id := range ids {
		send(ctx, Event{
			Type: EventVendorTaskReceived, TenantID: vendorID, RecipientID: id,
			ProjectID: projectID, ProjectName: projectName, ClientOrgName: client, TaskCount: count,
		})
	}
}

// NotifyVendorHandIn sends EventVendorTaskReady about one handed-in task (e
// names it and who handed it in) to every manager of the vendor but that
// person.
func NotifyVendorHandIn(ctx context.Context, q db.Querier, send func(context.Context, Event), vendorID int64, e Event) {
	e.Type = EventVendorTaskReady
	NotifyVendorManagers(ctx, q, send, vendorID, e)
}

// NotifyVendorManagers sends e, in the vendor org, to every manager of the
// vendor but its actor.
func NotifyVendorManagers(ctx context.Context, q db.Querier, send func(context.Context, Event), vendorID int64, e Event) {
	ids, err := q.ListVendorManagerIDs(ctx, vendorID)
	if err != nil {
		logging.Warn(ctx, err, "vendor managers not listed", "vendor-manager-notice-failed", logging.TenantID(vendorID))
		return
	}
	e.TenantID = vendorID
	for _, id := range ids {
		if id == e.ActorID {
			continue
		}
		e.RecipientID = id
		send(ctx, e)
	}
}

// VendorProject is one vendor's tasks on one client project.
type VendorProject struct {
	VendorID, ProjectID int64
	ProjectName         string
}

// VendorDeadlineMoves counts, per vendor and client project, the tasks whose
// vendor due date a client's deadline change moved back to the new deadline.
type VendorDeadlineMoves map[VendorProject]int

// Add counts one moved task.
func (m VendorDeadlineMoves) Add(vendorID, projectID int64, projectName string) {
	m[VendorProject{VendorID: vendorID, ProjectID: projectID, ProjectName: projectName}]++
}

// NotifyVendorDeadlinesMoved sends EventVendorDeadlineMoved to every manager
// of each vendor in moves, once per project, after the client's write
// committed.
func NotifyVendorDeadlinesMoved(ctx context.Context, q db.Querier, send func(context.Context, Event), clientTenantID int64, moves VendorDeadlineMoves) {
	if len(moves) == 0 {
		return
	}
	client := ""
	if t, err := q.GetTenant(ctx, clientTenantID); err == nil {
		client = t.Name
	}
	for vp, count := range moves {
		ids, err := q.ListVendorManagerIDs(ctx, vp.VendorID)
		if err != nil {
			logging.Warn(ctx, err, "vendor managers not listed", "vendor-deadline-notice-failed", logging.TenantID(vp.VendorID))
			continue
		}
		for _, id := range ids {
			send(ctx, Event{
				Type: EventVendorDeadlineMoved, TenantID: vp.VendorID, RecipientID: id,
				ProjectID: vp.ProjectID, ProjectName: vp.ProjectName, ClientOrgName: client, TaskCount: count,
			})
		}
	}
}
