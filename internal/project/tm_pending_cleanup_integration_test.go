package project_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/translationmemory"
)

// seedTMEntry inserts an editor entry for source in tmID, pending or confirmed,
// linked to projectID.
func seedTMEntry(t *testing.T, pool *pgxpool.Pool, tmID, projectID int64, source, status string) {
	t.Helper()
	testutil.Exec(t, pool, `
		INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text,
		                                source_hash, target_hash, created_by, updated_by, tu_id, status, project_id, origin)
		VALUES ($1, 'en', 'de', $2, $2 || ' DE', md5($2), md5($2 || ' DE'), '', '', '', $3::tm_entry_status, $4, 'editor')`,
		tmID, source, status, projectID)
}

// tmEntries lists the TM's entries as "status/project/source", in a stable
// order; project 0 means none.
func tmEntries(t *testing.T, pool *pgxpool.Pool, tmID int64) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT status::text, COALESCE(project_id, 0), source_text FROM translation_memory
		WHERE tm_id = $1 ORDER BY source_text, status, project_id`, tmID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var status, source string
		var project int64
		if err := rows.Scan(&status, &project, &source); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%s/%d/%s", status, project, source))
	}
	return out
}

// Completing a project, by hand or by its last job, deletes its pending TM
// entries and nothing else: its confirmed entries and another project's
// pending entries stay.
func TestIntegrationTMPending_ProjectCompletionDropsItsPendingEntries(t *testing.T) {
	for _, via := range []string{"status change", "last job completed"} {
		t.Run(via, func(t *testing.T) {
			pool, q, cleanup := testutil.SetupTestDB(t)
			defer cleanup()
			router := apptest.NewTestRouter(pool)
			tenant := testutil.SeedTenant(t, q, "PendingCleanupCo")
			user := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@pending.test", "pass", "owner")
			tm := testutil.SeedTM(t, q, tenant.ID, "Shared TM")
			done := testutil.SeedProject(t, q, tenant.ID, "Done", "en", []string{"de"})
			other := testutil.SeedProject(t, q, tenant.ID, "Other", "en", []string{"de"})
			file := testutil.SeedFile(t, q, done.ID, "f.txt", db.FileFormatTxt)
			job := testutil.SeedJob(t, q, file.ID, "de")

			seedTMEntry(t, pool, tm.ID, done.ID, "One", "pending")
			seedTMEntry(t, pool, tm.ID, done.ID, "Two", "confirmed")
			seedTMEntry(t, pool, tm.ID, done.ID, "Two", "pending")
			seedTMEntry(t, pool, tm.ID, other.ID, "One", "pending")

			if via == "status change" {
				setProjectField(t, router, done.ID, user.ID, tenant.ID, map[string]any{"status": "completed"})
			} else {
				completeJob(t, router, job.ID, user.ID, tenant.ID)
			}
			assertProjectStatus(t, q, done.ID, tenant.ID, db.ProjectStatusCompleted, "after "+via)

			want := []string{
				fmt.Sprintf("pending/%d/One", other.ID),
				fmt.Sprintf("confirmed/%d/Two", done.ID),
			}
			if got := tmEntries(t, pool, tm.ID); fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatalf("entries after %s = %v, want %v", via, got, want)
			}
		})
	}
}

// Another organization completing its own project leaves this tenant's
// pending entries alone, even for the same project id it cannot reach.
func TestIntegrationTMPending_CleanupIsTenantScoped(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	tenant := testutil.SeedTenant(t, q, "OwnerCo")
	other := testutil.SeedTenant(t, q, "OtherCo")
	tm := testutil.SeedTM(t, q, tenant.ID, "Owner TM")
	project := testutil.SeedProject(t, q, tenant.ID, "Owned", "en", []string{"de"})
	seedTMEntry(t, pool, tm.ID, project.ID, "One", "pending")

	n, err := q.DeleteProjectPendingTMBatch(context.Background(), db.DeleteProjectPendingTMBatchParams{TenantID: other.ID, ProjectID: project.ID, Lim: 100})
	if err != nil || n != 0 {
		t.Fatalf("cross-tenant cleanup deleted %d rows (err %v), want 0", n, err)
	}
	if got := tmEntries(t, pool, tm.ID); len(got) != 1 {
		t.Fatalf("entries = %v, want the pending entry kept", got)
	}
}

// The pending sweep deletes what completed projects still hold, in every
// tenant, and leaves the pending entries of open projects and every confirmed
// entry alone.
func TestIntegrationTMPending_SweepDeletesCompletedProjectsLeftovers(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, q, "SweepCo")
	tm := testutil.SeedTM(t, q, tenant.ID, "Sweep TM")
	done := testutil.SeedProject(t, q, tenant.ID, "Done", "en", []string{"de"})
	open := testutil.SeedProject(t, q, tenant.ID, "Open", "en", []string{"de"})
	seedTMEntry(t, pool, tm.ID, done.ID, "Left over", "pending")
	seedTMEntry(t, pool, tm.ID, done.ID, "Final", "confirmed")
	seedTMEntry(t, pool, tm.ID, open.ID, "Working", "pending")
	testutil.Exec(t, pool, "UPDATE projects SET status = 'completed' WHERE id = $1", done.ID)

	if err := translationmemory.NewPendingSweeper(q).HandleSweep(ctx, translationmemory.NewPendingSweepTask()); err != nil {
		t.Fatalf("HandleSweep: %v", err)
	}
	want := []string{fmt.Sprintf("confirmed/%d/Final", done.ID), fmt.Sprintf("pending/%d/Working", open.ID)}
	if got := tmEntries(t, pool, tm.ID); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("entries after the sweep = %v, want %v", got, want)
	}
}
