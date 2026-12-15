package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeDropBadOutput = int64(20261106080426)
	verDropBadOutput       = int64(20261106130258)
)

// TestMigrationDropBadOutputAction verifies migration 20261106130258: engine
// rows lose bad_output_action and keep everything else; Down brings the column
// back, filled with reject on LLM rows.
func TestMigrationDropBadOutputAction(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verBeforeDropBadOutput); err != nil {
		t.Fatalf("up to pre-migration: %v", err)
	}

	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Alpha','alpha') RETURNING id`)
	engine := f.scanID("insert engine",
		`INSERT INTO ai_engines (tenant_id, name, purpose) VALUES ($1,'Review','qe_ape') RETURNING id`, tenant)
	prompt := f.scanID("insert prompt",
		`INSERT INTO ai_prompts (tenant_id, name, prompt_text) VALUES ($1,'Reviewer','Check it') RETURNING id`, tenant)
	llm := f.scanID("insert llm row",
		`INSERT INTO ai_engine_rows (engine_id, source_lang, target_langs, system_prompt_id, bad_output_action, model, sort_order)
		 VALUES ($1,'*','{*}',$2,'ignore','gpt-4o',0) RETURNING id`, engine, prompt)

	columnCount := func(want int) {
		t.Helper()
		f.count(want, `SELECT count(*) FROM information_schema.columns
			WHERE table_name = 'ai_engine_rows' AND column_name = 'bad_output_action'`)
	}

	if err := goose.UpTo(sqldb, dir, verDropBadOutput); err != nil {
		t.Fatalf("up to drop migration: %v", err)
	}
	columnCount(0)
	f.count(1, `SELECT count(*) FROM ai_engine_rows WHERE id = $1 AND model = 'gpt-4o' AND system_prompt_id = $2`, llm, prompt)

	if err := goose.DownTo(sqldb, dir, verBeforeDropBadOutput); err != nil {
		t.Fatalf("down: %v", err)
	}
	columnCount(1)
	f.count(1, `SELECT count(*) FROM ai_engine_rows WHERE id = $1 AND bad_output_action = 'reject'`, llm)
}
