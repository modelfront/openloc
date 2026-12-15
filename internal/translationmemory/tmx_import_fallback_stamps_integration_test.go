package translationmemory_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"openloc/internal/auth"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/translationmemory"
)

// When the multi-row INSERT refuses a batch, the entries go in one by one —
// and keep the TU's creation date, change date and change user exactly as the
// multi-row path stores them, so an entry's stamps on the editor's match card
// do not depend on which path imported it.
func TestIntegrationTMXImport_FallbackKeepsTUStamps(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "TMXFallback")
	user := testutil.SeedUser(t, q, tenant.ID, "tmx-fallback@test.com", "pass")
	tm := testutil.SeedTM(t, q, tenant.ID, "Fallback TM")

	// The database refuses one unit, so the batch falls back: that unit
	// fails, the others go in.
	if _, err := pool.Exec(context.Background(), `CREATE OR REPLACE FUNCTION test_refuse_tm_write() RETURNS trigger AS $$
		BEGIN IF NEW.source_text = 'Refused' THEN RAISE EXCEPTION 'refused'; END IF; RETURN NEW; END $$ LANGUAGE plpgsql;
		CREATE TRIGGER test_refuse_tm_write BEFORE INSERT ON translation_memory
		FOR EACH ROW EXECUTE FUNCTION test_refuse_tm_write();`); err != nil {
		t.Fatal(err)
	}
	// The package's tests share the database, so the trigger goes before
	// the next test runs.
	defer func() {
		if _, err := pool.Exec(context.Background(), `DROP TRIGGER IF EXISTS test_refuse_tm_write ON translation_memory;
			DROP FUNCTION IF EXISTS test_refuse_tm_write();`); err != nil {
			t.Errorf("drop the refusing trigger: %v", err)
		}
	}()
	body := `<?xml version="1.0" encoding="UTF-8"?><tmx version="1.4"><header srclang="en" datatype="plaintext" segtype="sentence" adminlang="en" creationtool="t" creationtoolversion="1" o-tmf="t"/><body>` +
		`<tu creationid="human"><tuv xml:lang="en"><seg>Nobody</seg></tuv><tuv xml:lang="es"><seg>Nadie</seg></tuv></tu>` +
		`<tu><tuv xml:lang="en"><seg>Refused</seg></tuv><tuv xml:lang="es"><seg>Rechazado</seg></tuv></tu>` +
		`<tu creationid="translator01" creationdate="20250101T100000Z" changeid="reviewer02" changedate="20250601T120000Z"><tuv xml:lang="en"><seg>Stamped</seg></tuv><tuv xml:lang="es"><seg>Sellado</seg></tuv></tu>` +
		`</body></tmx>`
	resp, imp := uploadImport(t, router, tm.ID, "memory.tmx", body, map[string]string{"on_conflict": "both"}, user.ID, tenant.ID)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("upload status %d, want 202", resp.StatusCode)
	}
	done := waitImportDone(t, q, imp.ID)
	if done.Imported != 2 || done.Skipped != 1 {
		t.Fatalf("import = %+v, want 2 imported and 1 skipped (the batch must have fallen back)", done)
	}
	// The refused TU counts as failed, named by its place in the file: it
	// has no tuid.
	bd := translationmemory.ParseImportBreakdown(done.Breakdown)
	if bd.Failed != 1 || len(bd.FailedUnitIDs) != 1 || bd.FailedUnitIDs[0] != "#2" {
		t.Errorf("breakdown = %+v, want 1 failed unit named #2", bd)
	}

	importer := auth.UserLabel(user.Name, user.Email)
	var stamped *struct {
		createdAt, updatedAt time.Time
		createdBy, updatedBy string
	}
	for _, e := range tmEntries(t, q, tm.ID) {
		if e.SourceText == "Nobody" && (e.CreatedBy != importer || e.UpdatedBy != importer) {
			t.Errorf("unit naming nobody: users = created %q, updated %q; want the importer %q", e.CreatedBy, e.UpdatedBy, importer)
		}
		if e.SourceText == "Stamped" {
			stamped = &struct {
				createdAt, updatedAt time.Time
				createdBy, updatedBy string
			}{e.CreatedAt.Time, e.UpdatedAt.Time, e.CreatedBy, e.UpdatedBy}
		}
	}
	if stamped == nil {
		t.Fatal("the stamped TU was not imported")
	}
	if want := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC); !stamped.createdAt.Equal(want) {
		t.Errorf("created_at = %v, want %v", stamped.createdAt, want)
	}
	if want := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC); !stamped.updatedAt.Equal(want) {
		t.Errorf("updated_at = %v, want %v", stamped.updatedAt, want)
	}
	if stamped.createdBy != "translator01" || stamped.updatedBy != "reviewer02" {
		t.Errorf("users = created %q, updated %q; want translator01, reviewer02", stamped.createdBy, stamped.updatedBy)
	}
}
