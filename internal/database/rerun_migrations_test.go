package database_test

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/pressly/goose/v3"
)

// Migrations whose statements must also run on a database that has their
// objects already: some databases recorded them under another version.
var runAgainMigrations = []int64{
	20261217080823, // MadCap Flare format
	20261217080824, // MadCap Flare packages
	20261217080825, // tenant_storage view
	20261217080826, // MadCap Flare packages created_by index
}

// A database that ran these migrations under another version runs them once
// more: every statement must pass over the objects it finds. Both runs stop
// at the last of them, the schema those databases have when they do; a later
// migration may change the same objects.
func TestMigrationsRunAgainOverTheirOwnObjects(t *testing.T) {
	db := setupDB(t)
	ctx := context.Background()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS(migrationsDir()), goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatalf("load migrations: %v", err)
	}
	last := slices.Max(runAgainMigrations)
	if _, err := provider.UpTo(ctx, last); err != nil {
		t.Fatalf("up to %d: %v", last, err)
	}
	for _, v := range runAgainMigrations {
		res, err := db.ExecContext(ctx, `DELETE FROM goose_db_version WHERE version_id = $1`, v)
		if err != nil {
			t.Fatal(err)
		}
		if n, _ := res.RowsAffected(); n != 1 {
			t.Fatalf("version %d was not recorded: is the file gone?", v)
		}
	}
	results, err := provider.UpTo(ctx, last)
	if err != nil {
		t.Fatalf("running the migrations again: %v", err)
	}
	if len(results) != len(runAgainMigrations) {
		t.Fatalf("ran %d migrations again, want %d", len(results), len(runAgainMigrations))
	}
}
