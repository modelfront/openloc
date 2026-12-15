package vendorwork

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"openloc/internal/assignlimit"
	"openloc/internal/assignrank"
	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/notification"
	"openloc/internal/workflow"
)

var (
	errTaskNotFound = fmt.Errorf("vendor task: %w", pgx.ErrNoRows)
	errTaskDone     = httputil.NewClientError("a completed task keeps who did it")
	errNotCandidate = httputil.NewClientError("user_id must be an enabled member of this organization")
	errTaskIDs      = httputil.NewClientError("task_ids must name 1 to 200 tasks")
)

// HandleListCandidates — GET /api/vendor-work/candidates?task_ids=1,2: the
// vendor's enabled members, each with whether they may take every one of the
// tasks and why not.
func (h *Handler) HandleListCandidates(w http.ResponseWriter, r *http.Request) {
	ids, ok := parseIDList(r.URL.Query().Get("task_ids"))
	if !ok {
		httputil.BadRequest(w, "task_ids must name 1 to 200 tasks")
		return
	}
	rows, err := h.Candidates(r.Context(), ids)
	if httputil.ServiceError(w, err, "list", "task") {
		return
	}
	httputil.Data(w, rows)
}

// Candidate is a vendor member the assign picker offers: whether they may
// take every task (Qualified, else the Reasons), whether they have every
// task's pair (an exempt manager may lack it: "other pair"), and how well
// they fit the tasks.
type Candidate struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Email      string `json:"email"`
	Role       string `json:"role"`
	CoversPair bool   `json:"covers_pair"`
	assignlimit.Verdict
	assignrank.Ranked
}

// Candidates is the vendor's enabled members with their verdict on every one
// of the vendor's tasks taskIDs (1 to 200), best match first; pgx.ErrNoRows
// when a task is not the vendor's.
func (s *Service) Candidates(ctx context.Context, taskIDs []int64) ([]Candidate, error) {
	ids, ok := httputil.DistinctIDs(taskIDs, maxIDList)
	if !ok {
		return nil, errTaskIDs
	}
	sc, err := s.scope(ctx)
	if err != nil {
		return nil, err
	}
	tasks, err := s.queries.ListVendorTasksByIDs(ctx, db.ListVendorTasksByIDsParams{Ids: ids, VendorTenantID: &sc.vendorID, ClientTenantID: sc.clientID})
	if err != nil {
		return nil, fmt.Errorf("list vendor tasks: %w", err)
	}
	if len(tasks) != len(ids) {
		return nil, errTaskNotFound
	}
	return candidatesFor(ctx, s.queries, sc, tasks)
}

// candidatesFor is the vendor's enabled members with their verdict on every
// one of tasks, by assignlimit's rule: the vendor org's limits and their own.
func candidatesFor(ctx context.Context, q db.Querier, sc scope, tasks []db.ListVendorTasksByIDsRow) ([]Candidate, error) {
	rows, err := q.ListVendorAssignCandidates(ctx, sc.vendorID)
	if err != nil {
		return nil, fmt.Errorf("list vendor members: %w", err)
	}
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	taskIDs := make([]int64, len(tasks))
	for i, t := range tasks {
		taskIDs[i] = t.ID
	}
	limitTasks, err := assignlimit.LoadTasks(ctx, q, sc.clientID, taskIDs)
	if err != nil {
		return nil, err
	}
	pairs, err := assignlimit.PairsOf(ctx, q, sc.vendorID, ids)
	if err != nil {
		return nil, err
	}
	limits, err := assignlimit.LoadLimits(ctx, q, sc.vendorID, ids, sc.clientID, []int64{sc.vendorID})
	if err != nil {
		return nil, err
	}
	// Only the jobs they work on for the vendor: a vendor sees no other load.
	activeJobs, err := assignrank.ActiveJobs(ctx, q, sc.clientID, &sc.vendorID, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Candidate, len(rows))
	for i, r := range rows {
		role := auth.NormalizeRole(r.Role)
		subj := assignlimit.NewPerson(r.Name, role, pairs[r.ID], limits.User(r.ID), limits.Vendor(sc.vendorID))
		out[i] = Candidate{ID: r.ID, Name: r.Name, Email: r.Email, Role: role, CoversPair: subj.CoversAll(limitTasks),
			Verdict: assignlimit.Judge(subj, limitTasks), Ranked: assignrank.Rank(subj, role, limitTasks, activeJobs[r.ID])}
	}
	assignrank.Sort(assignrank.BestMatch, out, func(c Candidate) assignrank.Entry { return c.Entry(c.Name, c.Qualified) })
	return out, nil
}

// HandleAssign — POST /api/vendor-work/tasks/assign with
// {"task_ids": [...], "user_id": n} or {"user_id": null}: gives up to 200 of
// the vendor's tasks to a member, or back to the queue, in one write. An
// optional "due_date" (ISO 8601, or null to clear) sets the vendor's own due
// date in the same write; without it the dates stay. An optional "note" is
// the comment passed on with the tasks a later step sent back: all their
// member reads about why.
func (h *Handler) HandleAssign(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TaskIDs []int64      `json:"task_ids"`
		UserID  *int64       `json:"user_id"`
		DueDate dueDateField `json:"due_date"`
		Note    *string      `json:"note"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	due, ok := req.DueDate.parse()
	if !ok {
		httputil.BadRequest(w, "due_date must be an ISO 8601 date, or null to clear it")
		return
	}
	n, err := h.Assign(r.Context(), req.TaskIDs, req.UserID, due, req.Note)
	if httputil.ServiceError(w, err, "assign", "task") {
		return
	}
	httputil.Data(w, map[string]any{"assigned": n, "user_id": req.UserID})
}

// Assign gives the vendor's tasks taskIDs (1 to 200) to userID, or back to
// the queue when it is nil, with the vendor's due date when due says so, and
// reports how many. The check and the write share one transaction over the
// locked tasks: every task must be an open task of the vendor, with no
// deadline proposal pending, the member a candidate for all of them and the
// due date no later than their client deadlines, or nothing changes. Giving
// a member a task that waits for the vendor's answer accepts it, on the
// client's History too. The member is told once per project.
//
// note, when given with a member, is the comment passed on with the tasks a
// later step sent back (blank clears it): what their member reads instead of
// the reason the vendor's managers were given. Tasks that were not sent back
// take none.
func (s *Service) Assign(ctx context.Context, taskIDs []int64, userID *int64, due DueDate, note *string) (int, error) {
	ids, ok := httputil.DistinctIDs(taskIDs, maxIDList)
	if !ok {
		return 0, errTaskIDs
	}
	var passedOn *string
	if note != nil && userID != nil {
		n, err := workflow.CleanNote("comment", *note)
		if err != nil {
			return 0, err
		}
		note = &n
		if n != "" {
			passedOn = &n
		}
	}
	sc, err := s.scope(ctx)
	if err != nil {
		return 0, err
	}
	var tasks []db.ListVendorTasksByIDsRow
	err = database.InTx(ctx, s.pool, func(_ pgx.Tx, q db.Querier) error {
		if err := q.LockVendorTasks(ctx, db.LockVendorTasksParams{Ids: ids, VendorTenantID: &sc.vendorID}); err != nil {
			return err
		}
		var err error
		if tasks, err = assignable(ctx, q, sc, ids, userID); err != nil {
			return err
		}
		if err := writeDueDate(ctx, q, sc, tasks, due); err != nil {
			return err
		}
		if _, err = q.AssignVendorTasks(ctx, db.AssignVendorTasksParams{AssignedTo: userID, Ids: ids, VendorTenantID: &sc.vendorID}); err != nil {
			return err
		}
		if userID == nil {
			return nil
		}
		if note != nil {
			if _, err := q.SetVendorReturnNotes(ctx, db.SetVendorReturnNotesParams{Note: passedOn, Ids: ids, VendorTenantID: &sc.vendorID}); err != nil {
				return fmt.Errorf("pass on the comment: %w", err)
			}
		}
		for _, t := range tasks {
			if t.VendorAnswer != "waiting" {
				continue
			}
			if err := emitAnswer(ctx, q, sc, AnswerInput{Answer: AnswerAccept},
				answeredTask{t.ProjectID, t.JobID, t.FileID, t.FileName, t.TargetLanguage, t.StepName}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if userID != nil {
		s.notifyAssign(ctx, sc, tasks, *userID, passedOn)
	}
	return len(ids), nil
}

// assignable loads the tasks and checks the assignment rules.
func assignable(ctx context.Context, q db.Querier, sc scope, ids []int64, userID *int64) ([]db.ListVendorTasksByIDsRow, error) {
	tasks, err := openVendorTasks(ctx, q, sc, ids, errTaskDone)
	if err != nil {
		return nil, err
	}
	for _, t := range tasks {
		if t.VendorAnswer == "proposed" {
			return nil, errProposed
		}
	}
	if userID == nil {
		return tasks, nil
	}
	rows, err := q.ListVendorAssignCandidates(ctx, sc.vendorID)
	if err != nil {
		return nil, fmt.Errorf("list vendor members: %w", err)
	}
	if !slices.ContainsFunc(rows, func(c db.ListVendorAssignCandidatesRow) bool { return c.ID == *userID }) {
		return nil, errNotCandidate
	}
	// Only the tasks that change hands: limits apply to new assignments.
	var newIDs []int64
	for _, t := range tasks {
		if t.AssignedTo == nil || *t.AssignedTo != *userID {
			newIDs = append(newIDs, t.ID)
		}
	}
	if err := assignlimit.Enforce(ctx, q, sc.clientID, assignlimit.Target{UserID: *userID, VendorID: sc.vendorID}, newIDs); err != nil {
		return nil, err
	}
	return tasks, nil
}

// notifyAssign tells the member about the tasks that are newly theirs, in
// the vendor's bell: for a single task in a project, an assignment (or a
// heads-up when its step waits for an earlier one), and for several the
// count of tasks received. Nobody is told about tasks they took themself.
func (s *Service) notifyAssign(ctx context.Context, sc scope, tasks []db.ListVendorTasksByIDsRow, userID int64, passedOn *string) {
	actor := auth.UserIDFromContext(ctx)
	if s.notify == nil || actor == userID {
		return
	}
	byProject := map[int64][]db.ListVendorTasksByIDsRow{}
	var singles []int64
	for _, t := range tasks {
		if t.AssignedTo == nil || *t.AssignedTo != userID {
			byProject[t.ProjectID] = append(byProject[t.ProjectID], t)
		}
	}
	for _, got := range byProject {
		if len(got) == 1 {
			singles = append(singles, got[0].ID)
		}
	}
	for projectID, got := range byProject {
		if len(got) > 1 {
			s.notify(ctx, notification.Event{
				Type: notification.EventVendorTaskReceived, TenantID: sc.vendorID, RecipientID: userID, ActorID: actor,
				ProjectID: projectID, ProjectName: got[0].ProjectName, ClientOrgName: sc.clientName, TaskCount: len(got),
			})
		}
	}
	if len(singles) == 0 {
		return
	}
	var actorName string
	if u, err := s.queries.GetUser(ctx, actor); err == nil {
		actorName = u.Name
	} else {
		logging.Warn(ctx, err, "assigner name not found for the notice", "vendor-dispatch-notice-lookup-failed")
	}
	rows, err := s.queries.ListTaskNotices(ctx, singles)
	if err != nil {
		logging.Warn(ctx, err, "task names not found for the notice", "vendor-dispatch-notice-lookup-failed")
		return
	}
	returned := map[int64]bool{}
	for _, t := range tasks {
		returned[t.ID] = t.Returned
	}
	for _, t := range rows {
		if e, ok := notification.TaskAssigned(t, sc.vendorID, userID, actor, actorName); ok {
			// A task that was sent back comes with the manager's comment.
			if passedOn != nil && returned[t.ID] {
				e.Comment = *passedOn
			}
			s.notify(ctx, e)
		}
	}
}
