package pipeline_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

const (
	creatorAna  = "Ana <ana@example.com>"
	creatorBen  = "Ben <ben@example.com>"
	creatorCleo = "Cleo <cleo@example.com>"
)

// editorTMEntry is the creator and dates of one editor entry.
type editorTMEntry struct {
	createdBy, updatedBy string
	createdAt            time.Time
}

// editorEntry reads the editor entry of a source with the given status
// (pending entries of every project), failing unless there is exactly one.
func editorEntry(t *testing.T, ctx context.Context, pool *pgxpool.Pool, tmID int64, source string, status db.TmEntryStatus) (editorTMEntry, bool) {
	t.Helper()
	rows, err := pool.Query(ctx, `SELECT created_by, updated_by, created_at FROM translation_memory
		WHERE tm_id = $1 AND source_hash = md5($2) AND status = $3 AND origin = 'editor'`, tmID, source, status)
	if err != nil {
		t.Fatalf("read %s entry %q: %v", status, source, err)
	}
	defer rows.Close()
	var got []editorTMEntry
	for rows.Next() {
		var e editorTMEntry
		if err := rows.Scan(&e.createdBy, &e.updatedBy, &e.createdAt); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got = append(got, e)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	if len(got) > 1 {
		t.Fatalf("%s entries for %q = %+v, want at most one", status, source, got)
	}
	if len(got) == 0 {
		return editorTMEntry{}, false
	}
	return got[0], true
}

// upsertOne writes one editor entry as a confirm (pending) or a completion
// (confirmed) does.
func upsertOne(t *testing.T, ctx context.Context, q db.Querier, tmID, projectID int64, source, target, by string, status db.TmEntryStatus) {
	t.Helper()
	if _, err := q.UpsertTMPipelineEntry(ctx, db.UpsertTMPipelineEntryParams{
		TmID: tmID, SourceLanguage: "en", TargetLanguage: "es", SourceText: source, TargetText: target,
		UpdatedBy: by, Status: status, ProjectID: &projectID,
	}); err != nil {
		t.Fatalf("upsert %s %q: %v", status, source, err)
	}
}

// upsertMany writes editor entries in one statement, as job completion does.
func upsertMany(t *testing.T, ctx context.Context, q db.Querier, tmID, projectID int64, sources, targets []string, by string, status db.TmEntryStatus) {
	t.Helper()
	blank := make([]string, len(sources))
	if _, err := q.UpsertTMPipelineEntries(ctx, db.UpsertTMPipelineEntriesParams{
		SourceTexts: sources, TargetTexts: targets,
		SourceRichTexts: blank, TargetRichTexts: blank, PrevSourceHashes: blank, NextSourceHashes: blank,
		TmID: tmID, SourceLanguage: "en", TargetLanguage: "es", Status: status,
		ProjectID: &projectID, UpdatedBy: by, ChangeReason: "feedback_bulk",
	}); err != nil {
		t.Fatalf("batch upsert %s: %v", status, err)
	}
}

// The first confirm in a project names its person as the pending entry's
// creator; a later confirm by someone else changes only the last editor.
func TestIntegrationTMWriteBack_PendingEntryKeepsItsFirstConfirmer(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, q, "CreatorCorp")
	tmID, projectID := setupTMWriteBackFixtureForTenant(t, q, tenant.ID)

	upsertOne(t, ctx, q, tmID, projectID, "Hello", "Hola", creatorAna, db.TmEntryStatusPending)
	upsertOne(t, ctx, q, tmID, projectID, "Hello", "Hola amiga", creatorBen, db.TmEntryStatusPending)

	got, ok := editorEntry(t, ctx, pool, tmID, "Hello", db.TmEntryStatusPending)
	if !ok || got.createdBy != creatorAna || got.updatedBy != creatorBen {
		t.Fatalf("pending entry = %+v (found %v); want created by Ana, last changed by Ben", got, ok)
	}
}

// Job completion carries the pending entry's creator to the shared entry it
// inserts, one entry at a time and many in one statement, and dates it at
// completion. A pending entry with no creator gives none; with no
// pending entry the person completing is the creator; a shared entry that
// exists keeps its own creator and date.
func TestIntegrationTMWriteBack_CompletionCarriesThePendingCreator(t *testing.T) {
	for _, batch := range []bool{false, true} {
		name := "one"
		if batch {
			name = "batch"
		}
		t.Run(name, func(t *testing.T) {
			pool, q, cleanup := testutil.SetupTestDB(t)
			defer cleanup()
			ctx := context.Background()
			tenant := testutil.SeedTenant(t, q, "CarryCorp")
			tmID, projectID := setupTMWriteBackFixtureForTenant(t, q, tenant.ID)

			confirmedAt := time.Date(2025, 3, 1, 9, 0, 0, 0, time.UTC)
			// Ana confirmed "Hello" in the project; a write with no person
			// wrote "Bye"; Cleo's "Thanks" is already shared, and Ana
			// confirmed it again in this project.
			upsertOne(t, ctx, q, tmID, projectID, "Hello", "Hola", creatorAna, db.TmEntryStatusPending)
			upsertOne(t, ctx, q, tmID, projectID, "Bye", "Adiós", "", db.TmEntryStatusPending)
			upsertOne(t, ctx, q, tmID, projectID, "Thanks", "Gracias", creatorCleo, db.TmEntryStatusConfirmed)
			upsertOne(t, ctx, q, tmID, projectID, "Thanks", "Muchas gracias", creatorAna, db.TmEntryStatusPending)
			if _, err := pool.Exec(ctx, `UPDATE translation_memory SET created_at = $2 WHERE tm_id = $1 AND status = 'pending'`, tmID, confirmedAt); err != nil {
				t.Fatalf("date the pending entries: %v", err)
			}
			shared, ok := editorEntry(t, ctx, pool, tmID, "Thanks", db.TmEntryStatusConfirmed)
			if !ok {
				t.Fatal("Cleo's shared \"Thanks\" entry is missing")
			}
			sharedAt := shared.createdAt
			var completedFrom time.Time
			if err := pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&completedFrom); err != nil {
				t.Fatalf("read the clock: %v", err)
			}

			// Ben completes the job.
			sources := []string{"Hello", "Bye", "Thanks", "Fresh"}
			targets := []string{"Hola", "Adiós", "Muchas gracias", "Nuevo"}
			if batch {
				upsertMany(t, ctx, q, tmID, projectID, sources, targets, creatorBen, db.TmEntryStatusConfirmed)
			} else {
				for i := range sources {
					upsertOne(t, ctx, q, tmID, projectID, sources[i], targets[i], creatorBen, db.TmEntryStatusConfirmed)
				}
			}

			for _, c := range []struct {
				source, createdBy string
				keptAt            *time.Time // nil: dated at completion
			}{
				{"Hello", creatorAna, nil},
				{"Bye", "", nil},
				{"Thanks", creatorCleo, &sharedAt},
				{"Fresh", creatorBen, nil},
			} {
				got, ok := editorEntry(t, ctx, pool, tmID, c.source, db.TmEntryStatusConfirmed)
				if !ok || got.createdBy != c.createdBy || got.updatedBy != creatorBen {
					t.Errorf("%q shared entry = %+v (found %v); want created by %q, last changed by Ben", c.source, got, ok, c.createdBy)
				}
				if c.keptAt != nil && !got.createdAt.Equal(*c.keptAt) {
					t.Errorf("%q created_at = %s, want its own %s", c.source, got.createdAt, *c.keptAt)
				}
				if c.keptAt == nil && got.createdAt.Before(completedFrom) {
					t.Errorf("%q created_at = %s, want the completion (from %s), not the pending entry's %s", c.source, got.createdAt, completedFrom, confirmedAt)
				}
				if _, pending := editorEntry(t, ctx, pool, tmID, c.source, db.TmEntryStatusPending); pending {
					t.Errorf("%q pending entry left after completion", c.source)
				}
			}
		})
	}
}
