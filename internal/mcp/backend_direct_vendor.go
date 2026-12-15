package mcp

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/ptr"
	"openloc/internal/vendorwork"
)

// WireVendorWork gives the backend a vendor org's side of its client's work,
// the service behind the vendor-work routes.
func WireVendorWork(b Backend, svc *vendorwork.Service) {
	if d, ok := b.(*directBackend); ok {
		d.vendorWork = svc
	}
}

func (b *directBackend) vendorWorkService() (*vendorwork.Service, error) {
	if b.vendorWork == nil {
		return nil, invalidf("vendor work is not available on this server")
	}
	return b.vendorWork, nil
}

// listVendorTasks is openloc_list_my_tasks in a vendor org: the client's
// tasks the member holds for their vendor and has not handed in, from the
// vendor's queue. The job's active step is in tasks; a later one is in
// upcoming.
func (b *directBackend) listVendorTasks(ctx context.Context, in ListMyTasksIn) (TaskList, error) {
	page, err := vendorwork.ListTasks(ctx, b.q, vendorwork.TasksMine, int32(clampLimit(in.Limit)), "")
	if err != nil {
		return TaskList{}, serviceErr(err, "list vendor tasks")
	}
	out := TaskList{Tasks: []TaskSummary{}, Upcoming: []UpcomingTask{}}
	for _, t := range page.Tasks {
		if !t.IsCurrent {
			out.Upcoming = append(out.Upcoming, UpcomingTask{
				JobID: t.JobID, ProjectName: t.ProjectName, FileName: t.FileName,
				TargetLanguage: t.TargetLanguage, StepName: t.StepName, Deadline: tsString(t.Deadline),
			})
			continue
		}
		out.Tasks = append(out.Tasks, TaskSummary{
			JobID:           t.JobID,
			ProjectName:     t.ProjectName,
			StepName:        t.StepName,
			FileName:        t.FileName,
			TargetLanguage:  t.TargetLanguage,
			Status:          t.StepStatus,
			WordCount:       t.WordCount,
			TranslatedCount: ptr.Deref(t.TranslatedCount),
			TotalCount:      ptr.Deref(t.TotalCount),
			Deadline:        tsString(t.Deadline),
		})
	}
	out.Count = len(out.Tasks)
	return out, nil
}

func (b *directBackend) ListVendorTasks(ctx context.Context, in ListVendorTasksIn) (VendorTaskPage, error) {
	page, err := vendorwork.ListTasks(ctx, b.q, vendorwork.TaskView(in.View), int32(clampLimit(in.Limit)), in.Cursor)
	if err != nil {
		return VendorTaskPage{}, serviceErr(err, "list vendor tasks")
	}
	out := VendorTaskPage{Tasks: make([]VendorTask, 0, len(page.Tasks)), NextCursor: page.Cursor}
	for _, t := range page.Tasks {
		out.Tasks = append(out.Tasks, vendorTaskView(t))
	}
	out.Count = len(out.Tasks)
	return out, nil
}

func vendorTaskView(t db.ListVendorTasksRow) VendorTask {
	return VendorTask{
		TaskID: t.StepAssignmentID, JobID: t.JobID, ProjectID: t.ProjectID, ProjectName: t.ProjectName,
		FileName: t.FileName, SourceLanguage: t.SourceLanguage, TargetLanguage: t.TargetLanguage,
		StepName: t.StepName, Status: t.StepStatus, IsCurrent: t.IsCurrent,
		Deadline: tsString(t.Deadline), VendorDeadline: tsString(t.VendorDeadline),
		AssigneeID: t.AssignedTo, AssigneeName: t.AssigneeName, WordCount: t.WordCount,
		TranslatedCount: ptr.Deref(t.TranslatedCount), TotalCount: ptr.Deref(t.TotalCount),
		HandedInAt: tsString(t.VendorReadyAt), HandedInBy: t.ReadyByName, HandInNote: ptr.Deref(t.VendorReadyNote),
		SentBackAt: tsString(t.VendorReturnedAt), SentBackFrom: t.ReturnedFromName,
		SentBackReason: ptr.Deref(t.VendorReturnReason), SentBackNote: ptr.Deref(t.VendorReturnNote),
		Answer: t.VendorAnswer, ProposedDeadline: tsString(t.VendorProposedDeadline),
	}
}

func (b *directBackend) ListVendorProjects(ctx context.Context, in ListVendorProjectsIn) (VendorProjectPage, error) {
	svc, err := b.vendorWorkService()
	if err != nil {
		return VendorProjectPage{}, err
	}
	page, err := svc.ListProjects(ctx, int32(clampLimit(in.Limit)), in.Cursor)
	if err != nil {
		return VendorProjectPage{}, serviceErr(err, "list vendor projects")
	}
	out := VendorProjectPage{Projects: make([]VendorProject, 0, len(page.Projects)), NextCursor: page.Cursor}
	for _, p := range page.Projects {
		out.Projects = append(out.Projects, VendorProject{
			ProjectID: p.ID, Name: p.Name, SourceLanguage: p.SourceLanguage, TargetLanguages: p.TargetLanguages,
			OpenTasks: p.OpenTasks, QueuedTasks: p.QueuedTasks, DoneTasks: p.DoneTasks,
		})
	}
	out.Count = len(out.Projects)
	return out, nil
}

func (b *directBackend) GetVendorProject(ctx context.Context, in GetVendorProjectIn) (VendorProjectDetail, error) {
	svc, err := b.vendorWorkService()
	if err != nil {
		return VendorProjectDetail{}, err
	}
	page, err := svc.ProjectTasks(ctx, in.ProjectID, int32(clampLimit(in.Limit)), in.Cursor)
	if err != nil {
		return VendorProjectDetail{}, serviceErr(err, "get vendor project")
	}
	p := page.Project
	out := VendorProjectDetail{
		Project: VendorProject{
			ProjectID: p.ID, Name: p.Name, SourceLanguage: p.SourceLanguage, TargetLanguages: p.TargetLanguages,
		},
		Tasks:      make([]VendorProjectTask, 0, len(page.Tasks)),
		NextCursor: page.Cursor,
	}
	for _, t := range page.Tasks {
		out.Tasks = append(out.Tasks, VendorProjectTask{
			TaskID: t.ID, JobID: t.JobID, FileID: t.FileID, FileName: t.FileName,
			TargetLanguage: t.TargetLanguage, WordCount: t.WordCount, StepName: t.StepName, Status: t.Status,
			Deadline: tsString(t.Deadline), VendorDeadline: tsString(t.VendorDeadline),
			AssigneeID: t.AssignedTo, AssigneeName: t.AssigneeName,
			HandedInAt: tsString(t.VendorReadyAt), CompletedAt: tsString(t.CompletedAt),
			Answer: ptr.Deref(t.VendorAnswer), ProposedDeadline: tsString(t.VendorProposedDeadline),
		})
	}
	out.Count = len(out.Tasks)
	return out, nil
}

func (b *directBackend) ListVendorTaskCandidates(ctx context.Context, in VendorTaskIDsIn) (VendorCandidateList, error) {
	svc, err := b.vendorWorkService()
	if err != nil {
		return VendorCandidateList{}, err
	}
	rows, err := svc.Candidates(ctx, in.TaskIDs)
	if err != nil {
		return VendorCandidateList{}, serviceErr(err, "list candidates")
	}
	out := VendorCandidateList{Candidates: make([]VendorCandidate, 0, len(rows))}
	for _, c := range rows {
		if !c.Qualified {
			continue
		}
		out.Candidates = append(out.Candidates, VendorCandidate{UserID: c.ID, Name: c.Name, Email: c.Email, Role: auth.NormalizeRole(c.Role), CoversPair: c.CoversPair,
			ActiveJobs: c.Signals.ActiveJobs, Match: c.Match})
	}
	out.Count = len(out.Candidates)
	return out, nil
}

func (b *directBackend) AssignVendorTasks(ctx context.Context, in AssignVendorTasksIn) (VendorTasksAssigned, error) {
	svc, err := b.vendorWorkService()
	if err != nil {
		return VendorTasksAssigned{}, err
	}
	var due vendorwork.DueDate
	if in.DueDate != "" {
		at, err := parseDueDate(in.DueDate)
		if err != nil {
			return VendorTasksAssigned{}, err
		}
		due = vendorwork.DueDate{Set: true, At: at}
	}
	var note *string
	if in.Note != "" {
		note = &in.Note
	}
	n, err := svc.Assign(ctx, in.TaskIDs, in.UserID, due, note)
	if err != nil {
		return VendorTasksAssigned{}, serviceErr(err, "assign vendor tasks")
	}
	return VendorTasksAssigned{Assigned: n, UserID: in.UserID}, nil
}

func (b *directBackend) SetVendorTaskDueDate(ctx context.Context, in SetVendorTaskDueDateIn) (VendorTaskDueDateSet, error) {
	svc, err := b.vendorWorkService()
	if err != nil {
		return VendorTaskDueDateSet{}, err
	}
	at, err := parseDueDate(in.DueDate)
	if err != nil {
		return VendorTaskDueDateSet{}, err
	}
	n, err := svc.SetDueDate(ctx, in.TaskIDs, at)
	if err != nil {
		return VendorTaskDueDateSet{}, serviceErr(err, "set vendor task due date")
	}
	return VendorTaskDueDateSet{Updated: n, DueDate: tsString(at)}, nil
}

// parseDueDate is an ISO 8601 due date; empty is none.
func parseDueDate(s string) (pgtype.Timestamptz, error) {
	at, ok := httputil.ParseDeadline(&s)
	if !ok {
		return pgtype.Timestamptz{}, invalidf("due_date must be ISO 8601, e.g. 2026-11-18T17:00:00Z")
	}
	return at, nil
}

func (b *directBackend) SendBackVendorTasks(ctx context.Context, in VendorTaskIDsIn) (VendorTasksSentBack, error) {
	svc, err := b.vendorWorkService()
	if err != nil {
		return VendorTasksSentBack{}, err
	}
	n, err := svc.SendBack(ctx, in.TaskIDs)
	if err != nil {
		return VendorTasksSentBack{}, serviceErr(err, "send back vendor tasks")
	}
	return VendorTasksSentBack{SentBack: n}, nil
}

// vendorAnswers maps the tool's answer to the service's.
var vendorAnswers = map[string]vendorwork.Answer{
	"accept": vendorwork.AnswerAccept, "decline": vendorwork.AnswerDecline, "propose_deadline": vendorwork.AnswerPropose,
}

func (b *directBackend) AnswerVendorTasks(ctx context.Context, in AnswerVendorTasksIn) (VendorTasksAnswered, error) {
	svc, err := b.vendorWorkService()
	if err != nil {
		return VendorTasksAnswered{}, err
	}
	answer, ok := vendorAnswers[in.Answer]
	if !ok {
		return VendorTasksAnswered{}, invalidf("answer must be accept, decline or propose_deadline, got %q", in.Answer)
	}
	var deadline time.Time
	if raw := strings.TrimSpace(in.Deadline); raw != "" {
		if deadline, err = time.Parse(time.RFC3339, raw); err != nil {
			return VendorTasksAnswered{}, invalidf("deadline must be an RFC3339 timestamp like 2026-10-01T17:00:00Z, got %q", in.Deadline)
		}
	}
	n, err := svc.AnswerTasks(ctx, vendorwork.AnswerInput{TaskIDs: in.TaskIDs, Answer: answer, Reason: in.Reason, Deadline: deadline})
	if err != nil {
		return VendorTasksAnswered{}, serviceErr(err, "answer vendor tasks")
	}
	return VendorTasksAnswered{Answered: n, Answer: in.Answer}, nil
}
