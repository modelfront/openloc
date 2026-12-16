package database_test

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pressly/goose/v3/lock"

	"openloc/internal/database"
	"openloc/internal/testutil"
)

// sqlMigrationsOnDisk lists the migration files in the repo, which is what
// `make migrate-up` applies.
func sqlMigrationsOnDisk(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(migrationsDir())
	if err != nil {
		t.Fatalf("read migrations dir: %v", err)
	}
	var names []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	return names
}

func TestMigrationsFSHoldsEveryMigration(t *testing.T) {
	onDisk := sqlMigrationsOnDisk(t)
	embedded, err := fs.Glob(database.MigrationsFS(), "*.sql")
	if err != nil {
		t.Fatalf("glob embedded: %v", err)
	}
	if len(embedded) != len(onDisk) || len(onDisk) == 0 {
		t.Fatalf("binary embeds %d migrations, repo has %d", len(embedded), len(onDisk))
	}
}

// `server migrate` on an empty database, one database for every step below,
// in order: each step starts from the state the one before leaves.
func TestIntegrationMigrateEmptyDatabase(t *testing.T) {
	sqlDB, connStr := setupDBWithURL(t)
	ctx := context.Background()
	onDisk := sqlMigrationsOnDisk(t)
	var pool *pgxpool.Pool
	t.Cleanup(func() {
		if pool != nil {
			pool.Close()
		}
	})

	// Two migration runners on the empty database, as two runs of `server
	// migrate` overlap: every migration is applied exactly once and both
	// runs end without error. The runner that comes second waits for the
	// first and then finds nothing left to apply.
	if !t.Run("concurrent runners apply each migration once", func(t *testing.T) {
		const runners = 2
		start := make(chan struct{})
		applied := make([]int, runners)
		errs := make([]error, runners)
		var wg sync.WaitGroup
		for i := range runners {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				applied[i], errs[i] = database.Migrate(ctx, connStr)
			}()
		}
		close(start)
		wg.Wait()

		for i := range runners {
			if errs[i] != nil {
				t.Errorf("runner %d: %v", i, errs[i])
			}
		}
		if applied[0]+applied[1] != len(onDisk) || min(applied[0], applied[1]) != 0 {
			t.Errorf("runners applied %v migrations; want one runner to apply all %d and the other none", applied, len(onDisk))
		}

		var recorded, distinct int
		err := sqlDB.QueryRowContext(ctx,
			"SELECT COUNT(*), COUNT(DISTINCT version_id) FROM goose_db_version WHERE version_id <> 0 AND is_applied").
			Scan(&recorded, &distinct)
		if err != nil {
			t.Fatalf("read goose versions: %v", err)
		}
		if recorded != len(onDisk) || distinct != recorded {
			t.Errorf("goose records %d applied versions (%d distinct), want %d distinct", recorded, distinct, len(onDisk))
		}

		pool, err = database.New(ctx, connStr)
		if err != nil {
			t.Fatalf("connect: %v", err)
		}
		if err := database.VerifyMigrated(ctx, pool); err != nil {
			t.Errorf("VerifyMigrated after both runners: %v", err)
		}
	}) {
		return
	}

	// The migrated database is in the state the server checks at startup, and
	// one more run is a no-op.
	if !t.Run("startup checks pass and a rerun applies nothing", func(t *testing.T) {
		if err := database.VerifySchema(ctx, pool); err != nil {
			t.Fatalf("VerifySchema after Migrate: %v", err)
		}
		if err := database.DeepHealthCheck(ctx, pool); err != nil {
			t.Fatalf("DeepHealthCheck after Migrate: %v", err)
		}

		var newest int64
		for _, name := range onDisk {
			v, err := strconv.ParseInt(strings.SplitN(name, "_", 2)[0], 10, 64)
			if err == nil && v > newest {
				newest = v
			}
		}
		var recorded int64
		if err := sqlDB.QueryRowContext(ctx, "SELECT MAX(version_id) FROM goose_db_version WHERE is_applied").Scan(&recorded); err != nil {
			t.Fatalf("read goose version: %v", err)
		}
		if recorded != newest {
			t.Fatalf("goose records version %d, newest migration is %d", recorded, newest)
		}

		again, err := database.Migrate(ctx, connStr)
		if err != nil || again != 0 {
			t.Fatalf("second Migrate: applied %d, err %v; want 0, nil", again, err)
		}
	}) {
		return
	}

	// A database behind the binary is unhealthy, whichever migration it
	// lacks: the newest one, or an older one applied out of order (`up
	// -allow-missing`), which the highest recorded version does not reveal.
	// Each lacking migration is recorded again afterwards.
	if !t.Run("deep health check fails while a migration is pending", func(t *testing.T) {
		older, newest := onDisk[0], onDisk[len(onDisk)-1]
		if older == newest {
			t.Fatalf("only one migration file (%s), need an older and a newest one", newest)
		}
		for _, name := range []string{newest, older} {
			version := migrationVersion(t, name)
			if _, err := sqlDB.ExecContext(ctx, "DELETE FROM goose_db_version WHERE version_id = $1", version); err != nil {
				t.Fatalf("unrecord %s: %v", name, err)
			}
			err := database.DeepHealthCheck(ctx, pool)
			if err == nil || !strings.Contains(err.Error(), name) {
				t.Errorf("DeepHealthCheck with %s pending = %v, want an error naming it", name, err)
			}
			if _, err := sqlDB.ExecContext(ctx, "INSERT INTO goose_db_version (version_id, is_applied) VALUES ($1, true)", version); err != nil {
				t.Fatalf("re-record %s: %v", name, err)
			}
		}
	}) {
		return
	}

	// The startup check reads the migration state and must not queue behind
	// the migration lock: a pod that starts while a migration still runs, or a
	// health probe during a long index build, gets an answer at once. The lock
	// is what a running migrate holds, so holding it here stands in for that
	// run. It stays held until the database is dropped, so this step is last.
	t.Run("verify migrated does not wait for the migration lock", func(t *testing.T) {
		pending := onDisk[len(onDisk)-1]
		if _, err := sqlDB.ExecContext(ctx, "DELETE FROM goose_db_version WHERE version_id = $1", migrationVersion(t, pending)); err != nil {
			t.Fatalf("unrecord %s: %v", pending, err)
		}

		holder, err := sqlDB.Conn(ctx)
		if err != nil {
			t.Fatalf("lock holder connection: %v", err)
		}
		defer holder.Close()
		if _, err := holder.ExecContext(ctx, "SELECT pg_advisory_lock($1)", lock.DefaultLockID); err != nil {
			t.Fatalf("take the migration lock: %v", err)
		}

		checkCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		err = database.VerifyMigrated(checkCtx, pool)
		if err == nil || !strings.Contains(err.Error(), pending) {
			t.Fatalf("VerifyMigrated while the lock is held = %v, want an error naming %s without waiting for the lock", err, pending)
		}
	})
}

// migrationVersion is the goose version in a migration file's name.
func migrationVersion(t *testing.T, name string) int64 {
	t.Helper()
	version, err := strconv.ParseInt(strings.SplitN(name, "_", 2)[0], 10, 64)
	if err != nil {
		t.Fatalf("version of %s: %v", name, err)
	}
	return version
}

// A migration that is older than the newest applied one still runs: two
// branches can merge their timestamped migrations in either order.
func TestIntegrationMigrateAppliesOlderMissingMigration(t *testing.T) {
	sqlDB := setupDB(t)
	ctx := context.Background()

	tableMigration := func(table string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte("-- +goose Up\nCREATE TABLE " + table + " (id int);\n" +
			"-- +goose Down\nDROP TABLE " + table + ";\n")}
	}
	newer := fstest.MapFS{"20260102000000_newer.sql": tableMigration("ooo_newer")}
	if n, err := database.MigrateFS(ctx, sqlDB, newer); err != nil || n != 1 {
		t.Fatalf("apply the newer migration: applied %d, err %v", n, err)
	}

	both := fstest.MapFS{
		"20260101000000_older.sql": tableMigration("ooo_older"),
		"20260102000000_newer.sql": newer["20260102000000_newer.sql"],
	}
	n, err := database.MigrateFS(ctx, sqlDB, both)
	if err != nil || n != 1 {
		t.Fatalf("apply the older migration after the newer one: applied %d, err %v", n, err)
	}
	var exists bool
	if err := sqlDB.QueryRowContext(ctx, "SELECT to_regclass('ooo_older') IS NOT NULL").Scan(&exists); err != nil || !exists {
		t.Fatalf("older migration's table missing: exists=%v err=%v", exists, err)
	}
}

// A runner killed in the middle of a long statement (a concurrent index build)
// gives the migration lock back within seconds: Postgres notices the dead
// client and ends its session. Otherwise the statement runs on to its end
// with the lock held, and the next runner waits for a build nobody will
// record. A killed pod's kernel closes its sockets and nothing more, so the
// test closes the runner's sockets and refuses its later dials: a live pgx
// would otherwise send a cancel request on a new connection, which a dead
// process never does. pg_sleep stands in for the long build.
func TestIntegrationMigrateKilledRunnerReleasesTheLock(t *testing.T) {
	_, connStr := setupDBWithURL(t)
	ctx := context.Background()

	cfg, err := pgx.ParseConfig(connStr)
	if err != nil {
		t.Fatalf("parse %s: %v", connStr, err)
	}
	var mu sync.Mutex
	var sockets []net.Conn
	killed := false
	cfg.DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error) {
		mu.Lock()
		defer mu.Unlock()
		if killed {
			return nil, errors.New("the runner is dead")
		}
		c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		if err == nil {
			sockets = append(sockets, c)
		}
		return c, err
	}
	slow := fstest.MapFS{"20260101000000_slow.sql": &fstest.MapFile{Data: []byte(
		"-- +goose NO TRANSACTION\n-- +goose Up\nSELECT pg_sleep(600);\n-- +goose Down\nSELECT 1;\n")}}
	done := make(chan error, 1)
	go func() {
		_, err := database.MigrateConfig(ctx, cfg, slow)
		done <- err
	}()

	observer, err := sql.Open("pgx", connStr)
	if err != nil {
		t.Fatalf("open observer: %v", err)
	}
	t.Cleanup(func() { observer.Close() })
	testutil.WaitForWithin(t, 30*time.Second, func() bool {
		var n int
		err := observer.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM pg_stat_activity WHERE state = 'active' AND query LIKE 'SELECT pg_sleep(600)%'").Scan(&n)
		return err == nil && n == 1
	}, "the slow migration starts")
	if !sleeperHoldsMigrationLock(t, observer) {
		t.Fatal("the session running the slow migration does not hold the migration lock")
	}

	mu.Lock()
	killed = true
	for _, c := range sockets {
		c.Close()
	}
	mu.Unlock()
	if err := <-done; err == nil {
		t.Fatal("migrate returned no error after its connection was cut")
	}

	testutil.WaitForWithin(t, 20*time.Second, func() bool {
		var n int
		err := observer.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM pg_stat_activity WHERE query LIKE 'SELECT pg_sleep(600)%'").Scan(&n)
		return err == nil && n == 0 && tryMigrationLock(t, observer)
	}, "the killed runner's session ends and its migration lock is released")
}

// sleeperHoldsMigrationLock reports whether the session running the slow
// migration's pg_sleep is the one holding the migration lock.
func sleeperHoldsMigrationLock(t *testing.T, db *sql.DB) bool {
	t.Helper()
	var n int
	err := db.QueryRowContext(context.Background(), `
		SELECT COUNT(*) FROM pg_locks l JOIN pg_stat_activity a ON a.pid = l.pid
		WHERE l.locktype = 'advisory' AND l.granted
		  AND (l.classid::bigint << 32) + l.objid::bigint = $1
		  AND a.query LIKE 'SELECT pg_sleep(600)%'`, lock.DefaultLockID).Scan(&n)
	if err != nil {
		t.Fatalf("read the migration lock holder: %v", err)
	}
	return n == 1
}

// Every migrate session asks Postgres to watch its client: the socket check a
// killed runner needs, and the keepalives that make a runner lost with its node
// look killed. A migration records the settings of the session it runs on.
func TestIntegrationMigrateSessionsWatchTheClient(t *testing.T) {
	sqlDB, connStr := setupDBWithURL(t)
	ctx := context.Background()
	cfg, err := pgx.ParseConfig(connStr)
	if err != nil {
		t.Fatalf("parse %s: %v", connStr, err)
	}
	record := fstest.MapFS{"20260101000000_record.sql": &fstest.MapFile{Data: []byte(
		"-- +goose Up\nCREATE TABLE migrate_session AS SELECT " +
			"current_setting('client_connection_check_interval') AS check_interval, " +
			"current_setting('tcp_keepalives_idle') AS idle, " +
			"current_setting('tcp_keepalives_interval') AS probe_interval, " +
			"current_setting('tcp_keepalives_count') AS probes, " +
			"current_setting('tcp_user_timeout') AS user_timeout;\n" +
			"-- +goose Down\nDROP TABLE migrate_session;\n")}}
	if _, err := database.MigrateConfig(ctx, cfg, record); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	var check, idle, interval, probes, userTimeout string
	if err := sqlDB.QueryRowContext(ctx, "SELECT check_interval, idle, probe_interval, probes, user_timeout FROM migrate_session").
		Scan(&check, &idle, &interval, &probes, &userTimeout); err != nil {
		t.Fatalf("read the recorded settings: %v", err)
	}
	if check != "5s" || idle != "30" || interval != "10" || probes != "3" || userTimeout != "60000" {
		t.Errorf("migrate session settings: check %q, keepalive idle %q, interval %q, count %q, user timeout %q; want 5s, 30, 10, 3, 60000",
			check, idle, interval, probes, userTimeout)
	}
}

// tryMigrationLock takes the migration lock if it is free, releases it again,
// and reports whether it was free.
func tryMigrationLock(t *testing.T, db *sql.DB) bool {
	t.Helper()
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatalf("lock probe connection: %v", err)
	}
	defer conn.Close()
	var got bool
	if err := conn.QueryRowContext(context.Background(), "SELECT pg_try_advisory_lock($1)", lock.DefaultLockID).Scan(&got); err != nil {
		t.Fatalf("try the migration lock: %v", err)
	}
	if got {
		if _, err := conn.ExecContext(context.Background(), "SELECT pg_advisory_unlock($1)", lock.DefaultLockID); err != nil {
			t.Fatalf("release the migration lock: %v", err)
		}
	}
	return got
}
