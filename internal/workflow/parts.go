package workflow

// parts.go — a task (one workflow step of a job) split into parts, so several
// linguists work on one file at once. A part is a range of the job's segment
// positions: it starts at its start_position and ends where the next part
// starts. A split task has no assignee of its own; each part has one. A task
// with a vendor is not split: the vendor shares its work out itself.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/assignlimit"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/projectevents"
	"openloc/internal/stepdef"
)

// Part is one part of a split task, with its progress.
type Part struct {
	ID            int64 `json:"id"`
	StartPosition int32 `json:"start_position"`
	// EndPosition is where the next part starts; nil for the last part,
	// which runs to the end of the file.
	EndPosition   *int32     `json:"end_position"`
	AssignedTo    *int64     `json:"assigned_to"`
	AssigneeName  *string    `json:"assignee_name"`
	AssigneeEmail *string    `json:"assignee_email"`
	Deadline      *time.Time `json:"deadline"`
	Status        string     `json:"status"`
	CompletedAt   *time.Time `json:"completed_at"`
	Segments      int32      `json:"segments"`
	Words         int32      `json:"words"`
	Confirmed     int32      `json:"confirmed"`
}

// PartInput is one part a manager sends: an existing part (ID set) or a new
// one. Deadline is ISO 8601, or empty for none.
type PartInput struct {
	ID            *int64  `json:"id"`
	StartPosition int32   `json:"start_position"`
	AssignedTo    *int64  `json:"assigned_to"`
	Deadline      *string `json:"deadline"`
}

// PartsLayout is what the split dialog measures a split on: the words of
// each segment position of the job. The dialog cuts the parts itself.
type PartsLayout struct {
	Positions []PositionWords `json:"positions"`
}

// ErrTaskIsSplit refuses to give a shared task (split into parts, or in a
// filtered view) to one person or vendor.
var ErrTaskIsSplit = httputil.NewClientError("This task is shared between linguists: split into parts or in a view. Pick its linguists there.")

var (
	errSplitVendorTask = httputil.NewClientError("A task given to a vendor cannot be split into parts.")
	errPartCompleted   = httputil.NewConflictError("A completed part keeps its segments and its linguist. Reopen it first.")
	errUnknownPart     = httputil.NewClientError("A part does not belong to this task.")
)

// taskOfJob returns the job and its task after checking both are the
// tenant's and the task is the job's.
func (s *Service) taskOfJob(ctx context.Context, tenantID, jobID, taskID int64) (db.Job, db.GetCurrentStepForJobRow, error) {
	job, err := s.tenantJob(ctx, tenantID, jobID)
	if err != nil {
		return db.Job{}, db.GetCurrentStepForJobRow{}, err
	}
	task, err := s.queries.GetCurrentStepForJob(ctx, taskID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && task.JobID != jobID) {
		return db.Job{}, db.GetCurrentStepForJobRow{}, pgx.ErrNoRows
	}
	if err != nil {
		return db.Job{}, db.GetCurrentStepForJobRow{}, fmt.Errorf("get task: %w", err)
	}
	return job, task, nil
}

// ListParts returns the parts of a task in file order; none when the task is
// not split. withProgress adds each part's rows, words and confirmed rows,
// which sums every segment of the file: only a caller that shows them asks.
func (s *Service) ListParts(ctx context.Context, tenantID, jobID, taskID int64, withProgress bool) ([]Part, error) {
	job, _, err := s.taskOfJob(ctx, tenantID, jobID, taskID)
	if err != nil {
		return nil, err
	}
	rows, err := s.queries.ListTaskParts(ctx, taskID)
	if err != nil {
		return nil, fmt.Errorf("list parts: %w", err)
	}
	parts := make([]Part, 0, len(rows))
	if len(rows) == 0 {
		return parts, nil
	}
	byID := map[int64]db.ListTaskPartProgressRow{}
	if withProgress {
		progress, err := s.queries.ListTaskPartProgress(ctx, db.ListTaskPartProgressParams{
			TaskID: taskID, FileID: job.FileID, TargetLanguage: job.TargetLanguage,
		})
		if err != nil {
			return nil, fmt.Errorf("part progress: %w", err)
		}
		for _, p := range progress {
			byID[p.PartID] = p
		}
	}
	staff := auth.IsClientStaff(ctx)
	for i, r := range rows {
		p := Part{
			ID: r.ID, StartPosition: r.StartPosition, AssignedTo: r.AssignedTo,
			AssigneeName: r.AssigneeName, AssigneeEmail: r.AssigneeEmail,
			Deadline: timeOrNil(r.Deadline), Status: r.Status, CompletedAt: timeOrNil(r.CompletedAt),
			Segments: byID[r.ID].Segments, Words: byID[r.ID].Words, Confirmed: byID[r.ID].Confirmed,
		}
		if i+1 < len(rows) {
			end := rows[i+1].StartPosition
			p.EndPosition = &end
		}
		// A portal customer sees the client's people by name only.
		if !staff {
			p.AssigneeEmail = nil
		}
		parts = append(parts, p)
	}
	return parts, nil
}

// PartsLayout returns the words of each segment position of the job.
func (s *Service) PartsLayout(ctx context.Context, tenantID, jobID, taskID int64) (PartsLayout, error) {
	job, _, err := s.taskOfJob(ctx, tenantID, jobID, taskID)
	if err != nil {
		return PartsLayout{}, err
	}
	positions, err := s.positionWords(ctx, s.queries, job)
	if err != nil {
		return PartsLayout{}, err
	}
	return PartsLayout{Positions: positions}, nil
}

func (s *Service) positionWords(ctx context.Context, q db.Querier, job db.Job) ([]PositionWords, error) {
	rows, err := q.ListJobPositionWords(ctx, db.ListJobPositionWordsParams{FileID: job.FileID, TargetLanguage: job.TargetLanguage})
	if err != nil {
		return nil, fmt.Errorf("position words: %w", err)
	}
	out := make([]PositionWords, len(rows))
	for i, r := range rows {
		out[i] = PositionWords{Position: r.Position, Words: r.Words}
	}
	return out, nil
}

// partWrite is one part as SetParts will store it.
type partWrite struct {
	id       *int64
	start    int32
	assignee *int64
	deadline pgtype.Timestamptz
}

// SetParts replaces the parts of a task with in, in file order; an empty in
// takes the split away, and the task waits for an assignee. Existing parts
// keep their id, so their completion stays. A completed part must keep its
// segments and its assignee. The people who get a part they did not hold
// are told.
func (s *Service) SetParts(ctx context.Context, tenantID, jobID, taskID int64, in []PartInput) error {
	job, task, err := s.taskOfJob(ctx, tenantID, jobID, taskID)
	if err != nil {
		return err
	}
	if stepdef.IsAutomated(task.StepType) {
		return httputil.NewClientError("An automated step runs by itself and cannot be split.")
	}
	writes, err := s.partWrites(ctx, tenantID, in)
	if err != nil {
		return err
	}
	var told []int64
	err = s.tx.InTx(ctx, func(q db.Querier) error {
		locked, err := q.LockTaskForParts(ctx, taskID)
		if err != nil {
			return fmt.Errorf("lock task: %w", err)
		}
		switch {
		case locked.Status == "completed":
			return errStepDone
		case locked.VendorTenantID != nil:
			return errSplitVendorTask
		}
		inView, err := q.IsTaskInView(ctx, taskID)
		if err != nil {
			return fmt.Errorf("check view: %w", err)
		}
		if inView {
			return errViewSplitInitial
		}
		old, err := q.ListTaskParts(ctx, taskID)
		if err != nil {
			return fmt.Errorf("list parts: %w", err)
		}
		if len(writes) > 0 {
			positions, err := s.positionWords(ctx, q, job)
			if err != nil {
				return err
			}
			if err := CheckStarts(positions, startsOf(writes)); err != nil {
				return err
			}
		}
		if err := checkCompletedParts(old, writes); err != nil {
			return err
		}
		told = newHolders(old, writes)
		// A new holder takes the task like any assignee: their language
		// pairs and workload limits apply.
		for _, u := range told {
			if err := assignlimit.Enforce(ctx, q, tenantID, assignlimit.Target{UserID: u}, []int64{taskID}); err != nil {
				return err
			}
		}
		return writeParts(ctx, q, taskID, locked.AssignedTo != nil, writes)
	})
	if err != nil {
		return err
	}
	s.emitStepEvent(ctx, tenantID, projectevents.TypeStepSplit, jobID, map[string]any{
		"step": task.StepName, "parts": len(writes),
	})
	for _, u := range told {
		s.NotifyAssigned(ctx, tenantID, u, []int64{taskID})
	}
	return nil
}

// partWrites checks what a manager sent: the deadlines parse and every
// assignee may hold a task of the org. Starts are checked against the job in
// the transaction.
func (s *Service) partWrites(ctx context.Context, tenantID int64, in []PartInput) ([]partWrite, error) {
	if len(in) > MaxTaskParts {
		return nil, httputil.NewClientError(fmt.Sprintf("a split task has %d to %d parts", MinTaskParts, MaxTaskParts))
	}
	checked := map[int64]bool{}
	out := make([]partWrite, len(in))
	for i, p := range in {
		d, ok := httputil.ParseDeadline(p.Deadline)
		if !ok {
			return nil, httputil.NewClientError("invalid deadline format (use ISO 8601)")
		}
		if p.AssignedTo != nil && !checked[*p.AssignedTo] {
			if _, err := CheckAssignee(ctx, s.queries, tenantID, *p.AssignedTo); err != nil {
				return nil, err
			}
			checked[*p.AssignedTo] = true
		}
		out[i] = partWrite{id: p.ID, start: p.StartPosition, assignee: p.AssignedTo, deadline: d}
	}
	return out, nil
}

func startsOf(ws []partWrite) []int32 {
	out := make([]int32, len(ws))
	for i, w := range ws {
		out[i] = w.start
	}
	return out
}

// partRange is a part's positions: [start, end), end -1 for the last part.
type partRange struct{ start, end int32 }

// checkCompletedParts refuses a write that would change a completed part:
// drop it, move its start or end, or give it to someone else. Taking the
// whole split away is allowed. Every id sent must be one of the task's parts.
func checkCompletedParts(old []db.ListTaskPartsRow, ws []partWrite) error {
	oldRange := map[int64]partRange{}
	oldRow := map[int64]db.ListTaskPartsRow{}
	for i, r := range old {
		end := int32(-1)
		if i+1 < len(old) {
			end = old[i+1].StartPosition
		}
		oldRange[r.ID] = partRange{r.StartPosition, end}
		oldRow[r.ID] = r
	}
	newRange := map[int64]partRange{}
	newAssignee := map[int64]*int64{}
	for i, w := range ws {
		if w.id == nil {
			continue
		}
		if _, ok := oldRow[*w.id]; !ok {
			return errUnknownPart
		}
		end := int32(-1)
		if i+1 < len(ws) {
			end = ws[i+1].start
		}
		newRange[*w.id] = partRange{w.start, end}
		newAssignee[*w.id] = w.assignee
	}
	if len(ws) == 0 {
		return nil
	}
	for id, r := range oldRow {
		if r.Status != "completed" {
			continue
		}
		nr, kept := newRange[id]
		if !kept || nr != oldRange[id] || !sameUser(newAssignee[id], r.AssignedTo) {
			return errPartCompleted
		}
	}
	return nil
}

func sameUser(a, b *int64) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// newHolders is who holds a part after the write and held none before.
func newHolders(old []db.ListTaskPartsRow, ws []partWrite) []int64 {
	had := map[int64]bool{}
	for _, r := range old {
		if r.AssignedTo != nil {
			had[*r.AssignedTo] = true
		}
	}
	seen := map[int64]bool{}
	var out []int64
	for _, w := range ws {
		if w.assignee != nil && !had[*w.assignee] && !seen[*w.assignee] {
			seen[*w.assignee] = true
			out = append(out, *w.assignee)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// writeParts stores ws as the task's parts: parts left out are deleted,
// existing ones updated, new ones inserted. A task that gets parts loses its
// own assignee.
func writeParts(ctx context.Context, q db.Querier, taskID int64, hadAssignee bool, ws []partWrite) error {
	keep := []int64{}
	for _, w := range ws {
		if w.id != nil {
			keep = append(keep, *w.id)
		}
	}
	if err := q.DeleteTaskPartsExcept(ctx, db.DeleteTaskPartsExceptParams{TaskID: taskID, KeepIds: keep}); err != nil {
		return fmt.Errorf("delete parts: %w", err)
	}
	for _, w := range ws {
		if w.id != nil {
			if err := q.UpdateTaskPart(ctx, db.UpdateTaskPartParams{
				ID: *w.id, TaskID: taskID, StartPosition: w.start, AssignedTo: w.assignee, Deadline: w.deadline,
			}); err != nil {
				return fmt.Errorf("update part: %w", err)
			}
			continue
		}
		if err := q.InsertTaskPart(ctx, db.InsertTaskPartParams{
			TaskID: taskID, StartPosition: w.start, AssignedTo: w.assignee, Deadline: w.deadline,
		}); err != nil {
			return fmt.Errorf("insert part: %w", err)
		}
	}
	if len(ws) > 0 && hadAssignee {
		if err := q.ClearTaskAssignee(ctx, taskID); err != nil {
			return fmt.Errorf("clear task assignee: %w", err)
		}
	}
	return nil
}

func timeOrNil(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}
