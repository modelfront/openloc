package workflow

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/notification"
	"openloc/internal/projectevents"
	"openloc/internal/ptr"
)

// VendorAnswerInfo is where a task sent to a vendor organization stands:
// waiting for its answer (since VendorSentAt), proposed (VendorProposedDeadline
// waits for the client's verdict), accepted, or declined (back with the
// client, by DeclinedByVendorName with VendorDeclineReason). All empty on a
// task never sent to a vendor.
type VendorAnswerInfo struct {
	VendorAnswer           string  `json:"vendor_answer,omitempty"`
	VendorSentAt           *string `json:"vendor_sent_at,omitempty"`
	VendorProposedDeadline *string `json:"vendor_proposed_deadline,omitempty"`
	DeclinedByVendorName   string  `json:"declined_by_vendor_name,omitempty"`
	VendorDeclineReason    string  `json:"vendor_decline_reason,omitempty"`
}

// NewVendorAnswerInfo builds a VendorAnswerInfo from a task's columns.
func NewVendorAnswerInfo(answer *string, sentAt, proposed pgtype.Timestamptz, declinedBy string, reason *string) VendorAnswerInfo {
	return VendorAnswerInfo{
		VendorAnswer: ptr.Deref(answer), VendorSentAt: optionalTS(sentAt), VendorProposedDeadline: optionalTS(proposed),
		DeclinedByVendorName: declinedBy, VendorDeclineReason: ptr.Deref(reason),
	}
}

// optionalTS is t in RFC 3339 (UTC), nil when unset.
func optionalTS(t pgtype.Timestamptz) *string {
	if !t.Valid {
		return nil
	}
	s := t.Time.UTC().Format(time.RFC3339)
	return &s
}

// errNoProposal refuses a verdict when a picked task's vendor has no
// deadline proposal open: answered meanwhile, taken back, never proposed, or
// not a task of the caller's organization.
var errNoProposal = httputil.NewConflictError("a picked task has no deadline proposal open; reload to see where it stands")

// errVerdictIDs refuses an empty or too long list of tasks.
var errVerdictIDs = httputil.NewClientError(fmt.Sprintf("task_ids must name 1 to %d tasks", maxVerdictTasks))

// maxVerdictTasks bounds one verdict, like a vendor's answer: a page of the
// Tasks list holds at most 200 tasks.
const maxVerdictTasks = 200

// AnswerVendorDeadline is the client's verdict on the deadline its vendor
// proposed for one of the job's tasks (AnswerVendorDeadlines).
func (s *Service) AnswerVendorDeadline(ctx context.Context, tenantID, jobID, stepAssignmentID int64, approve bool) error {
	if _, err := s.stepOfJob(ctx, tenantID, jobID, stepAssignmentID); err != nil {
		return err
	}
	_, err := s.AnswerVendorDeadlines(ctx, tenantID, []int64{stepAssignmentID}, approve)
	return err
}

// AnswerVendorDeadlines is the client's verdict on the deadlines its vendors
// proposed for up to 200 of its tasks, and reports how many. Approving makes
// each proposal its task's deadline and accepts the task; rejecting keeps the
// deadline, and the task waits for the vendor's answer again. All or nothing:
// a task of another organization, or one with no proposal open, refuses the
// whole call. Each verdict goes on its project's History; each vendor's
// managers are told once per project, also when the new deadline moved their
// own due date.
func (s *Service) AnswerVendorDeadlines(ctx context.Context, tenantID int64, taskIDs []int64, approve bool) (int, error) {
	ids, ok := httputil.DistinctIDs(taskIDs, maxVerdictTasks)
	if !ok {
		return 0, errVerdictIDs
	}
	var rows []db.AnswerVendorDeadlinesRow
	err := s.tx.InTx(ctx, func(q db.Querier) error {
		var err error
		if rows, err = q.AnswerVendorDeadlines(ctx, db.AnswerVendorDeadlinesParams{Approve: approve, Ids: ids, TenantID: tenantID}); err != nil {
			return fmt.Errorf("answer vendor deadlines: %w", err)
		}
		if len(rows) != len(ids) {
			return errNoProposal
		}
		actorID, actorName := projectevents.ActorFromContext(ctx)
		for _, r := range rows {
			fileID, jobID := r.FileID, r.JobID
			if err := projectevents.EmitInTx(ctx, q, projectevents.Event{
				ProjectID: r.ProjectID, TenantID: tenantID, Type: projectevents.TypeStepVendorDeadlineAnswered,
				ActorID: actorID, ActorName: actorName, FileID: &fileID, JobID: &jobID,
				Details: map[string]any{
					"step": r.StepName, "approved": approve, "deadline": r.Proposed.Time.UTC().Format(time.RFC3339),
					"vendor_org_name": r.VendorOrgName, "file_name": r.FileName, "target_language": r.TargetLanguage,
				},
			}); err != nil {
				return fmt.Errorf("emit vendor deadline verdict: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	s.notifyDeadlineVerdict(ctx, tenantID, approve, rows)
	return len(rows), nil
}

// notifyDeadlineVerdict tells each vendor's managers of the verdict, once per
// vendor and project, after the write committed. The approved deadline may be
// earlier than the vendor's own due date, which then moved back to it, as on
// any other deadline change.
func (s *Service) notifyDeadlineVerdict(ctx context.Context, tenantID int64, approve bool, rows []db.AnswerVendorDeadlinesRow) {
	moves := notification.VendorDeadlineMoves{}
	type key struct{ vendor, project int64 }
	groups := map[key][]db.AnswerVendorDeadlinesRow{}
	var order []key
	for _, r := range rows {
		if r.VendorDeadlineMoved {
			moves.Add(r.VendorTenantID, r.ProjectID, r.ProjectName)
		}
		k := key{r.VendorTenantID, r.ProjectID}
		if _, seen := groups[k]; !seen {
			order = append(order, k)
		}
		groups[k] = append(groups[k], r)
	}
	notification.NotifyVendorDeadlinesMoved(ctx, s.queries, s.onEvent, tenantID, moves)
	client := ""
	if t, err := s.queries.GetTenant(ctx, tenantID); err == nil {
		client = t.Name
	}
	for _, k := range order {
		got := groups[k]
		e := notification.Event{
			Type: notification.EventVendorDeadlineAnswered, ActorID: auth.UserIDFromContext(ctx), Approved: approve,
			ProjectID: k.project, ProjectName: got[0].ProjectName, ClientOrgName: client, TaskCount: len(got),
			DeadlineAt: sameProposal(got),
		}
		if len(got) == 1 {
			e.FileName, e.TargetLang, e.StepName = got[0].FileName, got[0].TargetLanguage, got[0].StepName
		}
		notification.NotifyVendorManagers(ctx, s.queries, s.onEvent, k.vendor, e)
	}
}

// sameProposal is the deadline the tasks' vendor proposed for all of them,
// zero when the proposals differ.
func sameProposal(rows []db.AnswerVendorDeadlinesRow) time.Time {
	at := rows[0].Proposed.Time
	for _, r := range rows[1:] {
		if !r.Proposed.Time.Equal(at) {
			return time.Time{}
		}
	}
	return at
}

// HandleAnswerVendorDeadline — POST /api/jobs/{jobID}/workflow/steps/{stepID}/vendor-deadline
// with {"approve": bool}: AnswerVendorDeadline. For the client's managers,
// like setting a deadline.
func (h *Handler) HandleAnswerVendorDeadline(w http.ResponseWriter, r *http.Request) {
	jobID, err := httputil.ParseID(r, "jobID")
	if err != nil {
		httputil.BadRequest(w, "invalid job ID")
		return
	}
	stepAssignmentID, err := httputil.ParseID(r, "stepID")
	if err != nil {
		httputil.BadRequest(w, "invalid step ID")
		return
	}
	var req struct {
		Approve *bool `json:"approve"`
	}
	if err := httputil.Decode(r, &req); err != nil || req.Approve == nil {
		httputil.BadRequest(w, "approve (true or false) is required")
		return
	}
	err = h.svc.AnswerVendorDeadline(r.Context(), auth.TenantIDFromContext(r.Context()), jobID, stepAssignmentID, *req.Approve)
	if httputil.ServiceError(w, err, "answer", "deadline proposal") {
		return
	}
	httputil.Data(w, map[string]any{"approved": *req.Approve})
}

// HandleAnswerVendorDeadlines — POST /api/vendor-deadlines with
// {"task_ids": [...], "approve": bool}: AnswerVendorDeadlines. For the
// client's managers, like the one-task route.
func (h *Handler) HandleAnswerVendorDeadlines(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TaskIDs []int64 `json:"task_ids"`
		Approve *bool   `json:"approve"`
	}
	if err := httputil.Decode(r, &req); err != nil || req.Approve == nil {
		httputil.BadRequest(w, "approve (true or false) is required")
		return
	}
	n, err := h.svc.AnswerVendorDeadlines(r.Context(), auth.TenantIDFromContext(r.Context()), req.TaskIDs, *req.Approve)
	if httputil.ServiceError(w, err, "answer", "deadline proposals") {
		return
	}
	httputil.Data(w, map[string]any{"answered": n, "approved": *req.Approve})
}
