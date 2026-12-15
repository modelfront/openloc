package workflow

// view_read.go — reading filtered views: one view with its joined tasks and
// created tasks, or every view of a project.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
)

// View is a filtered view: the tasks it joins and the tasks it created.
type View struct {
	ID             int64  `json:"id"`
	ProjectID      int64  `json:"project_id"`
	TargetLanguage string `json:"target_language"`
	WorkflowStepID int64  `json:"workflow_step_id"`
	StepName       string `json:"step_name"`
	// State is creating (the segments are being matched in the background),
	// ready, failed, or cancelling (the segments are being put back in the
	// background, then the view goes). FailureReason says why a creation
	// failed.
	State         string  `json:"state"`
	FailureReason *string `json:"failure_reason"`
	// DoneAt is when the view's files began to move on, every task it
	// created completed; a done view is never cancelled.
	DoneAt    *time.Time   `json:"done_at"`
	CreatedAt time.Time    `json:"created_at"`
	Members   []ViewMember `json:"members"`
	Tasks     []ViewTask   `json:"tasks"`
}

// ViewMember is a task the view joins (an initial task) with its job and
// file.
type ViewMember struct {
	TaskID   int64  `json:"task_id"`
	JobID    int64  `json:"job_id"`
	FileID   int64  `json:"file_id"`
	FileName string `json:"file_name"`
	Status   string `json:"status"`
}

// ViewTask is a task the view created. Segments, Words and Confirmed are
// sent only when progress is asked for, and on create. Segments and words
// are stored at creation; Confirmed reads the task's rows.
type ViewTask struct {
	ID            int64      `json:"id"`
	Order         int32      `json:"order"`
	Kind          string     `json:"kind"`
	MinMatch      *int16     `json:"min_match"`
	MaxMatch      *int16     `json:"max_match"`
	AssignedTo    *int64     `json:"assigned_to"`
	AssigneeName  *string    `json:"assignee_name"`
	AssigneeEmail *string    `json:"assignee_email"`
	Deadline      *time.Time `json:"deadline"`
	Status        string     `json:"status"`
	CompletedAt   *time.Time `json:"completed_at"`
	Segments      *int32     `json:"segments,omitempty"`
	Words         *int32     `json:"words,omitempty"`
	Confirmed     *int32     `json:"confirmed,omitempty"`

	storedSegments, storedWords int32
}

// ViewRead picks what GetView adds: each created task's segments, words and
// confirmed segments.
type ViewRead struct {
	Progress bool
}

// GetView returns one view of the tenant. A manager reads any; anyone else
// must hold a created task of it or a task on one of its jobs; otherwise,
// as for another org's view, it is not found.
func (s *Service) GetView(ctx context.Context, tenantID, viewID int64, actor Actor, read ViewRead) (View, error) {
	head, err := s.viewOfTenant(ctx, tenantID, viewID)
	if err != nil {
		return View{}, err
	}
	if !auth.IsManagerRole(actor.Role) {
		ok, err := s.queries.UserMayReadTaskView(ctx, db.UserMayReadTaskViewParams{ViewID: viewID, UserID: &actor.UserID})
		if err != nil {
			return View{}, fmt.Errorf("check view access: %w", err)
		}
		if !ok || actor.Role == auth.RoleCustomer {
			return View{}, pgx.ErrNoRows
		}
	}
	return readView(ctx, s.queries, head, read)
}

// readView is one view with what read asks for, on q (the caller's
// transaction, for a view just written).
func readView(ctx context.Context, q db.Querier, head db.GetTaskViewRow, read ViewRead) (View, error) {
	views, err := assembleViews(ctx, q, []db.ListProjectTaskViewsRow{db.ListProjectTaskViewsRow(head)})
	if err != nil {
		return View{}, err
	}
	if read.Progress {
		if err := addViewsProgress(ctx, q, views); err != nil {
			return View{}, err
		}
	}
	return views[0], nil
}

// ListViews returns every view of a project of the tenant, newest first;
// read.Progress adds each created task's counts, in one more read for all
// the views. Manager-only, gated at the route.
func (s *Service) ListViews(ctx context.Context, tenantID, projectID int64, read ViewRead) ([]View, error) {
	if _, err := s.queries.GetProject(ctx, db.GetProjectParams{ID: projectID, TenantID: tenantID}); err != nil {
		return nil, err
	}
	heads, err := s.queries.ListProjectTaskViews(ctx, db.ListProjectTaskViewsParams{ProjectID: projectID, TenantID: tenantID})
	if err != nil {
		return nil, fmt.Errorf("list views: %w", err)
	}
	views, err := assembleViews(ctx, s.queries, heads)
	if err != nil || !read.Progress {
		return views, err
	}
	if err := addViewsProgress(ctx, s.queries, views); err != nil {
		return nil, err
	}
	return views, nil
}

// assembleViews adds the joined and created tasks to each view, two reads
// for all of them.
func assembleViews(ctx context.Context, q db.Querier, heads []db.ListProjectTaskViewsRow) ([]View, error) {
	out := make([]View, len(heads))
	if len(heads) == 0 {
		return out, nil
	}
	ids := make([]int64, len(heads))
	at := map[int64]int{}
	for i, h := range heads {
		ids[i] = h.ID
		at[h.ID] = i
		out[i] = View{
			ID: h.ID, ProjectID: h.ProjectID, TargetLanguage: h.TargetLanguage, WorkflowStepID: h.WorkflowStepID,
			StepName: h.StepName, State: h.State, FailureReason: h.FailureReason, DoneAt: utcOrNil(h.DoneAt),
			CreatedAt: h.CreatedAt.Time.UTC(), Members: []ViewMember{}, Tasks: []ViewTask{},
		}
	}
	members, err := q.ListTaskViewMembers(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list view members: %w", err)
	}
	for _, m := range members {
		v := &out[at[m.TaskViewID]]
		v.Members = append(v.Members, ViewMember{TaskID: m.TaskID, JobID: m.JobID, FileID: m.FileID, FileName: m.FileName, Status: m.Status})
	}
	tasks, err := q.ListTaskViewTasks(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list created tasks: %w", err)
	}
	staff := auth.IsClientStaff(ctx)
	for _, t := range tasks {
		vt := ViewTask{
			ID: t.ID, Order: t.TaskOrder, Kind: t.Kind, MinMatch: t.MinMatch, MaxMatch: t.MaxMatch,
			AssignedTo: t.AssignedTo, AssigneeName: t.AssigneeName, AssigneeEmail: t.AssigneeEmail,
			Deadline: utcOrNil(t.Deadline), Status: t.Status, CompletedAt: utcOrNil(t.CompletedAt),
			storedSegments: t.Segments, storedWords: t.Words,
		}
		if !staff {
			vt.AssigneeEmail = nil
		}
		v := &out[at[t.TaskViewID]]
		v.Tasks = append(v.Tasks, vt)
	}
	return out, nil
}

// addViewsProgress puts on each created task of the views its stored
// segments and words and its confirmed segments, in one read.
func addViewsProgress(ctx context.Context, q db.Querier, views []View) error {
	if len(views) == 0 {
		return nil
	}
	ids := make([]int64, len(views))
	for i, v := range views {
		ids[i] = v.ID
	}
	rows, err := q.ListTaskViewConfirmed(ctx, ids)
	if err != nil {
		return fmt.Errorf("view progress: %w", err)
	}
	confirmed := map[int64]int32{}
	for _, r := range rows {
		confirmed[r.ViewTaskID] = r.Confirmed
	}
	for i := range views {
		for j := range views[i].Tasks {
			t := &views[i].Tasks[j]
			c := confirmed[t.ID]
			t.Segments, t.Words, t.Confirmed = &t.storedSegments, &t.storedWords, &c
		}
	}
	return nil
}

// viewOfTenant resolves a view of the tenant, not found otherwise.
func (s *Service) viewOfTenant(ctx context.Context, tenantID, viewID int64) (db.GetTaskViewRow, error) {
	v, err := s.queries.GetTaskView(ctx, db.GetTaskViewParams{ID: viewID, TenantID: tenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return v, pgx.ErrNoRows
	}
	if err != nil {
		return v, fmt.Errorf("get view: %w", err)
	}
	return v, nil
}

// utcOrNil is a nullable time in UTC, as the customer API sends every time.
func utcOrNil(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time.UTC()
	return &v
}
