package mcp

// filtered_views.go — the filtered view tools. A filtered view joins tasks
// (one workflow step of several jobs of one project and target language) and
// shares their segments out as new tasks by filter. Listing, creating and
// cancelling are manager-only, like the REST routes; completing a created
// task is on both tiers: the service lets only the task's linguist or a
// manager do it.

import (
	"context"
	"fmt"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"openloc/internal/workflow"
)

const (
	toolListFilteredViews        = "openloc_list_views"
	toolCreateFilteredView       = "openloc_create_view"
	toolCancelFilteredView       = "openloc_roll_back_view" // the tool name is the API's
	toolCompleteFilteredViewTask = "openloc_complete_view_task"
)

// filteredViewTools are the filtered view tools' backend.
type filteredViewTools interface {
	ListFilteredViews(ctx context.Context, in ListFilteredViewsIn) (FilteredViewList, error)
	CreateFilteredView(ctx context.Context, in CreateFilteredViewIn) (workflow.View, error)
	PreviewCancelFilteredView(ctx context.Context, in CancelFilteredViewIn) (Preview, error)
	CancelFilteredView(ctx context.Context, in CancelFilteredViewIn) (FilteredViewCancelled, error)
	CompleteFilteredViewTask(ctx context.Context, in CompleteFilteredViewTaskIn) (FilteredViewTaskCompleted, error)
}

type ListFilteredViewsIn struct {
	ProjectID int64 `json:"project_id" jsonschema:"the project, from openloc_list_projects"`
}

type FilteredViewList struct {
	Views []workflow.View `json:"views"`
}

type CreateFilteredViewIn struct {
	ProjectID int64                    `json:"project_id" jsonschema:"the project, from openloc_list_projects"`
	TaskIDs   []int64                  `json:"task_ids" jsonschema:"the tasks to join: step_assignment_id values from openloc_list_job_steps, one workflow step of jobs of this project in one target language"`
	Tasks     []workflow.ViewTaskInput `json:"tasks" jsonschema:"the tasks to create, in order: kind repetitions, or tm_match with min_match and max_match (0 to 101); assigned_to a user_id from openloc_list_members; deadline RFC 3339 or empty. A segment matching several goes to the first"`
	Rest      workflow.ViewHolderInput `json:"rest,omitempty" jsonschema:"who takes the segments no filter takes (assigned_to, deadline); used only when some are left"`
}

type CancelFilteredViewIn struct {
	Confirm
	ViewID int64 `json:"view_id" jsonschema:"the view, from openloc_list_views"`
}

type FilteredViewCancelled struct {
	ViewID int64 `json:"view_id"`
	// State is "cancelling": the segments go back in the background, then
	// the view is removed.
	State string `json:"state"`
}

type CompleteFilteredViewTaskIn struct {
	ViewID int64 `json:"view_id" jsonschema:"the view, from openloc_list_my_tasks (view_id) or openloc_list_views"`
	TaskID int64 `json:"task_id" jsonschema:"the created task, from openloc_list_my_tasks (view_task_id) or openloc_list_views"`
}

type FilteredViewTaskCompleted struct {
	ViewID int64 `json:"view_id"`
	TaskID int64 `json:"task_id"`
	// Status is "completed": once every task of the view is completed, all
	// its joined files move on to their next step in the background, and a
	// file whose workflow that finishes is closed.
	Status string `json:"status"`
}

func registerFilteredViews(s *Server, srv *sdk.Server, tr tier, b Backend) {
	addTool(s, srv, tr, toolSpec{
		name:  toolListFilteredViews,
		title: "List views",
		description: "List a project's views, newest first: the state (creating, ready, " +
			"failed with failure_reason, or cancelling), the tasks each joins (task_id, job_id, file) and the " +
			"tasks it created (id, kind, TM match range, linguist, due date, open or completed). Managers.",
		requireManager: true,
	}, b.ListFilteredViews)

	addTool(s, srv, tr, toolSpec{
		name:  toolCreateFilteredView,
		title: "Create a view",
		description: "Join tasks of one workflow step (several files of one project and target " +
			"language) and share their segments out as new tasks: one with every occurrence of the " +
			"repeated source texts, one per TM match range, and a rest task for the segments left " +
			"(only when some are left). The joined tasks stay read-only for linguists; each created " +
			"task is a regular task its linguist completes. The segments are matched in the " +
			"background: the view's state is creating, then ready, or failed with failure_reason " +
			"(for example a task with no segment; cancel it). Refused while the project is archived. Managers.",
		requireManager: true,
		requireWrite:   true,
	}, b.CreateFilteredView)

	addGuardedTool(s, srv, tr, toolSpec{
		name:  toolCancelFilteredView,
		title: "Cancel a view",
		description: "Cancel a view: it answers at once with the view's state cancelling, and its " +
			"tasks take no more work. In the background every segment of its files goes back to how it " +
			"was when the view began (the view's work is dropped), the tasks it created are removed, and " +
			"the joined tasks are normal tasks again, with nobody on them. Refused once the view's files " +
			"have moved on, even after a send back, when a segment of its files was split or joined " +
			"since the view began, and while the project is archived. Managers.",
		requireManager: true,
		destructive:    true,
	}, b.PreviewCancelFilteredView, b.CancelFilteredView)

	addTool(s, srv, tr, toolSpec{
		name:  toolCompleteFilteredViewTask,
		title: "Complete a view task",
		description: "Complete a task a view created, once every file it holds segments " +
			"of has reached the view's step. Once every task of the view is completed, all its " +
			"joined files move on to their next step together, in the background, and a file whose " +
			"workflow that finishes is marked completed. Refused while the project is archived. " +
			"The task's linguist or a manager.",
		requireWrite: true,
	}, b.CompleteFilteredViewTask)
}

func (b *directBackend) ListFilteredViews(ctx context.Context, in ListFilteredViewsIn) (FilteredViewList, error) {
	s, err := b.jobServices()
	if err != nil {
		return FilteredViewList{}, err
	}
	tenantID, _ := scope(ctx)
	views, err := s.Workflow.ListViews(ctx, tenantID, in.ProjectID, workflow.ViewRead{})
	if err != nil {
		return FilteredViewList{}, serviceErr(err, "list views")
	}
	return FilteredViewList{Views: views}, nil
}

func (b *directBackend) CreateFilteredView(ctx context.Context, in CreateFilteredViewIn) (workflow.View, error) {
	s, err := b.jobServices()
	if err != nil {
		return workflow.View{}, err
	}
	tenantID, _ := scope(ctx)
	v, err := s.Workflow.CreateView(ctx, tenantID, in.ProjectID, workflow.CreateViewInput{TaskIDs: in.TaskIDs, Tasks: in.Tasks, Rest: in.Rest})
	if err != nil {
		return workflow.View{}, serviceErr(err, "create view")
	}
	return v, nil
}

func (b *directBackend) PreviewCancelFilteredView(ctx context.Context, in CancelFilteredViewIn) (Preview, error) {
	s, err := b.jobServices()
	if err != nil {
		return Preview{}, err
	}
	tenantID, _ := scope(ctx)
	v, err := s.Workflow.GetView(ctx, tenantID, in.ViewID, actor(ctx), workflow.ViewRead{})
	if err != nil {
		return Preview{}, serviceErr(err, "get view")
	}
	return Preview{
		Summary: fmt.Sprintf("Cancel the view of %d file(s) on the step %s, with its %d task(s).", len(v.Members), v.StepName, len(v.Tasks)),
		Effects: []string{
			"Every segment of its files goes back to how it was when the view began: the work done in the view is dropped, and this cannot be undone.",
			"The joined tasks become normal tasks again, with nobody on them.",
			"It runs in the background: the view says cancelling until it is gone.",
		},
	}, nil
}

func (b *directBackend) CancelFilteredView(ctx context.Context, in CancelFilteredViewIn) (FilteredViewCancelled, error) {
	s, err := b.jobServices()
	if err != nil {
		return FilteredViewCancelled{}, err
	}
	tenantID, _ := scope(ctx)
	v, err := s.Workflow.CancelView(ctx, tenantID, in.ViewID, actor(ctx))
	if err != nil {
		return FilteredViewCancelled{}, serviceErr(err, "cancel view")
	}
	return FilteredViewCancelled{ViewID: v.ID, State: v.State}, nil
}

func (b *directBackend) CompleteFilteredViewTask(ctx context.Context, in CompleteFilteredViewTaskIn) (FilteredViewTaskCompleted, error) {
	s, err := b.jobServices()
	if err != nil {
		return FilteredViewTaskCompleted{}, err
	}
	tenantID, _ := scope(ctx)
	if _, err := s.Workflow.CompleteViewTask(ctx, tenantID, in.ViewID, in.TaskID, actor(ctx)); err != nil {
		return FilteredViewTaskCompleted{}, serviceErr(err, "complete view task")
	}
	return FilteredViewTaskCompleted{ViewID: in.ViewID, TaskID: in.TaskID, Status: "completed"}, nil
}
