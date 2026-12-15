package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const verTMEditorMarkerBackfill = int64(20261210065108)

// TestMigrationTMEditorMarkerBackfill verifies that the backfill turns every
// marker into no person, makes a marker-created entry an editor entry, leaves
// the people of other entries alone, reaches ids past its first batch, and
// drops the marker-only index; that the previous release's upsert still finds
// a backfilled entry; and that Down gives the previous release its index and
// its marker back.
func TestMigrationTMEditorMarkerBackfill(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verTMEditorDedupeOrigin); err != nil {
		t.Fatalf("up to the editor dedupe index: %v", err)
	}
	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Alpha','alpha') RETURNING id`)
	tm := f.scanID("insert tm", `INSERT INTO tm_collections (name, tenant_id) VALUES ('TM', $1) RETURNING id`, tenant)
	insert := `INSERT INTO translation_memory (id, tm_id, source_language, target_language, source_text, target_text,
	                                          source_hash, target_hash, created_by, updated_by, tu_id, origin)
		OVERRIDING SYSTEM VALUE VALUES ($1, $2, 'en', 'de', $3, $4, md5($3), md5($4), $5, $6, '', $7)`
	f.exec("editor entry from before the origin column", insert, 1, tm, "Hello", "Hallo", "human", "human", "import")
	f.exec("editor entry the previous release wrote", insert, 2, tm, "Bye", "Tschüss", "human", "Ben <ben@example.com>", "editor")
	f.exec("imported entry with a marker editor", insert, 3, tm, "Thanks", "Danke", "translator01", "human", "import")
	f.exec("imported entry", insert, 4, tm, "Yes", "Ja", "translator01", "reviewer02", "import")
	f.exec("editor entry past the first batch", insert, 25000, tm, "No", "Nein", "human", "human", "import")

	if err := goose.UpTo(sqldb, dir, verTMEditorMarkerBackfill); err != nil {
		t.Fatalf("up: %v", err)
	}
	entry := `SELECT count(*) FROM translation_memory WHERE id = $1 AND created_by = $2 AND updated_by = $3 AND origin = $4`
	f.count(1, entry, 1, "", "", "editor")
	f.count(1, entry, 2, "", "Ben <ben@example.com>", "editor")
	f.count(1, entry, 3, "translator01", "", "import")
	f.count(1, entry, 4, "translator01", "reviewer02", "import")
	f.count(1, entry, 25000, "", "", "editor")
	f.count(0, `SELECT count(*) FROM pg_indexes WHERE indexname = 'translation_memory_human_dedupe'`)

	// The previous release's write finds the backfilled entry.
	f.exec("the previous release's write", originUpsert, tm, "Hello", "Hallo Welt", "human")
	f.count(1, `SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND source_text = 'Hello'`, tm)
	f.count(1, entry, 1, "", "", "editor")

	if err := goose.DownTo(sqldb, dir, verTMEditorDedupeOrigin); err != nil {
		t.Fatalf("down: %v", err)
	}
	f.count(1, `SELECT count(*) FROM pg_indexes WHERE indexname = 'translation_memory_human_dedupe'`)
	f.count(3, `SELECT count(*) FROM translation_memory WHERE created_by = 'human' AND origin = 'editor'`)
	f.exec("a marker-only write after Down", markerOnlyUpsert, tm, "Bye", "Ciao")
	f.count(1, `SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND source_text = 'Bye' AND target_text = 'Ciao'`, tm)
	f.count(5, `SELECT count(*) FROM translation_memory WHERE tm_id = $1`, tm)
}
