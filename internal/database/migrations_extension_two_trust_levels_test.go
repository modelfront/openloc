package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeTwoTrustLevels = int64(20261207131722)
	verTwoTrustLevels       = int64(20261208141947)
)

// TestMigrationTwoTrustLevels verifies migration 20261208141947: an official
// extension becomes verified and a community one keeps its value; a policy
// that allowed official allows verified, community is dropped, never turned
// into sideloaded, and the list stays in canonical order. Down lets a policy
// that allows verified allow official again.
func TestMigrationTwoTrustLevels(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verBeforeTwoTrustLevels); err != nil {
		t.Fatalf("up to pre-migration: %v", err)
	}
	tenant := func(slug string) int64 {
		return f.scanID("insert tenant "+slug, `INSERT INTO tenants (name, slug) VALUES ($1, $1) RETURNING id`, slug)
	}
	ext := func(tenantID int64, tier string) int64 {
		return f.scanID("insert extension "+tier,
			`INSERT INTO extensions (tenant_id, ext_id, name, version, api_version, capabilities, manifest, storage_key, sha256, tier)
			 VALUES ($1, $2, $2, '1.0.0', 1, '{qe}', '{}', 'k', 'x', $2) RETURNING id`, tenantID, tier)
	}
	policy := func(tenantID int64, tiers string) {
		f.exec("insert policy "+tiers, `INSERT INTO extension_policies (tenant_id, allowed_tiers) VALUES ($1, $2::text[])`, tenantID, tiers)
	}
	a, b, c, d, e := tenant("a"), tenant("b"), tenant("c"), tenant("d"), tenant("e")
	official, community, sideloaded := ext(a, "official"), ext(a, "community"), ext(a, "sideloaded")
	policy(a, `{official,verified,sideloaded}`)
	policy(b, `{official,community}`)
	policy(c, `{community}`)
	policy(d, `{community,sideloaded}`)
	policy(e, `{}`)

	if err := goose.UpTo(sqldb, dir, verTwoTrustLevels); err != nil {
		t.Fatalf("up to two-trust-levels migration: %v", err)
	}
	for id, want := range map[int64]string{official: "verified", community: "community", sideloaded: "sideloaded"} {
		f.count(1, `SELECT count(*) FROM extensions WHERE id = $1 AND tier = $2`, id, want)
	}
	up := map[int64]string{a: `{verified,sideloaded}`, b: `{verified}`, c: `{}`, d: `{sideloaded}`, e: `{}`}
	for id, want := range up {
		f.count(1, `SELECT count(*) FROM extension_policies WHERE tenant_id = $1 AND allowed_tiers = $2::text[]`, id, want)
	}

	if err := goose.DownTo(sqldb, dir, verBeforeTwoTrustLevels); err != nil {
		t.Fatalf("down: %v", err)
	}
	down := map[int64]string{a: `{official,verified,sideloaded}`, b: `{official,verified}`, c: `{}`, d: `{sideloaded}`, e: `{}`}
	for id, want := range down {
		f.count(1, `SELECT count(*) FROM extension_policies WHERE tenant_id = $1 AND allowed_tiers = $2::text[]`, id, want)
	}
}
