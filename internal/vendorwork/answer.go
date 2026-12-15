package vendorwork

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/notification"
	"openloc/internal/projectevents"
)

// A vendor answers each task its client sends it, before anyone at the
// vendor works it: its admins and project managers accept it, decline it
// with a reason (it goes back to the client), or propose another deadline,
// which the client approves or rejects. Giving a waiting task to a member
// accepts it (Assign).

// Answer is a vendor's answer to tasks, as job_step_assignments.vendor_answer
// stores it.
type Answer string

const (
	AnswerAccept  Answer = "accepted"
	AnswerDecline Answer = "declined"
	AnswerPropose Answer = "proposed"
)

// maxReasonLength bounds a decline's reason, like a rejection's.
const maxReasonLength = 2000

var (
	errNotWaiting   = httputil.NewConflictError("a task no longer waits for your answer; reload to see where it stands")
	errNoReason     = httputil.NewClientError("reason is required to decline")
	errLongReason   = httputil.NewClientError("reason must be at most 2000 characters")
	errNoDeadline   = httputil.NewClientError("deadline is required to propose one")
	errPastDeadline = httputil.NewClientError("deadline must be in the future")
	errProposed     = httputil.NewClientError("a task with a proposed deadline waits for the client's answer and cannot be assigned until then")
)

// AnswerInput is one answer to up to 200 tasks: Reason for a decline,
// Deadline for a proposal.
type AnswerInput struct {
	TaskIDs  []int64
	Answer   Answer
	Reason   string
	Deadline time.Time
}

// params checks the input and builds the query's parameters.
func (in AnswerInput) params(ids []int64, sc scope) (db.AnswerVendorTasksParams, error) {
	p := db.AnswerVendorTasksParams{Answer: string(in.Answer), Ids: ids, VendorTenantID: sc.vendorID, ClientTenantID: sc.clientID}
	switch in.Answer {
	case AnswerAccept:
	case AnswerDecline:
		reason := strings.TrimSpace(in.Reason)
		if reason == "" {
			return p, errNoReason
		}
		if len([]rune(reason)) > maxReasonLength {
			return p, errLongReason
		}
		p.Reason = &reason
	case AnswerPropose:
		if in.Deadline.IsZero() {
			return p, errNoDeadline
		}
		if !in.Deadline.After(time.Now()) {
			return p, errPastDeadline
		}
		p.ProposedDeadline = pgtype.Timestamptz{Time: in.Deadline, Valid: true}
	default:
		return p, httputil.NewClientError("answer must be accepted, declined or proposed")
	}
	return p, nil
}

// AnswerTasks answers up to 200 of the vendor's tasks at once and reports
// how many. All or nothing: a task that is not the vendor's is not found, and
// one answered meanwhile refuses the whole call. Each answer goes on the
// client's project History under the vendor's name; a decline or a proposal
// tells whoever sent the tasks.
func (s *Service) AnswerTasks(ctx context.Context, in AnswerInput) (int, error) {
	ids, ok := httputil.DistinctIDs(in.TaskIDs, maxIDList)
	if !ok {
		return 0, errTaskIDs
	}
	sc, err := s.scope(ctx)
	if err != nil {
		return 0, err
	}
	params, err := in.params(ids, sc)
	if err != nil {
		return 0, err
	}
	var rows []db.AnswerVendorTasksRow
	err = database.InTx(ctx, s.pool, func(_ pgx.Tx, q db.Querier) error {
		if err := q.LockVendorTasks(ctx, db.LockVendorTasksParams{Ids: ids, VendorTenantID: &sc.vendorID}); err != nil {
			return err
		}
		tasks, err := openVendorTasks(ctx, q, sc, ids, errNotWaiting)
		if err != nil {
			return err
		}
		for _, t := range tasks {
			if t.VendorAnswer != "waiting" && t.VendorAnswer != "proposed" {
				return errNotWaiting
			}
		}
		if rows, err = q.AnswerVendorTasks(ctx, params); err != nil {
			return err
		}
		if len(rows) != len(ids) {
			return errNotWaiting
		}
		for _, r := range rows {
			if err := emitAnswer(ctx, q, sc, in, answeredTask{r.ProjectID, r.JobID, r.FileID, r.FileName, r.TargetLanguage, r.StepName}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	s.notifyAnswer(ctx, sc, in, rows)
	return len(rows), nil
}

// answeredTask is what History names of an answered task.
type answeredTask struct {
	projectID, jobID, fileID int64
	fileName, lang, step     string
}

// emitAnswer records one answer on the client's project History, under the
// vendor's name: the client never learns which of its people answered.
func emitAnswer(ctx context.Context, q db.Querier, sc scope, in AnswerInput, t answeredTask) error {
	details := map[string]any{
		"step": t.step, "answer": string(in.Answer), "file_name": t.fileName, "target_language": t.lang,
	}
	switch in.Answer {
	case AnswerDecline:
		details["reason"] = strings.TrimSpace(in.Reason)
	case AnswerPropose:
		details["deadline"] = in.Deadline.UTC().Format(time.RFC3339)
	}
	fileID, jobID := t.fileID, t.jobID
	return projectevents.EmitInTx(ctx, q, projectevents.Event{
		ProjectID: t.projectID, TenantID: sc.clientID, Type: projectevents.TypeStepVendorAnswered,
		ActorName: sc.vendorName, FileID: &fileID, JobID: &jobID, Details: details,
	})
}

// notifyAnswer tells the client of a decline or a proposal, once per person
// and project, in the client org: whoever sent the tasks, else the project's
// creator (a step's default sent them, or the sender left), else, when
// neither is still an enabled member, the client's owners and admins.
func (s *Service) notifyAnswer(ctx context.Context, sc scope, in AnswerInput, rows []db.AnswerVendorTasksRow) {
	typ := notification.EventVendorTaskDeclined
	switch in.Answer {
	case AnswerDecline:
	case AnswerPropose:
		typ = notification.EventVendorDeadlineProposed
	default:
		return
	}
	if s.notify == nil {
		return
	}
	type key struct{ to, project int64 }
	groups := map[key][]db.AnswerVendorTasksRow{}
	var order []key
	var admins []int64
	adminsListed := false
	for _, r := range rows {
		var to []int64
		switch {
		case r.VendorSentBy != nil && r.SenderIsMember:
			to = []int64{*r.VendorSentBy}
		case r.ProjectCreatedBy != nil && r.CreatorIsMember:
			to = []int64{*r.ProjectCreatedBy}
		default:
			if !adminsListed {
				adminsListed = true
				ids, err := s.queries.ListTenantAdminIDs(ctx, sc.clientID)
				if err != nil {
					logging.Warn(ctx, err, "client admins not listed for a vendor answer notice", "vendor-answer-notice-failed", logging.TenantID(sc.clientID))
				}
				admins = ids
			}
			to = admins
		}
		for _, id := range to {
			k := key{id, r.ProjectID}
			if _, seen := groups[k]; !seen {
				order = append(order, k)
			}
			groups[k] = append(groups[k], r)
		}
	}
	for _, k := range order {
		got := groups[k]
		e := notification.Event{
			Type: typ, TenantID: sc.clientID, RecipientID: k.to, ActorName: sc.vendorName,
			ProjectID: k.project, ProjectName: got[0].ProjectName, VendorOrgName: sc.vendorName,
			TaskCount: len(got), Reason: strings.TrimSpace(in.Reason), DeadlineAt: in.Deadline,
		}
		if len(got) == 1 {
			e.FileName, e.TargetLang, e.StepName = got[0].FileName, got[0].TargetLanguage, got[0].StepName
		}
		s.notify(ctx, e)
	}
}

// HandleAnswer — POST /api/vendor-work/tasks/{accept|decline|propose-deadline}
// with {"task_ids": [...]}, plus "reason" to decline or "deadline" (RFC 3339)
// to propose one: AnswerTasks.
func (h *Handler) HandleAnswer(answer Answer) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			TaskIDs  []int64   `json:"task_ids"`
			Reason   string    `json:"reason"`
			Deadline time.Time `json:"deadline"`
		}
		if err := httputil.Decode(r, &req); err != nil {
			httputil.BadRequest(w, "invalid request body")
			return
		}
		n, err := h.AnswerTasks(r.Context(), AnswerInput{TaskIDs: req.TaskIDs, Answer: answer, Reason: req.Reason, Deadline: req.Deadline})
		if httputil.ServiceError(w, err, "answer", "tasks") {
			return
		}
		httputil.Data(w, map[string]any{"answered": n})
	}
}

// HandleAnswerCount — GET /api/vendor-work/tasks/answer-count: how many of
// the vendor's tasks wait for its answer. For its admins and project
// managers.
func (h *Handler) HandleAnswerCount(w http.ResponseWriter, r *http.Request) {
	n, err := h.AnswerCount(r.Context())
	if httputil.ServiceError(w, err, "count", "vendor tasks") {
		return
	}
	httputil.Data(w, map[string]int32{"count": n})
}

// AnswerCount is how many of the vendor's tasks wait for its answer.
func (s *Service) AnswerCount(ctx context.Context) (int32, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return 0, err
	}
	return s.queries.CountVendorUnansweredTasks(ctx, db.CountVendorUnansweredTasksParams{VendorTenantID: &sc.vendorID, ClientTenantID: sc.clientID})
}
