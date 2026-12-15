package workflow_test

import (
	"context"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/notification"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
	"openloc/internal/workflow"
)

// recordAll is a workflow service that records every notification it sends.
func recordAll(q db.Querier, tx pipeline.TxRunner) (*workflow.Service, func() []notification.Event) {
	var sent []notification.Event
	svc := workflow.NewService(q, tx, func(_ context.Context, ev notification.Event) { sent = append(sent, ev) })
	return svc, func() []notification.Event { return sent }
}

func assigneeOf(t *testing.T, q db.Querier, jobID, stepID int64) *int64 {
	t.Helper()
	rows, err := q.ListJobStepAssignments(context.Background(), jobID)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.ID == stepID {
			return r.AssignedTo
		}
	}
	t.Fatalf("step %d not on job %d", stepID, jobID)
	return nil
}

// A step that starts never goes to a person who has left the org, whether the
// blueprint names them as its default or a manager put them on it earlier:
// the step starts unassigned and nobody is notified. Their membership of
// another org does not count.
func TestIntegrationAdvanceSkipsFormerMembers(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	ownerID, tenantID := testutil.RegisterUser(t, q, "advance-former")
	gone := testutil.SeedUserWithRole(t, q, tenantID, "gone@advance-former.test", "pw", "linguist")
	elsewhere := testutil.SeedTenant(t, q, "Elsewhere")
	testutil.SeedMembership(t, q, gone.ID, elsewhere.ID, "linguist")
	if err := q.DeleteMembership(ctx, db.DeleteMembershipParams{UserID: gone.ID, TenantID: tenantID}); err != nil {
		t.Fatal(err)
	}
	// Still a member, but the account is deactivated.
	inactive := testutil.SeedUserWithRole(t, q, tenantID, "inactive@advance-former.test", "pw", "linguist")
	if _, err := pool.Exec(ctx, `UPDATE users SET is_active = false WHERE id = $1`, inactive.ID); err != nil {
		t.Fatal(err)
	}
	owner := workflow.Actor{UserID: ownerID, Role: "owner"}

	for _, tc := range []struct {
		name string
		who  int64
		spec testutil.WorkflowStepSpec
	}{
		{"default assignee", gone.ID, testutil.WorkflowStepSpec{Name: "Review", StepType: "human", DefaultAssignee: &gone.ID}},
		{"earlier assignee", gone.ID, testutil.WorkflowStepSpec{Name: "Review", StepType: "human", Assignee: &gone.ID}},
		{"deactivated default assignee", inactive.ID, testutil.WorkflowStepSpec{Name: "Review", StepType: "human", DefaultAssignee: &inactive.ID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := testutil.SeedProject(t, q, tenantID, tc.name, "en", []string{"es"})
			file := testutil.SeedFile(t, q, project.ID, "former.txt", db.FileFormatTxt)
			job := testutil.SeedJob(t, q, file.ID, "es")
			steps := testutil.SeedWorkflow(t, q, project.SettingsProfileID, job.ID,
				testutil.WorkflowStepSpec{Name: "Translate", StepType: "human", Status: "in_progress"}, tc.spec)

			svc, sent := recordAll(q, pipeline.NewPgxTxRunner(pool))
			if _, err := svc.Advance(ctx, tenantID, job.ID, owner, ""); err != nil {
				t.Fatalf("advance: %v", err)
			}
			if a := assigneeOf(t, q, job.ID, steps[1]); a != nil {
				t.Errorf("review step went to %d, who may not hold it", *a)
			}
			for _, ev := range sent() {
				if ev.RecipientID == tc.who {
					t.Errorf("%d notified: %+v", tc.who, ev)
				}
			}
		})
	}
}

// A rejection reopens the earlier step without its former person on it and
// without notifying them.
func TestIntegrationRejectSkipsFormerMembers(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	ownerID, tenantID := testutil.RegisterUser(t, q, "reject-former")
	gone := testutil.SeedUserWithRole(t, q, tenantID, "gone@reject-former.test", "pw", "linguist")
	stays := testutil.SeedUserWithRole(t, q, tenantID, "stays@reject-former.test", "pw", "linguist")
	owner := workflow.Actor{UserID: ownerID, Role: "owner"}

	for _, tc := range []struct {
		name     string
		assignee int64
		left     bool
	}{
		{"former member", gone.ID, true},
		{"member", stays.ID, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := testutil.SeedProject(t, q, tenantID, tc.name, "en", []string{"es"})
			file := testutil.SeedFile(t, q, project.ID, "former.txt", db.FileFormatTxt)
			job := testutil.SeedJob(t, q, file.ID, "es")
			steps := testutil.SeedWorkflow(t, q, project.SettingsProfileID, job.ID,
				testutil.WorkflowStepSpec{Name: "Translate", StepType: "human", Status: "completed", Assignee: &tc.assignee},
				testutil.WorkflowStepSpec{Name: "Review", StepType: "human", Status: "in_progress"})
			if tc.left {
				if err := q.DeleteMembership(ctx, db.DeleteMembershipParams{UserID: tc.assignee, TenantID: tenantID}); err != nil {
					t.Fatal(err)
				}
			}

			svc, sent := recordAll(q, pipeline.NewPgxTxRunner(pool))
			if _, err := svc.Reject(ctx, tenantID, job.ID, owner, workflow.RejectOpts{Reason: "again", ToStepID: &steps[0]}); err != nil {
				t.Fatalf("reject: %v", err)
			}
			a := assigneeOf(t, q, job.ID, steps[0])
			notified := false
			for _, ev := range sent() {
				notified = notified || ev.RecipientID == tc.assignee
			}
			if tc.left && (a != nil || notified) {
				t.Errorf("reopened step: assignee %v, notified %v; want nobody", a, notified)
			}
			if !tc.left && (a == nil || *a != tc.assignee || !notified) {
				t.Errorf("reopened step: assignee %v, notified %v; want %d, notified", a, notified, tc.assignee)
			}
		})
	}
}

// A rejection that reopens a vendor-queue step whose person left the vendor
// org puts the step back in the vendor's queue: no person, the vendor kept,
// nobody notified. Their membership of the client org does not count.
func TestIntegrationRejectSkipsAFormerVendorMember(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	ownerID, tenantID := testutil.RegisterUser(t, q, "reject-vendor")
	vendor := testutil.SeedVendorTenant(t, q, tenantID, "Reject Vendor")
	gone := testutil.SeedUserWithRole(t, q, vendor.ID, "gone@reject-vendor.test", "pw", "linguist")
	// Also a member of the client: only the vendor gave them this task.
	testutil.SeedMembership(t, q, gone.ID, tenantID, "linguist")
	owner := workflow.Actor{UserID: ownerID, Role: "owner"}

	project := testutil.SeedProject(t, q, tenantID, "Vendor reject", "en", []string{"es"})
	file := testutil.SeedFile(t, q, project.ID, "vendor.txt", db.FileFormatTxt)
	job := testutil.SeedJob(t, q, file.ID, "es")
	steps := testutil.SeedWorkflow(t, q, project.SettingsProfileID, job.ID,
		testutil.WorkflowStepSpec{Name: "Translate", StepType: "human", Status: "completed", Assignee: &gone.ID},
		testutil.WorkflowStepSpec{Name: "Review", StepType: "human", Status: "in_progress"})
	if _, err := pool.Exec(ctx, `UPDATE job_step_assignments SET vendor_tenant_id = $2 WHERE id = $1`, steps[0], vendor.ID); err != nil {
		t.Fatal(err)
	}
	if err := q.DeleteMembership(ctx, db.DeleteMembershipParams{UserID: gone.ID, TenantID: vendor.ID}); err != nil {
		t.Fatal(err)
	}

	svc, sent := recordAll(q, pipeline.NewPgxTxRunner(pool))
	if _, err := svc.Reject(ctx, tenantID, job.ID, owner, workflow.RejectOpts{Reason: "again", ToStepID: &steps[0]}); err != nil {
		t.Fatalf("reject: %v", err)
	}
	var who, vendorID *int64
	if err := pool.QueryRow(ctx, `SELECT assigned_to, vendor_tenant_id FROM job_step_assignments WHERE id = $1`, steps[0]).Scan(&who, &vendorID); err != nil {
		t.Fatal(err)
	}
	if who != nil || vendorID == nil || *vendorID != vendor.ID {
		t.Errorf("reopened step: person %v, vendor %v; want no person, vendor %d", who, vendorID, vendor.ID)
	}
	for _, ev := range sent() {
		if ev.RecipientID == gone.ID {
			t.Errorf("former vendor member notified: %+v", ev)
		}
	}
}
