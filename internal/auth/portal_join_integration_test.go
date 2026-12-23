package auth_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

const portalJoinPath = "/api/auth/portal/join"

// portalOrg is an approved org on domain; open lets its domain into the portal.
func portalOrg(t *testing.T, pool *pgxpool.Pool, q db.Querier, domain string, open bool) db.Tenant {
	t.Helper()
	org := testutil.SeedTenant(t, q, domain)
	if _, err := pool.Exec(testutil.Ctx(), "UPDATE tenants SET domain = $1, open_registration = $2 WHERE id = $3", domain, open, org.ID); err != nil {
		t.Fatalf("set domain: %v", err)
	}
	return org
}

func joinPortal(t *testing.T, r http.Handler, userID int64) *httptest.ResponseRecorder {
	t.Helper()
	return testutil.DoRequestWithRawToken(t, r, http.MethodPost, portalJoinPath, nil, testutil.IdentityJWT(userID))
}

// entered is the org and role the answer's session opens.
func entered(t *testing.T, rec *httptest.ResponseRecorder) (tenantID int64, role string) {
	t.Helper()
	testutil.AssertStatus(t, rec, http.StatusOK)
	var body struct {
		Token string `json:"token"`
	}
	testutil.DecodeJSON(t, rec, &body)
	claims, err := auth.ValidateToken(body.Token, testutil.TestJWTSecret)
	if err != nil {
		t.Fatalf("no session in %s: %v", rec.Body.String(), err)
	}
	return claims.TenantID, auth.NormalizeRole(claims.Role)
}

func membershipCount(t *testing.T, pool *pgxpool.Pool, userID int64) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(testutil.Ctx(), "SELECT count(*) FROM memberships WHERE user_id = $1", userID).Scan(&n); err != nil {
		t.Fatalf("count memberships: %v", err)
	}
	return n
}

// TestIntegrationPortalJoin_OpenDomain: a new person on the domain of an org
// whose portal is on becomes its customer, stored as "requester" and marked as
// joined through the domain, with the org's portal rights.
func TestIntegrationPortalJoin_OpenDomain(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r := apptest.NewTestRouter(pool)
	org := portalOrg(t, pool, q, "joiners.test", true)
	// A stored role for domain sign-ups is ignored: everyone joins as a customer.
	if _, err := pool.Exec(testutil.Ctx(), "UPDATE tenants SET domain_join_role = 'project_manager' WHERE id = $1", org.ID); err != nil {
		t.Fatal(err)
	}
	user := testutil.SeedIdentity(t, q, "newbie@joiners.test")

	for range 2 { // joining again only enters
		if id, role := entered(t, joinPortal(t, r, user.ID)); id != org.ID || role != auth.RoleCustomer {
			t.Fatalf("entered org %d as %q, want %d as a customer", id, role, org.ID)
		}
	}
	m, err := q.GetMembership(testutil.Ctx(), db.GetMembershipParams{UserID: user.ID, TenantID: org.ID})
	if err != nil {
		t.Fatalf("no membership: %v", err)
	}
	if m.Role != "requester" || m.JoinedVia == nil || *m.JoinedVia != "domain" || m.PortalHuman != nil {
		t.Errorf("membership = role %q, via %v, portal_human %v; want requester, domain, nil", m.Role, m.JoinedVia, m.PortalHuman)
	}
}

// TestIntegrationSignIn_NeverJoinsByDomain: signing in to the app and listing
// the orgs make nobody a customer, even while the domain's portal is on.
func TestIntegrationSignIn_NeverJoinsByDomain(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r := apptest.NewTestRouter(pool)
	portalOrg(t, pool, q, "joiners.test", true)
	user := testutil.SeedIdentity(t, q, "newbie@joiners.test")
	hash, err := auth.HashPassword("Brand-new-pw-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(testutil.Ctx(), "UPDATE users SET password_hash = $1 WHERE id = $2", hash, user.ID); err != nil {
		t.Fatal(err)
	}

	rec := testutil.DoRequestWithRawToken(t, r, http.MethodPost, "/api/auth/login", map[string]string{"email": user.Email, "password": "Brand-new-pw-1"}, "")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"needs_org_selection":true`) {
		t.Errorf("sign-in = %s, want no org to enter", rec.Body.String())
	}
	rec = testutil.DoRequestWithRawToken(t, r, http.MethodGet, "/api/auth/orgs", nil, testutil.IdentityJWT(user.ID))
	testutil.AssertStatus(t, rec, http.StatusOK)
	if n := membershipCount(t, pool, user.ID); n != 0 {
		t.Errorf("%d memberships after a sign-in and an org list, want 0", n)
	}
}

// TestIntegrationPortalJoin_Refused: each way in that is closed has its own
// code, and none leaves a membership behind.
func TestIntegrationPortalJoin_Refused(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r := apptest.NewTestRouter(pool)
	portalOrg(t, pool, q, "closed.test", false)
	for _, status := range []string{"pending", "suspended"} {
		org := portalOrg(t, pool, q, status+".test", true)
		if _, err := q.SetTenantStatus(testutil.Ctx(), db.SetTenantStatusParams{ID: org.ID, Status: status}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ email, code string }{
		{"new@closed.test", "portal_off"},
		{"new@pending.test", "org_inactive"},
		{"new@suspended.test", "org_inactive"},
		{"new@gmail.com", "free_email_domain"},
		{"new@nobody.test", "no_org"},
	} {
		t.Run(c.email, func(t *testing.T) {
			user := testutil.SeedIdentity(t, q, c.email)
			rec := joinPortal(t, r, user.ID)
			testutil.AssertStatus(t, rec, http.StatusConflict)
			if !strings.Contains(rec.Body.String(), `"`+c.code+`"`) {
				t.Errorf("answer %s lacks code %s", rec.Body.String(), c.code)
			}
			if n := membershipCount(t, pool, user.ID); n != 0 {
				t.Errorf("%d memberships after a refusal, want 0", n)
			}
		})
	}
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, r, http.MethodPost, portalJoinPath, nil, ""), http.StatusUnauthorized)
}

// TestIntegrationPortalJoin_ExistingPeople: people who already have an org
// enter it whether the portal is on or off, with the role they have.
func TestIntegrationPortalJoin_ExistingPeople(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r := apptest.NewTestRouter(pool)
	closed := portalOrg(t, pool, q, "closed.test", false)
	other := testutil.SeedTenant(t, q, "Other")
	third := testutil.SeedTenant(t, q, "Third")
	owner := testutil.SeedUser(t, q, closed.ID, "owner@closed.test", "pass")

	member := func(email, role string, orgs ...db.Tenant) db.User {
		u := testutil.SeedIdentity(t, q, email)
		for _, org := range orgs {
			testutil.SeedMembership(t, q, u.ID, org.ID, role)
		}
		return u
	}
	lastIn := func(u db.User, org db.Tenant) db.User {
		if err := q.SetLastTenant(testutil.Ctx(), db.SetLastTenantParams{ID: u.ID, LastTenantID: &org.ID}); err != nil {
			t.Fatal(err)
		}
		return u
	}
	for _, c := range []struct {
		name string
		user db.User
		org  int64
		role string
	}{
		{"a team member", member("pm@closed.test", auth.RoleProjectManager, closed), closed.ID, auth.RoleProjectManager},
		{"a customer from before", member("old@closed.test", "requester", closed), closed.ID, auth.RoleCustomer},
		{"their domain's org, with several and none used yet", member("both@closed.test", "requester", other, closed), closed.ID, auth.RoleCustomer},
		{"the org they used last", lastIn(member("back@closed.test", "requester", other, closed), other), other.ID, auth.RoleCustomer},
		{"a customer with a personal address", member("ana@gmail.com", "requester", other), other.ID, auth.RoleCustomer},
	} {
		t.Run(c.name, func(t *testing.T) {
			before := membershipCount(t, pool, c.user.ID)
			if id, role := entered(t, joinPortal(t, r, c.user.ID)); id != c.org || role != c.role {
				t.Errorf("entered org %d as %q, want %d as %q", id, role, c.org, c.role)
			}
			if n := membershipCount(t, pool, c.user.ID); n != before {
				t.Errorf("memberships went from %d to %d", before, n)
			}
		})
	}

	// The app tells them their access is disabled; joining does not undo it.
	t.Run("a disabled customer of an open portal", func(t *testing.T) {
		open := portalOrg(t, pool, q, "open.test", true)
		u := member("off@open.test", "requester", open)
		if _, err := pool.Exec(testutil.Ctx(), "UPDATE memberships SET disabled_at = now() WHERE user_id = $1", u.ID); err != nil {
			t.Fatal(err)
		}
		if id, _ := entered(t, joinPortal(t, r, u.ID)); id != open.ID {
			t.Errorf("entered org %d, want %d", id, open.ID)
		}
		m, err := q.GetMembership(testutil.Ctx(), db.GetMembershipParams{UserID: u.ID, TenantID: open.ID})
		if err != nil {
			t.Fatal(err)
		}
		if !m.DisabledAt.Valid {
			t.Error("joining enabled a membership the organization disabled")
		}
	})

	t.Run("a customer elsewhere joins their domain's open portal", func(t *testing.T) {
		open := portalOrg(t, pool, q, "wide.test", true)
		u := lastIn(member("ana@wide.test", "requester", other), other)
		if id, role := entered(t, joinPortal(t, r, u.ID)); id != open.ID || role != auth.RoleCustomer {
			t.Errorf("entered org %d as %q, want %d as a customer", id, role, open.ID)
		}
	})

	t.Run("several orgs elsewhere", func(t *testing.T) {
		rec := joinPortal(t, r, member("two@gmail.com", "requester", other, third).ID)
		testutil.AssertStatus(t, rec, http.StatusOK)
		if !strings.Contains(rec.Body.String(), `"needs_org_selection":true`) {
			t.Errorf("answer = %s, want the org picker", rec.Body.String())
		}
	})

	// The admins answer a request for access with an invite: it lets the
	// person in though the portal is off.
	t.Run("an invited person", func(t *testing.T) {
		if _, err := q.CreateInvite(testutil.Ctx(), db.CreateInviteParams{
			Kind: "member", TenantID: closed.ID, Email: "asked@closed.test", Role: auth.StoredRole(auth.RoleCustomer),
			InvitedBy: owner.ID, Token: "tok-asked", ExpiresAt: futureTimestamp(),
		}); err != nil {
			t.Fatal(err)
		}
		if id, role := entered(t, joinPortal(t, r, member("asked@closed.test", "").ID)); id != closed.ID || role != auth.RoleCustomer {
			t.Errorf("entered org %d as %q, want %d as a customer", id, role, closed.ID)
		}
	})
}

// TestIntegrationPortalSignIn_FailedOAuth: a Google sign-in that fails goes
// back to the portal's sign-in page when it started there.
func TestIntegrationPortalSignIn_FailedOAuth(t *testing.T) {
	o, cleanup := newOAuthEnv(t)
	defer cleanup()
	for next, want := range map[string]string{
		"/portal/sign-in":                "/portal/sign-in?error=invalid_state",
		"/portal/sign-in?next=%2Fissues": "/portal/sign-in?error=invalid_state&next=%2Fissues",
		"/portal/sign-in-elsewhere":      "/login?error=invalid_state&next=%2Fportal%2Fsign-in-elsewhere",
	} {
		start := o.startSignIn(url.Values{"next": {next}})
		req := httptest.NewRequest(http.MethodGet, appBase+"/api/auth/google/callback?code=c&state=not-the-cookie", nil)
		for _, c := range start.Result().Cookies() {
			req.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
		}
		rec := httptest.NewRecorder()
		o.h.OAuthCallbackForTest(o.cfg, o.relay, "nobody@next.test")(rec, req)
		if got := rec.Header().Get("Location"); got != appBase+want {
			t.Errorf("next %q: sent to %q, want %q", next, got, appBase+want)
		}
	}
}

// TestIntegrationOrgSettings_PortalRights: the org's settings carry what the
// customers who joined through the domain may use in the portal.
func TestIntegrationOrgSettings_PortalRights(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	org := portalOrg(t, pool, q, "joiners.test", false)
	owner := testutil.SeedUser(t, q, org.ID, "owner@joiners.test", "pass")
	rec := testutil.DoRequestWithRole(t, apptest.NewTestRouter(pool), "PUT", "/api/org/settings",
		map[string]any{"open_registration": true, "domain_portal_human": true}, owner.ID, org.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if body := rec.Body.String(); !strings.Contains(body, `"domain_portal_human":true`) || strings.Contains(body, "domain_join_role") {
		t.Errorf("settings answer = %s, want domain_portal_human true and no domain_join_role", body)
	}
}
