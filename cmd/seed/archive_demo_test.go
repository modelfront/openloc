package main

import (
	"context"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// The archive demo lands in the second org once, archived and on hold, with
// an open task: Status: Archived lists it and the default list does not.
func TestHealArchiveDemo_SeedsOneArchivedProject(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	q := db.New(pool)

	healLanguages(ctx, pool)
	mainTenantID, userID := seedCoreData(ctx, q)
	seedSecondOrg(ctx, q, userID)
	acme, err := q.GetTenantBySlug(ctx, "acme")
	if err != nil {
		t.Fatalf("GetTenantBySlug(acme): %v", err)
	}

	healArchiveDemo(ctx, q, pool, userID)
	healArchiveDemo(ctx, q, pool, userID)

	if got := projectsNamed(t, q, acme.ID, archiveDemoProjectName); got != 1 {
		t.Fatalf("Acme has %d %q projects after two runs, want 1", got, archiveDemoProjectName)
	}
	if got := projectsNamed(t, q, mainTenantID, archiveDemoProjectName); got != 0 {
		t.Errorf("main org has %d %q projects, want 0", got, archiveDemoProjectName)
	}

	listed := func(archived bool) *db.ListProjectsFilteredRow {
		rows, err := q.ListProjectsFiltered(ctx, db.ListProjectsFilteredParams{
			TenantID: acme.ID, Archived: archived, Lim: 100,
		})
		if err != nil {
			t.Fatalf("ListProjectsFiltered(archived=%v): %v", archived, err)
		}
		for i := range rows {
			if rows[i].Name == archiveDemoProjectName {
				return &rows[i]
			}
		}
		return nil
	}
	if listed(false) != nil {
		t.Errorf("the default project list shows %q, want it only under Archived", archiveDemoProjectName)
	}
	p := listed(true)
	if p == nil {
		t.Fatalf("Status: Archived does not list %q", archiveDemoProjectName)
	}
	if p.Status != db.ProjectStatusOnHold {
		t.Errorf("status = %s, want on_hold (what Unarchive gives back)", p.Status)
	}

	var openTasks, translated int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM job_step_assignments a
		JOIN jobs j ON j.id = a.job_id JOIN files f ON f.id = j.file_id
		WHERE f.project_id = $1 AND a.status = 'in_progress' AND a.assigned_to = $2`,
		p.ID, userID).Scan(&openTasks); err != nil {
		t.Fatal(err)
	}
	if openTasks != 1 {
		t.Errorf("open tasks = %d, want 1 (the one archiving hides)", openTasks)
	}
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM translations tr
		JOIN segments s ON s.id = tr.segment_id JOIN files f ON f.id = s.file_id
		WHERE f.project_id = $1 AND tr.active_text <> ''`, p.ID).Scan(&translated); err != nil {
		t.Fatal(err)
	}
	if translated != len(archiveDemoSegments) {
		t.Errorf("translated segments = %d, want %d", translated, len(archiveDemoSegments))
	}
}
