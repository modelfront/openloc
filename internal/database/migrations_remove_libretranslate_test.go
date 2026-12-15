package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeRemoveLibreTranslate = int64(20261213112539)
	verRemoveLibreTranslate       = int64(20261214080626)
)

// TestMigrationRemoveLibreTranslate verifies migration 20261214080626: the
// LibreTranslate integration leaves the server, and so does every
// LibreTranslate engine no live router uses. An engine a live router uses
// stays, as the engine delete in the app would refuse it too, and is switched
// off, so its routers show that it cannot translate; other engines and
// integrations are not touched.
func TestMigrationRemoveLibreTranslate(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verBeforeRemoveLibreTranslate); err != nil {
		t.Fatalf("up to pre-migration: %v", err)
	}
	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('t', 't') RETURNING id`)
	engine := func(name, engineType string) int64 {
		return f.scanID("insert engine "+name,
			`INSERT INTO mt_engines (tenant_id, name, engine_type) VALUES ($1, $2, $3) RETURNING id`, tenant, name, engineType)
	}
	unused := engine("unused", "libretranslate")
	routerDefault := engine("router default", "libretranslate")
	inRule := engine("in a rule", "libretranslate")
	deletedRouterOnly := engine("deleted router only", "libretranslate")
	longGone := engine("long gone", "libretranslate")
	mock := engine("mock", "mock")
	other := engine("other", "deepl")
	f.exec("delete an engine before", `UPDATE mt_engines SET deleted_at = '2026-01-01' WHERE id = $1`, longGone)

	router := func(name string, def *int64) int64 {
		return f.scanID("insert router "+name,
			`INSERT INTO mt_routers (tenant_id, name, default_mt_engine_id) VALUES ($1, $2, $3) RETURNING id`, tenant, name, def)
	}
	router("default", &routerDefault)
	rules := router("rules", &other)
	f.exec("insert rule", `INSERT INTO mt_router_rules (router_id, target_lang, mt_engine_id) VALUES ($1, 'de', $2)`, rules, inRule)
	gone := router("gone", &deletedRouterOnly)
	f.exec("delete a router", `UPDATE mt_routers SET deleted_at = now() WHERE id = $1`, gone)

	insertExt := `INSERT INTO server_extensions (ext_id, name, version, api_version, capabilities, manifest, sha256, zip_sha256, storage_key, developer_key)
		VALUES ($1, $1, '1.0.0', 1, '{mt_engine}', '{}', 'x', 'x', 'k', 'd')`
	f.exec("insert integration", insertExt, "libretranslate")
	f.exec("insert integration", insertExt, "deepl")

	if err := goose.UpTo(sqldb, dir, verRemoveLibreTranslate); err != nil {
		t.Fatalf("up to the removal: %v", err)
	}
	for _, id := range []int64{unused, deletedRouterOnly} {
		f.count(1, `SELECT count(*) FROM mt_engines WHERE id = $1 AND deleted_at IS NOT NULL`, id)
	}
	for _, id := range []int64{routerDefault, inRule, mock, other} {
		f.count(1, `SELECT count(*) FROM mt_engines WHERE id = $1 AND deleted_at IS NULL`, id)
	}
	for _, id := range []int64{routerDefault, inRule} {
		f.count(1, `SELECT count(*) FROM mt_engines WHERE id = $1 AND NOT enabled`, id)
	}
	for _, id := range []int64{mock, other} {
		f.count(1, `SELECT count(*) FROM mt_engines WHERE id = $1 AND enabled`, id)
	}
	f.count(1, `SELECT count(*) FROM mt_engines WHERE id = $1 AND deleted_at = '2026-01-01'`, longGone)
	f.count(0, `SELECT count(*) FROM server_extensions WHERE ext_id = 'libretranslate'`)
	f.count(1, `SELECT count(*) FROM server_extensions WHERE ext_id = 'deepl'`)

	if err := goose.DownTo(sqldb, dir, verBeforeRemoveLibreTranslate); err != nil {
		t.Fatalf("down: %v", err)
	}
}
