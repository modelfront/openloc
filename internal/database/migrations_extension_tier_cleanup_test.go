package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeTierCleanup = int64(20261208163433)
	verTierCleanup       = int64(20261208210814)
)

// TestMigrationTierCleanup verifies migration 20261208210814: an official
// extension becomes verified, a community one sideloaded and still under the
// Store license rule, a policy keeps only the two levels, and the old values
// are refused from then on. Down allows them again.
func TestMigrationTierCleanup(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verBeforeTierCleanup); err != nil {
		t.Fatalf("up to pre-migration: %v", err)
	}
	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('t', 't') RETURNING id`)
	other := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('o', 'o') RETURNING id`)
	insertExt := `INSERT INTO extensions (tenant_id, ext_id, name, version, api_version, capabilities, manifest, storage_key, sha256, tier, store_signed)
		VALUES ($1, $2, $2, '1.0.0', 1, '{qe}', '{}', 'k', 'x', $2, false) RETURNING id`
	official := f.scanID("insert official", insertExt, tenant, "official")
	community := f.scanID("insert community", insertExt, tenant, "community")
	sideloaded := f.scanID("insert sideloaded", insertExt, tenant, "sideloaded")
	f.exec("insert policy", `INSERT INTO extension_policies (tenant_id, allowed_tiers) VALUES ($1, '{official,community,sideloaded}')`, tenant)
	f.exec("insert policy", `INSERT INTO extension_policies (tenant_id, allowed_tiers) VALUES ($1, '{community}')`, other)

	if err := goose.UpTo(sqldb, dir, verTierCleanup); err != nil {
		t.Fatalf("up to the tier cleanup: %v", err)
	}
	for id, want := range map[int64]string{official: "verified", community: "sideloaded", sideloaded: "sideloaded"} {
		f.count(1, `SELECT count(*) FROM extensions WHERE id = $1 AND tier = $2`, id, want)
	}
	f.count(1, `SELECT count(*) FROM extensions WHERE id = $1 AND store_signed`, community)
	f.count(0, `SELECT count(*) FROM extensions WHERE id = $1 AND store_signed`, sideloaded)
	f.count(1, `SELECT count(*) FROM extension_policies WHERE tenant_id = $1 AND allowed_tiers = '{verified,sideloaded}'`, tenant)
	f.count(1, `SELECT count(*) FROM extension_policies WHERE tenant_id = $1 AND allowed_tiers = '{}'`, other)
	if _, err := sqldb.Exec(`UPDATE extensions SET tier = 'official' WHERE id = $1`, sideloaded); err == nil {
		t.Fatal("an old trust level was stored after the cleanup")
	}
	if _, err := sqldb.Exec(`UPDATE extension_policies SET allowed_tiers = '{community}' WHERE tenant_id = $1`, other); err == nil {
		t.Fatal("an old trust level was stored in a policy after the cleanup")
	}

	if err := goose.DownTo(sqldb, dir, verBeforeTierCleanup); err != nil {
		t.Fatalf("down: %v", err)
	}
	f.exec("store an old level", `UPDATE extensions SET tier = 'community' WHERE id = $1`, sideloaded)
}
