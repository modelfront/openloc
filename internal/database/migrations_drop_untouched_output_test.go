package database_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pressly/goose/v3"

	"openloc/internal/testutil"
)

const (
	verUntouchedOutput     = int64(20261211123640)
	verDropUntouchedOutput = int64(20261212072538)
	verRebuildHistoryKind  = int64(20261212175709)
)

// untouchedOutputGone asserts the schema has none of the untouched-output
// objects, the history enum has no `reapproved`, and an empty text without
// tags is refused.
func untouchedOutputGone(f *routerFixture, tr int64) {
	f.t.Helper()
	f.count(0, `SELECT count(*) FROM information_schema.columns WHERE table_name IN ('jobs','translations','tenants')
		AND column_name IN ('completed_at','untouched_swept_at','untouched_deleted_segments','text_deleted_at','untouched_output_days','untouched_output_from')`)
	f.count(0, `SELECT count(*) FROM information_schema.tables WHERE table_name = 'untouched_output_state'`)
	f.count(0, `SELECT count(*) FROM pg_proc WHERE proname IN ('translation_untouched_output', 'translation_text_deleted')`)
	f.count(0, `SELECT count(*) FROM pg_indexes WHERE indexname = 'idx_jobs_untouched_due'`)
	f.count(0, `SELECT count(*) FROM pg_constraint WHERE conname = 'tenants_untouched_output_days_check'`)
	f.count(0, `SELECT count(*) FROM pg_enum e JOIN pg_type t ON t.oid = e.enumtypid
		WHERE t.typname = 'translation_history_kind' AND e.enumlabel = 'reapproved'`)
	f.count(12, `SELECT count(*) FROM pg_enum e JOIN pg_type t ON t.oid = e.enumtypid WHERE t.typname = 'translation_history_kind'`)
	if _, err := f.db.Exec(`UPDATE translations SET active_text = '', active_rich_text = NULL WHERE id = $1`, tr); err == nil {
		f.t.Error("an empty text without tags was stored")
	}
}

// TestMigrationDropUntouchedOutput verifies migrations 20261212072538 and
// 20261212175709: a blanked text becomes no target, every object of
// 20261211123640 is dropped, and the `reapproved` history rows and enum value
// go; Down through both puts them back empty, and Up runs again.
func TestMigrationDropUntouchedOutput(t *testing.T) {
	t.Run("with data", func(t *testing.T) {
		sqldb := setupDB(t)
		dir := migrationsDir()
		f := &routerFixture{t: t, db: sqldb}

		if err := goose.UpTo(sqldb, dir, verUntouchedOutput); err != nil {
			t.Fatalf("up to 20261211123640: %v", err)
		}
		tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug, untouched_output_days) VALUES ('Alpha','alpha',30) RETURNING id`)
		profile := f.scanID("insert profile", `INSERT INTO settings_profiles (tenant_id) VALUES ($1) RETURNING id`, tenant)
		project := f.scanID("insert project",
			`INSERT INTO projects (tenant_id, settings_profile_id, name, source_language, target_languages)
			 VALUES ($1,$2,'P','en','{de,fr}') RETURNING id`, tenant, profile)
		file := f.scanID("insert file",
			`INSERT INTO files (project_id, name, format, storage_path) VALUES ($1,'f.txt','txt','x') RETURNING id`, project)
		f.scanID("insert job", `INSERT INTO jobs (file_id, target_language, status, completed_at)
			VALUES ($1,'de','completed',now()) RETURNING id`, file)
		seg := f.scanID("insert segment", `INSERT INTO segments (file_id, source_text, position) VALUES ($1,'s',1) RETURNING id`, file)
		blanked := f.scanID("insert blanked translation", `INSERT INTO translations (segment_id, target_language, status, active_text, origin, text_deleted_at)
			VALUES ($1,'de','needs_review','','mt',now()) RETURNING id`, seg)
		kept := f.scanID("insert translation", `INSERT INTO translations (segment_id, target_language, status, active_text, origin)
			VALUES ($1,'fr','needs_review','Texte','mt') RETURNING id`, seg)
		f.exec("reapproved history", `INSERT INTO translation_history (translation_id, kind) VALUES ($1, 'reapproved')`, kept)
		f.exec("mt history", `INSERT INTO translation_history (translation_id, kind) VALUES ($1, 'mt')`, kept)

		if err := goose.UpTo(sqldb, dir, verRebuildHistoryKind); err != nil {
			t.Fatalf("up: %v", err)
		}
		f.count(1, `SELECT count(*) FROM translations WHERE id = $1 AND active_text IS NULL AND active_rich_text IS NULL`, blanked)
		f.count(1, `SELECT count(*) FROM translations WHERE id = $1 AND active_text = 'Texte'`, kept)
		f.count(1, `SELECT count(*) FROM translation_history WHERE translation_id = $1`, kept)
		f.count(1, `SELECT count(*) FROM translation_history WHERE translation_id = $1 AND kind = 'mt'`, kept)
		untouchedOutputGone(f, kept)

		if err := goose.DownTo(sqldb, dir, verDropUntouchedOutput-1); err != nil {
			t.Fatalf("down: %v", err)
		}
		f.count(6, `SELECT count(*) FROM information_schema.columns WHERE table_name IN ('jobs','translations','tenants')
			AND column_name IN ('completed_at','untouched_swept_at','untouched_deleted_segments','text_deleted_at','untouched_output_days','untouched_output_from')`)
		f.count(1, `SELECT count(*) FROM untouched_output_state`)
		f.count(2, `SELECT count(*) FROM pg_proc WHERE proname IN ('translation_untouched_output', 'translation_text_deleted')`)
		f.count(1, `SELECT count(*) FROM pg_indexes WHERE indexname = 'idx_jobs_untouched_due'`)
		f.count(1, `SELECT count(*) FROM pg_enum e JOIN pg_type t ON t.oid = e.enumtypid
			WHERE t.typname = 'translation_history_kind' AND e.enumlabel = 'reapproved'`)
		f.exec("blank the text", `UPDATE translations SET active_text = '', text_deleted_at = now() WHERE id = $1`, blanked)
		if _, err := sqldb.Exec(`UPDATE tenants SET untouched_output_days = -1 WHERE id = $1`, tenant); err == nil {
			t.Error("after Down, negative days were stored")
		}

		f.exec("reapproved history again", `INSERT INTO translation_history (translation_id, kind) VALUES ($1, 'reapproved')`, kept)

		if err := goose.UpTo(sqldb, dir, verRebuildHistoryKind); err != nil {
			t.Fatalf("up again: %v", err)
		}
		f.count(1, `SELECT count(*) FROM translation_history WHERE translation_id = $1`, kept)
		f.count(1, `SELECT count(*) FROM translations WHERE id = $1 AND active_text IS NULL`, blanked)
		untouchedOutputGone(f, kept)
	})

	t.Run("without data", func(t *testing.T) {
		sqldb := setupDB(t)
		f := &routerFixture{t: t, db: sqldb}
		if err := goose.Up(sqldb, migrationsDir()); err != nil {
			t.Fatalf("up: %v", err)
		}
		tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Alpha','alpha') RETURNING id`)
		profile := f.scanID("insert profile", `INSERT INTO settings_profiles (tenant_id) VALUES ($1) RETURNING id`, tenant)
		project := f.scanID("insert project",
			`INSERT INTO projects (tenant_id, settings_profile_id, name, source_language, target_languages)
			 VALUES ($1,$2,'P','en','{de}') RETURNING id`, tenant, profile)
		file := f.scanID("insert file",
			`INSERT INTO files (project_id, name, format, storage_path) VALUES ($1,'f.txt','txt','x') RETURNING id`, project)
		seg := f.scanID("insert segment", `INSERT INTO segments (file_id, source_text, position) VALUES ($1,'s',1) RETURNING id`, file)
		tr := f.scanID("insert translation", `INSERT INTO translations (segment_id, target_language, status, active_text, origin)
			VALUES ($1,'de','needs_review','Text','mt') RETURNING id`, seg)
		untouchedOutputGone(f, tr)

		// The rebuild also runs on a type that already has no `reapproved`.
		f.exec("forget the rebuild", `DELETE FROM goose_db_version WHERE version_id = $1`, verRebuildHistoryKind)
		if err := goose.Up(sqldb, migrationsDir(), goose.WithAllowMissing()); err != nil {
			t.Fatalf("rebuild again: %v", err)
		}
		untouchedOutputGone(f, tr)
	})
}

// TestMigrationDropUntouchedOutputLockWait verifies that 20261212072538 gives
// up within its 10s lock timeout when a long transaction holds translations,
// instead of queueing every read and write of the table behind it; that the
// functions the old code calls are still there after the failure; and that a
// second run after the transaction ends finishes the job.
func TestMigrationDropUntouchedOutputLockWait(t *testing.T) {
	sqldb, connStr := setupDBWithURL(t)
	// One connection, as a deploy runs every migration on one session, so a
	// session setting the migration left behind would show below.
	sqldb.SetMaxOpenConns(1)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}
	// Every migration before the drop runs first, so the lock below meets
	// only the drop: an earlier one that alters translations has no timeout.
	if err := goose.UpTo(sqldb, dir, verDropUntouchedOutput-1); err != nil {
		t.Fatalf("up to just before 20261212072538: %v", err)
	}

	blocker, err := openDB(t, connStr).Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := blocker.Exec(`LOCK TABLE translations IN ACCESS SHARE MODE`); err != nil {
		t.Fatalf("lock: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- goose.UpTo(sqldb, dir, verDropUntouchedOutput) }()
	// The wait is timed from the moment the migration queues for the lock:
	// on a busy shared test server, getting there can take seconds of its own.
	testutil.WaitForWithin(t, 10*time.Second, func() bool {
		var n int
		if err := blocker.QueryRow(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n); err != nil {
			t.Fatalf("watch for the lock wait: %v", err)
		}
		return n > 0
	}, "the migration queues for the lock")
	start := time.Now()
	select {
	case err = <-done:
	case <-time.After(20 * time.Second):
		if rbErr := blocker.Rollback(); rbErr != nil {
			t.Errorf("rollback: %v", rbErr)
		}
		<-done
		t.Fatalf("the migration still waited for the lock after %s", time.Since(start).Round(time.Second))
	}
	waited := time.Since(start)
	if rbErr := blocker.Rollback(); rbErr != nil {
		t.Fatalf("rollback: %v", rbErr)
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
		t.Fatalf("up behind a lock: err = %v, want a lock timeout (55P03)", err)
	}
	if waited < 9*time.Second || waited > 15*time.Second {
		t.Errorf("gave up after %s, want about 10s", waited.Round(time.Second))
	}
	f.count(2, `SELECT count(*) FROM pg_proc WHERE proname IN ('translation_untouched_output', 'translation_text_deleted')`)
	f.count(1, `SELECT count(*) FROM information_schema.tables WHERE table_name = 'untouched_output_state'`)
	f.count(1, `SELECT count(*) FROM pg_settings WHERE name = 'lock_timeout' AND setting = '0'`)

	if err := goose.UpTo(sqldb, dir, verRebuildHistoryKind); err != nil {
		t.Fatalf("up after the lock ends: %v", err)
	}
	f.count(1, `SELECT count(*) FROM pg_settings WHERE name = 'lock_timeout' AND setting = '0'`)
	tr := f.scanID("insert translation", `WITH t AS (INSERT INTO tenants (name, slug) VALUES ('Alpha','alpha') RETURNING id),
		p AS (INSERT INTO settings_profiles (tenant_id) SELECT id FROM t RETURNING id, tenant_id),
		pr AS (INSERT INTO projects (tenant_id, settings_profile_id, name, source_language, target_languages)
			SELECT tenant_id, id, 'P', 'en', '{de}' FROM p RETURNING id),
		fl AS (INSERT INTO files (project_id, name, format, storage_path) SELECT id, 'f.txt', 'txt', 'x' FROM pr RETURNING id),
		sg AS (INSERT INTO segments (file_id, source_text, position) SELECT id, 's', 1 FROM fl RETURNING id)
		INSERT INTO translations (segment_id, target_language, status, active_text, origin)
		SELECT id, 'de', 'needs_review', 'Text', 'mt' FROM sg RETURNING id`)
	untouchedOutputGone(f, tr)
}
