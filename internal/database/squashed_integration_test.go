package database_test

import (
	"context"
	"database/sql"
	"slices"
	"strconv"
	"strings"
	"testing"

	"openloc/internal/database"
)

// recordOldDatabase makes a migrated database look like one migrated file by
// file before the squash: every squashed version is recorded, except missing.
// Newer migrations stay recorded.
func recordOldDatabase(t *testing.T, sqlDB *sql.DB, missing ...int64) {
	t.Helper()
	ctx := context.Background()
	squashed := database.SquashedVersions()
	if _, err := sqlDB.ExecContext(ctx, "DELETE FROM goose_db_version WHERE version_id BETWEEN 1 AND $1", squashed[len(squashed)-1]); err != nil {
		t.Fatalf("clear goose versions: %v", err)
	}
	for _, v := range squashed {
		if slices.Contains(missing, v) {
			continue
		}
		if _, err := sqlDB.ExecContext(ctx, "INSERT INTO goose_db_version (version_id, is_applied) VALUES ($1, true)", v); err != nil {
			t.Fatalf("record version %d: %v", v, err)
		}
	}
}

func recordedVersions(t *testing.T, sqlDB *sql.DB) int {
	t.Helper()
	var n int
	if err := sqlDB.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM goose_db_version").Scan(&n); err != nil {
		t.Fatalf("count goose versions: %v", err)
	}
	return n
}

// A database from before the squash is either complete, and then skips the
// squashed file, or refused by both the migrate run and the startup check.
func TestIntegrationMigrateDatabaseFromBeforeTheSquash(t *testing.T) {
	sqlDB, connStr := setupDBWithURL(t)
	ctx := context.Background()
	if _, err := database.Migrate(ctx, connStr); err != nil {
		t.Fatalf("migrate the empty database: %v", err)
	}
	pool, err := database.New(ctx, connStr)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	squashed := database.SquashedVersions()
	newest := squashed[len(squashed)-1]
	older := squashed[len(squashed)-2]

	t.Run("complete", func(t *testing.T) {
		recordOldDatabase(t, sqlDB)
		// A version recorded by a branch whose migration never reached a release.
		if _, err := sqlDB.ExecContext(ctx, "INSERT INTO goose_db_version (version_id, is_applied) VALUES (20261105095235, true)"); err != nil {
			t.Fatalf("record a withdrawn version: %v", err)
		}
		if err := database.VerifyMigrated(ctx, pool); err != nil {
			t.Errorf("VerifyMigrated = %v, want nil", err)
		}
		if _, err := database.Migrate(ctx, connStr); err != nil {
			t.Errorf("Migrate = %v, want nil", err)
		}
	})

	for _, tc := range []struct {
		name    string
		missing []int64
		want    string
	}{
		// What a server several versions behind looks like.
		{"behind", []int64{older, newest}, "lacks 2 migration(s)"},
		// The squashed file's own version is recorded, so goose sees nothing
		// pending although a table or column is missing.
		{"only an older one missing", []int64{older}, "lacks 1 migration(s)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recordOldDatabase(t, sqlDB, tc.missing...)
			before := recordedVersions(t, sqlDB)

			_, migrateErr := database.Migrate(ctx, connStr)
			for check, err := range map[string]error{"Migrate": migrateErr, "VerifyMigrated": database.VerifyMigrated(ctx, pool)} {
				if err == nil {
					t.Errorf("%s accepted the database", check)
					continue
				}
				for _, want := range []string{tc.want, strconv.FormatInt(older, 10), "Upgrade to v0.3.0 first"} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("%s = %v, want it to say %q", check, err, want)
					}
				}
			}
			if after := recordedVersions(t, sqlDB); after != before {
				t.Errorf("a refused run recorded %d version(s)", after-before)
			}
		})
	}
}

// A migration numbered below the squashed file runs before it on an empty
// database, where the tables it changes do not exist yet.
func TestMigrationsAreNewerThanTheSquashedFile(t *testing.T) {
	squashed := database.SquashedVersions()
	newest := squashed[len(squashed)-1]
	if !slices.IsSorted(squashed) || squashed[0] != 1 {
		t.Fatalf("squashed_versions.txt must be sorted and start at 1")
	}
	found := false
	for _, name := range sqlMigrationsOnDisk(t) {
		switch v := migrationVersion(t, name); {
		case v == newest:
			found = true
		case v < newest:
			t.Errorf("%s is older than the squashed migration %d: create it again with `make migrate-create`", name, newest)
		}
	}
	if !found {
		t.Errorf("no migration file has the newest squashed version %d", newest)
	}
}
