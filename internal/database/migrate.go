package database

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"path"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

// The migrations ship inside the binary so `server migrate` works from the
// image alone. The embed lives here, not in migrations/: the goose CLI
// (`make migrate-up`) reads that folder and must find only SQL files there.
//
//go:embed migrations/*.sql
var embeddedMigrations embed.FS

// The version of every migration the first file in migrations/ replaces, one
// per line, oldest first. The last one is that file's own version.
//
//go:embed squashed_versions.txt
var squashedVersionList string

// lastVersionBeforeSquash is the public version that still has every migration
// in squashedVersionList: an older server upgrades to it first.
const lastVersionBeforeSquash = "v0.3.0"

func squashedVersions() []int64 {
	var versions []int64
	for _, line := range strings.Fields(squashedVersionList) {
		v, err := strconv.ParseInt(line, 10, 64)
		if err != nil {
			panic(err) // the file is part of the binary; a test reads it
		}
		versions = append(versions, v)
	}
	return versions
}

// MigrationsFS is the embedded migrations folder, rooted at the SQL files.
func MigrationsFS() fs.FS {
	sub, err := fs.Sub(embeddedMigrations, "migrations")
	if err != nil {
		panic(err) // the embed pattern above guarantees the folder exists
	}
	return sub
}

// Migrate applies every pending migration embedded in the binary to the
// database at databaseURL and returns how many it applied. It refuses a
// database checkSquashed finds incomplete, before it changes anything. Out-of-order
// versions are allowed, as with `make migrate-up -allow-missing`: timestamped
// migrations from different branches merge in any order.
func Migrate(ctx context.Context, databaseURL string) (int, error) {
	cfg, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		return 0, fmt.Errorf("parse database URL: %w", err)
	}
	return migrateConfig(ctx, cfg, MigrationsFS())
}

// migrateConfig opens its own connections, so every migrate run watches its
// client (watchClient).
func migrateConfig(ctx context.Context, cfg *pgx.ConnConfig, migrations fs.FS) (int, error) {
	sqlDB := stdlib.OpenDB(*cfg, stdlib.OptionAfterConnect(watchClient))
	defer sqlDB.Close()
	return migrate(ctx, sqlDB, migrations)
}

// watchClient has Postgres end the session of a runner that is gone, and the
// migration lock with it, even in the middle of a long statement (a
// concurrent index build), which would otherwise run on to its end with the
// lock held. The socket check sees a killed runner, whose kernel closes its
// sockets, within 5 s; the keepalives, and the user timeout for data the
// runner never acknowledges, make a runner lost with its node look the same
// within about a minute. They are session SETs, not startup
// parameters: a pooler in front of Postgres may refuse startup parameters it
// does not know.
func watchClient(ctx context.Context, conn *pgx.Conn) error {
	for _, set := range []string{
		"SET client_connection_check_interval = '5s'",
		"SET tcp_keepalives_idle = 30",
		"SET tcp_keepalives_interval = 10",
		"SET tcp_keepalives_count = 3",
		"SET tcp_user_timeout = '60s'",
	} {
		if _, err := conn.Exec(ctx, set); err != nil {
			return fmt.Errorf("%s: %w", set, err)
		}
	}
	return nil
}

func migrate(ctx context.Context, sqlDB *sql.DB, migrations fs.FS) (int, error) {
	if err := checkSquashed(ctx, sqlDB); err != nil {
		return 0, err
	}
	provider, err := newProvider(sqlDB, migrations, true)
	if err != nil {
		return 0, err
	}
	results, err := provider.Up(ctx)
	if err != nil {
		return len(results), fmt.Errorf("apply migrations: %w", err)
	}
	return len(results), nil
}

// VerifyMigrated returns an error naming every embedded migration the database
// has not applied. Out-of-order versions count, as with `up -allow-missing`:
// an older migration merged after a newer one is pending even though the
// highest recorded version is current. Call it after VerifySchema, which
// reports an empty database more plainly.
func VerifyMigrated(ctx context.Context, pool *pgxpool.Pool) error {
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	if err := checkSquashed(ctx, sqlDB); err != nil {
		return err
	}
	provider, err := newProvider(sqlDB, MigrationsFS(), false)
	if err != nil {
		return err
	}
	pending, err := provider.HasPending(ctx)
	if err != nil {
		return fmt.Errorf("check pending migrations: %w", err)
	}
	if !pending {
		return nil
	}
	statuses, err := provider.Status(ctx)
	if err != nil {
		return fmt.Errorf("list pending migrations: %w", err)
	}
	var names []string
	for _, s := range statuses {
		if s.State == goose.StatePending {
			names = append(names, path.Base(s.Source.Path))
		}
	}
	return fmt.Errorf("database is missing %d migration(s): %s — run migrations before starting the server",
		len(names), strings.Join(names, ", "))
}

// checkSquashed refuses a database that an earlier version migrated only
// partly: the statements it lacks exist only inside the squashed file, which
// creates every table and so cannot run on it. goose alone is not enough: it
// sees nothing pending when the squashed file's own version is recorded and an
// older one is not. Version 1 marks a database migrated file by file; a
// database created by the squashed file never records it.
func checkSquashed(ctx context.Context, sqlDB *sql.DB) error {
	var exists bool
	if err := sqlDB.QueryRowContext(ctx, "SELECT to_regclass('goose_db_version') IS NOT NULL").Scan(&exists); err != nil {
		return fmt.Errorf("look up the migration table: %w", err)
	}
	if !exists {
		return nil
	}
	rows, err := sqlDB.QueryContext(ctx, "SELECT version_id FROM goose_db_version WHERE is_applied")
	if err != nil {
		return fmt.Errorf("read applied migrations: %w", err)
	}
	defer rows.Close()
	applied := map[int64]bool{}
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			return fmt.Errorf("read applied migrations: %w", err)
		}
		applied[v] = true
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read applied migrations: %w", err)
	}

	squashed := squashedVersions()
	if !applied[squashed[0]] {
		return nil
	}
	var missing []int64
	for _, v := range squashed {
		if !applied[v] {
			missing = append(missing, v)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("this database is from an older version and lacks %d migration(s), the first is %d. "+
		"Nothing was changed. Upgrade to %s first, then to this version (see Upgrade in deploy/README.md)",
		len(missing), missing[0], lastVersionBeforeSquash)
}

// Migration runs on one database take turns. Two runs of `server migrate` can
// overlap (two deploys at once, a run by hand during a deploy); the runner
// holding the lock applies what is pending, the others wait and then find
// nothing to apply. A
// runner that dies releases the lock with its session (watchClient). The
// wait covers a slow migration such as a concurrent index build on a large
// table.
const (
	migrateLockProbeSeconds = 1
	migrateLockProbes       = 30 * 60
)

// newProvider is the one goose setup Migrate and VerifyMigrated share, so the
// check counts as pending exactly what a migrate run would apply. A migrate
// run takes the lock: a Postgres session-level advisory lock on a connection
// of its own, so it also covers migrations that run outside a transaction.
// The check runs without it: goose takes the lock for Status as well as for
// Up, and a startup or health check must answer at once while a migrate run
// holds it.
func newProvider(sqlDB *sql.DB, migrations fs.FS, withLock bool) (*goose.Provider, error) {
	opts := []goose.ProviderOption{goose.WithAllowOutofOrder(true)}
	if withLock {
		locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(migrateLockProbeSeconds, migrateLockProbes))
		if err != nil {
			return nil, fmt.Errorf("migration lock: %w", err)
		}
		opts = append(opts, goose.WithSessionLocker(locker))
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations, opts...)
	if err != nil {
		return nil, fmt.Errorf("load migrations: %w", err)
	}
	return provider, nil
}
