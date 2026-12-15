package pipeline_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

// reverseTMFixture: an English→Italian TM, read and write, on an
// Italian→English project with no MT engine (only the TM phase runs).
type reverseTMFixture struct {
	q         db.Querier
	tenantID  int64
	tmID      int64
	projectID int64
	profileID int64
}

func newReverseTMFixture(t *testing.T, q db.Querier) reverseTMFixture {
	t.Helper()
	tenant := testutil.SeedTenant(t, q, "ReverseCorp")
	tm := testutil.SeedTMWithLangs(t, q, tenant.ID, "English to Italian", "en", []string{"it"})
	project := testutil.SeedProject(t, q, tenant.ID, "Italian to English", "it", []string{"en"})
	testutil.SeedTMAssignment(t, q, project.SettingsProfileID, tm.ID, "read_write", 0)
	testutil.SeedTMEntry(t, q, tm.ID, "en", "it", "Reset your password.", "Reimposta la password.")
	testutil.SeedTMEntry(t, q, tm.ID, "en", "it",
		"Open the settings page now and check the account.", "Apri adesso la pagina delle impostazioni e controlla l'account.")
	return reverseTMFixture{q: q, tenantID: tenant.ID, tmID: tm.ID, projectID: project.ID, profileID: project.SettingsProfileID}
}

// file seeds an it→en file with one needs_review English translation per
// source, and returns the file and the translation ids in order.
func (f reverseTMFixture) file(t *testing.T, name string, sources ...string) (int64, []int64) {
	t.Helper()
	file := testutil.SeedFile(t, f.q, f.projectID, name, db.FileFormatTxt)
	var ids []int64
	for i, src := range sources {
		seg := testutil.SeedSegment(t, f.q, file.ID, src, int32(i+1))
		ids = append(ids, testutil.SeedTranslation(t, f.q, seg.ID, "en", db.TranslationStatusNeedsReview).ID)
	}
	return file.ID, ids
}

func (f reverseTMFixture) translation(t *testing.T, fileID, id int64) db.Translation {
	t.Helper()
	rows, err := f.q.ListTranslationsByFile(context.Background(), db.ListTranslationsByFileParams{FileID: fileID, TargetLanguage: "en"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("translation %d not in file %d", id, fileID)
	return db.Translation{}
}

// searchingService is a pipeline service with its own fuzzy TM search index.
func searchingService(t *testing.T, pool *pgxpool.Pool, q db.Querier) *pipeline.Service {
	t.Helper()
	return pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil).SetTMSearch(tmSearchForPipeline(t, pool))
}

func pct(p *int16) int16 {
	if p == nil {
		return -1
	}
	return *p
}

// Pre-translation uses a TM in the reverse pair: an exact match on the
// entry's target text fills the English source, docked by the reversed TM
// penalty (5% by default), and a fuzzy one is found through the search
// index on the target text. Neither is approved.
func TestIntegrationTranslateFile_ReversedTMFillsForReview(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newReverseTMFixture(t, q)
	svc := searchingService(t, pool, q)

	fileID, ids := f.file(t, "doc.txt",
		"Reimposta la password.",
		"Apri adesso la pagina delle impostazioni e verifica l'account.")
	if _, err := svc.TranslateFile(ctx, f.tenantID, fileID, "it", "en", nil, pipeline.FullPipeline); err != nil {
		t.Fatalf("TranslateFile: %v", err)
	}

	exact := f.translation(t, fileID, ids[0])
	if exact.ActiveText == nil || *exact.ActiveText != "Reset your password." || pct(exact.TmMatchPercent) != 95 {
		t.Errorf("exact reversed match = %v at %d%%, want %q at 95%%", exact.ActiveText, pct(exact.TmMatchPercent), "Reset your password.")
	}
	if exact.Status == db.TranslationStatusApproved {
		t.Errorf("exact reversed match status = %s, want it left for review", exact.Status)
	}
	fuzzy := f.translation(t, fileID, ids[1])
	if fuzzy.ActiveText == nil || *fuzzy.ActiveText != "Open the settings page now and check the account." {
		t.Errorf("fuzzy reversed match = %v, want the English source of the near entry", fuzzy.ActiveText)
	}
	if p := pct(fuzzy.TmMatchPercent); p < 75 || p >= 95 || fuzzy.Status == db.TranslationStatusApproved {
		t.Errorf("fuzzy reversed match at %d%% status %s, want 75–94%% for review", p, fuzzy.Status)
	}
}

// With the reversed TM penalty at 0%, an exact reversed match scores 100%
// and still is not approved: a translation does not always read back to its
// source.
func TestIntegrationTranslateFile_ReversedTMNeverAutoConfirms(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newReverseTMFixture(t, q)
	if _, err := pool.Exec(ctx, `UPDATE settings_profiles SET reverse_penalty_pct = 0 WHERE id = $1`, f.profileID); err != nil {
		t.Fatal(err)
	}
	svc := searchingService(t, pool, q)

	fileID, ids := f.file(t, "doc.txt", "Reimposta la password.")
	if _, err := svc.TranslateFile(ctx, f.tenantID, fileID, "it", "en", nil, pipeline.FullPipeline); err != nil {
		t.Fatalf("TranslateFile: %v", err)
	}
	got := f.translation(t, fileID, ids[0])
	if pct(got.TmMatchPercent) != 100 || got.Status == db.TranslationStatusApproved {
		t.Errorf("reversed match at 0%% penalty: %d%% status %s, want 100%% left for review", pct(got.TmMatchPercent), got.Status)
	}
}

// A TM in the reverse pair is read only, whatever its mode: confirming a
// segment of the reversed project writes nothing to it.
func TestIntegrationSaveToTM_SkipsReversedTM(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newReverseTMFixture(t, q)
	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil)

	_, ids := f.file(t, "doc.txt", "Chiudi la finestra.")
	text := "Close the window."
	if _, err := q.UpdateTranslationHuman(ctx, db.UpdateTranslationHumanParams{ID: ids[0], HumanText: &text}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveToTM(ctx, f.tenantID, ids[0]); err != nil {
		t.Fatalf("SaveToTM: %v", err)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM translation_memory WHERE tm_id = $1`, f.tmID); n != 2 {
		t.Errorf("TM holds %d entries after the confirm, want the 2 seeded (a reversed TM is never written)", n)
	}
}

// Every forward TM comes before a reversed one, whatever the sequence: a
// forward TM's clean exact match is approved even when a reversed TM ranked
// above it holds the same sentence.
func TestIntegrationTranslateFile_ForwardTMBeforeReversed(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newReverseTMFixture(t, q) // the reversed en→it TM sits at priority 0
	forward := testutil.SeedTMWithLangs(t, q, f.tenantID, "Italian to English", "it", []string{"en"})
	testutil.SeedTMAssignment(t, q, f.profileID, forward.ID, "read", 1)
	testutil.SeedTMEntry(t, q, forward.ID, "it", "en", "Reimposta la password.", "Reset the password.")
	svc := searchingService(t, pool, q)

	fileID, ids := f.file(t, "doc.txt", "Reimposta la password.")
	if _, err := svc.TranslateFile(ctx, f.tenantID, fileID, "it", "en", nil, pipeline.FullPipeline); err != nil {
		t.Fatalf("TranslateFile: %v", err)
	}
	got := f.translation(t, fileID, ids[0])
	if got.ActiveText == nil || *got.ActiveText != "Reset the password." || pct(got.TmMatchPercent) != 100 || got.Status != db.TranslationStatusApproved {
		t.Errorf("segment = %v at %d%% status %s, want the forward TM's exact match, approved", got.ActiveText, pct(got.TmMatchPercent), got.Status)
	}
}

// Another project's pending entry in a reversed TM is not this project's
// leverage: the segment stays unfilled.
func TestIntegrationTranslateFile_ReversedTMSkipsOtherProjectsPending(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newReverseTMFixture(t, q)
	other := testutil.SeedProject(t, q, f.tenantID, "Other", "en", []string{"it"})
	pending := testutil.SeedTMEntry(t, q, f.tmID, "en", "it", "Close the window.", "Chiudi la finestra.")
	if _, err := pool.Exec(ctx, `UPDATE translation_memory SET status = 'pending', project_id = $2 WHERE id = $1`, pending.ID, other.ID); err != nil {
		t.Fatal(err)
	}
	svc := searchingService(t, pool, q)

	fileID, ids := f.file(t, "doc.txt", "Chiudi la finestra.")
	if _, err := svc.TranslateFile(ctx, f.tenantID, fileID, "it", "en", nil, pipeline.FullPipeline); err != nil {
		t.Fatalf("TranslateFile: %v", err)
	}
	if got := f.translation(t, fileID, ids[0]); got.ActiveText != nil || got.TmMatchPercent != nil {
		t.Errorf("segment = %v at %d%%, want it unfilled (the entry is another project's pending one)", got.ActiveText, pct(got.TmMatchPercent))
	}
}

// A text translated on the spot takes only clean exact matches: a reversed
// one, even at a 0% penalty, is left to the MT engine (none here).
func TestIntegrationTranslateText_SkipsReversedTM(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newReverseTMFixture(t, q)
	if _, err := pool.Exec(ctx, `UPDATE settings_profiles SET reverse_penalty_pct = 0 WHERE id = $1`, f.profileID); err != nil {
		t.Fatal(err)
	}
	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil)
	out, err := svc.TranslateText(ctx, pipeline.TextInput{
		TenantID: f.tenantID, SettingsProfileID: f.profileID, SourceLang: "it", TargetLang: "en", Text: "Reimposta la password.",
	})
	if !errors.Is(err, pipeline.ErrNoTextEngine) {
		t.Fatalf("TranslateText = %+v, %v; want ErrNoTextEngine (the reversed match is not used)", out, err)
	}
}

// The reverse exact lookup reads only the tenant's own TMs: another tenant's
// en→it TM, even assigned to this project's settings, fills nothing.
func TestIntegrationTranslateFile_ReversedTMOfAnotherTenantIsNotRead(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := newReverseTMFixture(t, q)
	if _, err := pool.Exec(ctx, `DELETE FROM settings_tm_assignments WHERE settings_profile_id = $1`, f.profileID); err != nil {
		t.Fatal(err)
	}
	otherTenant := testutil.SeedTenant(t, q, "OtherCorp")
	foreign := testutil.SeedTMWithLangs(t, q, otherTenant.ID, "Theirs", "en", []string{"it"})
	testutil.SeedTMEntry(t, q, foreign.ID, "en", "it", "Their password.", "Reimposta la password.")
	testutil.SeedTMAssignment(t, q, f.profileID, foreign.ID, "read", 0)
	svc := searchingService(t, pool, q)

	fileID, ids := f.file(t, "doc.txt", "Reimposta la password.")
	if _, err := svc.TranslateFile(ctx, f.tenantID, fileID, "it", "en", nil, pipeline.FullPipeline); err != nil {
		t.Fatalf("TranslateFile: %v", err)
	}
	if got := f.translation(t, fileID, ids[0]); got.ActiveText != nil {
		t.Errorf("segment = %q, want it unfilled (the TM is another tenant's)", *got.ActiveText)
	}
}
