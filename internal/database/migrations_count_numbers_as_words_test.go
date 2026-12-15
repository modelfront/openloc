package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeCountNumbers = int64(20261113180357)
	verCountNumbers       = int64(20261116065200)
)

// TestMigrationCountNumbersAsWords: an organization counts numbers as words
// unless it says no; a file stored before, or by a binary that does not name
// the column (an old pod during a rollout), is marked as counted without
// numbers, the rule that counted it. Down drops both columns.
func TestMigrationCountNumbersAsWords(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verBeforeCountNumbers); err != nil {
		t.Fatalf("up to pre-migration: %v", err)
	}
	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Alpha','alpha') RETURNING id`)
	profile := f.scanID("insert profile", `INSERT INTO settings_profiles (tenant_id) VALUES ($1) RETURNING id`, tenant)
	project := f.scanID("insert project",
		`INSERT INTO projects (tenant_id, settings_profile_id, name, source_language, target_languages)
		 VALUES ($1,$2,'P','en','{de}') RETURNING id`, tenant, profile)
	insertFile := `INSERT INTO files (project_id, name, format, storage_path) VALUES ($1,'f.txt','txt','x') RETURNING id`
	before := f.scanID("insert file before", insertFile, project)

	if err := goose.UpTo(sqldb, dir, verCountNumbers); err != nil {
		t.Fatalf("up to migration: %v", err)
	}
	during := f.scanID("insert file without the column", insertFile, project)

	var orgCounts bool
	if err := sqldb.QueryRow(`SELECT count_numbers_as_words FROM tenants WHERE id = $1`, tenant).Scan(&orgCounts); err != nil {
		t.Fatal(err)
	}
	if !orgCounts {
		t.Error("an existing organization does not count numbers as words; want on by default")
	}
	for name, id := range map[string]int64{"stored before": before, "written without the column": during} {
		var counts bool
		if err := sqldb.QueryRow(`SELECT count_numbers_as_words FROM files WHERE id = $1`, id).Scan(&counts); err != nil {
			t.Fatal(err)
		}
		if counts {
			t.Errorf("file %s is marked as counting numbers; it was counted without them", name)
		}
	}

	if err := goose.DownTo(sqldb, dir, verBeforeCountNumbers); err != nil {
		t.Fatalf("down: %v", err)
	}
	var n int
	if err := sqldb.QueryRow(`SELECT count(*) FROM information_schema.columns WHERE column_name = 'count_numbers_as_words'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("after Down, %d count_numbers_as_words columns remain, want 0", n)
	}
}
