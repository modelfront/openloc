package database_test

import (
	"context"
	"database/sql"
	"testing"

	"openloc/internal/database"
	"openloc/internal/langcode"
)

// A server set up with `server migrate` alone, with no seed run, offers the
// language list: the project form, templates and term bases pick from it.
func TestIntegrationMigrateFillsLanguages(t *testing.T) {
	sqlDB, connStr := setupDBWithURL(t)
	ctx := context.Background()
	if _, err := database.Migrate(ctx, connStr); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	rows, err := sqlDB.QueryContext(ctx, "SELECT code, name FROM languages")
	if err != nil {
		t.Fatalf("read languages: %v", err)
	}
	defer rows.Close()
	names := map[string]string{}
	for rows.Next() {
		var code, name string
		if err := rows.Scan(&code, &name); err != nil {
			t.Fatalf("scan language: %v", err)
		}
		if langcode.Normalize(code) != code {
			t.Errorf("language code %q is stored as %q would normalize to %q", code, code, langcode.Normalize(code))
		}
		if name == "" {
			t.Errorf("language %q has no name", code)
		}
		names[code] = name
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read languages: %v", err)
	}

	want := map[string]string{
		"en":      "English",
		"de":      "German",
		"pl":      "Polish",
		"en-us":   "English (US)",
		"pt-br":   "Portuguese (Brazil)",
		"zh-hans": "Chinese (Simplified)",
	}
	for code, name := range want {
		if names[code] != name {
			t.Errorf("language %q = %q, want %q (%d languages after migrate)", code, names[code], name, len(names))
		}
	}
}

// The migration keeps rows a database already holds, edited names included,
// and a rollback deletes none.
func TestIntegrationLanguagesMigrationKeepsExistingRows(t *testing.T) {
	db := setupDB(t)
	ctx := context.Background()
	provider, migrations := migrationProvider(t, db)
	const languagesVersion = 20261218122006
	before := int64(0)
	for _, m := range migrations {
		if m.Version < languagesVersion && m.Version > before {
			before = m.Version
		}
	}
	if _, err := provider.UpTo(ctx, before); err != nil {
		t.Fatalf("up to %d: %v", before, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO languages (code, name) VALUES
		('en', 'English (edited)'), ('xx-test', 'Test language')`); err != nil {
		t.Fatalf("insert existing languages: %v", err)
	}

	if _, err := provider.UpTo(ctx, languagesVersion); err != nil {
		t.Fatalf("up to %d over existing rows: %v", languagesVersion, err)
	}
	assertLanguageNames(t, db, map[string]string{
		"en":      "English (edited)",
		"xx-test": "Test language",
		"de":      "German",
	})

	if _, err := provider.Down(ctx); err != nil {
		t.Fatalf("down from %d: %v", languagesVersion, err)
	}
	assertLanguageNames(t, db, map[string]string{
		"en":      "English (edited)",
		"xx-test": "Test language",
		"de":      "German",
	})
}

func assertLanguageNames(t *testing.T, db *sql.DB, want map[string]string) {
	t.Helper()
	for code, name := range want {
		var got string
		err := db.QueryRowContext(context.Background(), "SELECT name FROM languages WHERE code = $1", code).Scan(&got)
		if err != nil || got != name {
			t.Errorf("language %q = %q (err %v), want %q", code, got, err, name)
		}
	}
}
