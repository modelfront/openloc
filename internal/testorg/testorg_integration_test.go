package testorg_test

import (
	"context"
	"testing"
	"time"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testorg"
	"openloc/internal/testutil"
)

// A project of a test organization goes 60 days after its last change, a
// change to its file, a job, its history or its translations included; a
// newer one stays, and so does an old project of the organization itself.
func TestIntegrationSweep_DeletesOldTestProjects(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	org := testutil.SeedTenant(t, q, "Acme")
	testID, err := auth.EnsureTestOrg(ctx, pool, org.ID)
	if err != nil {
		t.Fatal(err)
	}
	old := testutil.SeedProject(t, q, testID, "old", "en", []string{"de"})
	touched := testutil.SeedProject(t, q, testID, "file changed", "en", []string{"de"})
	file := testutil.SeedFile(t, q, touched.ID, "a.txt", db.FileFormatTxt)
	fresh := testutil.SeedProject(t, q, testID, "fresh", "en", []string{"de"})
	event := testutil.SeedProject(t, q, testID, "event", "en", []string{"de"})
	jobChanged := testutil.SeedProject(t, q, testID, "job changed", "en", []string{"de"})
	jobFile := testutil.SeedFile(t, q, jobChanged.ID, "j.txt", db.FileFormatTxt)
	testutil.SeedJob(t, q, jobFile.ID, "de")
	translated := testutil.SeedProject(t, q, testID, "translated", "en", []string{"de"})
	statsFile := testutil.SeedFile(t, q, translated.ID, "s.txt", db.FileFormatTxt)
	allOld := testutil.SeedProject(t, q, testID, "all old", "en", []string{"de"})
	allOldFile := testutil.SeedFile(t, q, allOld.ID, "o.txt", db.FileFormatTxt)
	testutil.SeedJob(t, q, allOldFile.ID, "de")
	real := testutil.SeedProject(t, q, org.ID, "real", "en", []string{"de"})

	now := time.Now()
	age := func(table string, id int64, days int) {
		if _, err := pool.Exec(ctx, `UPDATE `+table+` SET updated_at = $2 WHERE id = $1`, id, now.AddDate(0, 0, -days)); err != nil {
			t.Fatal(err)
		}
	}
	age("projects", old.ID, 61)
	age("projects", touched.ID, 61)
	age("files", file.ID, 10)
	age("projects", fresh.ID, 59)
	age("projects", real.ID, 400)
	for _, id := range []int64{event.ID, jobChanged.ID, translated.ID} {
		age("projects", id, 61)
	}
	age("files", jobFile.ID, 61)
	age("files", statsFile.ID, 61)
	exec := func(sql string, args ...any) {
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO project_events (project_id, tenant_id, event_type) VALUES ($1, $2, 'renamed')`, event.ID, testID)
	exec(`UPDATE jobs SET updated_at = $2 WHERE file_id = $1`, jobFile.ID, now.AddDate(0, 0, -10))
	exec(`INSERT INTO job_translation_stats (file_id, target_language, status, text_state, step_edited, edited, predict_this_round, locked, segments, words, last_activity_at)
		VALUES ($1, 'de', 'needs_review', 0, false, false, false, false, 1, 1, $2)`, statsFile.ID, now.AddDate(0, 0, -10))
	// Every change of this one is older than 60 days.
	long := now.AddDate(0, 0, -61)
	age("projects", allOld.ID, 61)
	age("files", allOldFile.ID, 61)
	exec(`UPDATE jobs SET updated_at = $2 WHERE file_id = $1`, allOldFile.ID, long)
	exec(`INSERT INTO project_events (project_id, tenant_id, event_type, created_at) VALUES ($1, $2, 'renamed', $3)`, allOld.ID, testID, long)
	exec(`INSERT INTO job_translation_stats (file_id, target_language, status, text_state, step_edited, edited, predict_this_round, locked, segments, words, last_activity_at)
		VALUES ($1, 'de', 'needs_review', 0, false, false, false, false, 1, 1, $2)`, allOldFile.ID, long)

	if err := testorg.New(q).Sweep(ctx, now); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		id      int64
		deleted bool
	}{{"old", old.ID, true}, {"file changed", touched.ID, false}, {"fresh", fresh.ID, false}, {"real", real.ID, false},
		{"event", event.ID, false}, {"job changed", jobChanged.ID, false}, {"translated", translated.ID, false}, {"all old", allOld.ID, true}} {
		n := testutil.CountRows(t, pool, `SELECT count(*) FROM projects WHERE id = $1 AND deleted_at IS NOT NULL`, c.id)
		if (n == 1) != c.deleted {
			t.Errorf("%s: deleted = %v, want %v", c.name, n == 1, c.deleted)
		}
	}
}

// On a server we host and share, a test organization has the Store access of
// its organization.
func TestIntegrationGetOrgStoreAccess_TestOrgFollowsItsOrganization(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	org := testutil.SeedTenant(t, q, "Acme")
	testID, err := auth.EnsureTestOrg(ctx, pool, org.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO shared_org_access (tenant_id, state) VALUES ($1, 'trial')`, org.ID); err != nil {
		t.Fatal(err)
	}
	a, err := q.GetOrgStoreAccess(ctx, testID)
	if err != nil || a.State != "trial" {
		t.Fatalf("access = %+v, %v", a, err)
	}
}
