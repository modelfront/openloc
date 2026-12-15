package notification_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	notif "openloc/internal/notification"
	"openloc/internal/testutil"
)

// archiveProjectOfJob marks the job's project archived.
func archiveProjectOfJob(t *testing.T, pool *pgxpool.Pool, jobID int64) {
	t.Helper()
	var projectID int64
	if err := pool.QueryRow(context.Background(),
		`SELECT f.project_id FROM jobs j JOIN files f ON f.id = j.file_id WHERE j.id = $1`, jobID).Scan(&projectID); err != nil {
		t.Fatalf("project of job %d: %v", jobID, err)
	}
	testutil.SetProjectArchived(t, pool, projectID, true)
}

// An archived project's task reminds nobody of its deadline; a task due as
// soon on a project that is not archived still does.
func TestScheduled_ArchivedProjectSendsNoDeadlineReminder(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	_, liveUser, _ := seedDeadlineTenant(t, q, "LiveCorp", 12*time.Hour)
	_, archivedUser, archivedJob := seedDeadlineTenant(t, q, "ArchivedCorp", 12*time.Hour)
	archiveProjectOfJob(t, pool, archivedJob)

	sender := &spySender{}
	handler := notif.NewScheduledHandler(q, notif.NewService(q, sender))
	if err := handler.HandleDeadlineCheck(context.Background(), nil); err != nil {
		t.Fatalf("HandleDeadlineCheck: %v", err)
	}

	if got := countDeadlineNotifsForUser(t, q, liveUser); got != 1 {
		t.Errorf("reminders on the live project = %d, want 1", got)
	}
	if got := countDeadlineNotifsForUser(t, q, archivedUser); got != 0 {
		t.Errorf("reminders on the archived project = %d, want 0", got)
	}
	emails := sender.Calls()
	if len(emails) != 1 || emails[0].To != "translator@livecorp.test" {
		t.Errorf("emails = %+v, want one to translator@livecorp.test", emails)
	}
}

// A vendor's managers are not reminded of the client's deadline on an
// archived project's task; they still are on a project that is not archived.
func TestScheduled_ArchivedProjectSendsNoVendorManagerReminder(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	client := testutil.SeedTenant(t, q, "ClientCorp")
	vendor := testutil.SeedVendorTenant(t, q, client.ID, "Vendor Corp")
	vendorAdmin := testutil.SeedUserWithRole(t, q, vendor.ID, "admin@vendorcorp.test", "pw", "admin")

	// vendorTask seeds a project whose only task is with the vendor, due in
	// 12 hours.
	vendorTask := func(name string) (projectID, jobID int64) {
		t.Helper()
		p := testutil.SeedProject(t, q, client.ID, name, "en", []string{"fr"})
		job := testutil.SeedJob(t, q, testutil.SeedFile(t, q, p.ID, "doc.txt", db.FileFormatTxt).ID, "fr")
		task := testutil.SeedWorkflow(t, q, p.SettingsProfileID, job.ID, testutil.WorkflowStepSpec{
			Name: "Translation", StepType: "human", Status: "in_progress", Deadline: time.Now().Add(12 * time.Hour),
		})[0]
		if _, err := pool.Exec(ctx, `UPDATE job_step_assignments SET vendor_tenant_id = $1, vendor_answer = 'accepted' WHERE id = $2`, vendor.ID, task); err != nil {
			t.Fatalf("send %s to the vendor: %v", name, err)
		}
		return p.ID, job.ID
	}
	liveProject, _ := vendorTask("Live project")
	_, archivedJob := vendorTask("Archived project")
	archiveProjectOfJob(t, pool, archivedJob)

	handler := notif.NewScheduledHandler(q, notif.NewService(q, &spySender{}))
	if err := handler.HandleDeadlineCheck(ctx, nil); err != nil {
		t.Fatalf("HandleDeadlineCheck: %v", err)
	}

	var remindedOf []int64
	for _, n := range allNotifsByUser(t, q, vendorAdmin.ID) {
		if n.EventType == string(notif.EventVendorDueSoon) {
			remindedOf = append(remindedOf, n.ReferenceID)
		}
	}
	if !slices.Equal(remindedOf, []int64{liveProject}) {
		t.Errorf("the vendor's admin was reminded of projects %v, want only the live project %d", remindedOf, liveProject)
	}
}
