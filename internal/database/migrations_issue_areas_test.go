package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

// Goose versions bracketing the issue areas list migration.
const (
	verBeforeIssueAreasList = int64(20261117103137)
	verIssueAreasList       = int64(20261118132008)
)

// TestMigrationIssueAreasList verifies migration 20261118132008: each issue's
// single area becomes a one-item list, an empty or unknown list is refused,
// and the way down keeps the first area of an issue and of a history entry.
func TestMigrationIssueAreasList(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping migration data test (-short)")
	}
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}
	if err := goose.UpTo(sqldb, dir, verBeforeIssueAreasList); err != nil {
		t.Fatalf("up to the migration before the areas list: %v", err)
	}

	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Areas','areas') RETURNING id`)
	reporter := f.scanID("insert reporter", `INSERT INTO users (email, name) VALUES ('rep@test.com','R') RETURNING id`)
	issue := f.scanID("insert issue",
		`INSERT INTO issues (tenant_id, reporter_id, kind, area, title, filed_title, description)
		 VALUES ($1,$2,'enhancement','qa','Invented','Invented','Invented.') RETURNING id`, tenant, reporter)

	if err := goose.UpTo(sqldb, dir, verIssueAreasList); err != nil {
		t.Fatalf("up to the areas list: %v", err)
	}
	f.count(1, `SELECT count(*) FROM issues WHERE id = $1 AND areas = ARRAY['qa']`, issue)
	for name, areas := range map[string]string{"empty": `'{}'`, "unknown": `'{qa,billing}'`} {
		if _, err := sqldb.Exec(`UPDATE issues SET areas = `+areas+` WHERE id = $1`, issue); err == nil {
			t.Errorf("%s areas were accepted", name)
		}
	}

	if _, err := sqldb.Exec(`UPDATE issues SET areas = '{ai_engines,qa}' WHERE id = $1`, issue); err != nil {
		t.Fatalf("set two areas: %v", err)
	}
	if _, err := sqldb.Exec(`INSERT INTO issue_comments (issue_id, internal, field, from_value, to_value, author_side)
		VALUES ($1, true, 'area', 'qa', 'ai_engines,qa', 'operator')`, issue); err != nil {
		t.Fatalf("insert area history: %v", err)
	}
	if err := goose.DownTo(sqldb, dir, verBeforeIssueAreasList); err != nil {
		t.Fatalf("down: %v", err)
	}
	f.count(1, `SELECT count(*) FROM issues WHERE id = $1 AND area = 'ai_engines'`, issue)
	f.count(1, `SELECT count(*) FROM issue_comments WHERE issue_id = $1 AND from_value = 'qa' AND to_value = 'ai_engines'`, issue)
}
