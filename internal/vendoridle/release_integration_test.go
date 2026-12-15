package vendoridle_test

import (
	"context"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/notification"
	"openloc/internal/testutil"
	"openloc/internal/vendoridle"
)

// A member the sweep disables gives their work back like one who is removed:
// their open task returns to the vendor's queue and their holds in the
// client's projects are released. A task they handed in stays theirs, waiting
// for the vendor's delivery; a task of a member still in use is untouched.
func TestIntegrationSweep_DisabledMemberReturnsTasks(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	client := testutil.SeedTenant(t, q, "Client Corp")
	vendor := testutil.SeedVendorTenant(t, q, client.ID, "Acme Vendors")
	idle := testutil.SeedUserWithRole(t, q, vendor.ID, "idle@acme.test", "pw", "linguist")
	active := testutil.SeedUserWithRole(t, q, vendor.ID, "active@acme.test", "pw", "linguist")
	age(t, pool, vendor.ID, idle.ID, 95, 8)

	project := testutil.SeedProject(t, q, client.ID, "Handbook", "en", []string{"de", "fr", "it"})
	task := func(lang string, holder int64, handedIn bool) (int64, int64) {
		file := testutil.SeedFile(t, q, project.ID, lang+".txt", db.FileFormatTxt)
		job := testutil.SeedJob(t, q, file.ID, lang)
		id := testutil.SeedWorkflow(t, q, project.SettingsProfileID, job.ID,
			testutil.WorkflowStepSpec{Name: "Translation " + lang, StepType: "human", Assignee: &holder, Status: "in_progress"})[0]
		if _, err := pool.Exec(ctx, `UPDATE job_step_assignments SET vendor_tenant_id = $1 WHERE id = $2`, vendor.ID, id); err != nil {
			t.Fatal(err)
		}
		if handedIn {
			if _, err := pool.Exec(ctx,
				`UPDATE job_step_assignments SET vendor_ready_at = now(), vendor_ready_by = $1 WHERE id = $2`, holder, id); err != nil {
				t.Fatal(err)
			}
		}
		tr := testutil.SeedTranslation(t, q, testutil.SeedSegment(t, q, file.ID, "Hello", 0).ID, lang, db.TranslationStatusNeedsReview)
		testutil.SeedHold(t, q, client.ID, job.ID, tr.ID, holder)
		return id, tr.ID
	}
	open, openSeg := task("de", idle.ID, false)
	handedIn, _ := task("fr", idle.ID, true)
	other, otherSeg := task("it", active.ID, false)

	sweeper := vendoridle.New(pool, q, &notification.ConsoleSender{}, "https://app.example.com")
	if err := sweeper.Sweep(ctx); err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if got := stateOf(t, pool, vendor.ID, idle.ID); !got.disabled {
		t.Fatalf("idle member not disabled: %+v", got)
	}

	holder := func(id int64) *int64 {
		var p *int64
		if err := pool.QueryRow(ctx, `SELECT assigned_to FROM job_step_assignments WHERE id = $1`, id).Scan(&p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := holder(open); p != nil {
		t.Errorf("open task of the disabled member: held by %d, want the vendor's queue", *p)
	}
	if p := holder(handedIn); p == nil || *p != idle.ID {
		t.Errorf("handed-in task: held by %v, want the member who handed it in", p)
	}
	if p := holder(other); p == nil || *p != active.ID {
		t.Errorf("active member's task: held by %v, want untouched", p)
	}
	held := func(translationID int64) bool {
		return testutil.CountRows(t, pool, "SELECT count(*) FROM translation_holds WHERE translation_id = $1", translationID) > 0
	}
	if held(openSeg) {
		t.Error("the disabled member still holds a segment in the client's project")
	}
	if !held(otherSeg) {
		t.Error("the sweep released an active member's hold")
	}
	if got := testutil.CountRows(t, pool, `SELECT count(*) FROM memberships WHERE user_id = $1 AND disabled_reason = 'inactive'`, idle.ID); got != 1 {
		t.Errorf("disabled_reason: %d rows 'inactive', want 1", got)
	}
}

// A vendor org its client turned off is left alone like a suspended one: a
// warning sent before is withdrawn, nobody idle is warned or disabled
// meanwhile, and no email goes out.
func TestIntegrationSweep_SkipsDisabledVendor(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	client := testutil.SeedTenant(t, q, "Client Corp")
	vendor := testutil.SeedVendorTenant(t, q, client.ID, "Acme Vendors")
	warned := testutil.SeedUserWithRole(t, q, vendor.ID, "warned@acme.test", "pw", "linguist")
	idle := testutil.SeedUserWithRole(t, q, vendor.ID, "idle@acme.test", "pw", "linguist")
	age(t, pool, vendor.ID, warned.ID, 95, 8)
	age(t, pool, vendor.ID, idle.ID, 85, -1)
	if _, err := pool.Exec(ctx, `UPDATE tenants SET vendor_disabled_at = now() WHERE id = $1`, vendor.ID); err != nil {
		t.Fatal(err)
	}
	outbox := notification.NewOutbox(10)
	sweeper := vendoridle.New(pool, q, &notification.RecordingSender{Next: &notification.ConsoleSender{}, Outbox: outbox}, "https://app.example.com")
	if err := sweeper.Sweep(ctx); err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	for _, u := range []db.User{warned, idle} {
		if got := stateOf(t, pool, vendor.ID, u.ID); got != (state{}) {
			t.Errorf("%s: %+v, want no warning, claim or disable", u.Email, got)
		}
		if n := len(outbox.For(u.Email)); n != 0 {
			t.Errorf("%s got %d emails", u.Email, n)
		}
	}
}
