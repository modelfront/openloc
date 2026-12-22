package workflow

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"openloc/internal/assignlimit"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/featureuse"
	"openloc/internal/httputil"
	"openloc/internal/notification"
	"openloc/internal/projectevents"
	"openloc/internal/stepdef"
)

// Target is who a task goes to: a person of the job's org (UserID) or a
// vendor organization's queue (VendorID). Exactly one is set.
type Target struct {
	UserID   int64
	VendorID int64
}

// DecodeTarget reads the `user_id` / `vendor_org_id` pair every assign
// endpoint takes: one of them, never both.
func DecodeTarget(userID, vendorID int64) (Target, error) {
	switch {
	case userID != 0 && vendorID != 0:
		return Target{}, httputil.NewClientError("give user_id or vendor_org_id, not both")
	case userID == 0 && vendorID == 0:
		return Target{}, httputil.NewClientError("user_id or vendor_org_id is required")
	}
	return Target{UserID: userID, VendorID: vendorID}, nil
}

// AssignRequest is the body of every assign endpoint.
type AssignRequest struct {
	UserID   int64 `json:"user_id"`
	VendorID int64 `json:"vendor_org_id"`
}

// DecodeAssignRequest reads an assign body into a Target; on a bad request it
// has answered 400.
func DecodeAssignRequest(w http.ResponseWriter, r *http.Request) (Target, bool) {
	var req AssignRequest
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return Target{}, false
	}
	to, err := DecodeTarget(req.UserID, req.VendorID)
	if err != nil {
		msg, _ := httputil.AsClientError(err)
		httputil.BadRequest(w, msg)
		return Target{}, false
	}
	return to, true
}

// Limit is the target as the assignment limits name it.
func (t Target) Limit() assignlimit.Target {
	return assignlimit.Target{UserID: t.UserID, VendorID: t.VendorID}
}

// CountUse counts a task given to a vendor organization as a use of vendors,
// in place of what the assign route counts.
func (t Target) CountUse(ctx context.Context) {
	if t.VendorID != 0 {
		featureuse.CountAs(ctx, featureuse.Vendors)
	}
}

// Response is what an assign endpoint answers: who the task went to.
func (t Target) Response() map[string]any {
	if t.VendorID != 0 {
		return map[string]any{"assigned": true, "vendor_org_id": t.VendorID}
	}
	return map[string]any{"assigned": true, "user_id": t.UserID}
}

// AssignStepTo puts one of the job's step assignments with a person or in a
// vendor's queue.
func (s *Service) AssignStepTo(ctx context.Context, tenantID, jobID, stepAssignmentID int64, to Target) error {
	if to.UserID != 0 {
		return s.AssignStep(ctx, tenantID, jobID, stepAssignmentID, to.UserID)
	}
	step, err := s.stepOfJob(ctx, tenantID, jobID, stepAssignmentID)
	if err != nil {
		return err
	}
	if stepdef.IsAutomated(step.StepType) {
		return httputil.NewClientError("an automated step runs by itself and cannot be assigned")
	}
	if step.Split {
		return ErrTaskIsSplit
	}
	vendor, err := auth.CheckClientVendor(ctx, s.queries, tenantID, to.VendorID)
	if err != nil {
		return err
	}
	if step.VendorTenantID == nil || *step.VendorTenantID != vendor.ID {
		if err := assignlimit.Enforce(ctx, s.queries, tenantID, to.Limit(), []int64{stepAssignmentID}); err != nil {
			return err
		}
	}
	if err := AssignToVendor(ctx, s.queries, stepAssignmentID, step.Status, vendor.ID); err != nil {
		return err
	}
	s.emitStepEvent(ctx, tenantID, projectevents.TypeStepAssigned, jobID, map[string]any{
		"step": step.StepName, "vendor_org_id": vendor.ID, "vendor_org_name": vendor.Name,
	})
	if step.Status == "in_progress" || step.Status == "pending" {
		s.NotifyVendorTasks(ctx, tenantID, vendor.ID, jobID, 1)
	}
	return nil
}

// AssignToVendor moves a task into a vendor's queue, sent by the signed-in
// user. A completed task is history and keeps who did it; a vendor its client
// turned off gets nothing.
func AssignToVendor(ctx context.Context, q db.Querier, stepAssignmentID int64, status string, vendorID int64) error {
	if status == "completed" {
		return errStepDone
	}
	n, err := q.AssignStepToVendor(ctx, db.AssignStepToVendorParams{ID: stepAssignmentID, VendorTenantID: &vendorID, VendorID: vendorID, SentBy: vendorSender(ctx)})
	if err != nil {
		return fmt.Errorf("assign step to vendor: %w", err)
	}
	if n > 0 {
		return nil
	}
	return vendorWriteRefused(ctx, q, vendorID)
}

// vendorSender is who sends tasks to a vendor: the signed-in user, or nobody.
func vendorSender(ctx context.Context) *int64 {
	if id := viewerID(ctx); id != 0 {
		return &id
	}
	return nil
}

// vendorWriteRefused is why a write to a vendor's queue missed tasks it
// named: the client turned the vendor off meanwhile, or a task was completed.
func vendorWriteRefused(ctx context.Context, q db.Querier, vendorID int64) error {
	usable, err := auth.VendorUsable(ctx, q, vendorID)
	if err != nil {
		return err
	}
	if !usable {
		return httputil.NewClientError(auth.ErrNotClientVendor)
	}
	return errStepDone
}

// errStepDone refuses to move a completed task: it keeps who did it.
var errStepDone = httputil.NewClientError("a completed step keeps who did it")

// NotifyVendorTasks tells a vendor's managers that count tasks of the
// job's project entered its queue. Best effort, like every notice.
func (s *Service) NotifyVendorTasks(ctx context.Context, clientTenantID, vendorID, jobID int64, count int) {
	if s.onEvent == nil || count <= 0 {
		return
	}
	pID, pName, _, _ := s.resolveJobContext(ctx, jobID)
	notification.NotifyVendorQueue(ctx, s.queries, s.onEvent, clientTenantID, vendorID, pID, pName, count)
}

// noticeTenant is the org whose bell a task's notice goes to: the vendor's
// when the task is with a vendor, so its person reads it where they work.
func noticeTenant(clientTenantID int64, vendorID *int64) int64 {
	if vendorID != nil {
		return *vendorID
	}
	return clientTenantID
}

// hideVendorPerson reports whether a task's person must not be shown to the
// viewer: the task is with a vendor, and the viewer is not the vendor's
// person on it. The client sees the vendor org, never the vendor's people.
func hideVendorPerson(vendorID, assignedTo *int64, viewer int64) bool {
	return vendorID != nil && (assignedTo == nil || *assignedTo != viewer)
}

// HideVendorPerson is hideVendorPerson for the caller in ctx.
func HideVendorPerson(ctx context.Context, vendorID, assignedTo *int64) bool {
	return hideVendorPerson(vendorID, assignedTo, viewerID(ctx))
}

// viewerID is the signed-in user, 0 without one (a worker).
func viewerID(ctx context.Context) int64 {
	if c, ok := auth.ClaimsFromContext(ctx); ok && c != nil {
		return c.UserID
	}
	return 0
}

// actorName is how a notice names the person who acted: their name, or their
// vendor org when a vendor member acted in the client's org, whose people
// the client never sees.
func (s *Service) actorName(ctx context.Context, userID int64) string {
	if a, acting := auth.ActingVendorFromContext(ctx); acting {
		return a.VendorName
	}
	if u, err := s.queries.GetUser(ctx, userID); err == nil {
		return u.Name
	}
	return ""
}

// aiTrigger is who an AI step started by this request runs for: nobody when a
// vendor's member acted, so the step's history, its pipeline events and its
// notices never name them to the client. The advance itself is on record
// under the vendor's name.
func aiTrigger(ctx context.Context, actor *int64) *int64 {
	if _, acting := auth.ActingVendorFromContext(ctx); acting {
		return nil
	}
	return actor
}

// actorNoticeTenant is the org whose bell a notice to the acting person
// goes to: their vendor's when a vendor member acted in the client's org.
func actorNoticeTenant(ctx context.Context, tenantID int64) int64 {
	if a, acting := auth.ActingVendorFromContext(ctx); acting {
		return a.VendorTenantID
	}
	return tenantID
}

// lockReopenedHolders locks the vendor org of the step a reject reopens and
// its person's membership there, so a disable of either that runs at the same
// time finishes first. Nothing to lock for a step of the client's own people.
func lockReopenedHolders(ctx context.Context, q db.Querier, target db.GetRollbackTargetRow) error {
	if target.VendorTenantID == nil {
		return nil
	}
	if _, err := q.GetTenantForShare(ctx, *target.VendorTenantID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("lock vendor org: %w", err)
	}
	if target.AssignedTo == nil {
		return nil
	}
	if _, err := q.LockMembershipsForUpdate(ctx, db.LockMembershipsForUpdateParams{
		TenantID: *target.VendorTenantID, UserIds: []int64{*target.AssignedTo},
	}); err != nil {
		return fmt.Errorf("lock vendor membership: %w", err)
	}
	return nil
}

// lockNextVendor share-locks the vendor org the step after activeID would
// start with (its own vendor, or the step's default when it has nobody), so
// a disable of that vendor running at the same time finishes first, and
// returns the vendor it locked. It takes the vendor before any task row, the
// order a disable takes them in.
func lockNextVendor(ctx context.Context, q db.Querier, activeID int64) (*int64, error) {
	next, err := q.GetNextStepAssignment(ctx, activeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get next step: %w", err)
	}
	vendor := next.VendorTenantID
	// Same rule as Advance: a step its vendor declined takes no default.
	if vendor == nil && next.AssignedTo == nil && next.VendorAnswer == nil {
		def, err := q.GetDefaultAssigneeForStep(ctx, next.ID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("get default assignee: %w", err)
		}
		vendor = def.DefaultVendorTenantID
	}
	if vendor == nil {
		return nil, nil
	}
	if _, err := q.GetTenantForShare(ctx, *vendor); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("lock vendor org: %w", err)
	}
	return vendor, nil
}
