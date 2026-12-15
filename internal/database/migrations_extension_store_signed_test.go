package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeStoreSigned = int64(20261208160128)
	verStoreSigned       = int64(20261208163433)
)

// TestMigrationExtensionStoreSigned verifies migration 20261208163433: every
// installed extension with a Store level (verified, official, community) is
// marked Store-signed, a sideloaded one is not. Down drops the column.
func TestMigrationExtensionStoreSigned(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verBeforeStoreSigned); err != nil {
		t.Fatalf("up to pre-migration: %v", err)
	}
	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('t', 't') RETURNING id`)
	insertExt := `INSERT INTO extensions (tenant_id, ext_id, name, version, api_version, capabilities, manifest, storage_key, sha256, tier)
		VALUES ($1, $2, $2, '1.0.0', 1, '{qe}', '{}', 'k', 'x', $2) RETURNING id`
	want := map[string]bool{"verified": true, "official": true, "community": true, "sideloaded": false}
	ids := map[string]int64{}
	for tier := range want {
		ids[tier] = f.scanID("insert "+tier, insertExt, tenant, tier)
	}

	if err := goose.UpTo(sqldb, dir, verStoreSigned); err != nil {
		t.Fatalf("up to the migration: %v", err)
	}
	for tier, signed := range want {
		n := 0
		if signed {
			n = 1
		}
		f.count(n, `SELECT count(*) FROM extensions WHERE id = $1 AND store_signed`, ids[tier])
	}

	if err := goose.DownTo(sqldb, dir, verBeforeStoreSigned); err != nil {
		t.Fatalf("down: %v", err)
	}
	f.count(0, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'extensions' AND column_name = 'store_signed'`)
}

const verStoreSignedSha256 = int64(20261208221949)

// TestMigrationExtensionStoreSignedSha256 verifies migration 20261208221949:
// a row marked from the Store and an unsigned one are decided for their zip;
// a developer-signed one without the mark is left undecided, and so is a row
// inserted without the column. Down drops the column.
func TestMigrationExtensionStoreSignedSha256(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verTierCleanup); err != nil {
		t.Fatalf("up to pre-migration: %v", err)
	}
	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('t', 't') RETURNING id`)
	insertExt := `INSERT INTO extensions (tenant_id, ext_id, name, version, api_version, capabilities, manifest, storage_key, sha256, tier, developer_key, store_signed)
		VALUES ($1, $2, $2, '1.0.0', 1, '{qe}', '{}', 'k', 'x', $3, NULLIF($4, ''), $5) RETURNING id`
	store := f.scanID("insert store", insertExt, tenant, "store", "sideloaded", "dev", true)
	unsigned := f.scanID("insert unsigned", insertExt, tenant, "unsigned", "sideloaded", "", false)
	signed := f.scanID("insert signed", insertExt, tenant, "signed", "sideloaded", "dev", false)

	if err := goose.UpTo(sqldb, dir, verStoreSignedSha256); err != nil {
		t.Fatalf("up to the migration: %v", err)
	}
	f.count(2, `SELECT count(*) FROM extensions WHERE id IN ($1, $2) AND store_signed_sha256 = sha256`, store, unsigned)
	f.count(1, `SELECT count(*) FROM extensions WHERE id = $1 AND store_signed_sha256 IS NULL`, signed)
	old := f.scanID("insert without the column", `INSERT INTO extensions (tenant_id, ext_id, name, version, api_version, capabilities, manifest, storage_key, sha256, tier)
		VALUES ($1, 'old', 'old', '1.0.0', 1, '{qe}', '{}', 'k', 'x', 'verified') RETURNING id`, tenant)
	f.count(1, `SELECT count(*) FROM extensions WHERE id = $1 AND store_signed_sha256 IS NULL`, old)

	if err := goose.DownTo(sqldb, dir, verTierCleanup); err != nil {
		t.Fatalf("down: %v", err)
	}
	f.count(0, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'extensions' AND column_name = 'store_signed_sha256'`)
}
