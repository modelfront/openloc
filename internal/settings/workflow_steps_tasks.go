package settings

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/assignlimit"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
	"openloc/internal/stepdef"
	"openloc/internal/stepround"
)

// StepTaskChange is what a workflow edit did to the open jobs of one step
// whose language scope changed. Each field counts jobs.
type StepTaskChange struct {
	Step db.WorkflowStep
	// Added: the step now runs for the job's language and is still ahead of
	// the job, so the job got a task for it.
	Added int
	// Passed: the step now runs for the job's language, but the job is past
	// it, so it gets no task.
	Passed int
	// Removed: the step no longer runs for the job's language and the job had
	// not reached it, so its waiting task is gone.
	Removed int
	// Kept: the step no longer runs for the job's language, but the job
	// reached it, so it keeps the task.
	Kept int
	// InView: the step no longer runs for the job's language and the job has
	// not reached it, but its waiting task is in a filtered view, which holds
	// its work, so it keeps the task.
	InView int
}

// touched reports whether the change moved any task.
func (c StepTaskChange) touched() bool {
	return c.Added+c.Passed+c.Removed+c.Kept+c.InView > 0
}

// syncJobTasks brings the open jobs on a profile in line with its steps after
// an edit appended steps or changed which languages a kept step runs for
// (rescoped, by step id). steps are the profile's rows after the edit.
//
// A job gets a waiting task for each such step that runs for its language and
// is still ahead of it, mirroring what upload does, and a job whose workflow
// had already finished starts the first one at once, so it is not left with a
// step it can never reach. A job loses its waiting task for a step that
// stopped running for its language; a task the job has reached stays, with
// its work and its history. The waiting tasks are written and removed in one
// statement each, whatever the number of jobs.
func syncJobTasks(ctx context.Context, q db.Querier, tenantID, profileID int64, steps, appended []db.WorkflowStep, rescoped map[int64]bool, vendorTasks map[int64]int) ([]StartedStep, []StepTaskChange, error) {
	if len(appended) == 0 && len(rescoped) == 0 {
		return nil, nil, nil
	}
	touched := make(map[int64]bool, len(appended)+len(rescoped))
	for _, s := range appended {
		touched[s.ID] = true
	}
	for id := range rescoped {
		touched[id] = true
	}
	jobs, err := q.ListJobsForSettingsProfile(ctx, profileID)
	if err != nil {
		return nil, nil, fmt.Errorf("list jobs on profile: %w", err)
	}
	tasks, err := q.ListOpenJobTasksForProfile(ctx, profileID)
	if err != nil {
		return nil, nil, fmt.Errorf("list job tasks on profile: %w", err)
	}
	tasksByJob := map[int64][]db.ListOpenJobTasksForProfileRow{}
	for _, t := range tasks {
		tasksByJob[t.JobID] = append(tasksByJob[t.JobID], t)
	}
	stepDeadlines, err := LoadStepDeadlines(ctx, q, profileID)
	if err != nil {
		return nil, nil, err
	}
	jobIDs := make([]int64, len(jobs))
	for i, j := range jobs {
		jobIDs[i] = j.ID
	}
	stepIDs := make([]int64, 0, len(touched))
	for id := range touched {
		stepIDs = append(stepIDs, id)
	}
	// A default the job's pair or the project's domain refuses counts as no
	// default: that task waits with nobody.
	gate, err := assignlimit.NewGate(ctx, q, tenantID, jobIDs, stepIDs)
	if err != nil {
		return nil, nil, err
	}
	changes := map[int64]*StepTaskChange{}
	var started []StartedStep
	var remove []int64
	var waiting db.CreateWaitingJobStepAssignmentsParams
	for _, job := range jobs {
		if job.Status == "completed" {
			continue
		}
		byStep := map[int64]db.ListOpenJobTasksForProfileRow{}
		// Where the job stands: the order of its current step, or of its last
		// step once its workflow has finished.
		at := int32(-1)
		for _, t := range tasksByJob[job.ID] {
			byStep[t.WorkflowStepID] = t
			if job.CurrentStepID == nil || t.ID == *job.CurrentStepID {
				at = max(at, t.StepOrder)
			}
		}
		startedOne := false
		for _, step := range steps {
			if !touched[step.ID] {
				continue
			}
			change := changes[step.ID]
			if change == nil {
				change = &StepTaskChange{Step: step}
				changes[step.ID] = change
			}
			task, has := byStep[step.ID]
			runs := StepRunsFor(step, job.TargetLanguage)
			switch {
			case runs && !has && step.StepOrder <= at:
				change.Passed++
			case runs && !has:
				assignee, vendor, err := taskDefault(ctx, gate, job.ID, step)
				if err != nil {
					return nil, nil, err
				}
				countVendorTasks(vendorTasks, vendor, 1)
				deadline := stepDeadlines.For(step, job.TargetLanguage)
				change.Added++
				if job.CurrentStepID == nil && !startedOne {
					if err := startJobTask(ctx, q, job.ID, step.ID, assignee, vendor, deadline); err != nil {
						return nil, nil, err
					}
					startedOne = true
					started = append(started, StartedStep{JobID: job.ID, Step: step, AssignedTo: assignee, VendorID: vendor})
					continue
				}
				waiting.JobIds = append(waiting.JobIds, job.ID)
				waiting.WorkflowStepIds = append(waiting.WorkflowStepIds, step.ID)
				waiting.AssignedTo = append(waiting.AssignedTo, ptr.Deref(assignee))
				waiting.VendorTenantIds = append(waiting.VendorTenantIds, ptr.Deref(vendor))
				waiting.Deadlines = append(waiting.Deadlines, deadline)
			case !runs && has && task.Reached:
				change.Kept++
			case !runs && has && task.InView:
				change.InView++
			case !runs && has:
				remove = append(remove, task.ID)
				change.Removed++
			}
		}
	}
	if len(remove) > 0 {
		if _, err := q.DeleteWaitingJobStepAssignments(ctx, remove); err != nil {
			return nil, nil, fmt.Errorf("remove waiting tasks: %w", err)
		}
	}
	if len(waiting.JobIds) > 0 {
		if err := q.CreateWaitingJobStepAssignments(ctx, waiting); err != nil {
			return nil, nil, fmt.Errorf("create waiting tasks: %w", err)
		}
	}
	// In step order, and only the kept steps: an appended step is new to
	// every job, which the caller already says.
	var out []StepTaskChange
	for _, step := range steps {
		if c := changes[step.ID]; c != nil && rescoped[step.ID] && c.touched() {
			out = append(out, *c)
		}
	}
	return started, out, nil
}

// taskDefault is who a new task of step on a job goes to: the step's default
// assignee or vendor, or nobody when the step is automated or the job's pair
// or the project's domain refuses the default.
func taskDefault(ctx context.Context, gate *assignlimit.Gate, jobID int64, step db.WorkflowStep) (assignee, vendor *int64, err error) {
	if stepdef.IsAutomated(step.StepType) {
		return nil, nil, nil
	}
	assignee, vendor = step.DefaultAssignee, step.DefaultVendorTenantID
	if to, ok := assignlimit.Default(assignee, vendor); ok {
		allowed, err := gate.Allows(ctx, to, jobID, step.ID)
		if err != nil {
			return nil, nil, err
		}
		if !allowed {
			return nil, nil, nil
		}
	}
	return assignee, vendor, nil
}

// startJobTask gives a job whose workflow had finished a task for a step and
// starts it at once: it becomes the job's current step.
func startJobTask(ctx context.Context, q db.Querier, jobID, stepID int64, assignee, vendor *int64, deadline pgtype.Timestamptz) error {
	a, err := q.CreateJobStepAssignment(ctx, db.CreateJobStepAssignmentParams{
		JobID: jobID, WorkflowStepID: stepID, AssignedTo: assignee, Status: "in_progress",
		Deadline: deadline, VendorTenantID: vendor,
	})
	if err != nil {
		return fmt.Errorf("create step assignment for job %d: %w", jobID, err)
	}
	if err := q.StartStepAssignment(ctx, a.ID); err != nil {
		return fmt.Errorf("start step for job %d: %w", jobID, err)
	}
	if err := stepround.Open(ctx, q, jobID, a.ID, stepround.Reset); err != nil {
		return err
	}
	if err := q.SetJobCurrentStep(ctx, db.SetJobCurrentStepParams{ID: jobID, CurrentStepID: &a.ID}); err != nil {
		return fmt.Errorf("set current step for job %d: %w", jobID, err)
	}
	return nil
}
