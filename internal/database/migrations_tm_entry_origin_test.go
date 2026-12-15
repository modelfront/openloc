package database_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeTMEntryOrigin  = int64(20261209082850)
	verTMEntryOrigin        = int64(20261209134432)
	verTMEditorDedupeOrigin = int64(20261209134434)
)

// The editor's TM upsert as the code before the origin column runs it: the
// conflict target names only the created_by marker.
const markerOnlyUpsert = `INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text,
                                source_hash, target_hash, created_by, updated_by, tu_id)
	VALUES ($1, 'en', 'de', $2, $3, md5($2), md5($3), 'human', 'human', '')
	ON CONFLICT (tm_id, source_language, target_language, source_hash,
	             (CASE WHEN status = 'pending' THEN project_id ELSE 0 END))
	  WHERE created_by = 'human'
	DO UPDATE SET target_text = EXCLUDED.target_text, target_hash = EXCLUDED.target_hash`

// The same upsert keyed on origin, as the code after the column runs it.
// created_by is a parameter: an entry written with its real creator must
// meet the same conflict target as one written with the marker.
const originUpsert = `INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text,
                                source_hash, target_hash, created_by, updated_by, tu_id, origin)
	VALUES ($1, 'en', 'de', $2, $3, md5($2), md5($3), $4, $4, '', 'editor')
	ON CONFLICT (tm_id, source_language, target_language, source_hash,
	             (CASE WHEN status = 'pending' THEN project_id ELSE 0 END))
	  WHERE created_by = 'human' OR origin = 'editor'
	DO UPDATE SET target_text = EXCLUDED.target_text, target_hash = EXCLUDED.target_hash, origin = 'editor'`

// TestMigrationTMEntryOrigin verifies that the origin column and the editor
// dedupe index keyed on it let three generations of code write the same
// editor entries: the code before the column (old pods during the rollout),
// the code that writes the marker and origin, and code that writes a real
// creator with origin. Each must update the one editor entry of a source,
// never add a second; an imported entry with the same source stays apart.
func TestMigrationTMEntryOrigin(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verBeforeTMEntryOrigin); err != nil {
		t.Fatalf("up to the migration before the origin column: %v", err)
	}
	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Alpha','alpha') RETURNING id`)
	tm := f.scanID("insert tm", `INSERT INTO tm_collections (name, tenant_id) VALUES ('TM', $1) RETURNING id`, tenant)
	f.exec("an editor entry before the column", markerOnlyUpsert, tm, "Hello", "Hallo")

	if err := goose.UpTo(sqldb, dir, verTMEditorDedupeOrigin); err != nil {
		t.Fatalf("up: %v", err)
	}
	// An entry written before the column reads as imported until something
	// writes it again: only the marker says it came from the editor.
	f.count(1, `SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND origin = 'import' AND created_by = 'human'`, tm)

	f.exec("an old pod's write after the migration", markerOnlyUpsert, tm, "Hello", "Hallo Welt")
	f.count(1, `SELECT count(*) FROM translation_memory WHERE tm_id = $1`, tm)
	f.exec("a write keyed on origin, with the marker", originUpsert, tm, "Hello", "Hallo neu", "human")
	f.count(1, `SELECT count(*) FROM translation_memory WHERE tm_id = $1`, tm)
	f.count(1, `SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND target_text = 'Hallo neu' AND origin = 'editor'`, tm)

	// An editor entry that names its real creator: the code keyed on origin
	// and the old pods both find it.
	f.exec("a write with a real creator", originUpsert, tm, "Bye", "Tschüss", "Anna <anna@example.com>")
	f.exec("an old pod's write over it", markerOnlyUpsert, tm, "Bye", "Ciao")
	f.exec("a write keyed on origin over it", originUpsert, tm, "Bye", "Servus", "human")
	f.count(1, `SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND source_text = 'Bye'`, tm)
	f.count(1, `SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND source_text = 'Bye' AND target_text = 'Servus'
	             AND created_by = 'Anna <anna@example.com>'`, tm)

	// An imported entry with the same source is another entry.
	f.exec("an imported entry", `INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text,
	                                      source_hash, target_hash, created_by, updated_by, tu_id)
		VALUES ($1, 'en', 'de', 'Hello', 'Guten Tag', md5('Hello'), md5('Guten Tag'), 'translator01', 'translator01', '')`, tm)
	f.count(3, `SELECT count(*) FROM translation_memory WHERE tm_id = $1`, tm)

	// Without the marker-only index, the writes keyed on origin still have
	// their conflict target.
	f.exec("drop the marker-only index", `DROP INDEX translation_memory_human_dedupe`)
	f.exec("a write keyed on origin without the marker-only index", originUpsert, tm, "Hello", "Hallo zuletzt", "human")
	f.count(3, `SELECT count(*) FROM translation_memory WHERE tm_id = $1`, tm)
	f.exec("restore the marker-only index", `CREATE UNIQUE INDEX translation_memory_human_dedupe
		ON translation_memory (tm_id, source_language, target_language, source_hash,
		                       (CASE WHEN status = 'pending' THEN project_id ELSE 0 END))
		WHERE created_by = 'human'`)

	if err := goose.DownTo(sqldb, dir, verBeforeTMEntryOrigin); err != nil {
		t.Fatalf("down: %v", err)
	}
	f.exec("an old pod's write after Down", markerOnlyUpsert, tm, "Hello", "Hallo wieder")
	f.count(1, `SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND source_text = 'Hello' AND target_text = 'Hallo wieder'`, tm)
	f.count(3, `SELECT count(*) FROM translation_memory WHERE tm_id = $1`, tm)
}

// TestMigrationTMEntryOrigin_GivesUpOnABusyTable verifies that the column
// migration does not wait for the table's lock behind a long transaction
// (every TM read and write would queue behind it): it fails, and the
// table is untouched, so a later run retries.
func TestMigrationTMEntryOrigin_GivesUpOnABusyTable(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	if err := goose.UpTo(sqldb, dir, verBeforeTMEntryOrigin); err != nil {
		t.Fatalf("up to the migration before the origin column: %v", err)
	}

	// A long read holds a lock the ALTER must wait for.
	reader, err := sqldb.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := reader.Exec(`SELECT count(*) FROM translation_memory`); err != nil {
		t.Fatalf("read: %v", err)
	}
	// The deadline only keeps a migration that waits forever from hanging
	// the test; the migration's own lock timeout is far shorter.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err = goose.UpToContext(ctx, sqldb, dir, verTMEntryOrigin)
	if err == nil || !strings.Contains(err.Error(), "lock timeout") {
		t.Fatalf("up on a busy table = %v, want a lock timeout", err)
	}
	if err := reader.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}

	f := &routerFixture{t: t, db: sqldb}
	f.count(0, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'translation_memory' AND column_name = 'origin'`)
	if err := goose.UpTo(sqldb, dir, verTMEntryOrigin); err != nil {
		t.Fatalf("up once the table is free: %v", err)
	}
	f.count(1, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'translation_memory' AND column_name = 'origin'`)
}
