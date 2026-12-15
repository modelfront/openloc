package notification_test

import (
	"context"
	"testing"

	db "openloc/internal/database/sqlcgen"
	notif "openloc/internal/notification"
	"openloc/internal/testutil"
)

// A member whose access the org turned off gets no notice from that org, in
// the bell or by email: the notice names its projects and files, which they
// may no longer open. An enabled member gets it, and so does a recipient with
// no membership there (someone the event reaches from outside the org).
func TestIntegrationSendSkipsDisabledMember(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	tenant := testutil.SeedTenant(t, q, "NoticeCorp")
	enabled := testutil.SeedUser(t, q, tenant.ID, "enabled@noticecorp.test", "pw")
	disabled := testutil.SeedUser(t, q, tenant.ID, "disabled@noticecorp.test", "pw")
	other := testutil.SeedTenant(t, q, "Elsewhere")
	outsider := testutil.SeedUser(t, q, other.ID, "outsider@elsewhere.test", "pw")
	if _, err := pool.Exec(ctx, `UPDATE memberships SET disabled_at = now(), disabled_reason = 'offboarded'
		WHERE tenant_id = $1 AND user_id = $2`, tenant.ID, disabled.ID); err != nil {
		t.Fatal(err)
	}
	project := testutil.SeedProject(t, q, tenant.ID, "Notice Project", "en", []string{"de"})
	file := testutil.SeedFile(t, q, project.ID, "brief.docx", db.FileFormatTxt)
	job := testutil.SeedJob(t, q, file.ID, "de")

	sender := &spySender{}
	svc := notif.NewService(q, sender)
	for _, u := range []db.User{enabled, disabled, outsider} {
		if err := svc.Send(ctx, notif.Event{
			Type: notif.EventAssignment, TenantID: tenant.ID, RecipientID: u.ID,
			ActorName: "Alice", JobID: job.ID, ProjectID: project.ID, ProjectName: project.Name,
			FileName: file.Name, TargetLang: "de", StepName: "Review",
		}); err != nil {
			t.Fatalf("Send to %s: %v", u.Email, err)
		}
	}

	for _, c := range []struct {
		user db.User
		want int
	}{{enabled, 1}, {disabled, 0}, {outsider, 1}} {
		if got := len(listFor(t, q, tenant.ID, c.user.ID)); got != c.want {
			t.Errorf("%s: %d bell notices, want %d", c.user.Email, got, c.want)
		}
	}
	emailed := map[string]bool{}
	for _, call := range sender.Calls() {
		emailed[call.To] = true
	}
	if !emailed[enabled.Email] || !emailed[outsider.Email] {
		t.Errorf("emails went to %v, want the enabled member and the outsider", emailed)
	}
	if emailed[disabled.Email] {
		t.Error("the disabled member got an email")
	}
}
