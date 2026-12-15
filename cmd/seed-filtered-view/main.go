// Command seed-filtered-view creates two projects. "Views": three
// German files on a two-step workflow (Translation, Review): five sentences
// every file shares (repetitions across the files) and ten of its own, some
// of them with a TM match of 99–101 %. Their Translation tasks are joined
// in a view: the repetitions for linguist@seed.example.com, TM
// matches 99–101 % for the owner (the seed's other linguists have step or
// language limits that refuse a Translation task here), and Not captured
// for the linguist too. "Views: many TM matches": six German files
// whose Translation tasks are open and joined in no view, with TM matches
// spread from 50 to 101 % and a fifth of the segments with none, to try the
// Create view dialog on.
//
//	make seed-filtered-view   (also run by `make reset`)
//
// Sign in as a linguist and open the task from the Tasks list: the other
// tasks' rows are read-only, and Complete task completes it. As the owner,
// the project's Tasks tab groups the joined Translation files under their
// view's row, whose box picks them for Cancel view, and Show views lists
// the view's tasks, which also offer Cancel view once all are ticked. On
// the second project, select the Translation tasks and click Create view.
//
// Idempotent: the projects are kept and their files and view are rebuilt.
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	"openloc/internal/config"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/devseed"
	"openloc/internal/pipeline"
	"openloc/internal/workflow"
)

const projectName = "Views"

// matchesProjectName is the project to try the dialog on.
const matchesProjectName = "Views: many TM matches"

// sharedSentences is how many sentences open every file: the repetitions.
const sharedSentences = 5

var steps = []devseed.Step{
	{Name: "Translation", Role: "linguist", Type: "human"},
	{Name: "Review", Role: "reviewer", Type: "human"},
}

var translating = devseed.Scenario{Name: "translating in a view",
	Steps:  []devseed.StepPlan{devseed.Active(-1, devseed.In(3*devseed.Day)), devseed.Pending()},
	Status: "in_progress", Label: devseed.Waiting}

func main() {
	// Each file has the five shared sentences (the repetitions) and ten of its
	// own, which repeat nothing: the seed corpus is too small for that.
	file := func(name string) devseed.File {
		segs := devseed.Sentences(0, sharedSentences)
		for i := 0; i < 10; i++ {
			segs = append(segs, fmt.Sprintf("Section %d of the %s explains one more thing.", i+1, name))
		}
		return devseed.File{Name: name, Segments: segs, Scenarios: []devseed.Scenario{
			devseed.WithText(translating, devseed.TextPlan{Filled: 6}),
		}}
	}
	res := devseed.Run(devseed.Spec{
		ProjectName: projectName, TargetLangs: []string{"de"}, Steps: steps, Translations: true,
		Files: []devseed.File{file("brochure.txt"), file("website.txt"), file("newsletter.txt")},
	})

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, config.Load().DatabaseURL)
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	defer pool.Close()
	// Clear this project's views so a re-run starts from a clean slate.
	if _, err := pool.Exec(ctx, `DELETE FROM task_views WHERE project_id = $1`, res.ProjectID); err != nil {
		log.Fatalf("clear old views: %v", err)
	}
	// Every third of each file's own sentences has a TM match of 99–101 %.
	if _, err := pool.Exec(ctx, `
		UPDATE translations t SET tm_match_percent = CASE WHEN s.position % 2 = 0 THEN 101 ELSE 99 END
		FROM segments s JOIN files f ON f.id = s.file_id
		WHERE s.id = t.segment_id AND f.project_id = $1 AND s.position >= $2 AND s.position % 3 = 0`, res.ProjectID, sharedSentences); err != nil {
		log.Fatalf("set TM matches: %v", err)
	}
	var owner int64
	if err := pool.QueryRow(ctx, `SELECT created_by FROM projects WHERE id = $1`, res.ProjectID).Scan(&owner); err != nil {
		log.Fatalf("find the owner: %v", err)
	}
	rows, err := pool.Query(ctx, `
		SELECT jsa.id FROM job_step_assignments jsa
		JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
		JOIN jobs j ON j.id = jsa.job_id
		JOIN files f ON f.id = j.file_id
		WHERE f.project_id = $1 AND ws.step_order = 0 ORDER BY f.name`, res.ProjectID)
	if err != nil {
		log.Fatalf("find the Translation tasks: %v", err)
	}
	var tasks []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			log.Fatalf("read task: %v", err)
		}
		tasks = append(tasks, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		log.Fatalf("read tasks: %v", err)
	}
	user := func(email string) *int64 {
		var id int64
		if err := pool.QueryRow(ctx, `SELECT id FROM users WHERE email = $1`, email).Scan(&id); err != nil {
			log.Fatalf("find %s: %v", email, err)
		}
		return &id
	}
	linguist := user("linguist@seed.example.com")
	lo, hi := int16(99), int16(101)
	// No queue: the view's build runs before CreateView returns, so the demo
	// view is ready when the seed ends.
	svc := workflow.NewService(db.New(pool), pipeline.NewPgxTxRunner(pool), nil)
	asOwner := auth.WithClaims(ctx, &auth.Claims{TenantID: res.TenantID, UserID: owner, Role: auth.RoleOwner})
	view, err := svc.CreateView(asOwner, res.TenantID, res.ProjectID, workflow.CreateViewInput{
		TaskIDs: tasks,
		Tasks: []workflow.ViewTaskInput{
			{Kind: workflow.ViewKindRepetitions, AssignedTo: linguist},
			{Kind: workflow.ViewKindTMMatch, MinMatch: &lo, MaxMatch: &hi, AssignedTo: &owner},
		},
		Rest: workflow.ViewHolderInput{AssignedTo: linguist},
	})
	if err != nil {
		log.Fatalf("create the view: %v", err)
	}
	if view.State != "ready" {
		reason := ""
		if view.FailureReason != nil {
			reason = *view.FailureReason
		}
		log.Fatalf("the view is %s: %s", view.State, reason)
	}

	matches := seedManyMatches(ctx, pool)

	fmt.Printf(`
✓ Project %q ready — organization %q (tenant %d)
  brochure.txt, website.txt, newsletter.txt (15 segments each, DE): Translation joined in a
  view with %d tasks — repetitions and Not captured for linguist@seed.example.com, TM 99–101 %% for
  the owner
✓ Project %q ready — six files, TM matches from 50 to 101 %%, Translation tasks in no view

  Sign in to the %q organization, then open:
    %s/projects/%d            (Tasks: the Translation files sit under their view's row; Show views lists its tasks)
    %s/tasks                  (as a linguist: the view's task opens the three files)
    %s/projects/%d            (Tasks: select the Translation tasks, click Create view)
`, projectName, res.TenantName, res.TenantID, len(view.Tasks), matchesProjectName, res.TenantName,
		devseed.BaseURL(), res.ProjectID, devseed.BaseURL(), devseed.BaseURL(), matches)
}

// seedManyMatches builds the project to try the dialog on: six files with
// the shared sentences and 35 of their own, their Translation tasks open and
// in no view, and TM matches spread over 50–101 % with every fifth segment
// unmatched. Returns the project id.
func seedManyMatches(ctx context.Context, pool *pgxpool.Pool) int64 {
	file := func(name string) devseed.File {
		segs := devseed.Sentences(0, sharedSentences)
		for i := 0; i < 35; i++ {
			segs = append(segs, fmt.Sprintf("Paragraph %d of %s covers one more detail.", i+1, name))
		}
		return devseed.File{Name: name, Segments: segs, Scenarios: []devseed.Scenario{
			devseed.WithText(translating, devseed.TextPlan{Filled: 6}),
		}}
	}
	var files []devseed.File
	for _, n := range []string{"manual.txt", "faq.txt", "release-notes.txt", "help-center.txt", "onboarding.txt", "pricing.txt"} {
		files = append(files, file(n))
	}
	res := devseed.Run(devseed.Spec{
		ProjectName: matchesProjectName, TargetLangs: []string{"de"}, Steps: steps, Translations: true, Files: files,
	})
	if _, err := pool.Exec(ctx, `DELETE FROM task_views WHERE project_id = $1`, res.ProjectID); err != nil {
		log.Fatalf("clear old views: %v", err)
	}
	// A hash of the file and position picks one of the 52 values 50–101 %,
	// or none for about a fifth of the segments.
	if _, err := pool.Exec(ctx, `
		UPDATE translations t SET tm_match_percent = CASE
			WHEN abs(hashtext('none:' || f.name || s.position)) % 5 = 0 THEN NULL
			ELSE (50 + abs(hashtext(f.name || ':' || s.position)) % 52)::smallint END
		FROM segments s JOIN files f ON f.id = s.file_id
		WHERE s.id = t.segment_id AND f.project_id = $1`, res.ProjectID); err != nil {
		log.Fatalf("set TM matches: %v", err)
	}
	return res.ProjectID
}
