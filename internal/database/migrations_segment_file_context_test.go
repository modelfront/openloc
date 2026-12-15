package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeSegmentFileContext = int64(20261116110013)
	verSegmentFileContext       = int64(20261116111212)
)

// TestMigrationSegmentFileContext verifies migration 20261116111212: segments
// gain an empty string_id and notes and no max_length; an Excel segment's
// JSON column mapping in context is cleared in every 10000-id batch, and
// every other context stays, a PO and an Excel context that start with "{"
// included. An Excel segment written with the mapping after the migration, as
// a server still running the previous release does, is cleared on insert.
// Down drops the three columns and the trigger.
func TestMigrationSegmentFileContext(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verBeforeSegmentFileContext); err != nil {
		t.Fatalf("up to pre-migration: %v", err)
	}
	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Alpha','alpha') RETURNING id`)
	profile := f.scanID("insert profile", `INSERT INTO settings_profiles (tenant_id) VALUES ($1) RETURNING id`, tenant)
	project := f.scanID("insert project",
		`INSERT INTO projects (tenant_id, settings_profile_id, name, source_language, target_languages)
		 VALUES ($1,$2,'P','en','{de}') RETURNING id`, tenant, profile)
	file := func(name, format string) int64 {
		return f.scanID("insert file",
			`INSERT INTO files (project_id, name, format, storage_path) VALUES ($1,$2,$3,'x') RETURNING id`, project, name, format)
	}
	xlsx, po := file("book.xlsx", "xlsx"), file("app.po", "po")
	pos := 0
	segment := func(fileID int64, context string) int64 {
		pos++
		return f.scanID("insert segment",
			`INSERT INTO segments (file_id, source_text, position, context) VALUES ($1,'s',$2,$3) RETURNING id`, fileID, pos, context)
	}
	const mapping = `{"sheet":"Sheet1","source_col":0,"target_cols":{"de":1}}`
	xlsxJSON := segment(xlsx, mapping)
	xlsxPlain := segment(xlsx, "Sheet1 notes")
	xlsxBrace := segment(xlsx, "{name} greeting")
	poBrace := segment(po, "{menu}")
	// Ids on both sides of the backfill's batch edges.
	for _, id := range []int64{10000, 10001, 20001} {
		pos++
		f.scanID("insert segment at id",
			`INSERT INTO segments (id, file_id, source_text, position, context) OVERRIDING SYSTEM VALUE
			 VALUES ($1,$2,'s',$3,$4) RETURNING id`, id, xlsx, pos, mapping)
	}

	if err := goose.UpTo(sqldb, dir, verSegmentFileContext); err != nil {
		t.Fatalf("up to segment file context: %v", err)
	}
	f.count(1, `SELECT count(*) FROM segments WHERE id = $1 AND context = ''`, xlsxJSON)
	f.count(1, `SELECT count(*) FROM segments WHERE id = $1 AND context = 'Sheet1 notes'`, xlsxPlain)
	f.count(1, `SELECT count(*) FROM segments WHERE id = $1 AND context = '{name} greeting'`, xlsxBrace)
	f.count(1, `SELECT count(*) FROM segments WHERE id = $1 AND context = '{menu}'`, poBrace)
	f.count(3, `SELECT count(*) FROM segments WHERE id IN (10000, 10001, 20001) AND context = ''`)
	f.count(7, `SELECT count(*) FROM segments WHERE file_id IN ($1, $2) AND string_id = '' AND notes = '{}' AND max_length IS NULL`, xlsx, po)

	lateXLSX := segment(xlsx, mapping)
	latePlain := segment(xlsx, "{late} Excel context")
	latePO := segment(po, "{late}")
	f.count(1, `SELECT count(*) FROM segments WHERE id = $1 AND context = ''`, lateXLSX)
	f.count(1, `SELECT count(*) FROM segments WHERE id = $1 AND context = '{late} Excel context'`, latePlain)
	f.count(1, `SELECT count(*) FROM segments WHERE id = $1 AND context = '{late}'`, latePO)

	if err := goose.DownTo(sqldb, dir, verBeforeSegmentFileContext); err != nil {
		t.Fatalf("down: %v", err)
	}
	f.count(0, `SELECT count(*) FROM information_schema.columns
		WHERE table_name = 'segments' AND column_name IN ('string_id', 'notes', 'max_length')`)
	f.count(0, `SELECT count(*) FROM pg_trigger WHERE tgname = 'segments_clear_xlsx_mapping'`)
}
