package notification_test

import (
	"context"
	"testing"

	db "openloc/internal/database/sqlcgen"
	notif "openloc/internal/notification"
	"openloc/internal/testutil"
)

// The customer of a portal request hears of it once, as a whole: a job's own
// completion or failure skips them, and still reaches anyone else it names.
func TestPortalRequesterSkipsPerJobNotices(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	tenant := testutil.SeedTenant(t, q, "PortalCorp")
	customer := testutil.SeedUser(t, q, tenant.ID, "customer@portalcorp.test", "pw")
	pm := testutil.SeedUser(t, q, tenant.ID, "pm@portalcorp.test", "pw")
	project := testutil.SeedProject(t, q, tenant.ID, "Portal request", "en", []string{"de"})
	if _, err := pool.Exec(ctx, `UPDATE projects SET created_by = $1, created_via = 'portal' WHERE id = $2`, customer.ID, project.ID); err != nil {
		t.Fatal(err)
	}
	file := testutil.SeedFile(t, q, project.ID, "report.docx", db.FileFormatTxt)
	job := testutil.SeedJob(t, q, file.ID, "de")
	svc := notif.NewService(q, &spySender{})

	if err := svc.NotifyJobFailed(ctx, notif.JobFailure{TenantID: tenant.ID, JobID: job.ID, StartedBy: &pm.ID, Reason: "boom"}); err != nil {
		t.Fatal(err)
	}
	for _, u := range []int64{customer.ID, pm.ID} {
		if err := svc.Send(ctx, notif.Event{Type: notif.EventCompletion, TenantID: tenant.ID, RecipientID: u,
			JobID: job.ID, ProjectID: project.ID, ProjectName: project.Name, FileName: file.Name, TargetLang: "de"}); err != nil {
			t.Fatal(err)
		}
	}
	if got := listFor(t, q, tenant.ID, customer.ID); len(got) != 0 {
		t.Errorf("customer got %d per-job notices, want 0", len(got))
	}
	if got := listFor(t, q, tenant.ID, pm.ID); len(got) != 2 {
		t.Errorf("project manager got %d notices, want the failure and the completion", len(got))
	}

	// The same project made in the app keeps its creator's notices.
	if _, err := pool.Exec(ctx, `UPDATE projects SET created_via = 'app' WHERE id = $1`, project.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.NotifyJobFailed(ctx, notif.JobFailure{TenantID: tenant.ID, JobID: job.ID, Reason: "boom"}); err != nil {
		t.Fatal(err)
	}
	if got := listFor(t, q, tenant.ID, customer.ID); len(got) != 1 {
		t.Errorf("creator of an app project got %d failure notices, want 1", len(got))
	}
}
