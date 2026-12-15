package testutil

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pressly/goose/v3"

	// pgx stdlib adapter for goose
	_ "github.com/jackc/pgx/v5/stdlib"
)

// testDatabaseURLEnv names a Postgres server that every test process of a run
// shares, as CI does: the URL of a superuser on its maintenance database.
// Each process then works in a database of its own, cloned from a template
// that holds every migration, instead of starting a container and migrating
// it. Unset, each process starts its own container. The server is meant for
// one run and then thrown away: a process leaves its database behind.
const testDatabaseURLEnv = "TEST_DATABASE_URL"

// sharedDBLockKey serializes template builds, clones and sweeps across the
// processes sharing one server (pg_advisory_lock on the maintenance database).
const sharedDBLockKey = 0x6f6c7464 // "oltd"

// staleTestDBAge is how old a test database must be before a later process
// drops it; far above any package's run time.
const staleTestDBAge = 6 * time.Hour

const (
	testDBPrefix   = "openloc_test_"
	templatePrefix = "openloc_tmpl_"
)

// cloneSharedDB returns the URL of a fresh database for this process on the
// shared server, building the migrated template first when no process has.
func cloneSharedDB(adminURL string) (string, error) {
	ctx := context.Background()
	sum, err := migrationsSum()
	if err != nil {
		return "", err
	}
	tmpl := templatePrefix + sum

	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return "", fmt.Errorf("connect to %s: %w", testDatabaseURLEnv, err)
	}
	defer admin.Close(ctx)

	// A session lock: released when the connection closes, also on a crash.
	if _, err := admin.Exec(ctx, "SELECT pg_advisory_lock($1)", sharedDBLockKey); err != nil {
		return "", fmt.Errorf("lock shared test server: %w", err)
	}

	var exists bool
	if err := admin.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", tmpl).Scan(&exists); err != nil {
		return "", fmt.Errorf("look up template: %w", err)
	}
	if !exists {
		if err := buildTemplate(ctx, admin, adminURL, tmpl); err != nil {
			return "", err
		}
	}
	if err := sweepStaleDatabases(ctx, admin, tmpl); err != nil {
		return "", err
	}

	name := testDBPrefix + strconv.FormatInt(time.Now().Unix(), 10) + "_" + strconv.Itoa(os.Getpid())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()+" TEMPLATE "+pgx.Identifier{tmpl}.Sanitize()); err != nil {
		return "", fmt.Errorf("clone template: %w", err)
	}
	return withDatabase(adminURL, name)
}

// buildTemplate migrates a new database under a temporary name and renames it
// only once every migration ran, so a crashed build never leaves a template.
func buildTemplate(ctx context.Context, admin *pgx.Conn, adminURL, tmpl string) error {
	build := tmpl + "_build"
	if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{build}.Sanitize()); err != nil {
		return fmt.Errorf("drop unfinished template: %w", err)
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{build}.Sanitize()); err != nil {
		return fmt.Errorf("create template: %w", err)
	}
	buildURL, err := withDatabase(adminURL, build)
	if err != nil {
		return err
	}
	if err := migrate(buildURL); err != nil {
		return err
	}
	if _, err := admin.Exec(ctx, "ALTER DATABASE "+pgx.Identifier{build}.Sanitize()+" RENAME TO "+pgx.Identifier{tmpl}.Sanitize()); err != nil {
		return fmt.Errorf("publish template: %w", err)
	}
	return nil
}

// sweepStaleDatabases drops test databases older than staleTestDBAge and
// templates of other migrations. On a server reused across runs this bounds
// what piles up; two checkouts with different migrations on one server drop
// each other's template. A database still in use refuses the drop and stays.
func sweepStaleDatabases(ctx context.Context, admin *pgx.Conn, keepTemplate string) error {
	rows, err := admin.Query(ctx, "SELECT datname FROM pg_database WHERE datname LIKE 'openloc\\_t%'")
	if err != nil {
		return fmt.Errorf("list test databases: %w", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("list test databases: %w", err)
	}
	cutoff := time.Now().Add(-staleTestDBAge).Unix()
	for _, n := range names {
		stale := false
		switch {
		case strings.HasPrefix(n, templatePrefix):
			stale = n != keepTemplate && !strings.HasSuffix(n, "_build")
		case strings.HasPrefix(n, testDBPrefix):
			created, err := strconv.ParseInt(strings.SplitN(strings.TrimPrefix(n, testDBPrefix), "_", 2)[0], 10, 64)
			stale = err == nil && created < cutoff
		}
		if !stale {
			continue
		}
		if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{n}.Sanitize()); err != nil {
			// A database another process still uses refuses the drop and stays.
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == pgerrcodeObjectInUse {
				continue
			}
			return fmt.Errorf("drop stale test database %s: %w", n, err)
		}
	}
	return nil
}

// pgerrcodeObjectInUse is Postgres SQLSTATE 55006.
const pgerrcodeObjectInUse = "55006"

// migrationsSum fingerprints the migration files, so a changed migration
// gets a template of its own.
func migrationsSum() (string, error) {
	dir := migrationsDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("read migrations: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		f, err := os.Open(filepath.Join(dir, n))
		if err != nil {
			return "", fmt.Errorf("read migration %s: %w", n, err)
		}
		fmt.Fprintf(h, "%s\x00", n)
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return "", fmt.Errorf("read migration %s: %w", n, err)
		}
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:16], nil
}

// withDatabase returns rawURL pointing at database name.
func withDatabase(rawURL, name string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("parse %s: %w", testDatabaseURLEnv, err)
	}
	u.Path = "/" + name
	return u.String(), nil
}

// migrate runs every migration on the database at connStr.
func migrate(connStr string) error {
	sqlDB, err := sql.Open("pgx", connStr)
	if err != nil {
		return fmt.Errorf("failed to open sql connection for migrations: %w", err)
	}
	defer sqlDB.Close()
	if err := goose.Up(sqlDB, migrationsDir()); err != nil {
		return fmt.Errorf("failed to run migrations: %w", err)
	}
	return nil
}

// HasSharedDB reports whether TEST_DATABASE_URL names a shared test server.
func HasSharedDB() bool { return os.Getenv(testDatabaseURLEnv) != "" }

// emptyDBSeq numbers the empty databases one process creates.
var emptyDBSeq atomic.Int64

// EmptySharedDB creates a new, empty database (from template0, no migrations)
// on the server TEST_DATABASE_URL names and drops it when the test ends. ok is
// false when the variable is unset; the caller then starts its own server.
// For tests that must run migrations themselves from nothing.
func EmptySharedDB(t testing.TB) (connStr string, ok bool) {
	t.Helper()
	adminURL := os.Getenv(testDatabaseURLEnv)
	if adminURL == "" {
		return "", false
	}
	ctx := context.Background()
	name := testDBPrefix + strconv.FormatInt(time.Now().Unix(), 10) + "_" + strconv.Itoa(os.Getpid()) +
		"_e" + strconv.FormatInt(emptyDBSeq.Add(1), 10)
	ident := pgx.Identifier{name}.Sanitize()

	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("connect to %s: %v", testDatabaseURLEnv, err)
	}
	defer admin.Close(ctx)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+ident+" TEMPLATE template0"); err != nil {
		t.Fatalf("create empty test database: %v", err)
	}
	t.Cleanup(func() {
		admin, err := pgx.Connect(ctx, adminURL)
		if err != nil {
			t.Errorf("connect to %s to drop %s: %v", testDatabaseURLEnv, name, err)
			return
		}
		defer admin.Close(ctx)
		// FORCE ends sessions the test left behind, such as a cut-off migrate runner's.
		if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+ident+" WITH (FORCE)"); err != nil {
			t.Errorf("drop empty test database %s: %v", name, err)
		}
	})

	connStr, err = withDatabase(adminURL, name)
	if err != nil {
		t.Fatalf("%v", err)
	}
	return connStr, true
}
