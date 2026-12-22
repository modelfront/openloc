package auth_test

import (
	"context"
	"net/http"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// TestMe_SignupBlocked: /me tells a person with no org, before they fill in
// the create-organization form, that their email domain already has an org,
// and whether that org waits for approval or is turned off.
func TestMe_SignupBlocked(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r := newSignupRouter(pool, nil, &fakeSender{})
	ctx := context.Background()

	orgs := map[string]db.Tenant{}
	for _, status := range []string{"approved", "pending", "rejected", "suspended"} {
		domain := status + ".test"
		org := testutil.SeedTenant(t, q, status)
		if err := q.SetTenantDomain(ctx, db.SetTenantDomainParams{ID: org.ID, Domain: &domain}); err != nil {
			t.Fatalf("set domain: %v", err)
		}
		if _, err := q.SetTenantStatus(ctx, db.SetTenantStatusParams{ID: org.ID, Status: status}); err != nil {
			t.Fatalf("set status: %v", err)
		}
		orgs[status] = org
	}

	for _, c := range []struct {
		email string
		want  any
	}{
		{"new@approved.test", "domain_taken"},
		{"new@pending.test", "domain_pending"},
		{"new@rejected.test", "domain_inactive"},
		{"new@suspended.test", "domain_inactive"},
		{"new@no-org.test", nil},
		{"new@gmail.com", nil},
	} {
		t.Run(c.email, func(t *testing.T) {
			user := testutil.SeedIdentity(t, q, c.email)
			code, body := do(t, r, "GET", "/api/auth/me", testutil.IdentityJWT(user.ID), nil)
			if code != http.StatusOK {
				t.Fatalf("expected 200, got %d (%v)", code, body)
			}
			me, _ := body["data"].(map[string]any)
			if got := me["signup_blocked"]; got != c.want {
				t.Errorf("signup_blocked = %v, want %v", got, c.want)
			}
		})
	}

	t.Run("a person working in the org", func(t *testing.T) {
		member := testutil.SeedIdentity(t, q, "member@approved.test")
		testutil.SeedMembership(t, q, member.ID, orgs["approved"].ID, "admin")
		code, body := do(t, r, "GET", "/api/auth/me", testutil.TestJWTWithRole(member.ID, orgs["approved"].ID, "admin"), nil)
		if code != http.StatusOK {
			t.Fatalf("expected 200, got %d (%v)", code, body)
		}
		me, _ := body["data"].(map[string]any)
		if me["tenant_id"] == nil {
			t.Fatalf("the member is not in the org: %v", me)
		}
		if got, ok := me["signup_blocked"]; ok {
			t.Errorf("signup_blocked = %v for a person already in an org", got)
		}
	})
}

// TestSignupDomainCheckFails: when the check itself fails, /me still answers,
// without the flag, and no second org is created for the domain.
func TestSignupDomainCheckFails(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	r := newSignupRouter(testutil.FailingPool(t, "GetTenantByDomain"), nil, &fakeSender{})

	taken := testutil.SeedTenant(t, q, "Taken")
	domain := "taken.test"
	if err := q.SetTenantDomain(ctx, db.SetTenantDomainParams{ID: taken.ID, Domain: &domain}); err != nil {
		t.Fatalf("set domain: %v", err)
	}
	user := testutil.SeedIdentity(t, q, "new@taken.test")
	token := testutil.IdentityJWT(user.ID)

	code, body := do(t, r, "GET", "/api/auth/me", token, nil)
	if code != http.StatusOK {
		t.Fatalf("/me: expected 200, got %d (%v)", code, body)
	}
	me, _ := body["data"].(map[string]any)
	if got, ok := me["signup_blocked"]; ok {
		t.Errorf("signup_blocked = %v after a failed check", got)
	}

	if code, body := do(t, r, "POST", "/api/auth/orgs", token, map[string]any{"accept_store_terms": true}); code != http.StatusInternalServerError {
		t.Fatalf("create org: expected 500, got %d (%v)", code, body)
	}
	var orgsOfDomain, memberships int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM tenants WHERE domain = $1`, domain).Scan(&orgsOfDomain); err != nil {
		t.Fatalf("count orgs: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM memberships WHERE user_id = $1`, user.ID).Scan(&memberships); err != nil {
		t.Fatalf("count memberships: %v", err)
	}
	if orgsOfDomain != 1 || memberships != 0 {
		t.Errorf("after a failed check: %d orgs for the domain and %d memberships, want 1 and 0", orgsOfDomain, memberships)
	}
}
