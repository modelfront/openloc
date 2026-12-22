package database_test

import (
	"context"
	"testing"
)

// An acceptance needs no version after the migration; a rollback names the
// version of such a row "unknown" and keeps every row, versions included.
func TestIntegrationStoreTermsVersionOptional(t *testing.T) {
	db := setupDB(t)
	ctx := context.Background()
	provider, migrations := migrationProvider(t, db)
	const version = 20261221141819
	before := int64(0)
	for _, m := range migrations {
		if m.Version < version && m.Version > before {
			before = m.Version
		}
	}
	if _, err := provider.UpTo(ctx, before); err != nil {
		t.Fatalf("up to %d: %v", before, err)
	}
	var oldID, newID int64
	if err := db.QueryRowContext(ctx, `INSERT INTO tenants (name, slug) VALUES ('Old', 'old') RETURNING id`).Scan(&oldID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO tenants (name, slug) VALUES ('New', 'new') RETURNING id`).Scan(&newID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO store_terms_acceptances (tenant_id, terms_version) VALUES ($1, NULL)`, newID); err == nil {
		t.Fatal("an acceptance without a version saved before the migration")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO store_terms_acceptances (tenant_id, terms_version) VALUES ($1, '2026-12-15')`, oldID); err != nil {
		t.Fatal(err)
	}

	if _, err := provider.UpTo(ctx, version); err != nil {
		t.Fatalf("up to %d: %v", version, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO store_terms_acceptances (tenant_id) VALUES ($1)`, newID); err != nil {
		t.Fatalf("an acceptance without a version after the migration: %v", err)
	}

	if _, err := provider.Down(ctx); err != nil {
		t.Fatalf("down: %v", err)
	}
	got := map[int64]string{}
	rows, err := db.QueryContext(ctx, `SELECT tenant_id, terms_version FROM store_terms_acceptances`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var v string
		if err := rows.Scan(&id, &v); err != nil {
			t.Fatal(err)
		}
		got[id] = v
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[oldID] != "2026-12-15" || got[newID] != "unknown" {
		t.Fatalf("rows after the rollback = %v, want %d: 2026-12-15, %d: unknown", got, oldID, newID)
	}
}
