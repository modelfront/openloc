package workflow_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

// A verdict on vendor deadline proposals leaves the tasks of an archived
// project untouched: a call that names one is refused whole, and the tasks of
// a project that is not archived are still answered.
func TestIntegrationAnswerVendorDeadlines_ArchivedProjectUntouched(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	tenant := testutil.SeedTenant(t, q, "ArchiveVerdictCo")
	pm := testutil.SeedUserWithRole(t, q, tenant.ID, "pm@archive-verdict.test", "pw", "project_manager")
	ctx := auth.WithClaims(context.Background(), &auth.Claims{UserID: pm.ID, TenantID: tenant.ID, Role: "project_manager"})
	vendor := testutil.SeedVendorTenant(t, q, tenant.ID, "Archive Verdict Vendor")
	testutil.SeedUserWithRole(t, q, vendor.ID, "pm@archive-vendor.test", "pw", "project_manager")

	deadline := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	proposed := deadline.Add(72 * time.Hour)
	live := testutil.SeedProject(t, q, tenant.ID, "Live", "en", []string{"de"})
	liveTask := proposedTask(t, pool, q, testutil.SeedFile(t, q, live.ID, "live.txt", db.FileFormatTxt), live.SettingsProfileID, "de", vendor.ID, deadline, proposed)
	archived := testutil.SeedProject(t, q, tenant.ID, "Archived", "en", []string{"de"})
	archivedTask := proposedTask(t, pool, q, testutil.SeedFile(t, q, archived.ID, "archived.txt", db.FileFormatTxt), archived.SettingsProfileID, "de", vendor.ID, deadline, proposed)
	testutil.SetProjectArchived(t, pool, archived.ID, true)

	svc, sent := recordAll(q, pipeline.NewPgxTxRunner(pool))
	untouched := func(label string, id int64) {
		t.Helper()
		if answer, d, open := taskAnswer(t, pool, id); answer != "proposed" || !d.Equal(deadline) || !open {
			t.Errorf("%s: task %d is %s due %s (proposal open %v), want it untouched", label, id, answer, d, open)
		}
	}

	for _, c := range []struct {
		name string
		ids  []int64
	}{
		{"the archived task alone", []int64{archivedTask}},
		{"the archived task with a live one", []int64{liveTask, archivedTask}},
	} {
		for _, approve := range []bool{true, false} {
			_, err := svc.AnswerVendorDeadlines(ctx, tenant.ID, c.ids, approve)
			var conflict *httputil.ConflictError
			if !errors.As(err, &conflict) {
				t.Fatalf("%s (approve %v): err = %v, want a conflict", c.name, approve, err)
			}
			untouched(c.name, archivedTask)
			untouched(c.name, liveTask)
		}
	}
	if n := len(sent()); n != 0 {
		t.Errorf("refused verdicts sent %d notices", n)
	}

	n, err := svc.AnswerVendorDeadlines(ctx, tenant.ID, []int64{liveTask}, true)
	if err != nil || n != 1 {
		t.Fatalf("approve the live task = %d, %v; want 1", n, err)
	}
	if answer, d, open := taskAnswer(t, pool, liveTask); answer != "accepted" || !d.Equal(proposed) || open {
		t.Errorf("the live task is %s due %s (proposal open %v), want accepted due %s", answer, d, open, proposed)
	}
	untouched("after the live verdict", archivedTask)
}
