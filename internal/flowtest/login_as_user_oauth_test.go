package flowtest

import (
	"testing"
	"time"

	"openloc/internal/auth"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// An operator logged in as a member cannot connect an app in the member's
// name: a grant would outlive the session.
func TestIntegrationLoginAsUserCannotAuthorizeOAuthApps(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	router := apptest.NewTestRouter(pool)
	org := testutil.SeedTenant(t, q, "Member Org")
	member := testutil.SeedUserWithRole(t, q, org.ID, "member@example.com", "pass", "owner")
	operator := testutil.SeedIdentity(t, q, "ops@example.com")
	token, err := auth.GenerateUserImpersonationToken(auth.Session{}, operator.ID, member.ID, org.ID, "owner", testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	assertOAuthConsentRefused(t, router, pool, token, org.ID, "logged in as another user")
}
