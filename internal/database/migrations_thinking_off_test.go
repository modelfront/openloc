package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeStripThinkingOff = int64(20261103135504)
	verStripThinkingOff       = int64(20261106051243)
)

// TestMigrationStripThinkingOff verifies migration 20261106051243: an engine
// row on a model that rejects thinking:{type:disabled} at every effort loses
// its stored thinking setting, so it can be saved again; its other settings
// stay, and rows on models that accept the setting keep it.
func TestMigrationStripThinkingOff(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verBeforeStripThinkingOff); err != nil {
		t.Fatalf("up to pre-migration: %v", err)
	}

	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Alpha','alpha') RETURNING id`)
	engine := f.scanID("insert engine",
		`INSERT INTO ai_engines (tenant_id, name, purpose) VALUES ($1,'Review','qe_ape') RETURNING id`, tenant)
	row := func(model, settings string) int64 {
		return f.scanID("insert row "+model,
			`INSERT INTO ai_engine_rows (engine_id, source_lang, target_langs, model, settings, sort_order)
			 VALUES ($1,'en','{de}',$2,$3::jsonb,0) RETURNING id`, engine, model, settings)
	}
	opus55 := row("claude-opus-5-5", `{"thinking":"disabled","effort":"low","batch_segments":10}`)
	sonnet55 := row("claude-sonnet-5-5-20261001", `{"thinking":"disabled"}`)
	fable := row("claude-fable-5-1", `{"thinking":"disabled"}`)
	opus5 := row("claude-opus-5", `{"thinking":"disabled","effort":"high"}`)
	haiku55 := row("claude-haiku-5-5", `{"thinking":"disabled"}`)

	if err := goose.UpTo(sqldb, dir, verStripThinkingOff); err != nil {
		t.Fatalf("up to strip-thinking-off migration: %v", err)
	}

	for _, id := range []int64{opus55, sonnet55, fable} {
		f.count(0, `SELECT count(*) FROM ai_engine_rows WHERE id = $1 AND settings ? 'thinking'`, id)
	}
	f.count(1, `SELECT count(*) FROM ai_engine_rows WHERE id = $1
		AND settings = '{"effort":"low","batch_segments":10}'::jsonb`, opus55)
	// Opus 5 and Haiku 5.5 accept thinking off at effort high or below.
	for _, id := range []int64{opus5, haiku55} {
		f.count(1, `SELECT count(*) FROM ai_engine_rows WHERE id = $1 AND settings->>'thinking' = 'disabled'`, id)
	}
}
