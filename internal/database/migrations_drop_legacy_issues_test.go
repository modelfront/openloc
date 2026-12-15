package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

// Goose versions bracketing the migration that drops the built-in issue
// tracker's tables.
const (
	verBeforeDropLegacyIssues = int64(20261120182503)
	verDropLegacyIssues       = int64(20261121224853)
)

// TestMigrationDropLegacyIssuesQueuesFiles verifies migration 20261121224853:
// the file of every attachment still stored and every file still waiting for
// its purge joins the upload purge queue, the issue tables go, and the down
// migration brings them back empty.
func TestMigrationDropLegacyIssuesQueuesFiles(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping migration data test (-short)")
	}
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}
	if err := goose.UpTo(sqldb, dir, verBeforeDropLegacyIssues); err != nil {
		t.Fatalf("up to the migration before the drop: %v", err)
	}

	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Drop','drop') RETURNING id`)
	reporter := f.scanID("insert reporter", `INSERT INTO users (email, name) VALUES ('rep@test.com','R') RETURNING id`)
	issue := f.scanID("insert issue",
		`INSERT INTO issues (tenant_id, reporter_id, kind, title, filed_title, description)
		 VALUES ($1,$2,'enhancement','Invented','Invented','Invented.') RETURNING id`, tenant, reporter)
	f.exec("insert attachment", `INSERT INTO issue_attachments (issue_id, filename, content_type, size_bytes, storage_key)
		 VALUES ($1,'a.png','image/png',1,'issues/1/stored.png')`, issue)
	f.exec("queue a deleted attachment's file", `INSERT INTO issue_attachment_blob_purges (storage_key) VALUES ('issues/1/queued.png')`)
	f.exec("queue an upload's file", `INSERT INTO chat_upload_blob_purges (storage_key) VALUES ('uploads/1/kept.png')`)

	if err := goose.UpTo(sqldb, dir, verDropLegacyIssues); err != nil {
		t.Fatalf("up to the drop: %v", err)
	}
	f.count(3, `SELECT count(*) FROM chat_upload_blob_purges`)
	f.count(2, `SELECT count(*) FROM chat_upload_blob_purges WHERE storage_key IN ('issues/1/stored.png','issues/1/queued.png')`)
	f.count(0, `SELECT count(*) FROM pg_class WHERE relnamespace = 'public'::regnamespace AND relname LIKE 'issue%'`)
	f.count(0, `SELECT count(*) FROM pg_proc WHERE pronamespace = 'public'::regnamespace AND proname LIKE '%issue%'`)

	if err := goose.DownTo(sqldb, dir, verBeforeDropLegacyIssues); err != nil {
		t.Fatalf("down past the drop: %v", err)
	}
	f.count(0, `SELECT count(*) FROM issues`)
	f.count(0, `SELECT count(*) FROM issue_attachments`)
	f.count(10, `SELECT count(*) FROM pg_class WHERE relnamespace = 'public'::regnamespace AND relkind = 'r' AND relname LIKE 'issue%'`)
	f.count(5, `SELECT count(*) FROM pg_proc WHERE pronamespace = 'public'::regnamespace AND proname LIKE '%issue%'`)
}
