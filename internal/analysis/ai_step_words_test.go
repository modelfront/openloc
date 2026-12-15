package analysis_test

import (
	"context"
	"encoding/json"
	"testing"

	"openloc/internal/analysis"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// A saved analysis records, per AI step of the job's workflow, the words its
// scope would send to the AI. A human step gets no entry.
func TestAnalysisWorker_AIStepWords(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	tenant := testutil.SeedTenant(t, q, "ana-ai")
	project := testutil.SeedProject(t, q, tenant.ID, "ana-ai-project", "en", []string{"de"})
	file := testutil.SeedFile(t, q, project.ID, "ana-ai.txt", db.FileFormatTxt)
	job := testutil.SeedJob(t, q, file.ID, "de")
	router := testutil.SeedAIRouter(t, q, tenant.ID, "QE", nil)
	testutil.SeedWorkflow(t, q, project.SettingsProfileID, job.ID,
		testutil.WorkflowStepSpec{Name: "Translation", Status: "in_progress"},
		testutil.WorkflowStepSpec{Name: "AI review", StepType: "ai", RouterID: &router.ID, Status: "pending"},
		testutil.WorkflowStepSpec{Name: "AI QA", StepType: "ai", RouterID: &router.ID, Status: "pending", Scope: `{}`},
		testutil.WorkflowStepSpec{Name: "AI terms", StepType: "ai", RouterID: &router.ID, Status: "pending", Scope: `{"confirmed": "score"}`},
	)

	// 3 words each: MT, a fuzzy TM match, an exact TM match, a person's text,
	// a locked MT row, a row with no text, and an approved MT row.
	rows := []struct {
		origin   *string
		match    *int16
		text     *string
		editedBy bool
		locked   bool
		approved bool
	}{
		{origin: strp("mt"), text: strp("a")},
		{origin: strp("tm"), match: int16p(90), text: strp("b")},
		{origin: strp("tm"), match: int16p(100), text: strp("c")},
		{origin: strp("mt"), text: strp("d"), editedBy: true},
		{origin: strp("mt"), text: strp("e"), locked: true},
		{},
		{origin: strp("mt"), text: strp("f"), approved: true},
	}
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "o@ana.com", "pass", "owner")
	for i, r := range rows {
		seg := testutil.SeedSegment(t, q, file.ID, "one two three", int32(i))
		if _, err := pool.Exec(ctx, `UPDATE segments SET word_count = 3 WHERE id = $1`, seg.ID); err != nil {
			t.Fatal(err)
		}
		status := "needs_review"
		if r.approved {
			status = "approved"
		}
		var editor *int64
		if r.editedBy {
			editor = &owner.ID
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO translations (segment_id, target_language, status, origin, tm_match_percent, active_text, edited_by, locked)
			VALUES ($1, 'de', $7::translation_status, $2::translation_origin, $3, $4, $5, $6)`,
			seg.ID, r.origin, r.match, r.text, editor, r.locked, status); err != nil {
			t.Fatalf("seed translation %d: %v", i, err)
		}
	}

	var analysisID int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO analyses (tenant_id, project_id, name, source_language, job_ids)
		VALUES ($1, $2, 'ai-steps', 'en', ARRAY[$3::bigint])
		RETURNING id`, tenant.ID, project.ID, job.ID).Scan(&analysisID); err != nil {
		t.Fatal(err)
	}
	if err := newService(pool, q).Run(ctx, analysisID, tenant.ID); err != nil {
		t.Fatalf("worker Run: %v", err)
	}
	breakdowns, err := q.ListJobAnalysisByAnalysis(ctx, analysisID)
	if err != nil || len(breakdowns) != 1 {
		t.Fatalf("breakdowns: %v (%d)", err, len(breakdowns))
	}
	var got []analysis.AIStepWords
	if err := json.Unmarshal(breakdowns[0].AiStepWords, &got); err != nil {
		t.Fatalf("ai_step_words %s: %v", breakdowns[0].AiStepWords, err)
	}
	// The default AI scope leaves out the person's text (9 words); an empty
	// scope takes it too (12), and one that scores confirmed segments the
	// approved row as well (15). Locked rows and rows with no text never go
	// to the AI.
	want := map[string]int64{"AI review": 9, "AI QA": 12, "AI terms": 15}
	if len(got) != len(want) {
		t.Fatalf("ai_step_words = %+v, want one entry per AI step", got)
	}
	for _, g := range got {
		if g.Words != want[g.Name] {
			t.Errorf("%s: words = %d, want %d", g.Name, g.Words, want[g.Name])
		}
	}
}

func strp(s string) *string { return &s }
func int16p(v int16) *int16 { return &v }
