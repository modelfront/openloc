package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeStoreTerms = int64(20261208142242)
	verStoreTerms       = int64(20261208160128)
)

// TestMigrationStoreTermsSignIn: every customer organization that exists at
// the upgrade must accept the Store Terms at sign-in; vendor organizations
// and the demo organization are not held, and nobody has accepted yet.
func TestMigrationStoreTermsSignIn(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}
	if err := goose.UpTo(sqldb, dir, verBeforeStoreTerms); err != nil {
		t.Fatalf("up to pre-migration: %v", err)
	}
	for _, q := range []string{
		`INSERT INTO tenants (name, slug) VALUES ('Acme', 'acme'), ('Globex', 'globex')`,
		`INSERT INTO tenants (name, slug, kind) VALUES ('Playground', 'playground', 'demo')`,
		`INSERT INTO tenants (name, slug, kind, client_tenant_id) SELECT 'Acme vendor', 'acme-vendor', 'vendor', id FROM tenants WHERE slug = 'acme'`,
	} {
		if _, err := sqldb.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	check := func(step string) {
		t.Helper()
		t.Log(step)
		f.count(2, `SELECT count(*) FROM store_terms_signin_required r JOIN tenants t ON t.id = r.tenant_id WHERE t.slug IN ('acme', 'globex')`)
		f.count(2, `SELECT count(*) FROM store_terms_signin_required`)
		f.count(0, `SELECT count(*) FROM store_terms_acceptances`)
	}
	if err := goose.UpTo(sqldb, dir, verStoreTerms); err != nil {
		t.Fatalf("up: %v", err)
	}
	check("after up")
	if err := goose.DownTo(sqldb, dir, verBeforeStoreTerms); err != nil {
		t.Fatalf("down: %v", err)
	}
	if err := goose.UpTo(sqldb, dir, verStoreTerms); err != nil {
		t.Fatalf("up again: %v", err)
	}
	check("after down and up again")
}
