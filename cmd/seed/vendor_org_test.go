package main

import (
	"context"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
	"openloc/internal/seedid"
	"openloc/internal/testutil"
)

// The seed vendor org is a vendor of the seed organization with an admin, a
// project manager and a linguist and no owner; none of its people are members
// of the client, even after they sign in (the seed org's open registration is
// on its own domain only). A second run changes nothing.
func TestSeedVendorOrg(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	q := db.New(pool)

	healLanguages(ctx, pool)
	clientID, _ := seedCoreData(ctx, q)
	healTenantFields(ctx, pool, clientID)

	first := seedVendorOrg(ctx, q, clientID)
	if first == 0 {
		t.Fatal("seedVendorOrg returned 0")
	}
	if again := seedVendorOrg(ctx, q, clientID); again != first {
		t.Fatalf("second run returned org %d, want the same org %d", again, first)
	}

	vendor, err := q.GetTenant(ctx, first)
	if err != nil {
		t.Fatalf("GetTenant: %v", err)
	}
	if vendor.Kind != "vendor" || vendor.ClientTenantID == nil || *vendor.ClientTenantID != clientID {
		t.Errorf("vendor org kind=%q client=%v, want vendor of %d", vendor.Kind, vendor.ClientTenantID, clientID)
	}
	if vendor.Name != seedid.VendorOrgName || vendor.Domain != nil || vendor.Status != "approved" {
		t.Errorf("vendor org name=%q domain=%v status=%q", vendor.Name, vendor.Domain, vendor.Status)
	}

	members, err := q.ListMembersByTenant(ctx, db.ListMembersByTenantParams{TenantID: first})
	if err != nil {
		t.Fatalf("ListMembersByTenant: %v", err)
	}
	got := map[string]string{}
	for _, m := range members {
		got[m.Email] = m.Role
	}
	want := map[string]string{
		seedid.VendorAdminEmail:        "admin",
		seedid.VendorPMEmail:           "project_manager",
		seedid.VendorLinguistEmail:     "linguist",
		seedid.VendorIdleAdminEmail:    "admin",
		seedid.VendorIdleLinguistEmail: "linguist",
		seedid.VendorDueLinguistEmail:  "linguist",
	}
	if len(got) != len(want) {
		t.Errorf("vendor org members = %v, want %v", got, want)
	}
	// Domain auto-join is what dev login and Google run at sign-in.
	if _, err := q.GetTenantByDomainOpenReg(ctx, ptr.To(seedid.VendorOrgEmailDomain)); err == nil {
		t.Errorf("an org auto-joins %s, so the vendor org's people would join it at sign-in", seedid.VendorOrgEmailDomain)
	}
	for email, role := range want {
		if got[email] != role {
			t.Errorf("%s role = %q, want %q", email, got[email], role)
		}
		user, err := q.GetUserByEmail(ctx, email)
		if err != nil {
			t.Fatalf("GetUserByEmail(%s): %v", email, err)
		}
		// The idle people show the inactivity rules: two disabled, one due a
		// warning at the next sweep; everyone else is in use.
		m, err := q.GetMembership(ctx, db.GetMembershipParams{UserID: user.ID, TenantID: first})
		if err != nil {
			t.Fatalf("GetMembership(%s): %v", email, err)
		}
		wantDisabled := email == seedid.VendorIdleAdminEmail || email == seedid.VendorIdleLinguistEmail
		unused := time.Since(m.LastActiveAt.Time)
		if m.DisabledAt.Valid != wantDisabled || m.InactivityWarnedAt.Valid != wantDisabled {
			t.Errorf("%s disabled=%v warned=%v, want %v", email, m.DisabledAt.Valid, m.InactivityWarnedAt.Valid, wantDisabled)
		}
		if email == seedid.VendorDueLinguistEmail && (unused < 84*24*time.Hour || unused > 86*24*time.Hour) {
			t.Errorf("%s unused for %v, want about 85 days", email, unused)
		}
		if _, err := q.GetMembership(ctx, db.GetMembershipParams{UserID: user.ID, TenantID: clientID}); err == nil {
			t.Errorf("%s is a member of the client org", email)
		}
	}
}

// The seed vendor org gets three of its client's English→German tasks, one in
// its queue and two assigned to its linguist, who handed one in; a second run
// adds none.
func TestSeedVendorWork(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	q := db.New(pool)

	healLanguages(ctx, pool)
	clientID, _ := seedCoreData(ctx, q)
	vendorID := seedVendorOrg(ctx, q, clientID)
	project := testutil.SeedProject(t, q, clientID, "Vendor demo", "en", []string{"de"})
	for range 3 {
		file := testutil.SeedFile(t, q, project.ID, "file.txt", db.FileFormatTxt)
		job := testutil.SeedJob(t, q, file.ID, "de")
		testutil.SeedWorkflow(t, q, project.SettingsProfileID, job.ID,
			testutil.WorkflowStepSpec{Name: "Translation", StepType: "human", Status: "in_progress"})
	}

	seedVendorWork(ctx, q, pool, clientID, vendorID)
	seedVendorWork(ctx, q, pool, clientID, vendorID)

	var queued, assigned, ready int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE assigned_to IS NULL), count(*) FILTER (WHERE assigned_to IS NOT NULL),
		count(*) FILTER (WHERE vendor_ready_at IS NOT NULL AND vendor_ready_by = assigned_to)
		FROM job_step_assignments WHERE vendor_tenant_id = $1`, vendorID).Scan(&queued, &assigned, &ready); err != nil {
		t.Fatal(err)
	}
	if queued != 1 || assigned != 2 || ready != 1 {
		t.Errorf("vendor tasks: %d queued, %d assigned, %d ready; want 1, 2 and 1", queued, assigned, ready)
	}
}

// The seed vendor org has five tasks waiting for its answer, each from its
// own file, sent by the client's owner; a second run adds none. A task one
// of the client's people works keeps its person: only unassigned tasks and
// the owner's own go to the vendor.
func TestSeedVendorAnswers(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	q := db.New(pool)

	healLanguages(ctx, pool)
	clientID, _ := seedCoreData(ctx, q)
	vendorID := seedVendorOrg(ctx, q, clientID)
	project := testutil.SeedProject(t, q, clientID, "Vendor answers", "en", []string{"de", "fr"})
	for range 7 {
		file := testutil.SeedFile(t, q, project.ID, "file.txt", db.FileFormatTxt)
		for _, lang := range []string{"de", "fr"} {
			job := testutil.SeedJob(t, q, file.ID, lang)
			testutil.SeedWorkflow(t, q, project.SettingsProfileID, job.ID,
				testutil.WorkflowStepSpec{Name: "Translation", StepType: "human", Status: "in_progress"})
		}
	}

	owner, err := q.GetUserByEmail(ctx, seedid.OwnerEmail)
	if err != nil {
		t.Fatal(err)
	}
	linguist, err := ensureSeedUser(ctx, q, seedid.LinguistEmail, seedid.LinguistName)
	if err != nil {
		t.Fatal(err)
	}
	// As the seed has it: the owner holds every current task, and the
	// in-house linguist the first one.
	if _, err := pool.Exec(ctx, `
		WITH t AS (
			SELECT jsa.id FROM job_step_assignments jsa JOIN jobs j ON j.current_step_id = jsa.id
			JOIN files f ON f.id = j.file_id WHERE f.project_id = $1)
		UPDATE job_step_assignments SET assigned_to = CASE WHEN id = (SELECT min(id) FROM t) THEN $2::bigint ELSE $3::bigint END
		WHERE id IN (SELECT id FROM t)`, project.ID, linguist.ID, owner.ID); err != nil {
		t.Fatal(err)
	}

	seedVendorAnswers(ctx, q, pool, clientID, vendorID)
	seedVendorAnswers(ctx, q, pool, clientID, vendorID)

	var held *int64
	var sentToVendor bool
	if err := pool.QueryRow(ctx, `
		SELECT assigned_to, vendor_tenant_id IS NOT NULL FROM job_step_assignments
		WHERE id = (SELECT min(jsa.id) FROM job_step_assignments jsa JOIN jobs j ON j.current_step_id = jsa.id
		            JOIN files f ON f.id = j.file_id WHERE f.project_id = $1)`, project.ID).Scan(&held, &sentToVendor); err != nil {
		t.Fatal(err)
	}
	if held == nil || *held != linguist.ID || sentToVendor {
		t.Errorf("the linguist's task: assigned_to=%v, sent to the vendor=%v; want the linguist %d, not sent", held, sentToVendor, linguist.ID)
	}
	var waiting, files, byOwner int
	if err := pool.QueryRow(ctx, `
		SELECT count(*), count(DISTINCT j.file_id), count(*) FILTER (WHERE jsa.vendor_sent_by = $2)
		FROM job_step_assignments jsa JOIN jobs j ON j.id = jsa.job_id
		WHERE jsa.vendor_tenant_id = $1 AND jsa.vendor_answer = 'waiting' AND jsa.assigned_to IS NULL`,
		vendorID, owner.ID).Scan(&waiting, &files, &byOwner); err != nil {
		t.Fatal(err)
	}
	if waiting != vendorAnswerTasks || files != vendorAnswerTasks || byOwner != vendorAnswerTasks {
		t.Errorf("tasks to answer: %d waiting from %d files, %d sent by the owner; want %d of each", waiting, files, byOwner, vendorAnswerTasks)
	}
}
