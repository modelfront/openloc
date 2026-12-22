// Package testutil provides helpers for integration tests that require a real PostgreSQL database.
// Tests using SetupTestDB are automatically skipped when running with -short flag.
package testutil

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/reporoot"
)

// PostgresImage is the testcontainers Postgres image. It matches the postgres
// image used by the dev and production stacks and CI.
const PostgresImage = "postgres:17.11-alpine@sha256:b0f9560a2de083e2cc7382e75f808c7381a32852a7ec49117deedb300e552b24"

var (
	sharedConnStr string
	sharedPool    *pgxpool.Pool
	containerOnce sync.Once
	containerErr  error
)

// migrationsDir returns the absolute path to the migrations directory.
func migrationsDir() string {
	return reporoot.Join("internal", "database", "migrations")
}

func init() {
	// Enable ryuk (reaper container) so test postgres containers get cleaned up
	// automatically after tests finish. Without this, containers pile up indefinitely.
	// Ryuk handles multiple parallel test processes fine with recent testcontainers versions.
	os.Setenv("TESTCONTAINERS_RYUK_DISABLED", "false")
}

// openSharedPool gives this process its database and the one pool every test
// shares (called once per process).
func openSharedPool() {
	sharedConnStr, containerErr = testDatabase()
	if containerErr == nil {
		sharedPool, containerErr = pgxpool.New(context.Background(), sharedConnStr)
	}
}

// testDatabase returns the URL of this process's database: a clone of the
// migrated template on the server TEST_DATABASE_URL names, or else a Postgres
// testcontainer of its own, migrated here.
func testDatabase() (string, error) {
	if adminURL := os.Getenv(testDatabaseURLEnv); adminURL != "" {
		return cloneSharedDB(adminURL)
	}

	ctx := context.Background()

	container, err := postgres.Run(ctx,
		PostgresImage,
		postgres.WithDatabase("openloc_test"),
		postgres.WithUsername("test"),
		postgres.WithPassword("test"),
		// Both waits: under full-gate load the "ready" log can appear before
		// docker exposes the host port mapping, and ConnectionString then fails
		// with `port "5432/tcp" not found`. The port wait blocks until it exists.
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
		return "", fmt.Errorf("failed to start postgres container: %w", err)
	}

	connStr, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return "", fmt.Errorf("failed to get connection string: %w", err)
	}

	if err := migrate(connStr); err != nil {
		return "", err
	}
	return connStr, nil
}

// SetupTestDB returns the connection pool and querier on this package's own
// Postgres database. Every test of the process shares the one pool, so a new
// connection's first query (loading the catalog, some 25 ms) is paid once per
// connection, not once per test. The tables are emptied before the test. When
// the test ends, its cleanup waits until no connection of the pool is in use,
// so the database work the test started on a connection has ended. Work that
// has not taken a connection yet (a detached goroutine) is not waited for: a
// row it writes later references the test's deleted rows, whose ids are never
// reused, and fails on the foreign key; only a table without one keeps it. A
// test that starts such work and counts rows waits for it itself. The
// returned cleanup function does nothing; it stays for the callers.
//
// Never Close the pool. A test that changes session state (SET, a session
// advisory lock) does it on a SessionConn.
// Automatically calls t.Skip when -short flag is set.
func SetupTestDB(t testing.TB) (*pgxpool.Pool, db.Querier, func()) {
	t.Helper()

	if testing.Short() {
		t.Skip("skipping integration test (use -short to skip)")
	}

	containerOnce.Do(openSharedPool)
	if containerErr != nil {
		t.Fatalf("testcontainer setup failed: %v", containerErr)
	}

	truncateAll(t, sharedPool)
	t.Cleanup(func() {
		WaitForWithin(t, 30*time.Second, func() bool { return sharedPool.Stat().AcquiredConns() == 0 },
			"every database connection the test took is back in the pool")
	})

	return sharedPool, db.New(sharedPool), func() {}
}

// SessionConn takes a connection of the shared pool for session state that
// must not reach a later test (SET, a session advisory lock), and closes it
// when the test ends, which ends that state.
func SessionConn(t testing.TB, pool *pgxpool.Pool) *pgxpool.Conn {
	t.Helper()
	conn, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatalf("acquire connection: %v", err)
	}
	t.Cleanup(func() {
		if err := conn.Conn().Close(context.Background()); err != nil {
			t.Errorf("close session connection: %v", err)
		}
		conn.Release()
	})
	return conn
}

// Ctx returns a background context for use in test fixtures.
func Ctx() context.Context {
	return context.Background()
}

// CountRows runs a `SELECT count(*) …` query and returns the count, for
// asserting from the database that a request did or did not write.
func CountRows(t testing.TB, pool *pgxpool.Pool, query string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("count rows %q: %v", query, err)
	}
	return n
}

// wipedTables are the tables every test starts with empty, together with
// every table that reaches one of them through foreign keys (the set
// TRUNCATE ... CASCADE would empty). A table with no foreign-key path into
// this list keeps its rows and leaks them into the next test, so when a
// migration adds such a table, ADD IT HERE.
var wipedTables = []string{
	"invites",
	"api_tokens",
	"mcp_tool_calls",
	"translation_memory",
	// No foreign key: the queue outlives the entries it names. Not
	// tm_index_state: the migration seeds its one row.
	"tm_index_outbox",
	// No foreign key: the mark outlives the organization that set it.
	"first_run_setup_done",
	"tm_imports",
	"translations",
	"segments",
	"jobs",
	"files",
	"mt_router_rules",
	"mt_routers",
	"settings_tm_assignments",
	"settings_terminology_assignments",
	"workflow_steps",
	"settings_profiles",
	"templates",
	"tm_collections",
	"mt_engines",
	"term_bases",
	"term_concept",
	"term",
	"ai_engine_rows",
	"ai_engines",
	"ai_vendor_tokens",
	"ai_connections",
	"ai_vendors",
	"demo_workspace_items",
	// Not segmentation_builtin_profiles: the migration seeds it and tests
	// read those rows.
	"segmentation_profiles",
	// No foreign key: the issue tracker client's own state.
	"tracker_client_state",
	"tracker_event_receipts",
	"tracker_outbox",
	// No foreign key: the Store state and the daily words outlive the
	// connection and the organizations they name.
	"app_store_access_history",
	"app_store_usage_daily",
	// No foreign key: the pre-installed integrations are the server's.
	"server_extensions",
	// No foreign key: a waiting sign-up and a wrong code belong to no user
	// or organization yet.
	"signup_codes",
	"signup_code_failures",
	"projects",
	"users",
	"tenants",
}

var (
	wipeOnce sync.Once
	wipeSQL  string
	wipeErr  error
)

// wipeStatement is one batch over wipedTables and their foreign-key closure,
// built once per process from the catalog.
func wipeStatement(ctx context.Context, pool *pgxpool.Pool) (string, error) {
	const closure = `
		WITH RECURSIVE wiped(rel) AS (
			SELECT to_regclass(name) FROM unnest($1::text[]) AS name
			UNION
			SELECT c.conrelid::regclass
			  FROM pg_constraint c JOIN wiped w ON c.confrelid = w.rel
			 WHERE c.contype = 'f'
		)
		SELECT rel::text FROM wiped ORDER BY 1`
	rows, err := pool.Query(ctx, closure, wipedTables)
	if err != nil {
		return "", fmt.Errorf("list wiped tables: %w", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[*string])
	if err != nil {
		return "", fmt.Errorf("list wiped tables: %w", err)
	}
	tables := make([]string, len(names))
	var b strings.Builder
	for i, n := range names {
		if n == nil {
			return "", errors.New("wipedTables names a table that does not exist")
		}
		tables[i] = *n
		b.WriteString("DELETE FROM " + *n + ";\n")
	}
	return "LOCK TABLE " + strings.Join(tables, ", ") + " IN EXCLUSIVE MODE;\n" + b.String(), nil
}

// truncateAll empties wipedTables and every table that references them.
//
// It runs DELETE, not TRUNCATE: on the near-empty tables of a test, TRUNCATE
// replaces the files of every table and index it touches and costs about ten
// times more (some 200 ms against 20 ms per test). Foreign-key checks
// and triggers are off for the batch (session_replication_role = replica,
// SET LOCAL so it ends with the transaction; the test role is a superuser),
// which matches TRUNCATE: no row trigger fires, the order of the DELETEs does
// not matter, and sequences keep counting.
//
// The batch first locks every table it empties (EXCLUSIVE: reads go on). A
// write a test left running, such as a detached goroutine's insert, either
// commits before the DELETEs, which then remove its row, or waits for the
// wipe and fails on the foreign key to the deleted tenant. Without the lock,
// a row committed between its table's DELETE and its parent's survives,
// pointing at nothing. A deadlock (40P01) with such a write is retried.
func truncateAll(t testing.TB, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()

	wipeOnce.Do(func() { wipeSQL, wipeErr = wipeStatement(ctx, pool) })
	if wipeErr != nil {
		t.Fatalf("failed to prepare the table wipe: %v", wipeErr)
	}

	// Bounded retry with a tiny backoff. Attempts are cheap (the tables are
	// empty or near-empty) and a real failure still surfaces as t.Fatalf.
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		if err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, wipeSQL)
			return err
		}); err == nil {
			return
		}
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != pgerrcodeDeadlockDetected {
			break // not retryable — fail with the original error
		}
		time.Sleep(time.Duration(attempt+1) * 50 * time.Millisecond)
	}
	t.Fatalf("failed to wipe tables: %v", err)
}

// pgerrcodeDeadlockDetected is Postgres SQLSTATE 40P01. Spelled out rather than
// pulling in a dependency for one constant.
const pgerrcodeDeadlockDetected = "40P01"
