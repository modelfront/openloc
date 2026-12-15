package mcp

import sdk "github.com/modelcontextprotocol/go-sdk/mcp"

const (
	toolListVendorTasks          = "openloc_list_vendor_tasks"
	toolListVendorProjects       = "openloc_list_vendor_projects"
	toolGetVendorProject         = "openloc_get_vendor_project"
	toolListVendorTaskCandidates = "openloc_list_vendor_task_candidates"
	toolAssignVendorTasks        = "openloc_assign_vendor_tasks"
	toolSendBackVendorTasks      = "openloc_send_back_vendor_tasks"
	toolAnswerVendorTasks        = "openloc_answer_vendor_tasks"
	toolSetVendorTaskDueDate     = "openloc_set_vendor_task_due_date"
)

// registerVendorWork registers a vendor organization's own work for its admins
// and project managers: the client's projects with the vendor's tasks, the
// queue, and who takes which task. Vendor tiers only (vendorOnly); a task is
// worked and delivered with the job tools (openloc_advance_step delivers).
func registerVendorWork(s *Server, srv *sdk.Server, tr tier, b Backend) {
	addTool(s, srv, tr, toolSpec{
		name:   toolListVendorTasks,
		vendor: vendorOnly,
		title:  "List the vendor's tasks",
		description: "List your vendor organization's open tasks in the client's jobs, soonest deadline " +
			"first. view: mine (yours, the default), answer (waiting for your answer), queued (accepted, " +
			"nobody holds them yet), ready (handed in by " +
			"a linguist, waiting for you to deliver with openloc_advance_step) or all. Each task names its " +
			"job_id, which the job and segment tools take, and its task_id, which " +
			"openloc_assign_vendor_tasks and openloc_send_back_vendor_tasks take. Page with next_cursor.",
		requireManager: true,
	}, b.ListVendorTasks)

	addTool(s, srv, tr, toolSpec{
		name:   toolListVendorProjects,
		vendor: vendorOnly,
		title:  "List the client's projects with your tasks",
		description: "List the client's projects that have tasks for your vendor organization, newest " +
			"first, with how many tasks are open, unassigned (queued) and done. Page with next_cursor.",
		requireManager: true,
	}, b.ListVendorProjects)

	addTool(s, srv, tr, toolSpec{
		name:   toolGetVendorProject,
		vendor: vendorOnly,
		title:  "Get a client project with your tasks",
		description: "Get one client project as your vendor organization sees it: its languages and " +
			"your tasks there, a page at a time, each with its file, language, step, status, assignee " +
			"and hand-in.",
		requireManager: true,
	}, b.GetVendorProject)

	addTool(s, srv, tr, toolSpec{
		name:   toolListVendorTaskCandidates,
		vendor: vendorOnly,
		title:  "List who can take tasks",
		description: "List the members of your vendor organization who may take every one of the given " +
			"tasks: linguists with each task's language pair, and admins and project managers, whose " +
			"steps and domains (and those your client allows your organization) allow each task. They " +
			"come best match first: the better language pair fit, then a domain in their own domains, " +
			"then linguists, then fewer active_jobs (jobs they work on now for your organization), then " +
			"by name; match says the same in words.",
		requireManager: true,
	}, b.ListVendorTaskCandidates)

	addTool(s, srv, tr, toolSpec{
		name:   toolAssignVendorTasks,
		vendor: vendorOnly,
		title:  "Assign the vendor's tasks",
		description: "Give up to 200 open tasks of your vendor organization to one member (a user_id from " +
			"openloc_list_vendor_task_candidates), or put them back in the queue by leaving user_id out. " +
			"All or nothing: every task must be open and the member must be able to take all of them. The " +
			"member is notified. due_date also sets your organization's own due date on every task, no later " +
			"than the client's deadline.",
		requireManager: true,
		requireWrite:   true,
	}, b.AssignVendorTasks)

	addTool(s, srv, tr, toolSpec{
		name:   toolSendBackVendorTasks,
		vendor: vendorOnly,
		title:  "Send handed-in tasks back",
		description: "Send up to 200 tasks a linguist handed in (view=ready of openloc_list_vendor_tasks) " +
			"back to them to rework instead of delivering them; a task whose linguist lost access goes to the " +
			"queue instead. All or nothing: a task no longer waiting " +
			"for delivery refuses the whole call. Each linguist is notified.",
		requireManager: true,
		requireWrite:   true,
	}, b.SendBackVendorTasks)

	addTool(s, srv, tr, toolSpec{
		name:   toolAnswerVendorTasks,
		vendor: vendorOnly,
		title:  "Answer the client's tasks",
		description: "Answer up to 200 tasks the client sent your vendor organization (view=answer of " +
			"openloc_list_vendor_tasks): accept them, decline them with a reason (they go back to the " +
			"client) or propose another deadline for the client to approve. Nobody works a task until it " +
			"is accepted; assigning a waiting task with openloc_assign_vendor_tasks accepts it too. All or " +
			"nothing: a task answered meanwhile refuses the whole call. The client is notified of a " +
			"decline or a proposal.",
		requireManager: true,
		requireWrite:   true,
	}, b.AnswerVendorTasks)

	addTool(s, srv, tr, toolSpec{
		name:   toolSetVendorTaskDueDate,
		vendor: vendorOnly,
		title:  "Set the vendor's due date",
		description: "Set your vendor organization's own due date on up to 200 open tasks, or clear it with an " +
			"empty due_date. Your member works to this date; the client never sees it. It may not be later than " +
			"a task's client deadline (deadline in openloc_list_vendor_tasks). All or nothing.",
		requireManager: true,
		requireWrite:   true,
	}, b.SetVendorTaskDueDate)
}
