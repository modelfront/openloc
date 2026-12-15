package workflow

// service_steps.go — the step actions behind the /api/jobs/{id}/workflow
// routes, shared by the HTTP handler and the MCP tools. Each method resolves
// the job tenant-scoped first (pgx.ErrNoRows = not in the tenant) and returns
// httputil Client/Forbidden errors for caller mistakes.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/assignlimit"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/notification"
	"openloc/internal/pipeline"
	"openloc/internal/projectevents"
	"openloc/internal/stepdef"
)

var errNoActiveStep = httputil.NewClientError("job has no active workflow step")

// Actor is the user performing a step action and their role.
type Actor struct {
	UserID int64
	Role   string
}

func (s *Service) tenantJob(ctx context.Context, tenantID, jobID int64) (db.Job, error) {
	return s.queries.GetJobTenant(ctx, db.GetJobTenantParams{ID: jobID, TenantID: tenantID})
}

// CanActOnStep is the hard lock on advance / reject: the
// step's assignee, or any manager (owner / admin / project_manager), may act.
// A linguist who is not the assignee may not — including on an unassigned
// step, which only a manager can push along. A customer reaches only the
// jobs of their own portal requests (the linguist gates), so they may also
// complete an unassigned step there once an edit reopened the job (one a
// manager reopened before them), never the MT step itself.
func CanActOnStep(role string, assignedTo *int64, userID int64, reopened bool) bool {
	if assignedTo != nil && *assignedTo == userID {
		return true
	}
	if assignedTo == nil && role == auth.RoleCustomer && reopened {
		return true
	}
	return auth.IsManagerRole(role)
}

// Reopened reports whether an edit reopened the job's completed task and it
// is still open.
func Reopened(j db.Job) bool {
	return j.Status == "in_progress" && j.CurrentStep == pipeline.ReopenedStepLabel
}

// vendorManagesStep reports whether the request is an acting vendor admin or
// project manager and the step is their vendor's: they may act on it like
// the member it was given to.
func vendorManagesStep(ctx context.Context, stepVendor *int64) bool {
	a, ok := auth.ActingVendorFromContext(ctx)
	return ok && a.Manager && stepVendor != nil && *stepVendor == a.VendorTenantID
}

// ListJobSteps returns every step assignment of a job, in step order.
func (s *Service) ListJobSteps(ctx context.Context, tenantID, jobID int64) ([]db.ListJobStepAssignmentsRow, error) {
	if _, err := s.tenantJob(ctx, tenantID, jobID); err != nil {
		return nil, err
	}
	steps, err := s.queries.ListJobStepAssignments(ctx, jobID)
	if err != nil {
		return nil, fmt.Errorf("list job steps: %w", err)
	}
	viewer, staff := viewerID(ctx), auth.IsClientStaff(ctx)
	acting, _, manager := auth.ActingGate(ctx)
	dates := DueDateViewerFrom(ctx)
	for i := range steps {
		steps[i].Deadline, steps[i].VendorDeadline = dates.DueDates(steps[i].VendorTenantID, steps[i].Deadline, steps[i].VendorDeadline)
		if hideVendorPerson(steps[i].VendorTenantID, steps[i].AssignedTo, viewer) {
			steps[i].AssignedTo, steps[i].AssigneeName, steps[i].AssigneeEmail = nil, nil, nil
		}
		// A hand-in is the vendor's own business: only its members see it.
		if acting == nil || steps[i].VendorTenantID == nil || *acting != *steps[i].VendorTenantID {
			steps[i].VendorReadyAt, steps[i].VendorReadyBy, steps[i].VendorReadyNote = pgtype.Timestamptz{}, nil, nil
		}
		// So is a job sent back to the vendor: its admins and project
		// managers read why and who had the task, its other members only
		// what was passed on to them.
		if acting == nil || steps[i].VendorTenantID == nil || *acting != *steps[i].VendorTenantID {
			steps[i].VendorReturnedAt, steps[i].VendorReturnedFrom = pgtype.Timestamptz{}, nil
			steps[i].VendorReturnReason, steps[i].VendorReturnNote = nil, nil
		} else if !manager {
			steps[i].VendorReturnedFrom, steps[i].VendorReturnReason = nil, nil
		}
		// Why a step sent the job back is not for a vendor's linguist or a
		// portal customer, whoever wrote it: a linguist reads the comment on
		// their own task.
		if !staff && (acting == nil || !manager) {
			steps[i].RejectionReason = ""
		}
		// Who sent a task to a vendor is the client's own record.
		if !staff {
			steps[i].VendorSentBy = nil
		}
		if !dates.SeesVendorAnswer(steps[i].VendorTenantID) {
			steps[i].VendorAnswer, steps[i].VendorSentAt, steps[i].VendorProposedDeadline = nil, pgtype.Timestamptz{}, pgtype.Timestamptz{}
			steps[i].VendorDeclinedBy, steps[i].VendorDeclineReason, steps[i].DeclinedByVendorName = nil, nil, ""
		}
		// A vendor member or a portal customer sees the client's people by
		// name only.
		if !staff {
			steps[i].AssigneeEmail = nil
		}
		// The note one step leaves for the next is for the people who work
		// it, never for a portal customer.
		if !staff && acting == nil {
			steps[i].HandoffNote = nil
		}
	}
	return steps, nil
}

// activeStepFor returns the job's active step after the actor check.
func (s *Service) activeStepFor(ctx context.Context, tenantID, jobID int64, actor Actor, verb string) (db.GetActiveStepForJobRow, error) {
	job, err := s.tenantJob(ctx, tenantID, jobID)
	if err != nil {
		return db.GetActiveStepForJobRow{}, err
	}
	active, err := s.queries.GetActiveStepForJob(ctx, jobID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.GetActiveStepForJobRow{}, errNoActiveStep
	}
	if err != nil {
		return db.GetActiveStepForJobRow{}, fmt.Errorf("get active step: %w", err)
	}
	if !CanActOnStep(actor.Role, active.AssignedTo, actor.UserID, Reopened(job)) && !vendorManagesStep(ctx, active.VendorTenantID) {
		return db.GetActiveStepForJobRow{}, httputil.NewForbiddenError(
			"only the assigned user or a manager can " + verb + " this step")
	}
	return active, nil
}

// ActiveStep returns the job's active step, or errNoActiveStep.
func (s *Service) ActiveStep(ctx context.Context, tenantID, jobID int64) (db.GetActiveStepForJobRow, error) {
	if _, err := s.tenantJob(ctx, tenantID, jobID); err != nil {
		return db.GetActiveStepForJobRow{}, err
	}
	active, err := s.queries.GetActiveStepForJob(ctx, jobID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.GetActiveStepForJobRow{}, errNoActiveStep
	}
	return active, err
}

// MaxNoteLength caps a hand-off comment or a rejection reason, in characters.
// The dialogs cap their text boxes at the same number.
const MaxNoteLength = 4000

// CleanNote trims a note a person typed and refuses one the database or a
// screen cannot hold: longer than MaxNoteLength, or with a control character
// other than a line break or a tab (Postgres rejects a NUL byte, and it
// would do so only at the write that follows the step's own writes).
func CleanNote(what, text string) (string, error) {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > MaxNoteLength {
		return "", httputil.NewClientError(fmt.Sprintf("The %s is too long: at most %d characters.", what, MaxNoteLength))
	}
	for _, r := range text {
		if unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' {
			return "", httputil.NewClientError(fmt.Sprintf("The %s contains a character that cannot be stored.", what))
		}
	}
	return text, nil
}

// ErrStepChanged refuses to complete a step that is no longer the job's step
// in progress: someone completed or sent it back meanwhile.
var ErrStepChanged = httputil.NewConflictError("this file's step changed since it was loaded; reload to see where it stands")

// Completion is what a person sends with the step they complete.
type Completion struct {
	// Comment is the hand-off note for whoever works the next step; blank
	// means none.
	Comment string
	// HandIn: a vendor's admin or project manager hands the step in, ready
	// to deliver, instead of delivering it. A vendor's linguist always does.
	HandIn bool
	// ShareComments: a vendor delivering its step shares its open internal
	// comment threads of the job with the client. It means nothing on a
	// hand-in, nor from anyone but the vendor that holds the step.
	ShareComments bool
}

// Advance completes the job's active step for a person (Complete step).
// comment is the hand-off note for whoever works the next step; blank means
// none.
func (s *Service) Advance(ctx context.Context, tenantID, jobID int64, actor Actor, comment string) (AdvanceResult, error) {
	return s.AdvanceExpecting(ctx, tenantID, jobID, 0, actor, Completion{Comment: comment})
}

// AdvanceExpecting is Advance for the step the caller saw (a job step
// assignment id; 0 for whichever is active): it refuses with ErrStepChanged
// when the active step is another one, so a request sent twice never
// completes two steps.
//
// A vendor's linguist never completes the vendor's step: it is handed in
// (AdvanceResult.HandedIn) and the vendor's admins and project managers
// deliver it. They complete it themselves, or hand it in too with HandIn.
func (s *Service) AdvanceExpecting(ctx context.Context, tenantID, jobID, expectedStepID int64, actor Actor, done Completion) (AdvanceResult, error) {
	c, err := CleanNote("comment", done.Comment)
	if err != nil {
		return AdvanceResult{}, err
	}
	active, err := s.activeStepFor(ctx, tenantID, jobID, actor, "complete")
	if err != nil {
		return AdvanceResult{}, err
	}
	if expectedStepID != 0 && active.ID != expectedStepID {
		return AdvanceResult{}, ErrStepChanged
	}
	var note *string
	if c != "" {
		note = &c
	}
	a, forVendor := actsForStepVendor(ctx, active)
	if forVendor && (!a.Manager || done.HandIn) {
		return s.handIn(ctx, jobID, active, a, actor, note)
	}
	// The hand-in's comment and the vendor's internal threads are the
	// vendor's own: a delivery passes on only what the deliverer wrote, and
	// shares the threads only when asked.
	var shareVendor *int64
	if forVendor && done.ShareComments {
		shareVendor = &a.VendorTenantID
	}
	// A task joined in a filtered view completes through the view's tasks,
	// never on its own: advanceJob refuses it under the job's lock.
	return s.advanceJob(ctx, tenantID, jobID, active, &actor.UserID, note, false, nil, shareVendor, true, 0)
}

// CheckAssignee verifies userID may hold a task of the tenant
// (auth.TaskHolder), so a client-supplied id cannot assign work to a foreign
// user or to someone who cannot open it. A failed lookup is a server error.
func CheckAssignee(ctx context.Context, q db.Querier, tenantID, userID int64) (db.User, error) {
	if userID == 0 {
		return db.User{}, httputil.NewClientError("user_id is required")
	}
	u, ok, err := auth.TaskHolder(ctx, q, tenantID, nil, userID)
	if err != nil {
		return db.User{}, err
	}
	if !ok {
		return db.User{}, httputil.NewClientError("assignee must be an active member of this organization")
	}
	return u, nil
}

// stepOfJob returns the step assignment after checking it belongs to the job.
func (s *Service) stepOfJob(ctx context.Context, tenantID, jobID, stepAssignmentID int64) (db.GetCurrentStepForJobRow, error) {
	if _, err := s.tenantJob(ctx, tenantID, jobID); err != nil {
		return db.GetCurrentStepForJobRow{}, err
	}
	step, err := s.queries.GetCurrentStepForJob(ctx, stepAssignmentID)
	if err != nil || step.JobID != jobID {
		return db.GetCurrentStepForJobRow{}, pgx.ErrNoRows
	}
	return step, nil
}

// AssignStep assigns a member to one of the job's step assignments, and tells
// them unless the task was already theirs.
func (s *Service) AssignStep(ctx context.Context, tenantID, jobID, stepAssignmentID, assigneeID int64) error {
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
	assignee, err := CheckAssignee(ctx, s.queries, tenantID, assigneeID)
	if err != nil {
		return err
	}
	if !HeldBy(step.AssignedTo, step.VendorTenantID, assigneeID) {
		if err := assignlimit.Enforce(ctx, s.queries, tenantID, assignlimit.Target{UserID: assigneeID}, []int64{stepAssignmentID}); err != nil {
			return err
		}
	}
	if err := s.queries.AssignStepToUser(ctx, db.AssignStepToUserParams{
		ID:         stepAssignmentID,
		AssignedTo: &assigneeID,
	}); err != nil {
		return fmt.Errorf("assign step: %w", err)
	}
	s.emitStepEvent(ctx, tenantID, projectevents.TypeStepAssigned, jobID, map[string]any{
		"step": step.StepName, "assignee_id": assigneeID, "assignee_email": assignee.Email,
		"assignee_name": projectevents.PersonName(assignee),
	})
	if !HeldBy(step.AssignedTo, step.VendorTenantID, assigneeID) {
		s.NotifyAssigned(ctx, tenantID, assigneeID, []int64{stepAssignmentID})
	}
	return nil
}

// HeldBy reports whether a task is already with the person userID of the
// job's own org.
func HeldBy(assignedTo, vendorID *int64, userID int64) bool {
	return vendorID == nil && assignedTo != nil && *assignedTo == userID
}

// SetStepDeadline sets (or, with an invalid timestamp, clears) the deadline
// on one of the job's step assignments.
func (s *Service) SetStepDeadline(ctx context.Context, tenantID, jobID, stepAssignmentID int64, deadline pgtype.Timestamptz) error {
	step, err := s.stepOfJob(ctx, tenantID, jobID, stepAssignmentID)
	if err != nil {
		return err
	}
	// Same rule as the workflow editor (workflow_steps_ai_no_deadline).
	if deadline.Valid && stepdef.IsAutomated(step.StepType) {
		return httputil.NewClientError("an automated step runs by itself and cannot have a deadline")
	}
	moved, err := s.queries.UpdateStepAssignmentDeadline(ctx, db.UpdateStepAssignmentDeadlineParams{
		ID:       stepAssignmentID,
		Deadline: deadline,
	})
	if err != nil {
		return fmt.Errorf("update deadline: %w", err)
	}
	if len(moved) > 0 && s.onEvent != nil {
		moves := notification.VendorDeadlineMoves{}
		for _, m := range moved {
			moves.Add(m.VendorTenantID, m.ProjectID, m.ProjectName)
		}
		notification.NotifyVendorDeadlinesMoved(ctx, s.queries, s.onEvent, tenantID, moves)
	}
	if from, to := tsOrNil(step.Deadline), tsOrNil(deadline); from != to {
		s.emitStepEvent(ctx, tenantID, projectevents.TypeStepDeadlineSet, jobID, map[string]any{
			"step": step.StepName,
			"changes": map[string]projectevents.Change{
				"deadline": {From: from, To: to},
			},
		})
	}
	return nil
}
