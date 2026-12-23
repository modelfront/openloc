package notification_test

import (
	"strings"
	"testing"

	"openloc/internal/auth"
	notif "openloc/internal/notification"
	"openloc/internal/portalhost"
	"openloc/internal/testutil"
)

// A notification email links to the host its reader uses: a customer's to the
// Portal's own, the team's to the app's, and the app's for all with one host.
func TestIntegrationSend_LinksFollowTheRole(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	const app, portal = "https://app.example.com", "https://portal.example.com"
	org := testutil.SeedTenant(t, q, "Acme")
	customer := testutil.SeedUserWithRole(t, q, org.ID, "c@acme.test", "pw", "requester")
	linguist := testutil.SeedUserWithRole(t, q, org.ID, "l@acme.test", "pw", auth.RoleLinguist)

	for _, c := range []struct {
		name       string
		baseURL    string
		portalHost string
		userID     int64
		want, not  string
	}{
		{"customer", app, "portal.example.com", customer.ID, portal, app},
		{"customer, BASE_URL with a slash", app + "/", "portal.example.com", customer.ID, portal, app},
		{"linguist", app, "portal.example.com", linguist.ID, app, portal},
		{"customer, one host", app, "", customer.ID, app, portal},
	} {
		t.Run(c.name, func(t *testing.T) {
			spy := &spySender{}
			svc := notif.NewServiceWithBroker(q, spy, notif.NewInProcessBroker(), portalhost.New(c.baseURL, c.portalHost))
			if err := svc.Send(t.Context(), notif.Event{Type: notif.EventIssueUpdated, TenantID: org.ID, RecipientID: c.userID, Link: app + "/issues/7"}); err != nil {
				t.Fatal(err)
			}
			calls := spy.Calls()
			if len(calls) != 1 {
				t.Fatalf("%d emails, want 1", len(calls))
			}
			body := calls[0].HTMLBody
			if !strings.Contains(body, c.want+"/issues/7\"") || strings.Contains(body, c.not) {
				t.Errorf("want links on %s only:\n%s", c.want, body)
			}
		})
	}
}
