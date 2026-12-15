package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeStripModelSettings = int64(20261106051243)
	verStripModelSettings       = int64(20261106075710)
)

// TestMigrationStripModelSettings verifies migration 20261106075710: engine rows
// lose the stored settings their model rejects, so they can be saved again,
// and keep everything else.
func TestMigrationStripModelSettings(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verBeforeStripModelSettings); err != nil {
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
	gpt56 := row("gpt-5.6-luna", `{"reasoning_effort":"minimal","verbosity":"low"}`)
	gpt6 := row("gpt-6.1-terra", `{"reasoning_effort":"minimal"}`)
	o3 := row("o3", `{"reasoning_effort":"minimal"}`)
	gpt5 := row("gpt-5", `{"reasoning_effort":"minimal"}`)
	gpt5mini := row("gpt-5-mini", `{"reasoning_effort":"minimal"}`)
	opus47 := row("claude-opus-4-7", `{"temperature":0.3,"top_k":40,"thinking_budget_tokens":4096,"max_tokens":8000}`)
	opus46 := row("claude-opus-4-6", `{"temperature":0.3}`)
	mythos := row("claude-mythos-5-1", `{"thinking":"disabled","effort":"high"}`)
	haikuMax := row("claude-haiku-5-5", `{"thinking":"disabled","effort":"max"}`)
	haikuHigh := row("claude-haiku-5-5", `{"thinking":"disabled","effort":"high"}`)

	if err := goose.UpTo(sqldb, dir, verStripModelSettings); err != nil {
		t.Fatalf("up to strip-model-settings migration: %v", err)
	}

	settingsAre := func(id int64, want string) {
		t.Helper()
		f.count(1, `SELECT count(*) FROM ai_engine_rows WHERE id = $1 AND settings = $2::jsonb`, id, want)
	}
	// Minimal effort is gone after the original GPT-5 line, and never existed
	// on the o-series.
	settingsAre(gpt56, `{"verbosity":"low"}`)
	settingsAre(gpt6, `{}`)
	settingsAre(o3, `{}`)
	settingsAre(gpt5, `{"reasoning_effort":"minimal"}`)
	settingsAre(gpt5mini, `{"reasoning_effort":"minimal"}`)
	// Opus 4.7 takes no sampling knobs and no thinking budget; Opus 4.6 does.
	settingsAre(opus47, `{"max_tokens":8000}`)
	settingsAre(opus46, `{"temperature":0.3}`)
	// Mythos always thinks.
	settingsAre(mythos, `{"effort":"high"}`)
	// Haiku 5.5 takes thinking off only at effort high or below.
	settingsAre(haikuMax, `{"thinking":"disabled"}`)
	settingsAre(haikuHigh, `{"thinking":"disabled","effort":"high"}`)
}
