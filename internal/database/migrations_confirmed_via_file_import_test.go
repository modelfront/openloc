package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeConfirmedViaFileImport = int64(20261103104204)
	verConfirmedViaFileImport       = int64(20261106040449)
)

// TestMigrationConfirmedViaFileImport verifies migration 20261106040449: the
// check accepts 'file_import' after Up, and Down turns those rows into
// 'assistant' (still kept out of TM) before it narrows the check again.
func TestMigrationConfirmedViaFileImport(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verBeforeConfirmedViaFileImport); err != nil {
		t.Fatalf("up to pre-migration: %v", err)
	}
	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Alpha','alpha') RETURNING id`)
	profile := f.scanID("insert profile", `INSERT INTO settings_profiles (tenant_id) VALUES ($1) RETURNING id`, tenant)
	project := f.scanID("insert project",
		`INSERT INTO projects (tenant_id, settings_profile_id, name, source_language, target_languages)
		 VALUES ($1,$2,'P','en','{de}') RETURNING id`, tenant, profile)
	file := f.scanID("insert file",
		`INSERT INTO files (project_id, name, format, storage_path) VALUES ($1,'f.xlf','xliff','x') RETURNING id`, project)
	seg := f.scanID("insert segment",
		`INSERT INTO segments (file_id, source_text, position) VALUES ($1,'s',0) RETURNING id`, file)
	insert := `INSERT INTO translations (segment_id, target_language, status, confirmed_via, active_text)
		VALUES ($1,'de','approved','file_import','Text') RETURNING id`

	if _, err := sqldb.Exec(insert, seg); err == nil {
		t.Fatal("pre-migration check accepted confirmed_via='file_import'")
	}

	if err := goose.UpTo(sqldb, dir, verConfirmedViaFileImport); err != nil {
		t.Fatalf("up: %v", err)
	}
	id := f.scanID("insert file_import translation", insert, seg)

	if err := goose.DownTo(sqldb, dir, verBeforeConfirmedViaFileImport); err != nil {
		t.Fatalf("down: %v", err)
	}
	f.count(1, `SELECT count(*) FROM translations WHERE id = $1 AND confirmed_via = 'assistant'`, id)
}
