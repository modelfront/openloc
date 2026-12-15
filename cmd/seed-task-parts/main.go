// Command seed-task-parts creates the "Split task" project: one 40-segment
// file in German on a two-step workflow (Translation, Review), whose
// Translation task is split into two parts: segments 1–20 for
// linguist@seed.example.com and 21–40 for reviewer@seed.example.com, both
// linguists with the en→de pair.
//
//	make seed-task-parts   (also run by `make reset`)
//
// Sign in as either linguist to see the other part read-only and Complete
// part; as the owner, select the Translation task on the Tasks tab and click
// Split to change the parts.
//
// Idempotent: the project is kept and its file and parts are rebuilt.
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/config"
	"openloc/internal/devseed"
)

const projectName = "Split task"

var steps = []devseed.Step{
	{Name: "Translation", Role: "linguist", Type: "human"},
	{Name: "Review", Role: "reviewer", Type: "human"},
}

var translating = devseed.Scenario{Name: "translating split",
	Steps:  []devseed.StepPlan{devseed.Active(-1, devseed.In(3*devseed.Day)), devseed.Pending()},
	Status: "in_progress", Label: devseed.Waiting}

// The parts: where each starts and who has it.
var parts = []struct {
	start int
	email string
}{
	{0, "linguist@seed.example.com"},
	{20, "reviewer@seed.example.com"},
}

func main() {
	res := devseed.Run(devseed.Spec{
		ProjectName: projectName, TargetLangs: []string{"de"}, Steps: steps, Translations: true,
		Files: []devseed.File{{Name: "user-manual.txt", Segments: devseed.Sentences(0, 40), Scenarios: []devseed.Scenario{
			devseed.WithText(translating, devseed.TextPlan{Approved: 4, Filled: 30}),
		}}},
	})

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, config.Load().DatabaseURL)
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	defer pool.Close()
	var taskID int64
	if err := pool.QueryRow(ctx, `
		SELECT jsa.id FROM job_step_assignments jsa
		JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
		JOIN jobs j ON j.id = jsa.job_id
		JOIN files f ON f.id = j.file_id
		WHERE f.project_id = $1 AND ws.step_order = 0`, res.ProjectID).Scan(&taskID); err != nil {
		log.Fatalf("find the Translation task: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE job_step_assignments SET assigned_to = NULL WHERE id = $1`, taskID); err != nil {
		log.Fatalf("clear task assignee: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM job_step_parts WHERE job_step_assignment_id = $1`, taskID); err != nil {
		log.Fatalf("clear parts: %v", err)
	}
	for _, p := range parts {
		if _, err := pool.Exec(ctx, `
			INSERT INTO job_step_parts (job_step_assignment_id, start_position, assigned_to, deadline)
			SELECT $1, $2, u.id, now() + interval '3 days' FROM users u WHERE u.email = $3`,
			taskID, p.start, p.email); err != nil {
			log.Fatalf("insert part: %v", err)
		}
	}

	fmt.Printf(`
✓ Project %q ready — organization %q (tenant %d)
  user-manual.txt (40 segments, DE): Translation split into segments 1–20 (linguist@seed.example.com)
  and 21–40 (reviewer@seed.example.com)

  Sign in to the %q organization, then open:
    %s/projects/%d            (Tasks: select the Translation task, then Split)
`, projectName, res.TenantName, res.TenantID, res.TenantName, devseed.BaseURL(), res.ProjectID)
}
