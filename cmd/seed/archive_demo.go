package main

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/projectevents"
)

// The archive demo: an on-hold en→de project with a file, machine
// translations and an open task, archived. It shows under the project list's
// Status: Archived, its editor is read-only, its task is off the Tasks page,
// and Unarchive gives it back as On hold.
//
// It lives in the second org, like the other feature demos.
const archiveDemoProjectName = "Archive demo — spring campaign"

var archiveDemoSegments = [][2]string{
	{"The spring sale starts on Monday.", "Der Frühjahrsverkauf beginnt am Montag."},
	{"Free shipping on every order.", "Kostenloser Versand für jede Bestellung."},
	{"The offer ends on March 31.", "Das Angebot endet am 31. März."},
}

func healArchiveDemo(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, userID int64) {
	healSecondOrgDemo(ctx, q, pool, "Archive demo", archiveDemoProjectName,
		func(ctx context.Context, q *db.Queries, tx pgx.Tx, tenantID int64) (int64, error) {
			return createArchiveDemo(ctx, q, tx, tenantID, userID)
		})
}

func createArchiveDemo(ctx context.Context, q *db.Queries, tx pgx.Tx, tenantID, userID int64) (int64, error) {
	target := "de"
	demo, err := createDemoProject(ctx, q, tenantID, userID, archiveDemoProjectName, "en", []string{target})
	if err != nil {
		return 0, err
	}
	fileID, err := createDemoFile(ctx, q, demo.projectID, "spring-campaign.txt", db.FileFormatTxt,
		fmt.Sprintf("seed/archive-demo-%d.txt", demo.projectID), len(archiveDemoSegments))
	if err != nil {
		return 0, err
	}
	words := 0
	for pos, s := range archiveDemoSegments {
		segID, wc, err := insertDemoSegment(ctx, tx, fileID, pos, s[0])
		if err != nil {
			return 0, err
		}
		words += wc
		if _, err := tx.Exec(ctx,
			`INSERT INTO translations (segment_id, target_language, status, active_text, origin)
			 VALUES ($1, $2, 'needs_review', $3, 'mt')`,
			segID, target, s[1],
		); err != nil {
			return 0, fmt.Errorf("insert translation %d: %w", pos, err)
		}
	}
	job, err := q.CreateJob(ctx, db.CreateJobParams{FileID: fileID, TargetLanguage: target, WordCount: int32(words)})
	if err != nil {
		return 0, fmt.Errorf("create job: %w", err)
	}
	if _, err := startDemoJob(ctx, q, job.ID, demo.steps, userID); err != nil {
		return 0, err
	}
	if _, err := q.UpdateProjectMetadata(ctx, db.UpdateProjectMetadataParams{
		ID: demo.projectID, TenantID: tenantID,
		Status: db.NullProjectStatus{ProjectStatus: db.ProjectStatusOnHold, Valid: true},
	}); err != nil {
		return 0, fmt.Errorf("put on hold: %w", err)
	}
	if _, err := q.SetProjectArchived(ctx, db.SetProjectArchivedParams{
		Archived: true, ID: demo.projectID, TenantID: tenantID,
	}); err != nil {
		return 0, fmt.Errorf("archive: %w", err)
	}
	user, err := q.GetUser(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("get user: %w", err)
	}
	if err := projectevents.EmitInTx(ctx, q, projectevents.Event{
		ProjectID: demo.projectID, TenantID: tenantID, Type: projectevents.TypeProjectArchived,
		ActorID: &userID, ActorName: user.Name,
		Details: map[string]any{"status": string(db.ProjectStatusOnHold)},
	}); err != nil {
		return 0, fmt.Errorf("record archived event: %w", err)
	}
	return demo.projectID, nil
}
