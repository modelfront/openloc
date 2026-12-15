package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeQASegmentContext = int64(20261116173000)
	verQASegmentContext       = int64(20261117103137)
)

// TestMigrationQASegmentContext verifies migration 20261117103137: a saved
// prompt's qa_findings key reads qa afterwards, in the same position; a prompt
// without it is untouched; Down restores qa_findings.
func TestMigrationQASegmentContext(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verBeforeQASegmentContext); err != nil {
		t.Fatalf("up to pre-migration: %v", err)
	}

	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Alpha','alpha') RETURNING id`)
	withQA := f.scanID("insert prompt with qa_findings",
		`INSERT INTO ai_prompts (tenant_id, name, prompt_text, segment_context)
		 VALUES ($1,'Reviewer','Check it','{tm_match,qa_findings,terms}') RETURNING id`, tenant)
	without := f.scanID("insert prompt without qa_findings",
		`INSERT INTO ai_prompts (tenant_id, name, prompt_text, segment_context)
		 VALUES ($1,'Plain','Check it','{terms}') RETURNING id`, tenant)

	if err := goose.UpTo(sqldb, dir, verQASegmentContext); err != nil {
		t.Fatalf("up: %v", err)
	}
	f.count(1, `SELECT count(*) FROM ai_prompts WHERE id = $1 AND segment_context = '{tm_match,qa,terms}'`, withQA)
	f.count(1, `SELECT count(*) FROM ai_prompts WHERE id = $1 AND segment_context = '{terms}'`, without)

	if err := goose.DownTo(sqldb, dir, verBeforeQASegmentContext); err != nil {
		t.Fatalf("down: %v", err)
	}
	f.count(1, `SELECT count(*) FROM ai_prompts WHERE id = $1 AND segment_context = '{tm_match,qa_findings,terms}'`, withQA)
	f.count(1, `SELECT count(*) FROM ai_prompts WHERE id = $1 AND segment_context = '{terms}'`, without)
}
