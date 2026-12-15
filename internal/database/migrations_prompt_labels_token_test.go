package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforePromptLabelsToken = int64(20261109051252)
	verPromptLabelsToken       = int64(20261109132415)
)

// TestMigrationPromptLabelsToken verifies migration 20261109132415: saved
// prompts and their language additions that use <project_labels> read
// <labels> afterwards, the rest of their text unchanged; Down restores the
// earlier spelling.
func TestMigrationPromptLabelsToken(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verBeforePromptLabelsToken); err != nil {
		t.Fatalf("up to pre-migration: %v", err)
	}

	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Alpha','alpha') RETURNING id`)
	prompt := f.scanID("insert prompt",
		`INSERT INTO ai_prompts (tenant_id, name, prompt_text) VALUES ($1,'Reviewer','Project: <project_name>\n<project_labels>') RETURNING id`, tenant)
	other := f.scanID("insert untouched prompt",
		`INSERT INTO ai_prompts (tenant_id, name, prompt_text) VALUES ($1,'Plain','Check project_labels') RETURNING id`, tenant)
	addition := f.scanID("insert addition",
		`INSERT INTO ai_prompt_language_additions (prompt_id, target_languages, addition_text)
		 VALUES ($1,'{de}','Mind <project_labels> for German') RETURNING id`, prompt)

	if err := goose.UpTo(sqldb, dir, verPromptLabelsToken); err != nil {
		t.Fatalf("up: %v", err)
	}
	f.count(1, `SELECT count(*) FROM ai_prompts WHERE id = $1 AND prompt_text = 'Project: <project_name>\n<labels>'`, prompt)
	f.count(1, `SELECT count(*) FROM ai_prompts WHERE id = $1 AND prompt_text = 'Check project_labels'`, other)
	f.count(1, `SELECT count(*) FROM ai_prompt_language_additions WHERE id = $1 AND addition_text = 'Mind <labels> for German'`, addition)

	if err := goose.DownTo(sqldb, dir, verBeforePromptLabelsToken); err != nil {
		t.Fatalf("down: %v", err)
	}
	f.count(1, `SELECT count(*) FROM ai_prompts WHERE id = $1 AND prompt_text = 'Project: <project_name>\n<project_labels>'`, prompt)
	f.count(1, `SELECT count(*) FROM ai_prompt_language_additions WHERE id = $1 AND addition_text = 'Mind <project_labels> for German'`, addition)
}
