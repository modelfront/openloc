package main

import (
	"context"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// A demo project in the human state waits at its first human step: the AI
// step before it is done, the human one is the job's current step, and its
// translations wait for review. The other states mark the job as the portal
// shows them. A second run gives the same result.
func TestSetRequestState(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, q, "Demo states")
	router := testutil.SeedAIRouter(t, q, tenant.ID, "Auto APE", nil)

	// project builds a one-job project: an AI step, then a human step.
	project := func(name string) (db.Project, db.Job, int64, int64) {
		p := testutil.SeedProject(t, q, tenant.ID, name, "en", []string{"de"})
		f := testutil.SeedFile(t, q, p.ID, name+".txt", db.FileFormatTxt)
		s := testutil.SeedSegment(t, q, f.ID, "Hello.", 0)
		testutil.SeedTranslation(t, q, s.ID, "de", db.TranslationStatusApproved)
		j := testutil.SeedJob(t, q, f.ID, "de")
		ai := testutil.SeedAIJobStepWithRouter(t, q, p.SettingsProfileID, j.ID, router.ID)
		step, err := q.CreateSettingsWorkflowStep(ctx, db.CreateSettingsWorkflowStepParams{
			SettingsProfileID: p.SettingsProfileID, Name: "Review", StepOrder: 1, RoleRequired: "linguist", StepType: "human",
		})
		if err != nil {
			t.Fatal(err)
		}
		human, err := q.CreateJobStepAssignment(ctx, db.CreateJobStepAssignmentParams{JobID: j.ID, WorkflowStepID: step.ID, Status: "pending"})
		if err != nil {
			t.Fatal(err)
		}
		return p, j, ai, human.ID
	}

	t.Run("human", func(t *testing.T) {
		p, j, ai, human := project("Waiting")
		for run := range 2 {
			if err := setRequestState(ctx, pool, tenant.ID, p.ID, requestDemo{state: stateHuman}); err != nil {
				t.Fatalf("run %d: %v", run+1, err)
			}
			var aiStatus, humanStatus, translation, projectStatus string
			var current *int64
			if err := pool.QueryRow(ctx, `
				SELECT (SELECT status FROM job_step_assignments WHERE id = $2),
				       (SELECT status FROM job_step_assignments WHERE id = $3),
				       (SELECT current_step_id FROM jobs WHERE id = $1),
				       (SELECT t.status::text FROM translations t JOIN segments s ON s.id = t.segment_id JOIN jobs j ON j.file_id = s.file_id WHERE j.id = $1),
				       (SELECT status::text FROM projects WHERE id = $4)`,
				j.ID, ai, human, p.ID).Scan(&aiStatus, &humanStatus, &current, &translation, &projectStatus); err != nil {
				t.Fatal(err)
			}
			if aiStatus != "completed" || humanStatus != "in_progress" || current == nil || *current != human {
				t.Errorf("run %d: AI step %s, human step %s, current step %v; want completed, in_progress, %d", run+1, aiStatus, humanStatus, current, human)
			}
			if translation != "needs_review" || projectStatus != "in_progress" {
				t.Errorf("run %d: translation %s, project %s; want needs_review, in_progress", run+1, translation, projectStatus)
			}
		}
	})

	t.Run("failed", func(t *testing.T) {
		p, j, _, _ := project("Broken")
		if err := setRequestState(ctx, pool, tenant.ID, p.ID, requestDemo{state: stateFailed}); err != nil {
			t.Fatal(err)
		}
		var status string
		var message *string
		if err := pool.QueryRow(ctx, `SELECT status, error_message FROM jobs WHERE id = $1`, j.ID).Scan(&status, &message); err != nil {
			t.Fatal(err)
		}
		if status != "failed" || message == nil || *message != demoFailure {
			t.Errorf("job %s, %v; want failed, %q", status, message, demoFailure)
		}
	})
}
