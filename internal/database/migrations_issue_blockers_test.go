package database_test

import (
	"strconv"
	"testing"

	"github.com/pressly/goose/v3"
)

// Goose versions bracketing the issue blockers migration.
const (
	verBeforeIssueBlockers = int64(20261116173000)
	verIssueBlockers       = int64(20261117062749)
)

// TestMigrationIssueBlockersDown verifies migration 20261117062749 both ways:
// up, an issue blocked by an open issue is blocked and its blocker entries
// are internal; down, with blockers and their entries in place, removes them
// so the older checks hold, and up runs again.
func TestMigrationIssueBlockersDown(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping migration data test (-short)")
	}
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}
	if err := goose.UpTo(sqldb, dir, verIssueBlockers); err != nil {
		t.Fatalf("up to issue blockers: %v", err)
	}

	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Block','block') RETURNING id`)
	reporter := f.scanID("insert reporter", `INSERT INTO users (email, name) VALUES ('rep@test.com','R') RETURNING id`)
	newIssue := func(title string) int64 {
		return f.scanID("insert issue "+title,
			`INSERT INTO issues (tenant_id, reporter_id, kind, area, title, filed_title, description)
			 VALUES ($1,$2,'enhancement','other',$3,$3,'Invented.') RETURNING id`, tenant, reporter, title)
	}
	blocked, blocking := newIssue("Blocked"), newIssue("Blocking")
	f.exec("insert blocker", `INSERT INTO issue_blockers (issue_id, blocking_issue_id) VALUES ($1, $2)`, blocked, blocking)
	f.exec("insert entry", `INSERT INTO issue_comments (issue_id, author_side, internal, field, to_value)
		VALUES ($1, 'operator', true, 'blocked_by', $2)`, blocked, strconv.FormatInt(blocking, 10))
	f.count(1, `SELECT count(*) FROM issues WHERE id = $1 AND issue_blocked(id, status)`, blocked)
	f.count(0, `SELECT count(*) FROM issues WHERE id = $1 AND issue_blocked(id, status)`, blocking)

	if err := goose.DownTo(sqldb, dir, verBeforeIssueBlockers); err != nil {
		t.Fatalf("down to before issue blockers: %v", err)
	}
	f.count(0, `SELECT count(*) FROM issue_comments WHERE field = 'blocked_by'`)
	f.count(0, `SELECT count(*) FROM information_schema.tables WHERE table_name = 'issue_blockers'`)
	if err := goose.UpTo(sqldb, dir, verIssueBlockers); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
