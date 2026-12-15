package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeTagsOnlyTarget = int64(20261111143211)
	verTagsOnlyTarget       = int64(20261112162725)
)

// TestMigrationTagsOnlyTarget verifies migration 20261112162725: a target ''
// with no tags becomes NULL (no target) and leaves the job's untranslated
// count, a '' with tags and real text stay, and the database then refuses ''
// without tags. Down drops the rule.
func TestMigrationTagsOnlyTarget(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verBeforeTagsOnlyTarget); err != nil {
		t.Fatalf("up to pre-migration: %v", err)
	}
	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Alpha','alpha') RETURNING id`)
	profile := f.scanID("insert profile", `INSERT INTO settings_profiles (tenant_id) VALUES ($1) RETURNING id`, tenant)
	project := f.scanID("insert project",
		`INSERT INTO projects (tenant_id, settings_profile_id, name, source_language, target_languages)
		 VALUES ($1,$2,'P','en','{de}') RETURNING id`, tenant, profile)
	file := f.scanID("insert file",
		`INSERT INTO files (project_id, name, format, storage_path) VALUES ($1,'f.xliff','xliff','x') RETURNING id`, project)
	pos := 0
	row := func(text, rich any) int64 {
		pos++
		seg := f.scanID("insert segment",
			`INSERT INTO segments (file_id, source_text, position) VALUES ($1,'s',$2) RETURNING id`, file, pos)
		return f.scanID("insert translation",
			`INSERT INTO translations (segment_id, target_language, status, active_text, active_rich_text)
			 VALUES ($1,'de','needs_review',$2,$3) RETURNING id`, seg, text, rich)
	}
	blank := row("", nil)
	blankRich := row("", "")
	tags := row("", `<x id="1"></x>`)
	text := row("Text", nil)
	none := row(nil, nil)

	if err := goose.UpTo(sqldb, dir, verTagsOnlyTarget); err != nil {
		t.Fatalf("up to tags-only migration: %v", err)
	}
	f.count(1, `SELECT count(*) FROM translations WHERE id = $1 AND active_text IS NULL AND active_rich_text IS NULL`, blank)
	f.count(1, `SELECT count(*) FROM translations WHERE id = $1 AND active_text IS NULL AND active_rich_text IS NULL`, blankRich)
	f.count(1, `SELECT count(*) FROM translations WHERE id = $1 AND active_text = '' AND active_rich_text = '<x id="1"></x>'`, tags)
	f.count(1, `SELECT count(*) FROM translations WHERE id = $1 AND active_text = 'Text'`, text)
	f.count(1, `SELECT count(*) FROM translations WHERE id = $1 AND active_text IS NULL`, none)
	// The stats table follows: three untranslated rows, two with a target.
	f.count(3, `SELECT coalesce(sum(segments), 0) FROM job_translation_stats WHERE file_id = $1 AND text_state = 0`, file)
	f.count(1, `SELECT coalesce(sum(segments), 0) FROM job_translation_stats WHERE file_id = $1 AND text_state = 1`, file)

	if _, err := sqldb.Exec(`UPDATE translations SET active_text = '' WHERE id = $1`, text); err == nil {
		t.Error("'' without tags was stored after the migration")
	}

	if err := goose.DownTo(sqldb, dir, verBeforeTagsOnlyTarget); err != nil {
		t.Fatalf("down: %v", err)
	}
	if _, err := sqldb.Exec(`UPDATE translations SET active_text = '' WHERE id = $1`, text); err != nil {
		t.Errorf("after Down, '' is refused: %v", err)
	}
}
