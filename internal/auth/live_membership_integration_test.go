package auth_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"openloc/internal/auth"
	"openloc/internal/hold"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// liveFixture is an org with an owner and an admin, where the admin is also a
// member of a second org.
type liveFixture struct {
	router               http.Handler
	org, other           int64
	ownerID, adminID     int64
	adminToken, ownerTok string
}

func newLiveFixture(t *testing.T) *liveFixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	org := testutil.SeedTenant(t, q, "LiveOrg")
	other := testutil.SeedTenant(t, q, "LiveOther")
	owner := testutil.SeedUserWithRole(t, q, org.ID, "owner@live.test", "pw", "owner")
	admin := testutil.SeedUserWithRole(t, q, org.ID, "admin@live.test", "pw", "admin")
	testutil.SeedMembership(t, q, admin.ID, other.ID, "admin")
	return &liveFixture{
		router:     apptest.NewTestRouterWithHoldFeed(pool, hold.NewFeed(), nil),
		org:        org.ID,
		other:      other.ID,
		ownerID:    owner.ID,
		adminID:    admin.ID,
		adminToken: testutil.TestJWTWithRole(admin.ID, org.ID, "admin"),
		ownerTok:   testutil.TestJWTWithRole(owner.ID, org.ID, "owner"),
	}
}

func liveErrCode(rec *httptest.ResponseRecorder) string {
	var env struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &env)
	return env.Error.Code
}

// A removed member's session ends at once: the old token is refused on an API
// route and on the live streams, while their other org still works.
func TestIntegrationLiveMembership_RemovedMemberIsSignedOut(t *testing.T) {
	f := newLiveFixture(t)
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/projects", nil, f.adminToken), http.StatusOK)

	rec := testutil.DoRequestWithRawToken(t, f.router, "DELETE", fmt.Sprintf("/api/members/%d", f.adminID), nil, f.ownerTok)
	testutil.AssertStatus(t, rec, http.StatusNoContent)

	for _, path := range []string{"/api/projects", "/api/jobs/1/holds/stream"} {
		rec := testutil.DoRequestWithRawToken(t, f.router, "GET", path, nil, f.adminToken)
		testutil.AssertStatus(t, rec, http.StatusUnauthorized)
		if code := liveErrCode(rec); code != "membership_ended" {
			t.Errorf("%s: code = %q, want membership_ended", path, code)
		}
	}

	otherTok := testutil.TestJWTWithRole(f.adminID, f.other, "admin")
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/projects", nil, otherTok), http.StatusOK)
}

// A demoted admin's old token carries the admin role, but the live role is
// what the role gates see.
func TestIntegrationLiveMembership_DemotionAppliesAtOnce(t *testing.T) {
	f := newLiveFixture(t)
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/members/page", nil, f.adminToken), http.StatusOK)

	rec := testutil.DoRequestWithRawToken(t, f.router, "PUT", fmt.Sprintf("/api/members/%d/role", f.adminID),
		map[string]string{"role": "project_manager"}, f.ownerTok)
	testutil.AssertStatus(t, rec, http.StatusOK)

	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/members/page", nil, f.adminToken), http.StatusForbidden)
	// Still a member: routes for every member keep working.
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/projects", nil, f.adminToken), http.StatusOK)
	// The admin role in the second org is untouched.
	otherTok := testutil.TestJWTWithRole(f.adminID, f.other, "admin")
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/members/page", nil, otherTok), http.StatusOK)
}

// A platform operator opening an org they are not a member of keeps the
// owner view their token names.
func TestIntegrationLiveMembership_ImpersonationNeedsNoMembership(t *testing.T) {
	f := newLiveFixture(t)
	// LiveOrg's owner holds no membership in LiveOther.
	imp, err := auth.GenerateImpersonationToken(auth.Session{}, f.ownerID, f.other, auth.RoleOwner, testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/members/page", nil, imp), http.StatusOK)
	// The same caller without the impersonation mark is refused.
	plain := testutil.TestJWTWithRole(f.ownerID, f.other, "owner")
	rec := testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/projects", nil, plain)
	testutil.AssertStatus(t, rec, http.StatusUnauthorized)
}

// tokenIssuedAt signs a tenant token as if it had been issued at `at`.
func tokenIssuedAt(t *testing.T, userID, tenantID int64, role string, at time.Time) string {
	t.Helper()
	c := auth.Claims{TenantID: tenantID, UserID: userID, Role: role, Scope: auth.ScopeTenant}
	c.RegisteredClaims = jwt.RegisteredClaims{IssuedAt: jwt.NewNumericDate(at), ExpiresAt: jwt.NewNumericDate(at.Add(24 * time.Hour))}
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString([]byte(testutil.TestJWTSecret))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A password reset ends every session that existed before it; the session the
// reset itself opens works.
func TestIntegrationPasswordReset_EndsOtherSessions(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	sender := &fakeSender{}
	router := newSignupRouter(pool, nil, sender)
	tenant := testutil.SeedTenant(t, q, "ResetSessions")
	user := testutil.SeedUser(t, q, tenant.ID, "sessions@test.com", "old-password-1")
	old := tokenIssuedAt(t, user.ID, tenant.ID, "owner", time.Now().Add(-time.Minute))
	if status, _ := do(t, router, "GET", "/api/auth/me", old, nil); status != http.StatusOK {
		t.Fatalf("old session before reset: %d", status)
	}

	if status, _ := do(t, router, "POST", "/api/auth/forgot-password", "", map[string]string{"email": "sessions@test.com"}); status != http.StatusOK {
		t.Fatalf("forgot: %d", status)
	}
	sender.mu.Lock()
	raw := resetLinkRe.FindStringSubmatch(sender.sent[0].Body)[1]
	sender.mu.Unlock()
	status, body := do(t, router, "POST", "/api/auth/reset-password", "", map[string]string{"token": raw, "password": "New-password-9"})
	if status != http.StatusOK {
		t.Fatalf("reset: %d %v", status, body)
	}
	fresh, _ := body["token"].(string)

	for _, path := range []string{"/api/auth/me", "/api/projects"} {
		if status, _ := do(t, router, "GET", path, old, nil); status != http.StatusUnauthorized {
			t.Errorf("old session on %s after reset: %d, want 401", path, status)
		}
		if status, _ := do(t, router, "GET", path, fresh, nil); status != http.StatusOK {
			t.Errorf("new session on %s after reset: %d, want 200", path, status)
		}
	}
}

// A platform operator enters an org they are not a member of only through
// "log in as org" (an impersonation token), customer and vendor orgs alike,
// and reads the support tracker with no membership. An ordinary user can do
// neither, and a plain session for an org they are not in is refused.
func TestIntegrationLiveMembership_OperatorsAndNonMembers(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	home := testutil.SeedTenant(t, q, "OperatorHome")
	operator := testutil.SeedUserWithRole(t, q, home.ID, "operator@live.test", "pw", "owner")
	user := testutil.SeedUserWithRole(t, q, home.ID, "user@live.test", "pw", "owner")
	customer := testutil.SeedTenant(t, q, "CustomerOrg")
	testutil.SeedUserWithRole(t, q, customer.ID, "boss@customer.test", "pw", "owner")
	vendor := testutil.SeedVendorTenant(t, q, customer.ID, "VendorOrg")
	router := newSignupRouter(pool, []string{"operator@live.test"}, nil)

	for _, org := range []int64{customer.ID, vendor.ID} {
		opTok := testutil.TestJWTWithRole(operator.ID, home.ID, "owner")
		status, body := do(t, router, "POST", fmt.Sprintf("/api/platform/orgs/%d/login", org), opTok, nil)
		if status != http.StatusOK {
			t.Fatalf("operator login as org %d: %d %v", org, status, body)
		}
		imp, _ := body["token"].(string)
		if status, body := do(t, router, "GET", "/api/projects", imp, nil); status != http.StatusOK {
			t.Errorf("operator in org %d: %d %v", org, status, body)
		}

		userTok := testutil.TestJWTWithRole(user.ID, home.ID, "owner")
		if status, _ := do(t, router, "POST", fmt.Sprintf("/api/platform/orgs/%d/login", org), userTok, nil); status != http.StatusForbidden {
			t.Errorf("ordinary user login as org %d: %d, want 403", org, status)
		}
		plain := testutil.TestJWTWithRole(user.ID, org, "owner")
		if status, body := do(t, router, "GET", "/api/projects", plain, nil); status != http.StatusUnauthorized || errCode(body) != "membership_ended" {
			t.Errorf("ordinary user's plain session in org %d: %d %v, want 401 membership_ended", org, status, body)
		}
	}
	if status, _ := do(t, router, "GET", "/api/platform/orgs", testutil.TestJWTWithRole(operator.ID, home.ID, "owner"), nil); status != http.StatusOK {
		t.Errorf("operator's platform list: %d", status)
	}
}

// /api/auth/me reports the live role: a demoted member's old token shows the
// new role, and a removed member's old token lands on the org picker
// (needs_org_selection), as for an org that is gone, with no role.
func TestIntegrationLiveMembership_MeShowsTheLiveRole(t *testing.T) {
	f := newLiveFixture(t)
	me := func() map[string]any {
		t.Helper()
		rec := testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/auth/me", nil, f.adminToken)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var env struct{ Data map[string]any }
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		return env.Data
	}
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "PUT", fmt.Sprintf("/api/members/%d/role", f.adminID),
		map[string]string{"role": "project_manager"}, f.ownerTok), http.StatusOK)
	if got := me(); got["role"] != "project_manager" {
		t.Errorf("demoted member's /me role = %v, want project_manager", got["role"])
	}

	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "DELETE", fmt.Sprintf("/api/members/%d", f.adminID), nil, f.ownerTok), http.StatusNoContent)
	got := me()
	if got["needs_org_selection"] != true || got["role"] != nil || got["tenant_id"] != nil {
		t.Errorf("removed member's /me = %v, want the org picker with no org or role", got)
	}
}
