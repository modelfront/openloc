package main

import (
	"context"
	"fmt"
	"log"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/settings"
	"openloc/internal/wordcount"
)

// demoProjectRows is what createDemoProject wrote.
type demoProjectRows struct {
	profileID int64
	steps     []db.WorkflowStep
	projectID int64
}

// createDemoProject writes a demo project with its own settings profile and
// the default workflow; createDemoFile adds its files.
func createDemoProject(ctx context.Context, q *db.Queries, tenantID, userID int64, name, source string, targets []string) (demoProjectRows, error) {
	profile, err := settings.CreateProfileFor(ctx, q, db.CreateSettingsProfileParams{TenantID: tenantID, FuzzyThreshold: 0.75}, source)
	if err != nil {
		return demoProjectRows{}, fmt.Errorf("create settings profile: %w", err)
	}
	if err := settings.CreateDefaultWorkflowSteps(ctx, q, tenantID, profile.ID); err != nil {
		return demoProjectRows{}, fmt.Errorf("create workflow steps: %w", err)
	}
	steps, err := q.ListSettingsWorkflowSteps(ctx, profile.ID)
	if err != nil || len(steps) == 0 {
		return demoProjectRows{}, fmt.Errorf("list workflow steps (%d): %v", len(steps), err)
	}
	project, err := q.CreateProject(ctx, db.CreateProjectParams{
		Name: name, SourceLanguage: source, TargetLanguages: targets,
		TenantID: tenantID, SettingsProfileID: profile.ID,
		Status: db.ProjectStatusInProgress, CreatedBy: auth.UserIDPtr(userID),
	})
	if err != nil {
		return demoProjectRows{}, fmt.Errorf("create project: %w", err)
	}
	return demoProjectRows{profileID: profile.ID, steps: steps, projectID: project.ID}, nil
}

// createDemoFile writes one file of a demo project and returns its id. The
// storage_path is a placeholder, so the file is not S3-exportable.
func createDemoFile(ctx context.Context, q *db.Queries, projectID int64, name string, format db.FileFormat, storagePath string, segmentCount int) (int64, error) {
	file, err := q.CreateFile(ctx, db.CreateFileParams{
		ProjectID: projectID, Name: name, Format: format,
		StoragePath: storagePath, SegmentCount: int32(segmentCount),
	})
	if err != nil {
		return 0, fmt.Errorf("create file: %w", err)
	}
	return file.ID, nil
}

// insertDemoSegment writes one plain segment of a demo file at pos and returns
// its id and word count. The caller writes its translations.
func insertDemoSegment(ctx context.Context, tx pgx.Tx, fileID int64, pos int, text string) (int64, int, error) {
	wc := wordcount.CountWords(text, wordcount.Options{})
	var segID int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO segments (file_id, source_text, position, word_count) VALUES ($1, $2, $3, $4) RETURNING id`,
		fileID, text, pos, wc,
	).Scan(&segID); err != nil {
		return 0, 0, fmt.Errorf("insert segment %d: %w", pos, err)
	}
	return segID, wc, nil
}

// demoCreator writes one demo project inside the transaction it is given and
// returns the project's id.
type demoCreator func(ctx context.Context, q *db.Queries, tx pgx.Tx, tenantID int64) (int64, error)

// healSecondOrgDemo creates a demo project in the "acme" org unless a project
// named `name` is already there. Everything is written in one transaction, so
// a failed run leaves nothing half-made for the next one to skip over.
// `label` names the demo in the seed log.
func healSecondOrgDemo(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, label, name string, create demoCreator) {
	tenant, err := q.GetTenantBySlug(ctx, "acme")
	if err != nil {
		log.Printf("⚠ %s skipped, no second org: %v", label, err)
		return
	}
	projects, err := q.ListProjects(ctx, tenant.ID)
	if err != nil {
		log.Printf("⚠ %s: list projects: %v", label, err)
		return
	}
	for _, p := range projects {
		if p.Name == name {
			log.Printf("✓ %s already present (%s, project %d)", label, tenant.Name, p.ID)
			return
		}
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		log.Printf("⚠ %s: begin: %v", label, err)
		return
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after Commit
	projectID, err := create(ctx, q.WithTx(tx), tx, tenant.ID)
	if err != nil {
		log.Printf("⚠ %s not created: %v", label, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		log.Printf("⚠ %s: commit: %v", label, err)
		return
	}
	log.Printf("✓ %s created in %s (project %d)", label, tenant.Name, projectID)
}
