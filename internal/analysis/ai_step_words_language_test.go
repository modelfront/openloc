package analysis_test

import (
	"context"
	"encoding/json"
	"testing"

	"openloc/internal/analysis"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// A job counts only the AI steps that run for its language: the ones it has a
// task for. A job with no tasks yet counts every AI step of the workflow.
func TestAnalysisWorker_AIStepWordsFollowStepLanguages(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	tenant := testutil.SeedTenant(t, q, "ana-ai-lang")
	project := testutil.SeedProject(t, q, tenant.ID, "ana-ai-lang-project", "en", []string{"de", "fr"})
	file := testutil.SeedFile(t, q, project.ID, "ana-ai-lang.txt", db.FileFormatTxt)
	de := testutil.SeedJob(t, q, file.ID, "de")
	fr := testutil.SeedJob(t, q, file.ID, "fr")
	router := testutil.SeedAIRouter(t, q, tenant.ID, "QE", nil)
	testutil.SeedWorkflow(t, q, project.SettingsProfileID, de.ID,
		testutil.WorkflowStepSpec{Name: "Translation", Status: "in_progress"},
		testutil.WorkflowStepSpec{Name: "AI review", StepType: "ai", RouterID: &router.ID, Status: "pending"},
		testutil.WorkflowStepSpec{Name: "AI QA", StepType: "ai", RouterID: &router.ID, Status: "pending"},
	)
	// AI QA runs for FR only, so the DE job has no task for it.
	if _, err := pool.Exec(ctx, `
		UPDATE workflow_steps SET language_scope = 'only', scope_languages = '{fr}'
		WHERE settings_profile_id = $1 AND name = 'AI QA'`, project.SettingsProfileID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		DELETE FROM job_step_assignments jsa USING workflow_steps ws
		WHERE ws.id = jsa.workflow_step_id AND jsa.job_id = $1 AND ws.name = 'AI QA'`, de.ID); err != nil {
		t.Fatal(err)
	}

	var analysisID int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO analyses (tenant_id, project_id, name, source_language, job_ids)
		VALUES ($1, $2, 'ai-steps-lang', 'en', ARRAY[$3::bigint, $4::bigint])
		RETURNING id`, tenant.ID, project.ID, de.ID, fr.ID).Scan(&analysisID); err != nil {
		t.Fatal(err)
	}
	if err := newService(pool, q).Run(ctx, analysisID, tenant.ID); err != nil {
		t.Fatalf("worker Run: %v", err)
	}
	breakdowns, err := q.ListJobAnalysisByAnalysis(ctx, analysisID)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int64][]string{de.ID: {"AI review"}, fr.ID: {"AI review", "AI QA"}}
	if len(breakdowns) != len(want) {
		t.Fatalf("breakdowns = %d, want %d", len(breakdowns), len(want))
	}
	for _, b := range breakdowns {
		var got []analysis.AIStepWords
		if err := json.Unmarshal(b.AiStepWords, &got); err != nil {
			t.Fatalf("ai_step_words %s: %v", b.AiStepWords, err)
		}
		names := make([]string, len(got))
		for i, g := range got {
			names[i] = g.Name
		}
		if b.JobID == nil {
			t.Fatal("breakdown without a job")
		}
		if w := want[*b.JobID]; len(names) != len(w) || (len(w) > 0 && names[0] != w[0]) || (len(w) > 1 && names[1] != w[1]) {
			t.Errorf("job %d: AI steps %v, want %v", *b.JobID, names, w)
		}
	}
}
