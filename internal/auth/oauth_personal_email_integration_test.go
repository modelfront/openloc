package auth_test

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// A Google or Microsoft sign-in from a personal address creates an account
// only for an invited person; an existing account and a work address sign in
// as before.
func TestIntegrationOAuthSignIn_PersonalEmailNeedsAnInvite(t *testing.T) {
	o, cleanup := newOAuthEnv(t)
	defer cleanup()
	ctx := context.Background()
	org := testutil.SeedTenant(t, o.q, "Personal Org")
	owner := testutil.SeedUserWithRole(t, o.q, org.ID, "owner@personal-org.test", "pw", auth.RoleOwner)

	landing := o.finishSignIn(o.startSignIn(url.Values{}), "stranger@gmail.com")
	if !strings.Contains(landing, "error=personal_email") {
		t.Errorf("uninvited personal address landed on %q, want the personal_email error", landing)
	}
	if _, err := o.q.GetUserByEmail(ctx, "stranger@gmail.com"); err == nil {
		t.Error("an account was created for an uninvited personal address")
	}

	if _, err := o.q.CreateInvite(ctx, db.CreateInviteParams{
		Kind: "member", TenantID: org.ID, Email: "linguist@gmail.com", Role: auth.RoleLinguist,
		InvitedBy: owner.ID, Token: "tok-personal", ExpiresAt: futureTimestamp(),
	}); err != nil {
		t.Fatal(err)
	}
	if landing := o.finishSignIn(o.startSignIn(url.Values{}), "linguist@gmail.com"); strings.Contains(landing, "error=") {
		t.Errorf("invited personal address landed on %q", landing)
	}
	invited, err := o.q.GetUserByEmail(ctx, "linguist@gmail.com")
	if err != nil {
		t.Fatalf("no account for the invited personal address: %v", err)
	}
	if _, err := o.q.GetMembership(ctx, db.GetMembershipParams{UserID: invited.ID, TenantID: org.ID}); err != nil {
		t.Errorf("the invite gave no membership: %v", err)
	}

	testutil.SeedIdentity(t, o.q, "old@gmail.com")
	if landing := o.finishSignIn(o.startSignIn(url.Values{}), "old@gmail.com"); strings.Contains(landing, "error=") {
		t.Errorf("existing personal account landed on %q", landing)
	}

	if landing := o.finishSignIn(o.startSignIn(url.Values{}), "new@work-domain.test"); strings.Contains(landing, "error=") {
		t.Errorf("work address landed on %q", landing)
	}
	if _, err := o.q.GetUserByEmail(ctx, "new@work-domain.test"); err != nil {
		t.Errorf("no account for a work address: %v", err)
	}
}

// A platform operator named by a personal address gets an account with no
// invite: the operator console needs nothing more.
func TestIntegrationOAuthSignIn_PersonalEmailOperator(t *testing.T) {
	o, cleanup := newOAuthEnv(t)
	defer cleanup()
	o.h = auth.NewHandler(o.q, o.pool, testutil.TestJWTSecret, appBase, false, o.mail, []string{"ops@gmail.com"})

	if landing := o.finishSignIn(o.startSignIn(url.Values{}), "ops@gmail.com"); strings.Contains(landing, "error=") {
		t.Errorf("operator with a personal address landed on %q", landing)
	}
	if _, err := o.q.GetUserByEmail(context.Background(), "ops@gmail.com"); err != nil {
		t.Errorf("no account for the operator: %v", err)
	}
	if landing := o.finishSignIn(o.startSignIn(url.Values{}), "not-ops@gmail.com"); !strings.Contains(landing, "error=personal_email") {
		t.Errorf("a personal address that is not an operator landed on %q", landing)
	}
}
