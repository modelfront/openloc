package pipeline_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

// tmRow is one translation_memory row as the pending tests compare it.
type tmRow struct {
	status    string
	projectID int64 // 0 = none
	target    string
}

// tmRowsFor returns the TM's rows for source, ordered by status then project.
func tmRowsFor(t *testing.T, pool *pgxpool.Pool, tmID int64, source string) []tmRow {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT status::text, COALESCE(project_id, 0), target_text FROM translation_memory
		WHERE tm_id = $1 AND source_text = $2 ORDER BY status, project_id NULLS FIRST`, tmID, source)
	if err != nil {
		t.Fatalf("read TM rows: %v", err)
	}
	defer rows.Close()
	var out []tmRow
	for rows.Next() {
		var r tmRow
		if err := rows.Scan(&r.status, &r.projectID, &r.target); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

// pendingFixture is two projects of one tenant writing to the same TM, each
// with one file holding the segment "Hello".
type pendingFixture struct {
	tenantID   int64
	tm         db.TmCollection
	projects   [2]db.Project
	files      [2]db.File
	segments   [2]db.Segment
	translated [2]db.Translation
}

func newPendingFixture(t *testing.T, q db.Querier) pendingFixture {
	t.Helper()
	var f pendingFixture
	tenant := testutil.SeedTenant(t, q, "PendingCorp")
	f.tenantID = tenant.ID
	f.tm = testutil.SeedTM(t, q, tenant.ID, "Shared TM")
	for i := range f.projects {
		f.projects[i] = testutil.SeedProject(t, q, tenant.ID, fmt.Sprintf("Project %d", i), "en", []string{"es"})
		testutil.SeedTMAssignment(t, q, f.projects[i].SettingsProfileID, f.tm.ID, "read_write", 1)
		f.files[i] = testutil.SeedFile(t, q, f.projects[i].ID, "doc.json", db.FileFormatJsonI18n)
		f.segments[i] = testutil.SeedSegment(t, q, f.files[i].ID, "Hello", 0)
		f.translated[i] = testutil.SeedTranslation(t, q, f.segments[i].ID, "es", db.TranslationStatusNeedsReview)
	}
	return f
}

// confirm sets the translation's text as a person's confirm does.
func confirm(t *testing.T, q db.Querier, translationID int64, text string) {
	t.Helper()
	if _, err := q.UpdateTranslationHuman(context.Background(), db.UpdateTranslationHumanParams{ID: translationID, HumanText: &text}); err != nil {
		t.Fatalf("confirm: %v", err)
	}
}

// A person's confirm writes a pending entry for its project and leaves the
// shared entry for the same source alone, whether it is one confirm or a bulk
// confirm, and two projects keep their own pending entries side by side.
func TestIntegrationTMPending_ConfirmWritesPendingPerProject(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newPendingFixture(t, q)
	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil)

	if _, err := svc.SaveSegmentToTM(ctx, f.tenantID, "Hello", "Hola", "en", "es", "", "", f.projects[1].ID, nil, pipeline.TMReasonCompletionBulk); err != nil {
		t.Fatalf("seed confirmed entry: %v", err)
	}

	confirm(t, q, f.translated[0].ID, "Hola A")
	if saved, err := svc.SaveToTM(ctx, f.tenantID, f.translated[0].ID); err != nil || len(saved) != 1 {
		t.Fatalf("SaveToTM: %v, %v; want one TM", saved, err)
	}
	confirm(t, q, f.translated[1].ID, "Hola B")
	if n, err := svc.SaveTranslationsToTM(ctx, f.tenantID, []int64{f.translated[1].ID}, pipeline.TMReasonCATConfirm); err != nil || n != 1 {
		t.Fatalf("SaveTranslationsToTM: %d, %v; want 1", n, err)
	}

	got := tmRowsFor(t, pool, f.tm.ID, "Hello")
	want := []tmRow{
		{"confirmed", f.projects[1].ID, "Hola"},
		{"pending", f.projects[0].ID, "Hola A"},
		{"pending", f.projects[1].ID, "Hola B"},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("TM rows for Hello = %v, want %v", got, want)
	}

	// A re-confirm overwrites the project's own pending entry.
	confirm(t, q, f.translated[0].ID, "Hola A2")
	if _, err := svc.SaveToTM(ctx, f.tenantID, f.translated[0].ID); err != nil {
		t.Fatal(err)
	}
	if got := tmRowsFor(t, pool, f.tm.ID, "Hello"); len(got) != 3 || got[1] != (tmRow{"pending", f.projects[0].ID, "Hola A2"}) {
		t.Fatalf("after re-confirm, rows = %v; want project 0's pending entry to read Hola A2", got)
	}
}

// Job completion confirms the project's entry: the shared entry takes the
// text and the project link, its old text goes to history, the project's
// pending entry for that source is gone, and another project's pending entry
// stays.
func TestIntegrationTMPending_CompletionPromotes(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newPendingFixture(t, q)
	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil)

	if _, err := svc.SaveSegmentToTM(ctx, f.tenantID, "Hello", "Hola", "en", "es", "", "", f.projects[1].ID, nil, pipeline.TMReasonCompletionBulk); err != nil {
		t.Fatal(err)
	}
	for i, text := range []string{"Hola A", "Hola B"} {
		confirm(t, q, f.translated[i].ID, text)
		if _, err := svc.SaveToTM(ctx, f.tenantID, f.translated[i].ID); err != nil {
			t.Fatal(err)
		}
	}

	res, err := svc.SaveApprovedToTM(ctx, f.tenantID, f.files[0].ID, "en", "es")
	if err != nil || res.TMSavedCount != 1 {
		t.Fatalf("SaveApprovedToTM: %+v, %v; want 1 write", res, err)
	}

	got := tmRowsFor(t, pool, f.tm.ID, "Hello")
	want := []tmRow{
		{"confirmed", f.projects[0].ID, "Hola A"},
		{"pending", f.projects[1].ID, "Hola B"},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("TM rows for Hello = %v, want %v", got, want)
	}
	history := testutil.QueryInt64s(t, pool, `
		SELECT count(*) FROM translation_memory_history h
		JOIN translation_memory tm ON tm.id = h.entry_id
		WHERE tm.tm_id = $1 AND tm.status = 'confirmed' AND h.target_text = 'Hola'`, f.tm.ID)
	if history[0] != 1 {
		t.Errorf("history rows keeping the overwritten 'Hola' = %d, want 1", history[0])
	}
}

// A confirm on a job that already completed (a job without a workflow stays
// editable) writes the confirmed entry at once, one confirm or a bulk one: no
// completion follows to promote it. A job still open writes pending.
func TestIntegrationTMPending_ConfirmAfterCompletionWritesConfirmed(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newPendingFixture(t, q)
	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil)
	for i := range f.files {
		job := testutil.SeedJob(t, q, f.files[i].ID, "es")
		if i == 0 {
			testutil.Exec(t, pool, "UPDATE jobs SET status = 'completed' WHERE id = $1", job.ID)
		}
	}

	confirm(t, q, f.translated[0].ID, "Hola A")
	if _, err := svc.SaveToTM(ctx, f.tenantID, f.translated[0].ID); err != nil {
		t.Fatal(err)
	}
	confirm(t, q, f.translated[1].ID, "Hola B")
	if _, err := svc.SaveTranslationsToTM(ctx, f.tenantID, []int64{f.translated[1].ID}, pipeline.TMReasonCATConfirm); err != nil {
		t.Fatal(err)
	}
	want := []tmRow{
		{"confirmed", f.projects[0].ID, "Hola A"},
		{"pending", f.projects[1].ID, "Hola B"},
	}
	if got := tmRowsFor(t, pool, f.tm.ID, "Hello"); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("TM rows for Hello = %v, want %v", got, want)
	}

	testutil.Exec(t, pool, "UPDATE jobs SET status = 'completed' WHERE file_id = $1", f.files[1].ID)
	confirm(t, q, f.translated[1].ID, "Hola B2")
	if _, err := svc.SaveTranslationsToTM(ctx, f.tenantID, []int64{f.translated[1].ID}, pipeline.TMReasonCATConfirm); err != nil {
		t.Fatal(err)
	}
	if got := tmRowsFor(t, pool, f.tm.ID, "Hello"); len(got) != 1 || got[0] != (tmRow{"confirmed", f.projects[1].ID, "Hola B2"}) {
		t.Fatalf("after a bulk confirm on the completed job, rows = %v; want only the confirmed Hola B2 (the pending one promoted)", got)
	}
}
