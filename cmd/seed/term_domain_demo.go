package main

import (
	"context"
	"fmt"
	"log"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/label"
	"openloc/internal/ptr"
	"openloc/internal/settings"
	"openloc/internal/terminology"
)

// The term domain demo: "bank" has two concepts, Finance (Bank) and Geography
// (Ufer, with Bank forbidden). The en→de project carries the Domain label
// Finance, and its QA profile has the terminology check's "Match term domain"
// on, so QA and the editor check only the Finance translation.
const (
	termDomainProjectName = "Term domain demo"
	termDomainQAProfile   = "Term domain QA"
	termDomainTermBase    = "Banking (en→de)"
	termDomainProjectTag  = "Finance"
	termDomainFileName    = "banking.txt"
)

// termDomainSegments: the first has a finished target that is right for
// Finance and wrong for Geography; the second is empty, for F8; the third uses
// the Geography term, so QA names the other domain and the Finance term.
var termDomainSegments = []struct{ source, target string }{
	{"Transfer the money to your bank.", "Überweisen Sie das Geld an Ihre Bank."},
	{"Open a bank account today.", ""},
	{"Call your bank before you travel.", "Rufen Sie vor der Reise Ihr Ufer an."},
}

// healTermDomainDemo creates the demo in the main org unless a project by its
// name is already there, in one transaction.
func healTermDomainDemo(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, tenantID, userID int64) {
	if p, ok := findProjectByName(ctx, q, tenantID, termDomainProjectName); ok {
		log.Printf("✓ Term domain demo already present (project %d)", p.ID)
		return
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		log.Printf("⚠ Term domain demo: begin: %v", err)
		return
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after Commit
	projectID, err := createTermDomainDemo(ctx, q.WithTx(tx), tx, tenantID, userID)
	if err != nil {
		log.Printf("⚠ Term domain demo not created: %v", err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		log.Printf("⚠ Term domain demo: commit: %v", err)
		return
	}
	log.Printf("✓ Term domain demo created (project %d)", projectID)
}

func findProjectByName(ctx context.Context, q *db.Queries, tenantID int64, name string) (db.Project, bool) {
	projects, err := q.ListProjects(ctx, tenantID)
	if err != nil {
		log.Printf("⚠ Could not check projects: %v", err)
		return db.Project{}, false
	}
	for _, p := range projects {
		if p.Name == name {
			return p, true
		}
	}
	return db.Project{}, false
}

func createTermDomainDemo(ctx context.Context, q *db.Queries, tx pgx.Tx, tenantID, userID int64) (int64, error) {
	source, target := "en", "de"

	base, err := q.CreateTermBase(ctx, db.CreateTermBaseParams{
		TenantID: tenantID, Name: termDomainTermBase, SourceLanguage: source,
		Description: "One source term in two domains", CreatedBy: auth.UserIDPtr(userID),
	})
	if err != nil {
		return 0, fmt.Errorf("create term base: %w", err)
	}
	for _, ci := range []terminology.ConceptInput{
		{Domain: "Finance", Terms: []terminology.ConceptTermInput{
			{Language: source, Text: "bank", Status: "approved"}, {Language: target, Text: "Bank", Status: "approved"}}},
		{Domain: "Geography", Terms: []terminology.ConceptTermInput{
			{Language: source, Text: "bank", Status: "approved"}, {Language: target, Text: "Ufer", Status: "approved"},
			{Language: target, Text: "Bank", Status: "forbidden"}}},
	} {
		if _, err := terminology.CreateConcept(ctx, q, base, ci, nil); err != nil {
			return 0, fmt.Errorf("create concept: %w", err)
		}
	}
	if err := q.SyncTermBaseTargetLanguages(ctx, base.ID); err != nil {
		return 0, fmt.Errorf("sync term base languages: %w", err)
	}

	qaProfile, err := q.CreateQAProfile(ctx, db.CreateQAProfileParams{
		TenantID: tenantID, Name: termDomainQAProfile, Description: "Terminology with Match term domain on",
	})
	if err != nil {
		return 0, fmt.Errorf("create QA profile: %w", err)
	}
	for _, r := range []struct{ checkType, config string }{
		{"terminology", `{"match_domain":true}`},
		{"forbidden_terms", `{}`},
	} {
		if _, err := q.UpsertQARule(ctx, db.UpsertQARuleParams{
			ProfileID: qaProfile.ID, CheckType: r.checkType, Enabled: true, Severity: "error", Config: []byte(r.config),
		}); err != nil {
			return 0, fmt.Errorf("create QA rule %s: %w", r.checkType, err)
		}
	}

	profile, err := settings.CreateProfileFor(ctx, q, db.CreateSettingsProfileParams{
		TenantID: tenantID, FuzzyThreshold: 0.75, QaProfileID: ptr.To(qaProfile.ID),
	}, source)
	if err != nil {
		return 0, fmt.Errorf("create settings profile: %w", err)
	}
	if _, err := q.CreateSettingsTermAssignment(ctx, db.CreateSettingsTermAssignmentParams{
		SettingsProfileID: profile.ID, TermBaseID: base.ID,
		SourceLanguage: source, TargetLanguage: target, Mode: "read", Priority: 1,
	}); err != nil {
		return 0, fmt.Errorf("assign term base: %w", err)
	}
	if err := settings.CreateDefaultWorkflowSteps(ctx, q, tenantID, profile.ID); err != nil {
		return 0, fmt.Errorf("create workflow steps: %w", err)
	}
	steps, err := q.ListSettingsWorkflowSteps(ctx, profile.ID)
	if err != nil || len(steps) == 0 {
		return 0, fmt.Errorf("list workflow steps (%d): %v", len(steps), err)
	}
	project, err := q.CreateProject(ctx, db.CreateProjectParams{
		Name: termDomainProjectName, SourceLanguage: source, TargetLanguages: []string{target},
		TenantID: tenantID, SettingsProfileID: profile.ID,
		Status: db.ProjectStatusInProgress, CreatedBy: auth.UserIDPtr(userID),
	})
	if err != nil {
		return 0, fmt.Errorf("create project: %w", err)
	}
	if err := pickProjectDomain(ctx, q, tenantID, project.ID, termDomainProjectTag); err != nil {
		return 0, err
	}

	// storage_path is a placeholder — the file is not S3-exportable.
	file, err := q.CreateFile(ctx, db.CreateFileParams{
		ProjectID: project.ID, Name: termDomainFileName, Format: db.FileFormatTxt,
		StoragePath: fmt.Sprintf("seed/term-domain-demo-%d.txt", project.ID), SegmentCount: int32(len(termDomainSegments)),
	})
	if err != nil {
		return 0, fmt.Errorf("create file: %w", err)
	}
	words := 0
	for pos, s := range termDomainSegments {
		segID, wc, err := insertDemoSegment(ctx, tx, file.ID, pos, s.source)
		if err != nil {
			return 0, err
		}
		words += wc
		tr, err := q.CreateTranslation(ctx, db.CreateTranslationParams{
			SegmentID: segID, TargetLanguage: target, Status: db.TranslationStatusNeedsReview,
		})
		if err != nil {
			return 0, fmt.Errorf("insert translation: %w", err)
		}
		if s.target != "" {
			if _, err := q.UpdateTranslationHuman(ctx, db.UpdateTranslationHumanParams{ID: tr.ID, HumanText: ptr.To(s.target)}); err != nil {
				return 0, fmt.Errorf("set target: %w", err)
			}
		}
	}
	job, err := q.CreateJob(ctx, db.CreateJobParams{FileID: file.ID, TargetLanguage: target, WordCount: int32(words)})
	if err != nil {
		return 0, fmt.Errorf("create job: %w", err)
	}
	if _, err := startDemoJob(ctx, q, job.ID, steps, userID); err != nil {
		return 0, err
	}
	return project.ID, nil
}

// pickProjectDomain gives the project the Domain label value, adding the value
// when the org does not have it yet.
func pickProjectDomain(ctx context.Context, q *db.Queries, tenantID, projectID int64, value string) error {
	valueID, err := ensureDomainValue(ctx, q, tenantID, value)
	if err != nil {
		return err
	}
	return label.ReplaceProjectPicks(ctx, q, tenantID, projectID, []int64{valueID})
}

// ensureDomainValue is the id of the org's Domain value, adding it when missing.
func ensureDomainValue(ctx context.Context, q *db.Queries, tenantID int64, value string) (int64, error) {
	pick, err := ensureLabelValue(ctx, q, tenantID, func(l label.Label) bool { return l.SystemKey == label.DomainKey }, value)
	return pick.LabelValueID, err
}
