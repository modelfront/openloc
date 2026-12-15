package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeDropPipelineDedupe = int64(20261109082655)
	verDropPipelineDedupe       = int64(20261112063521)
)

// TestMigrationTMDropPipelineDedupeLast verifies that the source-only unique
// index goes last. The rollout runs every migration while old pods serve,
// and their upsert names that index as its conflict target: until the drop,
// an old pod's TM write still lands. After the drop a pending entry sits next
// to the confirmed one; Down removes the pending entries and restores it.
func TestMigrationTMDropPipelineDedupeLast(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verBeforeDropPipelineDedupe); err != nil {
		t.Fatalf("up to the migration before the drop: %v", err)
	}
	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Alpha','alpha') RETURNING id`)
	profile := f.scanID("insert profile", `INSERT INTO settings_profiles (tenant_id) VALUES ($1) RETURNING id`, tenant)
	project := f.scanID("insert project",
		`INSERT INTO projects (tenant_id, settings_profile_id, name, source_language, target_languages)
		 VALUES ($1,$2,'P','en','{de}') RETURNING id`, tenant, profile)
	tm := f.scanID("insert tm", `INSERT INTO tm_collections (name, tenant_id) VALUES ('TM', $1) RETURNING id`, tenant)

	// The old binary's upsert: conflict target is the source-only index.
	oldUpsert := `INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text,
	                                              source_hash, target_hash, created_by, updated_by, tu_id)
		VALUES ($1, 'en', 'de', 'Hello', $2, md5('Hello'), md5($2), 'human', 'human', '')
		ON CONFLICT (tm_id, source_language, target_language, source_hash) WHERE created_by = 'human'
		DO UPDATE SET target_text = EXCLUDED.target_text, target_hash = EXCLUDED.target_hash`
	for _, target := range []string{"Hallo", "Hallo Welt"} {
		if _, err := sqldb.Exec(oldUpsert, tm, target); err != nil {
			t.Fatalf("an old pod's TM write before the drop (%s): %v", target, err)
		}
	}
	f.count(1, `SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND target_text = 'Hallo Welt'`, tm)

	if err := goose.UpTo(sqldb, dir, verDropPipelineDedupe); err != nil {
		t.Fatalf("up: %v", err)
	}
	pending := `INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text,
	                                           source_hash, target_hash, created_by, updated_by, tu_id, status, project_id)
		VALUES ($1, 'en', 'de', 'Hello', 'Hallo P', md5('Hello'), md5('Hallo P'), 'human', 'human', '', 'pending', $2)`
	if _, err := sqldb.Exec(pending, tm, project); err != nil {
		t.Fatalf("a pending entry next to the confirmed one after the drop: %v", err)
	}

	if err := goose.DownTo(sqldb, dir, verBeforeDropPipelineDedupe); err != nil {
		t.Fatalf("down: %v", err)
	}
	f.count(0, `SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND status = 'pending'`, tm)
	f.count(1, `SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND status = 'confirmed' AND target_text = 'Hallo Welt'`, tm)
	if _, err := sqldb.Exec(oldUpsert, tm, "Hallo wieder"); err != nil {
		t.Fatalf("an old pod's TM write after Down: %v", err)
	}
	// The write updated the kept entry instead of adding a second one.
	f.count(1, `SELECT count(*) FROM translation_memory WHERE tm_id = $1`, tm)
	f.count(1, `SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND target_text = 'Hallo wieder'`, tm)
}
