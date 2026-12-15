package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

// Goose versions bracketing the issue watchers migration.
const (
	verBeforeIssueWatchers = int64(20261111143211)
	verIssueWatchers       = int64(20261112105623)
)

// TestMigrationIssueWatchersBackfill verifies migration 20261112105623: every
// assigned issue gets its assignee as a watcher, added by the assignee
// themself; an unassigned issue gets none.
func TestMigrationIssueWatchersBackfill(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping migration data test (-short)")
	}
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}
	if err := goose.UpTo(sqldb, dir, verBeforeIssueWatchers); err != nil {
		t.Fatalf("up to the migration before issue watchers: %v", err)
	}

	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Watch','watch') RETURNING id`)
	reporter := f.scanID("insert reporter", `INSERT INTO users (email, name) VALUES ('rep@test.com','R') RETURNING id`)
	operator := f.scanID("insert operator", `INSERT INTO users (email, name) VALUES ('ops@test.com','O') RETURNING id`)
	newIssue := func(title string, assignee any) int64 {
		return f.scanID("insert issue "+title,
			`INSERT INTO issues (tenant_id, reporter_id, kind, area, title, filed_title, description, assignee_id)
			 VALUES ($1,$2,'enhancement','other',$3,$3,'Invented.',$4) RETURNING id`, tenant, reporter, title, assignee)
	}
	assigned := newIssue("Assigned", operator)
	newIssue("Unassigned", nil)

	if err := goose.UpTo(sqldb, dir, verIssueWatchers); err != nil {
		t.Fatalf("up to issue watchers: %v", err)
	}
	f.count(1, `SELECT count(*) FROM issue_watchers`)
	f.count(1, `SELECT count(*) FROM issue_watchers WHERE issue_id = $1 AND user_id = $2 AND added_by = $2`, assigned, operator)
}
