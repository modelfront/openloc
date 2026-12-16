package database_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"openloc/internal/reporoot"
	"openloc/internal/testutil"
)

func migrationsDir() string {
	return reporoot.Join("internal", "database", "migrations")
}

// setupDB returns a *sql.DB on a fresh, empty database: a new database on the
// shared test server when TEST_DATABASE_URL is set, else a new Postgres
// container. Every test migrates it from nothing itself. On the shared server
// it also calls t.Parallel: the caller must share no state with other tests.
func setupDB(t *testing.T) *sql.DB {
	t.Helper()
	db, _ := setupDBWithURL(t)
	return db
}

// setupDBWithURL is setupDB plus the connection string, for code that opens
// its own connections.
func setupDBWithURL(t *testing.T) (*sql.DB, string) {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping migration rollback test (-short)")
	}
	if testutil.HasSharedDB() {
		// Before the database exists, so only the running tests hold one.
		// Containers stay serial to spare the laptop's Docker.
		t.Parallel()
		connStr, _ := testutil.EmptySharedDB(t)
		return openDB(t, connStr), connStr
	}

	os.Setenv("TESTCONTAINERS_RYUK_DISABLED", "false")

	ctx := context.Background()
	container, err := postgres.Run(ctx,
		testutil.PostgresImage,
		postgres.WithDatabase("migration_rollback_test"),
		postgres.WithUsername("test"),
		postgres.WithPassword("test"),
		// Wait for the log AND the mapped port: under full-gate docker load the
		// "ready" log can appear before the host port mapping is inspectable,
		// making ConnectionString fail with `port "5432/tcp" not found`
		testcontainers.WithWaitStrategy(
			wait.ForAll(
				wait.ForLog("database system is ready to accept connections").
					WithOccurrence(2).
					WithStartupTimeout(30*time.Second),
				wait.ForListeningPort("5432/tcp").
					WithStartupTimeout(30*time.Second),
			),
		),
	)
	if err != nil {
		t.Fatalf("start postgres container: %v", err)
	}
	t.Cleanup(func() {
		container.Terminate(ctx)
	})

	connStr, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}
	return openDB(t, connStr), connStr
}

// openDB opens connStr and closes it when the test ends.
func openDB(t *testing.T, connStr string) *sql.DB {
	t.Helper()
	db, err := sql.Open("pgx", connStr)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// migrationProvider reads and parses the migrations folder once, for tests
// that step through every migration many times.
func migrationProvider(t *testing.T, db *sql.DB) (*goose.Provider, []*goose.Source) {
	t.Helper()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS(migrationsDir()))
	if err != nil {
		t.Fatalf("load migrations: %v", err)
	}
	migrations := provider.ListSources()
	if len(migrations) == 0 {
		t.Fatal("no migrations found")
	}
	return provider, migrations
}

// TestMigrationUpDown applies every migration and rolls them back one by one,
// down to the first file, whose Down refuses: it would drop every table.
func TestMigrationUpDown(t *testing.T) {
	db := setupDB(t)
	ctx := context.Background()
	provider, migrations := migrationProvider(t, db)

	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	assertVersion(t, provider, migrations[len(migrations)-1].Version)

	for i := len(migrations) - 1; i >= 1; i-- {
		m := migrations[i]
		if _, err := provider.Down(ctx); err != nil {
			t.Fatalf("down from version %d (%s): %v", m.Version, filepath.Base(m.Path), err)
		}
	}
	first := migrations[0].Version
	assertVersion(t, provider, first)

	if _, err := provider.Down(ctx); err == nil || !strings.Contains(err.Error(), "cannot be rolled back") {
		t.Errorf("down from the first migration = %v, want it refused", err)
	}
	assertVersion(t, provider, first)
	var tenants bool
	if err := db.QueryRowContext(ctx, "SELECT to_regclass('public.tenants') IS NOT NULL").Scan(&tenants); err != nil || !tenants {
		t.Errorf("tables after the refused rollback: present=%v err=%v", tenants, err)
	}
}

// assertVersion fails the test unless want is the newest applied version.
func assertVersion(t *testing.T, provider *goose.Provider, want int64) {
	t.Helper()
	got, err := provider.GetDBVersion(context.Background())
	if err != nil {
		t.Fatalf("get db version: %v", err)
	}
	if got != want {
		t.Fatalf("database is at version %d, want %d", got, want)
	}
}

// TestMigrationUpDownIndividual takes each migration after the first up, down
// and up again, so every Up/Down pair is self-consistent.
func TestMigrationUpDownIndividual(t *testing.T) {
	db := setupDB(t)
	ctx := context.Background()
	provider, migrations := migrationProvider(t, db)

	// Migrations that cannot be taken down and up again, by version, with the
	// reason (an enum value added, a lossy data change).
	skipDownReUp := map[int64]string{}

	if _, err := provider.UpTo(ctx, migrations[0].Version); err != nil {
		t.Fatalf("up to the first migration: %v", err)
	}
	for i, m := range migrations[1:] {
		t.Run(fmt.Sprintf("up_down_%s", filepath.Base(m.Path)), func(t *testing.T) {
			if _, err := provider.UpTo(ctx, m.Version); err != nil {
				t.Fatalf("up to %d: %v", m.Version, err)
			}
			assertVersion(t, provider, m.Version)

			if reason, skip := skipDownReUp[m.Version]; skip {
				t.Logf("skipping down+re-up: %s", reason)
				return
			}

			if _, err := provider.Down(ctx); err != nil {
				t.Fatalf("down from %d: %v", m.Version, err)
			}
			assertVersion(t, provider, migrations[i].Version)

			// The next migration starts from this version.
			if _, err := provider.UpTo(ctx, m.Version); err != nil {
				t.Fatalf("re-up to %d: %v", m.Version, err)
			}
		})
	}
}
