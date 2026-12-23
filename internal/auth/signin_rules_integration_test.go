package auth_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// rulesFixture: an org with an owner, an admin, a manager and a customer, one
// vendor org of it with a member, and a second org where the admin is also
// an admin.
type rulesFixture struct {
	router                     http.Handler
	pool                       *pgxpool.Pool
	q                          db.Querier
	org, vendor, other         int64
	owner, admin, manager      int64
	customer, vendorMember     int64
	otherAdmin, otherVendorOrg int64
}

func newRulesFixture(t *testing.T) *rulesFixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	org := testutil.SeedTenant(t, q, "RulesOrg")
	other := testutil.SeedTenant(t, q, "RulesOther")
	vendor := testutil.SeedVendorTenant(t, q, org.ID, "Rules Vendor")
	otherVendor := testutil.SeedVendorTenant(t, q, other.ID, "Other Vendor")
	f := &rulesFixture{
		router:         apptest.NewTestRouterWithSSO(pool),
		pool:           pool,
		q:              q,
		org:            org.ID,
		vendor:         vendor.ID,
		other:          other.ID,
		owner:          testutil.SeedUserWithRole(t, q, org.ID, "owner@rules.test", "pw", "owner").ID,
		admin:          testutil.SeedUserWithRole(t, q, org.ID, "admin@rules.test", "pw", "admin").ID,
		manager:        testutil.SeedUserWithRole(t, q, org.ID, "pm@rules.test", "pw", "project_manager").ID,
		customer:       testutil.SeedUserWithRole(t, q, org.ID, "customer@rules.test", "pw", "requester").ID,
		vendorMember:   testutil.SeedUserWithRole(t, q, vendor.ID, "vendor@rules.test", "pw", "admin").ID,
		otherAdmin:     testutil.SeedUserWithRole(t, q, other.ID, "other@rules.test", "pw", "admin").ID,
		otherVendorOrg: otherVendor.ID,
	}
	testutil.SeedMembership(t, q, f.admin, other.ID, "admin")
	return f
}

func (f *rulesFixture) tok(user, tenant int64, role, method string) string {
	return testutil.TestJWTSignedIn(user, tenant, role, method)
}

// setRule saves a rule as the org's owner, signed in with method.
func (f *rulesFixture) setRule(t *testing.T, method string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	return testutil.DoRequestWithRawToken(t, f.router, "PUT", "/api/org/sign-in-rules", body, f.tok(f.owner, f.org, "owner", method))
}

// signInRequired reads /me's sign_in_required for a session ("" when none).
func signInRequired(t *testing.T, router http.Handler, token string) string {
	t.Helper()
	rec := testutil.DoRequestWithRawToken(t, router, "GET", "/api/auth/me", nil, token)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var env struct {
		Data struct {
			SignInRequired string `json:"sign_in_required"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode /me: %v", err)
	}
	return env.Data.SignInRequired
}

func TestIntegrationSignInRules_OwnerAdminOnly(t *testing.T) {
	f := newRulesFixture(t)
	body := map[string]any{"scope": "team", "requirement": "2fa"}
	pm := f.tok(f.manager, f.org, "project_manager", auth.SignInTwoStep)
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "PUT", "/api/org/sign-in-rules", body, pm), http.StatusForbidden)
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/org/sign-in-rules", nil, pm), http.StatusForbidden)

	admin := f.tok(f.admin, f.org, "admin", auth.SignInTwoStep)
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "PUT", "/api/org/sign-in-rules", body, admin), http.StatusOK)
	rec := testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/org/sign-in-rules", nil, admin)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var env struct {
		Data []struct{ Scope, Requirement string } `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || len(env.Data) != 1 || env.Data[0].Scope != "team" || env.Data[0].Requirement != "2fa" {
		t.Fatalf("rules = %s, want one team 2fa rule", rec.Body.String())
	}
}

// A team 2fa rule refuses the team's password sessions on every org route,
// and lets their two-step and SSO sessions through. Customers are not on the
// team.
func TestIntegrationSignInRules_TeamTwoStep(t *testing.T) {
	f := newRulesFixture(t)
	pmPassword := f.tok(f.manager, f.org, "project_manager", auth.SignInPassword)
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/projects", nil, pmPassword), http.StatusOK)

	testutil.AssertStatus(t, f.setRule(t, auth.SignInTwoStep, map[string]any{"scope": "team", "requirement": "2fa"}), http.StatusOK)

	rec := testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/projects", nil, pmPassword)
	testutil.AssertStatus(t, rec, http.StatusForbidden)
	if code := liveErrCode(rec); code != "sign_in_required" {
		t.Fatalf("code = %q, want sign_in_required", code)
	}
	if got := signInRequired(t, f.router, pmPassword); got != "2fa" {
		t.Errorf("/me sign_in_required = %q, want 2fa", got)
	}
	for _, method := range []string{auth.SignInTwoStep, auth.SignInGoogle, auth.SignInMicrosoft} {
		tok := f.tok(f.manager, f.org, "project_manager", method)
		testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/projects", nil, tok), http.StatusOK)
	}
	if got := signInRequired(t, f.router, f.tok(f.customer, f.org, "requester", auth.SignInPassword)); got != "" {
		t.Errorf("customer: sign_in_required = %q, want none", got)
	}
	// A token from before the method was recorded meets no rule.
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/projects", nil, testutil.TestJWTWithRole(f.manager, f.org, "project_manager")), http.StatusForbidden)
}

// The customers scope covers customers only.
func TestIntegrationSignInRules_Customers(t *testing.T) {
	f := newRulesFixture(t)
	testutil.AssertStatus(t, f.setRule(t, auth.SignInPassword, map[string]any{"scope": "customers", "requirement": "microsoft"}), http.StatusOK)
	if got := signInRequired(t, f.router, f.tok(f.customer, f.org, "requester", auth.SignInTwoStep)); got != "microsoft" {
		t.Errorf("customer: sign_in_required = %q, want microsoft", got)
	}
	if got := signInRequired(t, f.router, f.tok(f.customer, f.org, "requester", auth.SignInMicrosoft)); got != "" {
		t.Errorf("customer with Microsoft: sign_in_required = %q, want none", got)
	}
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/projects", nil, f.tok(f.manager, f.org, "project_manager", auth.SignInPassword)), http.StatusOK)
}

// An org rule for one provider covers everyone, vendor org members too, and
// a second provider for another scope is refused.
func TestIntegrationSignInRules_OrgProvider(t *testing.T) {
	f := newRulesFixture(t)
	testutil.AssertStatus(t, f.setRule(t, auth.SignInGoogle, map[string]any{"scope": "org", "requirement": "google"}), http.StatusOK)

	pm2fa := f.tok(f.manager, f.org, "project_manager", auth.SignInTwoStep)
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/projects", nil, pm2fa), http.StatusForbidden)
	if got := signInRequired(t, f.router, pm2fa); got != "google" {
		t.Errorf("manager: sign_in_required = %q, want google", got)
	}
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/projects", nil, f.tok(f.manager, f.org, "project_manager", auth.SignInGoogle)), http.StatusOK)
	if got := signInRequired(t, f.router, f.tok(f.vendorMember, f.vendor, "admin", auth.SignInMicrosoft)); got != "google" {
		t.Errorf("vendor member: sign_in_required = %q, want google", got)
	}

	rec := f.setRule(t, auth.SignInGoogle, map[string]any{"scope": "team", "requirement": "microsoft"})
	testutil.AssertStatus(t, rec, http.StatusConflict)
	if code := liveErrCode(rec); code != "provider_conflict" {
		t.Errorf("code = %q, want provider_conflict", code)
	}
	testutil.AssertStatus(t, f.setRule(t, auth.SignInGoogle, map[string]any{"scope": "team", "requirement": "2fa"}), http.StatusOK)
}

// A rule that would refuse the saver's own session is not saved, so an
// admin cannot lock the organization out of itself.
func TestIntegrationSignInRules_LockOutGuard(t *testing.T) {
	f := newRulesFixture(t)
	for _, c := range []struct {
		method string
		body   map[string]any
	}{
		{auth.SignInPassword, map[string]any{"scope": "team", "requirement": "2fa"}},
		{auth.SignInPassword, map[string]any{"scope": "org", "requirement": "2fa"}},
		{auth.SignInTwoStep, map[string]any{"scope": "org", "requirement": "google"}},
		{auth.SignInMicrosoft, map[string]any{"scope": "team", "requirement": "google"}},
	} {
		rec := f.setRule(t, c.method, c.body)
		testutil.AssertStatus(t, rec, http.StatusConflict)
		if code := liveErrCode(rec); code != "would_lock_you_out" {
			t.Errorf("%v as %s: code = %q, want would_lock_you_out", c.body, c.method, code)
		}
	}
	rules, err := f.q.ListSignInRules(context.Background(), f.org)
	if err != nil || len(rules) != 0 {
		t.Fatalf("rules after refused saves = %v (%v), want none", rules, err)
	}
	// A rule that does not cover the saver needs nothing of their session.
	testutil.AssertStatus(t, f.setRule(t, auth.SignInPassword, map[string]any{"scope": "customers", "requirement": "2fa"}), http.StatusOK)
}

// A vendor rule covers that vendor org's members; an org may set one only for
// its own vendor orgs, and a vendor org sets none.
func TestIntegrationSignInRules_Vendor(t *testing.T) {
	f := newRulesFixture(t)
	testutil.AssertStatus(t, f.setRule(t, auth.SignInPassword, map[string]any{"scope": "vendor", "vendor_tenant_id": f.vendor, "requirement": "2fa"}), http.StatusOK)
	if got := signInRequired(t, f.router, f.tok(f.vendorMember, f.vendor, "admin", auth.SignInPassword)); got != "2fa" {
		t.Errorf("vendor member: sign_in_required = %q, want 2fa", got)
	}
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/projects", nil, f.tok(f.manager, f.org, "project_manager", auth.SignInPassword)), http.StatusOK)

	// Another client's vendor org: not found.
	testutil.AssertStatus(t, f.setRule(t, auth.SignInPassword, map[string]any{"scope": "vendor", "vendor_tenant_id": f.otherVendorOrg, "requirement": "2fa"}), http.StatusNotFound)
	// The vendor org itself.
	rec := testutil.DoRequestWithRawToken(t, f.router, "PUT", "/api/org/sign-in-rules", map[string]any{"scope": "org", "requirement": "2fa"}, f.tok(f.vendorMember, f.vendor, "admin", auth.SignInTwoStep))
	testutil.AssertStatus(t, rec, http.StatusForbidden)
}

// One org's rules do not reach the same person's session in another org.
func TestIntegrationSignInRules_CrossTenant(t *testing.T) {
	f := newRulesFixture(t)
	testutil.AssertStatus(t, f.setRule(t, auth.SignInTwoStep, map[string]any{"scope": "org", "requirement": "2fa"}), http.StatusOK)
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/projects", nil, f.tok(f.admin, f.org, "admin", auth.SignInPassword)), http.StatusForbidden)
	otherTok := f.tok(f.admin, f.other, "admin", auth.SignInPassword)
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/projects", nil, otherTok), http.StatusOK)
	// The other org's admin sees none of this org's rules.
	rec := testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/org/sign-in-rules", nil, f.tok(f.otherAdmin, f.other, "admin", auth.SignInPassword))
	testutil.AssertStatus(t, rec, http.StatusOK)
	var env struct{ Data []any }
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || len(env.Data) != 0 {
		t.Errorf("other org's rules = %s, want none", rec.Body.String())
	}
}

// Removing a rule lets the sessions back in, and keeps the row (soft delete).
func TestIntegrationSignInRules_Remove(t *testing.T) {
	f := newRulesFixture(t)
	testutil.AssertStatus(t, f.setRule(t, auth.SignInTwoStep, map[string]any{"scope": "team", "requirement": "2fa"}), http.StatusOK)
	pm := f.tok(f.manager, f.org, "project_manager", auth.SignInPassword)
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/projects", nil, pm), http.StatusForbidden)
	testutil.AssertStatus(t, f.setRule(t, auth.SignInTwoStep, map[string]any{"scope": "team", "requirement": "none"}), http.StatusOK)
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/projects", nil, pm), http.StatusOK)
	var deleted int
	if err := f.pool.QueryRow(context.Background(), "SELECT count(*) FROM sign_in_rules WHERE tenant_id = $1 AND deleted_at IS NOT NULL", f.org).Scan(&deleted); err != nil || deleted != 1 {
		t.Errorf("soft-deleted rules = %d (%v), want 1", deleted, err)
	}
}

// A provider this server does not offer cannot be required.
func TestIntegrationSignInRules_ProviderMustBeOffered(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	org := testutil.SeedTenant(t, q, "NoSSO")
	owner := testutil.SeedUserWithRole(t, q, org.ID, "owner@nosso.test", "pw", "owner")
	router := apptest.NewTestRouter(pool)
	rec := testutil.DoRequestWithRawToken(t, router, "PUT", "/api/org/sign-in-rules", map[string]any{"scope": "customers", "requirement": "google"}, testutil.TestJWTSignedIn(owner.ID, org.ID, "owner", auth.SignInGoogle))
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
}

// Access keys made before the rule keep working; making a new one needs a
// session that meets it.
func TestIntegrationSignInRules_AccessKeys(t *testing.T) {
	f := newRulesFixture(t)
	key := testutil.SeedAPIToken(t, f.q, f.org, f.manager, "write", time.Hour)
	testutil.AssertStatus(t, f.setRule(t, auth.SignInTwoStep, map[string]any{"scope": "team", "requirement": "2fa"}), http.StatusOK)
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/projects", nil, key), http.StatusOK)

	body := map[string]any{"name": "ci"}
	rec := testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/api-tokens", body, f.tok(f.manager, f.org, "project_manager", auth.SignInPassword))
	testutil.AssertStatus(t, rec, http.StatusForbidden)
	if code := liveErrCode(rec); code != "sign_in_required" {
		t.Errorf("code = %q, want sign_in_required", code)
	}
}

// A rule for one vendor org leaves another vendor org of the same client
// alone, and a team or customers rule does not reach vendor members.
func TestIntegrationSignInRules_VendorGroupsApart(t *testing.T) {
	f := newRulesFixture(t)
	second := testutil.SeedVendorTenant(t, f.q, f.org, "Second Vendor")
	secondMember := testutil.SeedUserWithRole(t, f.q, second.ID, "second@rules.test", "pw", "admin")

	testutil.AssertStatus(t, f.setRule(t, auth.SignInPassword, map[string]any{"scope": "vendor", "vendor_tenant_id": f.vendor, "requirement": "2fa"}), http.StatusOK)
	if got := signInRequired(t, f.router, f.tok(secondMember.ID, second.ID, "admin", auth.SignInPassword)); got != "" {
		t.Errorf("second vendor's member: sign_in_required = %q, want none", got)
	}

	testutil.AssertStatus(t, f.setRule(t, auth.SignInMicrosoft, map[string]any{"scope": "team", "requirement": "microsoft"}), http.StatusOK)
	testutil.AssertStatus(t, f.setRule(t, auth.SignInMicrosoft, map[string]any{"scope": "customers", "requirement": "google"}), http.StatusOK)
	if got := signInRequired(t, f.router, f.tok(secondMember.ID, second.ID, "admin", auth.SignInPassword)); got != "" {
		t.Errorf("team and customers rules reached a vendor member: %q", got)
	}
}

// A platform operator logged in as a member is not held to the member's
// rules: the operator's sign-in is not the member's.
func TestIntegrationSignInRules_OperatorAsMember(t *testing.T) {
	f := newRulesFixture(t)
	testutil.AssertStatus(t, f.setRule(t, auth.SignInTwoStep, map[string]any{"scope": "team", "requirement": "2fa"}), http.StatusOK)
	tok, err := auth.GenerateUserImpersonationToken(auth.NewSession(context.Background(), auth.SignInPassword), f.otherAdmin, f.manager, f.org, "project_manager", testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "GET", "/api/projects", nil, tok), http.StatusOK)
	if got := signInRequired(t, f.router, tok); got != "" {
		t.Errorf("operator as member: sign_in_required = %q, want none", got)
	}
	// As the owner, the operator may save a rule that covers the owner: the
	// rule does not hold for the operator's session, so it locks nobody out.
	asOwner, err := auth.GenerateUserImpersonationToken(auth.NewSession(context.Background(), auth.SignInPassword), f.otherAdmin, f.owner, f.org, "owner", testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "PUT", "/api/org/sign-in-rules", map[string]any{"scope": "org", "requirement": "2fa"}, asOwner), http.StatusOK)
}

// The preview counts who a rule would cover and how many of them have
// two-step sign-in off, saves nothing, and is owner/admin only.
func TestIntegrationSignInRules_Preview(t *testing.T) {
	f := newRulesFixture(t)
	if _, err := f.pool.Exec(t.Context(), "UPDATE users SET totp_secret_encrypted = 'x', totp_enabled_at = now() WHERE id = $1", f.admin); err != nil {
		t.Fatal(err)
	}
	// A team member who signs in only with Google or Microsoft (no password):
	// that sign-in already meets a two-step rule.
	sso := testutil.SeedUserWithRole(t, f.q, f.org, "sso@rules.test", "pw", "linguist")
	if _, err := f.pool.Exec(t.Context(), "UPDATE users SET password_hash = NULL WHERE id = $1", sso.ID); err != nil {
		t.Fatal(err)
	}
	// Another organization's rule and members never count here.
	testutil.SeedUserWithRole(t, f.q, f.other, "other2@rules.test", "pw", "linguist")
	if _, err := f.pool.Exec(t.Context(), "INSERT INTO sign_in_rules (tenant_id, scope, requirement) VALUES ($1, 'org', '2fa')", f.other); err != nil {
		t.Fatal(err)
	}
	preview := func(body map[string]any) (int, int) {
		t.Helper()
		rec := testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/org/sign-in-rules/preview", body, f.tok(f.owner, f.org, "owner", auth.SignInPassword))
		testutil.AssertStatus(t, rec, http.StatusOK)
		var env struct {
			Data struct {
				People         int `json:"people"`
				WithoutTwoStep int `json:"without_two_step"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatal(err)
		}
		return env.Data.People, env.Data.WithoutTwoStep
	}
	for _, c := range []struct {
		body             map[string]any
		people, without2 int
	}{
		// owner, admin (two-step on), manager, the Google-only member (no setup needed)
		{map[string]any{"scope": "team", "requirement": "2fa"}, 4, 2},
		{map[string]any{"scope": "customers", "requirement": "2fa"}, 1, 1}, // the customer
		{map[string]any{"scope": "org", "requirement": "2fa"}, 6, 4},       // team, customer and the vendor member
		{map[string]any{"scope": "vendor", "vendor_tenant_id": f.vendor, "requirement": "2fa"}, 1, 1},
	} {
		if p, w := preview(c.body); p != c.people || w != c.without2 {
			t.Errorf("%v: people %d, without two-step %d; want %d, %d", c.body, p, w, c.people, c.without2)
		}
	}
	// Nothing was saved, though the owner's own session meets none of them.
	if rules, err := f.q.ListSignInRules(t.Context(), f.org); err != nil || len(rules) != 0 {
		t.Errorf("rules after previews = %v (%v), want none", rules, err)
	}
	// Only the people a rule adds count: with Customers covered already, an
	// Everyone rule adds the team and the vendor member.
	if _, err := f.pool.Exec(t.Context(), "INSERT INTO sign_in_rules (tenant_id, scope, requirement) VALUES ($1, 'customers', '2fa')", f.org); err != nil {
		t.Fatal(err)
	}
	if p, w := preview(map[string]any{"scope": "org", "requirement": "2fa"}); p != 5 || w != 3 {
		t.Errorf("org with customers covered: people %d, without two-step %d; want 5, 3", p, w)
	}
	pm := f.tok(f.manager, f.org, "project_manager", auth.SignInTwoStep)
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/org/sign-in-rules/preview", map[string]any{"scope": "team", "requirement": "2fa"}, pm), http.StatusForbidden)
	other := map[string]any{"scope": "vendor", "vendor_tenant_id": f.otherVendorOrg, "requirement": "2fa"}
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/org/sign-in-rules/preview", other, f.tok(f.owner, f.org, "owner", auth.SignInPassword)), http.StatusNotFound)
}
