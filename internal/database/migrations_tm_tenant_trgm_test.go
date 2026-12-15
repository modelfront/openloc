package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeTenantTrgm     = int64(20261106080426)
	verTenantTrgm           = int64(20261106104721)
	verBeforeDropTenantTrgm = int64(20261109072027)
	verDropTenantTrgm       = int64(20261109143749)
)

const (
	// tenantTrgmIndex counts a valid GiST index on (tm_id, source_text trigrams).
	tenantTrgmIndex = `SELECT count(*) FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
		WHERE c.relname = 'idx_tm_tenant_source_trgm' AND i.indisvalid
		  AND pg_get_indexdef(i.indexrelid) LIKE '%USING gist (tm_id, source_text gist_trgm_ops)%'`
	// anyTenantTrgmIndex also counts an invalid leftover of a failed build.
	anyTenantTrgmIndex = `SELECT count(*) FROM pg_class WHERE relname = 'idx_tm_tenant_source_trgm'`
	btreeGist          = `SELECT count(*) FROM pg_extension WHERE extname = 'btree_gist'`
	sourceTrgmIndex    = `SELECT count(*) FROM pg_class WHERE relname = 'idx_tm_source_trgm'`
)

// seedTMEntries adds one tenant and one TM holding 200 entries, and returns
// the TM's id.
func seedTMEntries(f *routerFixture) int64 {
	f.t.Helper()
	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Alpha','alpha') RETURNING id`)
	tm := f.scanID("insert tm", `INSERT INTO tm_collections (name, tenant_id) VALUES ('TM', $1) RETURNING id`, tenant)
	f.exec("entries", `INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text,
		source_hash, target_hash, created_by, updated_by, tu_id)
		SELECT $1, 'en', 'de', 'entry ' || g, 'eintrag ' || g, md5('entry ' || g), md5('eintrag ' || g), 'test', 'test', ''
		FROM generate_series(1, 200) g`, tm)
	return tm
}

// TestMigrationTMTenantTrgmIndex verifies migration 20261106104721 on a
// database that already holds TM entries: Up adds btree_gist and a valid GiST
// index on (tm_id, source_text trigrams) beside the source-only trigram
// index, Down removes the index and keeps the extension, and Up runs again
// cleanly after Down.
func TestMigrationTMTenantTrgmIndex(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verBeforeTenantTrgm); err != nil {
		t.Fatalf("up to pre-migration: %v", err)
	}
	tm := seedTMEntries(f)

	for round := 1; round <= 2; round++ {
		if err := goose.UpTo(sqldb, dir, verTenantTrgm); err != nil {
			t.Fatalf("round %d: up: %v", round, err)
		}
		f.count(1, tenantTrgmIndex)
		f.count(1, btreeGist)
		f.count(1, sourceTrgmIndex)

		if err := goose.DownTo(sqldb, dir, verBeforeTenantTrgm); err != nil {
			t.Fatalf("round %d: down: %v", round, err)
		}
		f.count(0, anyTenantTrgmIndex)
		f.count(1, btreeGist)
		f.count(1, sourceTrgmIndex)
	}
	f.count(200, `SELECT count(*) FROM translation_memory WHERE tm_id = $1`, tm)
}

// TestMigrationDropTMTenantTrgmIndex verifies migration 20261109143749 on a
// database that holds TM entries and the GiST index: Up drops the index and
// btree_gist and keeps the source-only trigram index, Down builds a valid
// GiST index again with its extension, also over the invalid leftover of a
// failed concurrent build, and Up runs again cleanly after Down.
func TestMigrationDropTMTenantTrgmIndex(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verBeforeDropTenantTrgm); err != nil {
		t.Fatalf("up to pre-migration: %v", err)
	}
	tm := seedTMEntries(f)
	f.count(1, tenantTrgmIndex)
	f.count(1, btreeGist)

	up := func(step string) {
		t.Helper()
		if err := goose.UpTo(sqldb, dir, verDropTenantTrgm); err != nil {
			t.Fatalf("%s: up: %v", step, err)
		}
		f.count(0, anyTenantTrgmIndex)
		f.count(0, btreeGist)
		f.count(1, sourceTrgmIndex)
	}
	down := func(step string) {
		t.Helper()
		if err := goose.DownTo(sqldb, dir, verBeforeDropTenantTrgm); err != nil {
			t.Fatalf("%s: down: %v", step, err)
		}
		f.count(1, tenantTrgmIndex)
		f.count(1, btreeGist)
		f.count(1, sourceTrgmIndex)
	}

	up("first")
	down("first")
	up("after down")

	// A unique index on tm_id fails on the 200 entries of one TM and leaves an
	// invalid index of that name behind, as a failed concurrent build does.
	if _, err := sqldb.Exec(`CREATE UNIQUE INDEX CONCURRENTLY idx_tm_tenant_source_trgm ON translation_memory (tm_id)`); err == nil {
		t.Fatal("unique index on tm_id was built; want it to fail and leave an invalid index")
	}
	f.count(1, anyTenantTrgmIndex)
	f.count(0, tenantTrgmIndex)
	down("over an invalid leftover")

	f.count(200, `SELECT count(*) FROM translation_memory WHERE tm_id = $1`, tm)
}
