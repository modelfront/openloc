package database_test

import (
	"context"
	"os"
	"testing"

	"github.com/pressly/goose/v3"
)

// An organization with a project is past its setup: the migration that adds
// the skips of the AI keys marks both as skipped there, keeps a time already
// set, and leaves an organization without a project, or with only a draft or
// a deleted one, as it was.
func TestIntegrationMigrateStartKeySkips(t *testing.T) {
	const version = 20261217133901
	db := setupDB(t)
	ctx := context.Background()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS(migrationsDir()), goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatalf("load migrations: %v", err)
	}
	if _, err := provider.UpTo(ctx, version-1); err != nil {
		t.Fatalf("up to the one before: %v", err)
	}
	org := func(slug, status string, deleted bool) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRowContext(ctx, `INSERT INTO tenants (name, slug) VALUES ($1, $1) RETURNING id`, slug).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if status != "" {
			if _, err := db.ExecContext(ctx, `WITH sp AS (INSERT INTO settings_profiles (tenant_id) VALUES ($1) RETURNING id)
				INSERT INTO projects (tenant_id, settings_profile_id, name, source_language, target_languages, status, deleted_at)
				SELECT $1, sp.id, 'P', 'en', '{de}', $2, CASE WHEN $3 THEN now() END FROM sp`, id, status, deleted); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	live := org("live", "in_progress", false)
	draft := org("draft", "draft", false)
	deleted := org("deleted", "in_progress", true)
	none := org("none", "", false)
	if _, err := db.ExecContext(ctx, `INSERT INTO get_started_org (tenant_id, store_skipped_at) VALUES ($1, '2026-01-01')`, live); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, version); err != nil {
		t.Fatalf("up: %v", err)
	}
	for _, c := range []struct {
		name    string
		id      int64
		skipped bool
	}{{"live", live, true}, {"draft", draft, false}, {"deleted", deleted, false}, {"none", none, false}} {
		var assistant, translation, store bool
		err := db.QueryRowContext(ctx, `SELECT
				COALESCE(bool_or(assistant_skipped_at IS NOT NULL), false),
				COALESCE(bool_or(translation_skipped_at IS NOT NULL), false),
				COALESCE(bool_or(store_skipped_at = '2026-01-01'), false)
			FROM get_started_org WHERE tenant_id = $1`, c.id).Scan(&assistant, &translation, &store)
		if err != nil {
			t.Fatal(err)
		}
		if assistant != c.skipped || translation != c.skipped {
			t.Errorf("%s: assistant skipped %v, translation skipped %v, want %v", c.name, assistant, translation, c.skipped)
		}
		if c.id == live && !store {
			t.Error("the store skip was lost")
		}
	}
}
