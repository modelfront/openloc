package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const verTMEditorMarkerRolloutFill = int64(20261210130532)

// The editor's TM upsert as the code that reads no marker runs it: the
// conflict target names origin alone, which implies the index's predicate.
const editorOnlyUpsert = `INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text,
                                source_hash, target_hash, created_by, updated_by, tu_id, origin)
	VALUES ($1, 'en', 'de', $2, $3, md5($2), md5($3), $4, $4, '', 'editor')
	ON CONFLICT (tm_id, source_language, target_language, source_hash,
	             (CASE WHEN status = 'pending' THEN project_id ELSE 0 END))
	  WHERE origin = 'editor'
	DO UPDATE SET target_text = EXCLUDED.target_text, target_hash = EXCLUDED.target_hash`

// TestMigrationTMEditorMarkerRolloutFill verifies that the fill turns the
// marker rows an older server writes during a rollout into editor entries with
// no person, leaves other entries alone and reaches ids past its first batch;
// that the code reading no marker then updates the filled entry in place, as
// the previous release does; and that Down changes nothing.
func TestMigrationTMEditorMarkerRolloutFill(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verTMEditorMarkerBackfill); err != nil {
		t.Fatalf("up to the marker backfill: %v", err)
	}
	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Alpha','alpha') RETURNING id`)
	tm := f.scanID("insert tm", `INSERT INTO tm_collections (name, tenant_id) VALUES ('TM', $1) RETURNING id`, tenant)
	insert := `INSERT INTO translation_memory (id, tm_id, source_language, target_language, source_text, target_text,
	                                          source_hash, target_hash, created_by, updated_by, tu_id, origin)
		OVERRIDING SYSTEM VALUE VALUES ($1, $2, 'en', 'de', $3, $4, md5($3), md5($4), $5, $6, '', $7)`
	f.exec("an older server's editor entry", insert, 1, tm, "Hello", "Hallo", "human", "human", "editor")
	f.exec("a v0.2.0 server's editor entry, before the origin column", insert, 4, tm, "Yes", "Ja", "human", "human", "import")
	f.exec("an older server's edit of an imported entry", insert, 2, tm, "Thanks", "Danke", "translator01", "human", "import")
	f.exec("an editor entry with its creator", insert, 3, tm, "Bye", "Tschüss", "Ana <ana@example.com>", "Ben <ben@example.com>", "editor")
	f.exec("an older server's entry past the first batch", insert, 25000, tm, "No", "Nein", "human", "human", "editor")

	if err := goose.UpTo(sqldb, dir, verTMEditorMarkerRolloutFill); err != nil {
		t.Fatalf("up: %v", err)
	}
	entry := `SELECT count(*) FROM translation_memory WHERE id = $1 AND created_by = $2 AND updated_by = $3 AND origin = $4`
	f.count(1, entry, 1, "", "", "editor")
	f.count(1, entry, 2, "translator01", "", "import")
	f.count(1, entry, 3, "Ana <ana@example.com>", "Ben <ben@example.com>", "editor")
	f.count(1, entry, 4, "", "", "editor")
	f.count(1, entry, 25000, "", "", "editor")
	f.count(0, `SELECT count(*) FROM translation_memory WHERE created_by = 'human' OR updated_by = 'human'`)

	// The code reading no marker and the previous release both update the
	// filled entry in place.
	f.exec("a write that reads no marker", editorOnlyUpsert, tm, "Hello", "Hallo Welt", "Ana <ana@example.com>")
	f.exec("the previous release's write", originUpsert, tm, "Hello", "Hallo Welt!", "")
	f.count(1, `SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND source_text = 'Hello'`, tm)
	f.count(1, `SELECT count(*) FROM translation_memory WHERE id = 1 AND target_text = 'Hallo Welt!'`)

	if err := goose.DownTo(sqldb, dir, verTMEditorMarkerBackfill); err != nil {
		t.Fatalf("down: %v", err)
	}
	f.count(1, entry, 25000, "", "", "editor")
	f.count(5, `SELECT count(*) FROM translation_memory WHERE tm_id = $1`, tm)
}
