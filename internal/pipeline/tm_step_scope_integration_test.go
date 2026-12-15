package pipeline_test

import (
	"context"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

// Pre-translation approves or locks a clean 100% TM match only as the job's
// current step says; with no workflow the first-step default approves it.
func TestIntegrationTranslateFile_ExactMatchFollowsStepScope(t *testing.T) {
	cases := []struct {
		name       string
		scope      string // "" seeds no workflow
		wantStatus db.TranslationStatus
		wantLocked bool
	}{
		{name: "no workflow: the default approves it", wantStatus: db.TranslationStatusApproved},
		{name: "a step that does not approve 100% leaves it for review", scope: `{"approve_types":["ice"]}`, wantStatus: db.TranslationStatusNeedsReview},
		{name: "a step that locks 100% approves and locks it", scope: `{"lock_types":["exact_tm"]}`, wantStatus: db.TranslationStatusApproved, wantLocked: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pool, q, cleanup := testutil.SetupTestDB(t)
			defer cleanup()
			ctx := context.Background()

			tenant := testutil.SeedTenant(t, q, "ScopeCorp")
			tm := testutil.SeedTMWithLangs(t, q, tenant.ID, "Main", "en", []string{"fr"})
			project := testutil.SeedProject(t, q, tenant.ID, "Scope", "en", []string{"fr"})
			testutil.SeedTMAssignment(t, q, project.SettingsProfileID, tm.ID, "read_write", 0)
			testutil.SeedTMEntry(t, q, tm.ID, "en", "fr", "Reset your password.", "Réinitialisez votre mot de passe.")
			file := testutil.SeedFile(t, q, project.ID, "doc.txt", db.FileFormatTxt)
			seg := testutil.SeedSegment(t, q, file.ID, "Reset your password.", 1)
			tr := testutil.SeedTranslation(t, q, seg.ID, "fr", db.TranslationStatusNeedsReview)
			if tc.scope != "" {
				job := testutil.SeedJob(t, q, file.ID, "fr")
				testutil.SeedWorkflow(t, q, project.SettingsProfileID, job.ID,
					testutil.WorkflowStepSpec{Name: "Translation", Status: "in_progress", Scope: tc.scope})
			}

			svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil)
			if _, err := svc.TranslateFile(ctx, tenant.ID, file.ID, "en", "fr", nil, pipeline.TranslatePhases{UseTM: true}); err != nil {
				t.Fatalf("TranslateFile: %v", err)
			}
			got, err := q.GetTranslationBySegmentAndLang(ctx, db.GetTranslationBySegmentAndLangParams{SegmentID: seg.ID, TargetLanguage: "fr"})
			if err != nil || got.ID != tr.ID {
				t.Fatalf("translation: %v", err)
			}
			if got.ActiveText == nil || *got.ActiveText != "Réinitialisez votre mot de passe." {
				t.Fatalf("fill = %v, want the TM's exact match", got.ActiveText)
			}
			if got.Status != tc.wantStatus || got.Locked != tc.wantLocked {
				t.Errorf("status %s locked %v, want %s locked %v", got.Status, got.Locked, tc.wantStatus, tc.wantLocked)
			}
		})
	}
}

// With no task in progress, pre-translation follows the job's own first step,
// not a first step of the project that runs only for another language.
func TestIntegrationTranslateFile_NoCurrentStepFollowsJobsFirstStep(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	tenant := testutil.SeedTenant(t, q, "ScopeLangCorp")
	tm := testutil.SeedTMWithLangs(t, q, tenant.ID, "Main", "en", []string{"fr"})
	project := testutil.SeedProject(t, q, tenant.ID, "ScopeLang", "en", []string{"fr", "de"})
	testutil.SeedTMAssignment(t, q, project.SettingsProfileID, tm.ID, "read_write", 0)
	testutil.SeedTMEntry(t, q, tm.ID, "en", "fr", "Reset your password.", "Réinitialisez votre mot de passe.")
	file := testutil.SeedFile(t, q, project.ID, "doc.txt", db.FileFormatTxt)
	seg := testutil.SeedSegment(t, q, file.ID, "Reset your password.", 1)
	testutil.SeedTranslation(t, q, seg.ID, "fr", db.TranslationStatusNeedsReview)

	// Step 0 runs for DE only and leaves a 100% match for review; the FR job's
	// first step is step 1, which locks it. Neither job has a task in progress.
	deJob := testutil.SeedJob(t, q, file.ID, "de")
	frJob := testutil.SeedJob(t, q, file.ID, "fr")
	testutil.SeedWorkflow(t, q, project.SettingsProfileID, deJob.ID,
		testutil.WorkflowStepSpec{Name: "DE prep", Status: "pending", Scope: `{"approve_types":["ice"]}`},
		testutil.WorkflowStepSpec{Name: "Translation", Status: "pending", Scope: `{"lock_types":["exact_tm"]}`},
	)
	var prepID, translationID int64
	if err := pool.QueryRow(ctx, `
		SELECT (SELECT id FROM workflow_steps WHERE settings_profile_id = $1 AND name = 'DE prep'),
		       (SELECT id FROM workflow_steps WHERE settings_profile_id = $1 AND name = 'Translation')`,
		project.SettingsProfileID).Scan(&prepID, &translationID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE workflow_steps SET language_scope = 'only', scope_languages = '{de}' WHERE id = $1`, prepID); err != nil {
		t.Fatal(err)
	}
	testutil.AssignStep(t, q, frJob.ID, translationID, testutil.WorkflowStepSpec{Status: "pending"})

	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil)
	if _, err := svc.TranslateFile(ctx, tenant.ID, file.ID, "en", "fr", nil, pipeline.TranslatePhases{UseTM: true}); err != nil {
		t.Fatalf("TranslateFile: %v", err)
	}
	got, err := q.GetTranslationBySegmentAndLang(ctx, db.GetTranslationBySegmentAndLangParams{SegmentID: seg.ID, TargetLanguage: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != db.TranslationStatusApproved || !got.Locked {
		t.Errorf("status %s locked %v, want approved and locked by the FR job's first step", got.Status, got.Locked)
	}
}
