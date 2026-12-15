package mcp

import "context"

// vendorWorkTools are a vendor organization's own side of its client's work,
// for the vendor's admins and project managers: the client's projects with
// the vendor's tasks, the vendor's task queue and who takes which task.
type vendorWorkTools interface {
	ListVendorTasks(ctx context.Context, in ListVendorTasksIn) (VendorTaskPage, error)
	ListVendorProjects(ctx context.Context, in ListVendorProjectsIn) (VendorProjectPage, error)
	GetVendorProject(ctx context.Context, in GetVendorProjectIn) (VendorProjectDetail, error)
	ListVendorTaskCandidates(ctx context.Context, in VendorTaskIDsIn) (VendorCandidateList, error)
	AssignVendorTasks(ctx context.Context, in AssignVendorTasksIn) (VendorTasksAssigned, error)
	SendBackVendorTasks(ctx context.Context, in VendorTaskIDsIn) (VendorTasksSentBack, error)
	AnswerVendorTasks(ctx context.Context, in AnswerVendorTasksIn) (VendorTasksAnswered, error)
	SetVendorTaskDueDate(ctx context.Context, in SetVendorTaskDueDateIn) (VendorTaskDueDateSet, error)
}

type ListVendorTasksIn struct {
	View   string `json:"view,omitempty" jsonschema:"which tasks: mine (yours, not handed in; the default), answer (waiting for your organization to accept, decline or propose a deadline, or for the client to approve your deadline), queued (accepted, nobody holds them yet), returned (sent back by the client, waiting for an admin or project manager to pass them on), ready (handed in, waiting for you to deliver) or all (every open task of your organization)"`
	Cursor string `json:"cursor,omitempty" jsonschema:"the cursor of the previous page; omit for the first page"`
	Limit  int    `json:"limit,omitempty" jsonschema:"max tasks to return (default 50, max 200)"`
}

// VendorTask is one of the vendor's tasks in its client's job. A task is one
// workflow step of one job (one file in one target language).
type VendorTask struct {
	TaskID         int64  `json:"task_id"`
	JobID          int64  `json:"job_id"`
	ProjectID      int64  `json:"project_id"`
	ProjectName    string `json:"project_name"`
	FileName       string `json:"file_name"`
	SourceLanguage string `json:"source_language"`
	TargetLanguage string `json:"target_language"`
	StepName       string `json:"step_name"`
	Status         string `json:"status"`
	// IsCurrent: the task is the job's active step, so it can be worked now.
	IsCurrent bool `json:"is_current"`
	// Deadline is the client's deadline for the vendor's admins and project
	// managers; for its other members, the date they work to.
	Deadline string `json:"deadline"`
	// VendorDeadline is the vendor's own due date, for its admins and
	// project managers.
	VendorDeadline  string `json:"vendor_deadline,omitempty"`
	AssigneeID      *int64 `json:"assignee_id"`
	AssigneeName    string `json:"assignee_name"`
	WordCount       int32  `json:"word_count"`
	TranslatedCount int32  `json:"translated_count"`
	TotalCount      int32  `json:"total_count"`
	// HandedInAt is set when the task waits for delivery.
	HandedInAt string `json:"handed_in_at,omitempty"`
	HandedInBy string `json:"handed_in_by,omitempty"`
	HandInNote string `json:"hand_in_note,omitempty"`
	// SentBackAt is set on a task a later step sent back. SentBackReason
	// (why) and SentBackFrom (who had the task) are for admins and project
	// managers; SentBackNote is the comment passed on to its member.
	SentBackAt     string `json:"sent_back_at,omitempty"`
	SentBackFrom   string `json:"sent_back_from,omitempty"`
	SentBackReason string `json:"sent_back_reason,omitempty"`
	SentBackNote   string `json:"sent_back_note,omitempty"`
	// Answer: waiting (for your answer), proposed (ProposedDeadline waits
	// for the client) or accepted.
	Answer           string `json:"answer"`
	ProposedDeadline string `json:"proposed_deadline,omitempty"`
}

type VendorTaskPage struct {
	Tasks []VendorTask `json:"tasks"`
	Count int          `json:"count"`
	// NextCursor is empty on the last page.
	NextCursor string `json:"next_cursor"`
}

type ListVendorProjectsIn struct {
	Cursor string `json:"cursor,omitempty" jsonschema:"the cursor of the previous page; omit for the first page"`
	Limit  int    `json:"limit,omitempty" jsonschema:"max projects to return (default 50, max 200)"`
}

// VendorProject is a client project with tasks for the vendor.
type VendorProject struct {
	ProjectID       int64    `json:"project_id"`
	Name            string   `json:"name"`
	SourceLanguage  string   `json:"source_language"`
	TargetLanguages []string `json:"target_languages"`
	OpenTasks       int32    `json:"open_tasks"`
	QueuedTasks     int32    `json:"queued_tasks"`
	DoneTasks       int32    `json:"done_tasks"`
}

type VendorProjectPage struct {
	Projects   []VendorProject `json:"projects"`
	Count      int             `json:"count"`
	NextCursor string          `json:"next_cursor"`
}

type GetVendorProjectIn struct {
	ProjectID int64  `json:"project_id" jsonschema:"the project, from openloc_list_vendor_projects"`
	Cursor    string `json:"cursor,omitempty" jsonschema:"the cursor of the previous page of tasks; omit for the first page"`
	Limit     int    `json:"limit,omitempty" jsonschema:"max tasks to return (default 50, max 200)"`
}

// VendorProjectTask is one of the vendor's tasks in the project, with its
// job (one file in one target language).
type VendorProjectTask struct {
	TaskID         int64  `json:"task_id"`
	JobID          int64  `json:"job_id"`
	FileID         int64  `json:"file_id"`
	FileName       string `json:"file_name"`
	TargetLanguage string `json:"target_language"`
	WordCount      int32  `json:"word_count"`
	StepName       string `json:"step_name"`
	Status         string `json:"status"`
	// Deadline is the client's; VendorDeadline the vendor's own due date.
	Deadline       string `json:"deadline"`
	VendorDeadline string `json:"vendor_deadline,omitempty"`
	AssigneeID     *int64 `json:"assignee_id"`
	AssigneeName   string `json:"assignee_name"`
	HandedInAt     string `json:"handed_in_at,omitempty"`
	CompletedAt    string `json:"completed_at,omitempty"`
	// Answer: waiting (for your answer), proposed (ProposedDeadline waits
	// for the client) or accepted.
	Answer           string `json:"answer"`
	ProposedDeadline string `json:"proposed_deadline,omitempty"`
}

type VendorProjectDetail struct {
	Project VendorProject       `json:"project"`
	Tasks   []VendorProjectTask `json:"tasks"`
	Count   int                 `json:"count"`
	// NextCursor is empty on the last page of tasks.
	NextCursor string `json:"next_cursor"`
}

type VendorTaskIDsIn struct {
	TaskIDs []int64 `json:"task_ids" jsonschema:"1 to 200 task ids, from openloc_list_vendor_tasks or openloc_get_vendor_project"`
}

// VendorCandidate is a member who may take every one of the tasks: their
// pair, steps and domains allow each (assignlimit).
type VendorCandidate struct {
	UserID int64  `json:"user_id"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Role   string `json:"role"`
	// CoversPair: they have every task's language pair (admins and project
	// managers may take a task without it).
	CoversPair bool `json:"covers_pair"`
	// ActiveJobs: jobs they work on now for the vendor (the job's current
	// step is theirs and in progress).
	ActiveJobs int `json:"active_jobs"`
	// Match is why they sit where they do in the list: "en→de match",
	// "1 active job".
	Match []string `json:"match"`
}

type VendorCandidateList struct {
	Candidates []VendorCandidate `json:"candidates"`
	Count      int               `json:"count"`
}

type AssignVendorTasksIn struct {
	TaskIDs []int64 `json:"task_ids" jsonschema:"1 to 200 open task ids, from openloc_list_vendor_tasks or openloc_get_vendor_project"`
	UserID  *int64  `json:"user_id,omitempty" jsonschema:"the member who takes every task, from openloc_list_vendor_task_candidates. Omit to put the tasks back in the queue."`
	DueDate string  `json:"due_date,omitempty" jsonschema:"optional: your organization's own due date for every task, ISO 8601 (e.g. 2026-11-18T17:00:00Z), no later than any task's client deadline. Omit to keep their dates."`
	Note    string  `json:"note,omitempty" jsonschema:"optional, for tasks that were sent back (sent_back_at set): your comment for the member who takes them, at most 4000 characters. It is all they read about why; the reason your organization was given (sent_back_reason) stays with its admins and project managers. Tasks that were not sent back ignore it."`
}

type SetVendorTaskDueDateIn struct {
	TaskIDs []int64 `json:"task_ids" jsonschema:"1 to 200 open task ids, from openloc_list_vendor_tasks or openloc_get_vendor_project"`
	DueDate string  `json:"due_date,omitempty" jsonschema:"your organization's own due date, ISO 8601 (e.g. 2026-11-18T17:00:00Z), no later than any task's client deadline. Empty clears it, so the member works to the client's deadline."`
}

type VendorTaskDueDateSet struct {
	Updated int    `json:"updated"`
	DueDate string `json:"due_date"`
}

type VendorTasksAssigned struct {
	Assigned int    `json:"assigned"`
	UserID   *int64 `json:"user_id"`
}

type VendorTasksSentBack struct {
	SentBack int `json:"sent_back"`
}

type AnswerVendorTasksIn struct {
	TaskIDs  []int64 `json:"task_ids" jsonschema:"1 to 200 task ids waiting for your answer, from openloc_list_vendor_tasks with view=answer"`
	Answer   string  `json:"answer" jsonschema:"accept, decline or propose_deadline"`
	Reason   string  `json:"reason,omitempty" jsonschema:"why you decline, shown to the client; required to decline, at most 2000 characters"`
	Deadline string  `json:"deadline,omitempty" jsonschema:"the deadline you propose, an RFC3339 timestamp in the future like 2026-10-01T17:00:00Z; required to propose one"`
}

type VendorTasksAnswered struct {
	Answered int    `json:"answered"`
	Answer   string `json:"answer"`
}
