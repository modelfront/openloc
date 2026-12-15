package main

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
)

// The reverse TM demo: a de→en project whose only TM is en→de, so the TM
// serves it in the reverse language pair. Its first segment is an exact
// match of a stored German target, its second a fuzzy one, its third has
// none: the editor's TM matches show the first two marked Reversed, and
// Apply TM fills them for review.
//
// It lives in the second org, like the other feature demos.
const (
	reverseTMDemoProjectName = "Reverse TM demo — German to English"
	reverseTMDemoTMName      = "Reverse TM demo — English to German"
)

var reverseTMDemoEntries = [][2]string{
	{"Reset your password.", "Setzen Sie Ihr Passwort zurück."},
	{"Open the settings page and check your account.", "Öffnen Sie die Einstellungen und prüfen Sie Ihr Konto."},
}

var reverseTMDemoSegments = []string{
	"Setzen Sie Ihr Passwort zurück.",
	"Öffnen Sie die Einstellungen und prüfen Sie Ihr Profil.",
	"Vielen Dank für Ihre Bestellung.",
}

func healReverseTMDemo(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, userID int64) {
	healSecondOrgDemo(ctx, q, pool, "Reverse TM demo", reverseTMDemoProjectName,
		func(ctx context.Context, q *db.Queries, tx pgx.Tx, tenantID int64) (int64, error) {
			return createReverseTMDemo(ctx, q, tx, tenantID, userID)
		})
}

func createReverseTMDemo(ctx context.Context, q *db.Queries, tx pgx.Tx, tenantID, userID int64) (int64, error) {
	tmSource := "en"
	tm, err := q.CreateTMCollection(ctx, db.CreateTMCollectionParams{
		Name: reverseTMDemoTMName, TenantID: tenantID, SourceLanguage: &tmSource, TargetLanguages: []string{"de"},
		CreatedBy: auth.UserIDPtr(userID),
	})
	if err != nil {
		return 0, fmt.Errorf("create TM: %w", err)
	}
	for _, e := range reverseTMDemoEntries {
		if _, err := q.InsertTM(ctx, db.InsertTMParams{
			TmID: tm.ID, SourceLanguage: "en", TargetLanguage: "de", SourceText: e[0], TargetText: e[1], CreatedBy: "seed",
		}); err != nil {
			return 0, fmt.Errorf("TM entry %q: %w", e[0], err)
		}
	}

	target := "en"
	demo, err := createDemoProject(ctx, q, tenantID, userID, reverseTMDemoProjectName, "de", []string{target})
	if err != nil {
		return 0, err
	}
	if _, err := q.CreateSettingsTMAssignment(ctx, db.CreateSettingsTMAssignmentParams{
		SettingsProfileID: demo.profileID, TmID: tm.ID, Mode: "read", Priority: 0,
	}); err != nil {
		return 0, fmt.Errorf("assign TM: %w", err)
	}
	fileID, err := createDemoFile(ctx, q, demo.projectID, "account-help.txt", db.FileFormatTxt,
		fmt.Sprintf("seed/reverse-tm-demo-%d.txt", demo.projectID), len(reverseTMDemoSegments))
	if err != nil {
		return 0, err
	}
	words := 0
	for pos, text := range reverseTMDemoSegments {
		segID, wc, err := insertDemoSegment(ctx, tx, fileID, pos, text)
		if err != nil {
			return 0, err
		}
		words += wc
		if _, err := q.CreateTranslation(ctx, db.CreateTranslationParams{
			SegmentID: segID, TargetLanguage: target, Status: db.TranslationStatusNeedsReview,
		}); err != nil {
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
	return demo.projectID, nil
}
