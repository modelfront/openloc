package notification

import (
	db "openloc/internal/database/sqlcgen"
)

// TaskAssigned is the notice for a person just given one task: an assignment
// when the task is in progress, a heads-up when its step waits for an earlier
// one. A finished task gets none (ok false).
func TaskAssigned(t db.ListTaskNoticesRow, tenantID, recipientID, actorID int64, actorName string) (Event, bool) {
	e := Event{
		TenantID: tenantID, RecipientID: recipientID, ActorID: actorID, ActorName: actorName,
		JobID: t.JobID, ProjectID: t.ProjectID, ProjectName: t.ProjectName,
		FileName: t.FileName, TargetLang: t.TargetLanguage, StepName: t.StepName,
	}
	if t.Deadline.Valid {
		e.DeadlineAt = t.Deadline.Time
	}
	switch t.Status {
	case "in_progress":
		e.Type = EventAssignment
	case "pending", "rejected":
		e.Type = EventAssignmentUpcoming
		e.PreviousStep = t.PreviousStepName
	default:
		return Event{}, false
	}
	return e, true
}

// ViewTasksAssigned is the notice for a person just given count tasks of a
// filtered view whose joined file tasks are tasks: one tasks_assigned that
// counts the created tasks, ready when a joined task is in progress. None
// when every joined task is finished.
func ViewTasksAssigned(tasks []db.ListTaskNoticesRow, count int, tenantID, recipientID, actorID int64, actorName string) []Event {
	var open []Event
	ready := false
	for _, t := range tasks {
		if e, ok := TaskAssigned(t, tenantID, recipientID, actorID, actorName); ok {
			open = append(open, e)
			ready = ready || e.Type == EventAssignment
		}
	}
	if len(open) == 0 || count == 0 {
		return nil
	}
	e := Event{
		Type: EventTasksAssigned, TenantID: tenantID, RecipientID: recipientID, ActorID: actorID, ActorName: actorName,
		ProjectID: open[0].ProjectID, ProjectName: open[0].ProjectName, TaskCount: count, FilteredView: true,
	}
	if ready {
		e.ReadyCount = count
	}
	return []Event{e}
}

// TasksAssigned is the notices for a person just given tasks in one write:
// per project, one task gets TaskAssigned's notice and several get one
// tasks_assigned with how many can start now. Finished tasks are left out.
func TasksAssigned(tasks []db.ListTaskNoticesRow, tenantID, recipientID, actorID int64, actorName string) []Event {
	byProject := map[int64][]Event{}
	var order []int64
	for _, t := range tasks {
		e, ok := TaskAssigned(t, tenantID, recipientID, actorID, actorName)
		if !ok {
			continue
		}
		if _, seen := byProject[t.ProjectID]; !seen {
			order = append(order, t.ProjectID)
		}
		byProject[t.ProjectID] = append(byProject[t.ProjectID], e)
	}
	out := make([]Event, 0, len(order))
	for _, projectID := range order {
		got := byProject[projectID]
		if len(got) == 1 {
			out = append(out, got[0])
			continue
		}
		ready := 0
		for _, e := range got {
			if e.Type == EventAssignment {
				ready++
			}
		}
		out = append(out, Event{
			Type: EventTasksAssigned, TenantID: tenantID, RecipientID: recipientID, ActorID: actorID, ActorName: actorName,
			ProjectID: projectID, ProjectName: got[0].ProjectName, TaskCount: len(got), ReadyCount: ready,
		})
	}
	return out
}
