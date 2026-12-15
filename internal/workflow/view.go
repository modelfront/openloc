package workflow

// view.go — a filtered view: a manager joins several tasks (one workflow step
// of several jobs of one project and target language) into one pool of
// segments and shares the pool out as new tasks by filter: repetitions, a TM
// match range, and the rest. The joined tasks ("initial tasks") have no
// assignee of their own while in the view; each created task has one. A
// segment matching several filters is in the first created task listed. The
// rest task exists only when some segment is left over. Membership is fixed
// when the view is created; only a created task's linguist and due date
// change after that.

import (
	"context"
	"fmt"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/assignlimit"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/projectevents"
	"openloc/internal/stepdef"
)

// MaxViewTasks bounds how many tasks one filtered view joins: the
// multi-file editor opens at most editor.MaxScopeJobs files.
const MaxViewTasks = 500

// MaxViewFilters bounds how many filtered tasks one view creates.
const MaxViewFilters = 20

// The kinds of a created task.
const (
	ViewKindRepetitions = "repetitions"
	ViewKindTMMatch     = "tm_match"
	ViewKindRest        = "rest"
)

// ViewFilter picks the segments of one created task: every occurrence of a
// source text repeated in the pool (repetitions), or the segments whose TM
// match percent is from MinMatch to MaxMatch (tm_match).
type ViewFilter struct {
	Kind     string `json:"kind"`
	MinMatch *int16 `json:"min_match"`
	MaxMatch *int16 `json:"max_match"`
}

// ViewTaskInput is one created task a manager asks for: its filter, its
// linguist and its due date (ISO 8601, or empty for none).
type ViewTaskInput struct {
	Kind       string  `json:"kind"`
	MinMatch   *int16  `json:"min_match,omitempty"`
	MaxMatch   *int16  `json:"max_match,omitempty"`
	AssignedTo *int64  `json:"assigned_to,omitempty"`
	Deadline   *string `json:"deadline,omitempty"`
}

// ViewHolderInput is the linguist and due date of one created task.
type ViewHolderInput struct {
	AssignedTo *int64  `json:"assigned_to,omitempty"`
	Deadline   *string `json:"deadline,omitempty"`
}

// CreateViewInput is a new filtered view: the tasks it joins, the filtered
// tasks in order, and who takes the rest (used only when segments are left).
type CreateViewInput struct {
	TaskIDs []int64         `json:"task_ids"`
	Tasks   []ViewTaskInput `json:"tasks"`
	Rest    ViewHolderInput `json:"rest"`
}

// PreviewViewInput is what the dialog measures: the tasks and the filters.
type PreviewViewInput struct {
	TaskIDs []int64      `json:"task_ids"`
	Filters []ViewFilter `json:"filters"`
}

// ViewCount is the segments and words of one created task.
type ViewCount struct {
	Segments int32 `json:"segments"`
	Words    int32 `json:"words"`
}

// ViewMatchCount is the segments and words of the selected tasks at one TM
// match percent (nil: no match).
type ViewMatchCount struct {
	Match    *int16 `json:"match"`
	Segments int32  `json:"segments"`
	Words    int32  `json:"words"`
}

// ViewPreview is what each filter would take, in order, and what is left
// for the rest task (zero segments: no rest task is created).
type ViewPreview struct {
	Tasks []ViewCount `json:"tasks"`
	Rest  ViewCount   `json:"rest"`
}

// ViewMatchSpread measures the selected tasks whatever the filters take:
// their repeated segments, and the others at each TM match percent, highest
// first, no match last. It depends on the tasks only, so the dialog reads it
// once per selection.
type ViewMatchSpread struct {
	Repetitions ViewCount        `json:"repetitions"`
	Matches     []ViewMatchCount `json:"matches"`
}

var (
	errViewTaskCount    = httputil.NewClientError(fmt.Sprintf("Select 1 to %d tasks for a view.", MaxViewTasks))
	errViewFilterCount  = httputil.NewClientError(fmt.Sprintf("A view creates 1 to %d filtered tasks.", MaxViewFilters))
	errViewProject      = httputil.NewClientError("The tasks of a view must be in this project.")
	errViewLanguage     = httputil.NewClientError("The tasks of a view must share one target language.")
	errViewStep         = httputil.NewClientError("The tasks of a view must be the same workflow step.")
	errViewAutomated    = httputil.NewClientError("An automated step runs by itself and cannot join a view.")
	errViewVendor       = httputil.NewClientError("A task given to a vendor cannot join a view.")
	errViewSplit        = httputil.NewClientError("A task split into parts cannot join a view. Remove the split first.")
	errViewAlready      = httputil.NewClientError("A task is already in a view. Cancel that view first.")
	errViewInitialTask  = httputil.NewConflictError("This task is in a view. Complete the tasks the view created instead.")
	errViewSplitInitial = httputil.NewClientError("This task is in a view and cannot be split. Cancel the view first.")
)

// checkViewFilters refuses a filter that is not repetitions or a TM match
// range within 0 to 101 %.
func checkViewFilters(filters []ViewFilter) error {
	if len(filters) == 0 || len(filters) > MaxViewFilters {
		return errViewFilterCount
	}
	for i, f := range filters {
		switch f.Kind {
		case ViewKindRepetitions:
		case ViewKindTMMatch:
			if f.MinMatch == nil || f.MaxMatch == nil || *f.MinMatch < 0 || *f.MaxMatch > 101 || *f.MinMatch > *f.MaxMatch {
				return httputil.NewClientError(fmt.Sprintf("Task %d: a TM match range goes from 0 to 101 %%, the first number not above the second.", i+1))
			}
		default:
			return httputil.NewClientError(fmt.Sprintf("Task %d: the filter is repetitions or a TM match range.", i+1))
		}
	}
	return nil
}

// matchArgs turns filters into task_view_match's arrays. Repetitions carry
// no range; their min and max are unused zeros.
func matchArgs(filters []ViewFilter) (kinds []string, mins, maxs []int32) {
	for _, f := range filters {
		kinds = append(kinds, f.Kind)
		var lo, hi int32
		if f.Kind == ViewKindTMMatch {
			lo, hi = int32(*f.MinMatch), int32(*f.MaxMatch)
		}
		mins = append(mins, lo)
		maxs = append(maxs, hi)
	}
	return kinds, mins, maxs
}

// checkViewCandidates checks the tasks may join a view of the project: the
// tenant's, one project, target language and workflow step, open, human,
// with no vendor, not split and in no view. An unknown id (or one of another
// org) reads as not found. It locks nothing: CreateView locks the tasks
// first (LockViewTasks) and checks them again.
func checkViewCandidates(ctx context.Context, q db.Querier, tenantID, projectID int64, ids []int64) ([]db.ListViewCandidateTasksRow, error) {
	rows, err := q.ListViewCandidateTasks(ctx, db.ListViewCandidateTasksParams{TaskIds: ids, TenantID: tenantID})
	if err != nil {
		return nil, fmt.Errorf("read tasks: %w", err)
	}
	if len(rows) != len(ids) {
		return nil, pgx.ErrNoRows
	}
	for _, r := range rows {
		switch {
		case r.ProjectID != projectID:
			return nil, errViewProject
		case r.TargetLanguage != rows[0].TargetLanguage:
			return nil, errViewLanguage
		case r.WorkflowStepID != rows[0].WorkflowStepID:
			return nil, errViewStep
		case r.Status != "pending" && r.Status != "in_progress":
			return nil, errStepDone
		case stepdef.IsAutomated(r.StepType):
			return nil, errViewAutomated
		case r.VendorTenantID != nil:
			return nil, errViewVendor
		case r.Split:
			return nil, errViewSplit
		case r.InView:
			return nil, errViewAlready
		}
	}
	return rows, nil
}

// viewTaskIDs reads the selection: 1 to MaxViewTasks distinct ids.
func viewTaskIDs(ids []int64) ([]int64, error) {
	out, ok := httputil.DistinctIDs(ids, MaxViewTasks)
	if !ok {
		return nil, errViewTaskCount
	}
	return out, nil
}

// matchCounts measures the filters on the tasks, for the preview.
func matchCounts(ctx context.Context, q db.Querier, ids []int64, filters []ViewFilter) (ViewPreview, error) {
	kinds, mins, maxs := matchArgs(filters)
	rows, err := q.PreviewViewMatch(ctx, db.PreviewViewMatchParams{TaskIds: ids, Kinds: kinds, Mins: mins, Maxs: maxs})
	if err != nil {
		return ViewPreview{}, fmt.Errorf("measure filters: %w", err)
	}
	out := ViewPreview{Tasks: make([]ViewCount, len(filters))}
	for _, r := range rows {
		c := ViewCount{Segments: r.Segments, Words: r.Words}
		if r.FilterIndex < 0 {
			out.Rest = c
		} else if int(r.FilterIndex) < len(filters) {
			out.Tasks[r.FilterIndex] = c
		}
	}
	return out, nil
}

// PreviewView returns the segments and words each filter would take from the
// tasks, and what the rest task would hold. A plain read: it locks nothing,
// so editing the filters never holds up work on the tasks. Manager-only,
// gated at the route.
func (s *Service) PreviewView(ctx context.Context, tenantID, projectID int64, in PreviewViewInput) (ViewPreview, error) {
	ids, err := viewTaskIDs(in.TaskIDs)
	if err != nil {
		return ViewPreview{}, err
	}
	if err := checkViewFilters(in.Filters); err != nil {
		return ViewPreview{}, err
	}
	if _, err := checkViewCandidates(ctx, s.queries, tenantID, projectID, ids); err != nil {
		return ViewPreview{}, err
	}
	return matchCounts(ctx, s.queries, ids, in.Filters)
}

// ViewMatchSpreadInput is the selection the words bar measures.
type ViewMatchSpreadInput struct {
	TaskIDs []int64 `json:"task_ids"`
}

// MatchSpread measures the selected tasks for the dialog's words bar: their
// repeated segments and words, and the others at each TM match percent. A
// plain read, checked like the preview. Manager-only, gated at the route.
func (s *Service) MatchSpread(ctx context.Context, tenantID, projectID int64, in ViewMatchSpreadInput) (ViewMatchSpread, error) {
	ids, err := viewTaskIDs(in.TaskIDs)
	if err != nil {
		return ViewMatchSpread{}, err
	}
	if _, err := checkViewCandidates(ctx, s.queries, tenantID, projectID, ids); err != nil {
		return ViewMatchSpread{}, err
	}
	spread, err := s.queries.PreviewViewMatchSpread(ctx, ids)
	if err != nil {
		return ViewMatchSpread{}, fmt.Errorf("measure TM matches: %w", err)
	}
	var out ViewMatchSpread
	out.Matches = make([]ViewMatchCount, 0, len(spread))
	for _, r := range spread {
		if r.Repeated {
			out.Repetitions.Segments += r.Segments
			out.Repetitions.Words += r.Words
			continue
		}
		out.Matches = append(out.Matches, ViewMatchCount{Match: r.MatchPercent, Segments: r.Segments, Words: r.Words})
	}
	return out, nil
}

// viewHolder is one created task's linguist and due date, checked.
type viewHolder struct {
	assignee *int64
	deadline pgtype.Timestamptz
}

// checkHolder parses a due date and checks the linguist may hold a task of
// the org. checked remembers who passed, so a person named twice is read once.
func (s *Service) checkHolder(ctx context.Context, tenantID int64, in ViewHolderInput, checked map[int64]bool) (viewHolder, error) {
	d, ok := httputil.ParseDeadline(in.Deadline)
	if !ok {
		return viewHolder{}, httputil.NewClientError("invalid deadline format (use ISO 8601)")
	}
	if in.AssignedTo != nil && !checked[*in.AssignedTo] {
		if _, err := CheckAssignee(ctx, s.queries, tenantID, *in.AssignedTo); err != nil {
			return viewHolder{}, err
		}
		checked[*in.AssignedTo] = true
	}
	return viewHolder{assignee: in.AssignedTo, deadline: d}, nil
}

// CreateView joins the tasks in a filtered view and creates its tasks, in
// one transaction, with the view in the creating state: the joined tasks are
// shared at once, and the created tasks take no work yet. The matching of
// the segments runs in the background (BuildView), which refuses a filter
// that takes no segment, drops the rest task when nothing is left, sets the
// view ready and tells the linguists. Each linguist passes the checks of any
// assignee here. Returns the view as stored, read in the write's
// transaction. Manager-only, gated at the route.
func (s *Service) CreateView(ctx context.Context, tenantID, projectID int64, in CreateViewInput) (View, error) {
	ids, err := viewTaskIDs(in.TaskIDs)
	if err != nil {
		return View{}, err
	}
	filters := make([]ViewFilter, len(in.Tasks))
	holders := make([]viewHolder, len(in.Tasks))
	checked := map[int64]bool{}
	for i, t := range in.Tasks {
		filters[i] = ViewFilter{Kind: t.Kind, MinMatch: t.MinMatch, MaxMatch: t.MaxMatch}
	}
	if err := checkViewFilters(filters); err != nil {
		return View{}, err
	}
	for i, t := range in.Tasks {
		if holders[i], err = s.checkHolder(ctx, tenantID, ViewHolderInput{AssignedTo: t.AssignedTo, Deadline: t.Deadline}, checked); err != nil {
			return View{}, err
		}
	}
	rest, err := s.checkHolder(ctx, tenantID, in.Rest, checked)
	if err != nil {
		return View{}, err
	}
	var view View
	err = s.tx.InTx(ctx, func(q db.Querier) error {
		if err := q.LockViewTasks(ctx, db.LockViewTasksParams{TaskIds: ids, TenantID: tenantID}); err != nil {
			return fmt.Errorf("lock tasks: %w", err)
		}
		rows, err := checkViewCandidates(ctx, q, tenantID, projectID, ids)
		if err != nil {
			return err
		}
		var by *int64
		if c, ok := auth.ClaimsFromContext(ctx); ok && c != nil && c.UserID != 0 {
			by = &c.UserID
		}
		viewID, err := q.InsertTaskView(ctx, db.InsertTaskViewParams{
			TenantID: tenantID, ProjectID: projectID, TargetLanguage: rows[0].TargetLanguage,
			WorkflowStepID: rows[0].WorkflowStepID, CreatedBy: by,
		})
		if err != nil {
			return fmt.Errorf("insert view: %w", err)
		}
		if err := q.InsertTaskViewMembers(ctx, db.InsertTaskViewMembersParams{ViewID: viewID, TaskIds: ids}); err != nil {
			return fmt.Errorf("insert view tasks: %w", err)
		}
		if err := q.ClearViewMemberAssignees(ctx, ids); err != nil {
			return fmt.Errorf("clear task assignees: %w", err)
		}
		// The rest task is made now with its linguist; the build drops it
		// when the filters take every segment.
		created := append(append([]viewHolder{}, holders...), rest)
		for i, h := range created {
			p := db.InsertTaskViewTaskParams{ViewID: viewID, TaskOrder: int32(i), Kind: ViewKindRest, AssignedTo: h.assignee, Deadline: h.deadline}
			if i < len(filters) {
				p.Kind, p.MinMatch, p.MaxMatch = filters[i].Kind, filters[i].MinMatch, filters[i].MaxMatch
			}
			if _, err := q.InsertTaskViewTask(ctx, p); err != nil {
				return fmt.Errorf("insert created task: %w", err)
			}
		}
		// A linguist takes the joined tasks like any assignee: their
		// language pairs, steps and domains apply.
		for _, u := range distinctHolders(created) {
			if err := assignlimit.Enforce(ctx, q, tenantID, assignlimit.Target{UserID: u}, ids); err != nil {
				return err
			}
		}
		head, err := q.GetTaskView(ctx, db.GetTaskViewParams{ID: viewID, TenantID: tenantID})
		if err != nil {
			return fmt.Errorf("read view: %w", err)
		}
		view, err = readView(ctx, q, head, ViewRead{})
		return err
	})
	if err != nil {
		return View{}, err
	}
	var actor int64
	if c, ok := auth.ClaimsFromContext(ctx); ok && c != nil {
		actor = c.UserID
	}
	if err := s.enqueueView(ctx, taskViewBuild, tenantID, view.ID, actor); err != nil {
		// Nothing would ever build it: the manager reads why and cancels it.
		if s.viewQueue != nil {
			s.failView(ctx, tenantID, view.ID, buildFailedReason)
		}
		return View{}, err
	}
	if s.viewQueue == nil {
		// Built in place: read the view as the build left it.
		return s.GetView(ctx, tenantID, view.ID, Actor{UserID: actor, Role: auth.RoleFromContext(ctx)}, ViewRead{Progress: true})
	}
	return view, nil
}

// storeViewRows runs the filters over the tasks once: it stores which
// filtered task holds each position, each task's segments and words, and how
// many segments of each joined task are left for the rest task, which it
// drops when nothing is left. A filtered task with no segment is refused.
func storeViewRows(ctx context.Context, q db.Querier, viewID int64, ids []int64, filters []ViewFilter) error {
	kinds, mins, maxs := matchArgs(filters)
	matched, err := q.MatchTaskViewRows(ctx, db.MatchTaskViewRowsParams{TaskIds: ids, Kinds: kinds, Mins: mins, Maxs: maxs, ViewID: viewID})
	if err != nil {
		return fmt.Errorf("match the filters: %w", err)
	}
	tasks := make([]ViewCount, len(filters))
	var left ViewCount
	restOf := map[int64]int32{}
	for _, m := range matched {
		switch {
		case m.FilterIndex < 0:
			left.Segments += m.Segments
			left.Words += m.Words
			restOf[m.MemberTaskID] += m.Segments
		case int(m.FilterIndex) < len(tasks):
			tasks[m.FilterIndex].Segments += m.Segments
			tasks[m.FilterIndex].Words += m.Words
		}
	}
	for i, c := range tasks {
		if c.Segments == 0 {
			return &buildRefusal{fmt.Sprintf("Task %d has no segments: an earlier task or no segment matches its filter.", i+1)}
		}
		if err := q.SetTaskViewTaskCounts(ctx, db.SetTaskViewTaskCountsParams{ViewID: viewID, TaskOrder: int32(i), Segments: c.Segments, Words: c.Words}); err != nil {
			return fmt.Errorf("store task counts: %w", err)
		}
	}
	if left.Segments == 0 {
		if err := q.DeleteTaskViewRest(ctx, viewID); err != nil {
			return fmt.Errorf("drop the rest task: %w", err)
		}
		return nil
	}
	if err := q.SetTaskViewTaskCounts(ctx, db.SetTaskViewTaskCountsParams{ViewID: viewID, TaskOrder: int32(len(filters)), Segments: left.Segments, Words: left.Words}); err != nil {
		return fmt.Errorf("store the rest's counts: %w", err)
	}
	restIDs, restCounts := make([]int64, 0, len(restOf)), make([]int32, 0, len(restOf))
	for id, n := range restOf {
		restIDs, restCounts = append(restIDs, id), append(restCounts, n)
	}
	if err := q.SetTaskViewMemberRest(ctx, db.SetTaskViewMemberRestParams{ViewID: viewID, TaskIds: restIDs, Rest: restCounts}); err != nil {
		return fmt.Errorf("store the rest's files: %w", err)
	}
	return nil
}

// distinctHolders is every linguist named, each once, in id order.
func distinctHolders(hs []viewHolder) []int64 {
	seen := map[int64]bool{}
	var out []int64
	for _, h := range hs {
		if h.assignee != nil && !seen[*h.assignee] {
			seen[*h.assignee] = true
			out = append(out, *h.assignee)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// viewEventOf is a project event of a view, by the request's user.
func viewEventOf(ctx context.Context, tenantID, projectID int64, eventType string, details map[string]any) projectevents.Event {
	actorID, actorName := projectevents.ActorFromContext(ctx)
	return projectevents.Event{
		ProjectID: projectID, TenantID: tenantID, Type: eventType,
		ActorID: actorID, ActorName: actorName, Details: details,
	}
}
