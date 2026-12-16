package auth_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// enterTestOrg selects the test organization of tenantID for userID and
// returns the token and the claims it carries.
func enterTestOrg(t *testing.T, router http.Handler, userID, tenantID int64) (string, *auth.Claims) {
	t.Helper()
	rec := testutil.DoRequestWithRawToken(t, router, http.MethodPost,
		fmt.Sprintf("/api/auth/orgs/%d/test/select", tenantID), nil, testutil.IdentityJWT(userID))
	testutil.AssertStatus(t, rec, http.StatusOK)
	var body struct {
		Token string `json:"token"`
	}
	testutil.DecodeJSON(t, rec, &body)
	claims, err := auth.ValidateToken(body.Token, testutil.TestJWTSecret)
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	return body.Token, claims
}

// The test organization is made on first use, once, and has its
// organization's people with their roles, also after a change there. A
// non-member and a vendor org get none.
func TestIntegrationTestOrg_MadeOnFirstUseWithTheSamePeople(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := context.Background()

	home := testutil.SeedTenant(t, q, "Home Org")
	owner := testutil.SeedUserWithRole(t, q, home.ID, "owner@home.test", "pass", "owner")
	pm := testutil.SeedUserWithRole(t, q, home.ID, "pm@home.test", "pass", "project_manager")
	foreign := testutil.SeedTenant(t, q, "Foreign Org")
	testutil.SeedUser(t, q, foreign.ID, "owner@foreign.test", "pass")
	vendor := testutil.SeedVendorTenant(t, q, home.ID, "Vendor Org")
	testutil.SeedMembership(t, q, pm.ID, vendor.ID, "admin")

	token, claims := enterTestOrg(t, router, pm.ID, home.ID)
	testID, err := q.GetTestTenantID(ctx, home.ID)
	if err != nil || claims.TenantID != testID || claims.Role != auth.RoleProjectManager {
		t.Fatalf("token for tenant %d role %q, test org %d (%v)", claims.TenantID, claims.Role, testID, err)
	}
	if _, again := enterTestOrg(t, router, owner.ID, home.ID); again.TenantID != testID || again.Role != auth.RoleOwner {
		t.Fatalf("second use: tenant %d role %q, want %d owner", again.TenantID, again.Role, testID)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM mt_engines WHERE tenant_id = $1`, testID); n == 0 {
		t.Error("the test organization has no defaults of a new organization")
	}

	rec := testutil.DoRequestWithRawToken(t, router, http.MethodGet, "/api/auth/me", nil, token)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var me struct {
		Data struct {
			TestOf     int64  `json:"test_of"`
			TenantName string `json:"tenant_name"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &me)
	if me.Data.TestOf != home.ID || me.Data.TenantName != "Home Org" {
		t.Errorf("me = %+v", me.Data)
	}

	if _, err := pool.Exec(ctx, `UPDATE memberships SET role = 'linguist' WHERE user_id = $1 AND tenant_id = $2`, pm.ID, home.ID); err != nil {
		t.Fatal(err)
	}
	if m, err := q.GetMembership(ctx, db.GetMembershipParams{UserID: pm.ID, TenantID: testID}); err != nil || m.Role != "linguist" {
		t.Errorf("after the role change: %+v, %v", m, err)
	}
	if err := q.DeleteMembership(ctx, db.DeleteMembershipParams{UserID: pm.ID, TenantID: home.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.GetMembership(ctx, db.GetMembershipParams{UserID: pm.ID, TenantID: testID}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("a person removed from the organization is still in its test organization: %v", err)
	}

	for name, c := range map[string]struct{ user, org int64 }{
		"not a member": {pm.ID, foreign.ID},
		"a vendor org": {pm.ID, vendor.ID},
	} {
		rec := testutil.DoRequestWithRawToken(t, router, http.MethodPost,
			fmt.Sprintf("/api/auth/orgs/%d/test/select", c.org), nil, testutil.IdentityJWT(c.user))
		testutil.AssertStatus(t, rec, http.StatusNotFound)
		if _, err := q.GetTestTenantID(ctx, c.org); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("%s: a test organization was made (%v)", name, err)
		}
	}

	// The picker lists the organizations, not their test organizations.
	orgs, err := q.ListMembershipsWithTenant(ctx, owner.ID)
	if err != nil || len(orgs) != 1 || orgs[0].TenantID != home.ID {
		t.Errorf("orgs = %+v, %v", orgs, err)
	}
}

// The test organization's banner says that its usage does not count toward the
// organization's, only where a Store plan counts that: not on a server with no
// plan, nor on one that needs no license (own content).
func TestIntegrationTestOrg_SaysWhetherUsageIsCounted(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := context.Background()

	home := testutil.SeedTenant(t, q, "Home Org")
	linguist := testutil.SeedUserWithRole(t, q, home.ID, "linguist@home.test", "pass", "linguist")
	token, _ := enterTestOrg(t, router, linguist.ID, home.ID)
	want := func(name string, counted bool) {
		t.Helper()
		rec := testutil.DoRequestWithRawToken(t, router, http.MethodGet, "/api/auth/me", nil, token)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var me struct {
			Data struct {
				UsageCounted *bool `json:"usage_counted"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &me)
		if me.Data.UsageCounted == nil || *me.Data.UsageCounted != counted {
			t.Errorf("%s: usage_counted = %v, want %v", name, me.Data.UsageCounted, counted)
		}
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	want("no Store connection", false)
	exec(`INSERT INTO app_store_connection (instance_id, secret_encrypted, plan, instance_key, key_expires_at, company, admin_email)
		VALUES ('iid-1', 'x', 'own_content', 'key', now() + interval '1 day', 'Acme', 'ops@acme.example')`)
	want("own content", false)
	exec(`INSERT INTO shared_org_access (tenant_id, state) VALUES ($1, 'trial')`, home.ID)
	want("a plan of the organization's own", true)
	exec(`DELETE FROM shared_org_access`)
	exec(`UPDATE app_store_connection SET plan = 'team'`)
	want("a licensed server", true)
}

// A test organization refuses changes of its people and its own delete; it
// works only while its organization does, and is read-only when it is.
func TestIntegrationTestOrg_GateFollowsItsOrganization(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := context.Background()

	home := testutil.SeedTenant(t, q, "Home Org")
	owner := testutil.SeedUserWithRole(t, q, home.ID, "owner@home.test", "pass", "owner")
	token, _ := enterTestOrg(t, router, owner.ID, home.ID)
	do := func(method, path string, body any) (int, string) {
		rec := testutil.DoRequestWithRawToken(t, router, method, path, body, token)
		return rec.Code, liveErrCode(rec)
	}

	for _, c := range []struct{ method, path string }{
		{http.MethodPost, "/api/invites"},
		{http.MethodDelete, "/api/invites/1"},
		{http.MethodPut, fmt.Sprintf("/api/members/%d/role", owner.ID)},
		{http.MethodPut, fmt.Sprintf("/api/members/%d/portal-rights", owner.ID)},
		{http.MethodPost, fmt.Sprintf("/api/members/%d/enable", owner.ID)},
		{http.MethodPost, fmt.Sprintf("/api/members/%d/disable", owner.ID)},
		{http.MethodDelete, fmt.Sprintf("/api/members/%d", owner.ID)},
		{http.MethodDelete, "/api/tenants/current"},
		{http.MethodPost, "/api/v1/invites"},
		{http.MethodDelete, "/api/v1/invites/1"},
		{http.MethodPatch, fmt.Sprintf("/api/v1/members/%d", owner.ID)},
		{http.MethodDelete, fmt.Sprintf("/api/v1/members/%d", owner.ID)},
	} {
		if code, errCode := do(c.method, c.path, map[string]any{"email": "new@home.test", "role": "admin"}); code != http.StatusForbidden || errCode != "test_org_people" {
			t.Errorf("%s %s = %d %s, want 403 test_org_people", c.method, c.path, code, errCode)
		}
	}
	if code, _ := do(http.MethodGet, "/api/members", nil); code != http.StatusOK {
		t.Errorf("GET /api/members = %d", code)
	}

	if _, err := pool.Exec(ctx, `INSERT INTO shared_org_access (tenant_id, state) VALUES ($1, 'expired')`, home.ID); err != nil {
		t.Fatal(err)
	}
	if code, errCode := do(http.MethodPost, "/api/projects", map[string]any{"name": "P"}); code != http.StatusForbidden || errCode != "org_read_only" {
		t.Errorf("a write while the organization is read-only = %d %s", code, errCode)
	}

	if _, err := q.SetTenantStatus(ctx, db.SetTenantStatusParams{ID: home.ID, Status: "suspended"}); err != nil {
		t.Fatal(err)
	}
	if code, errCode := do(http.MethodGet, "/api/projects", nil); code != http.StatusForbidden || errCode != "org_pending" {
		t.Errorf("while the organization is suspended = %d %s", code, errCode)
	}
}

// The sign-in rules of an organization hold in its test organization.
func TestIntegrationTestOrg_SignInRulesOfItsOrganization(t *testing.T) {
	f := newRulesFixture(t)
	testID, err := auth.EnsureTestOrg(context.Background(), f.pool, f.org)
	if err != nil {
		t.Fatal(err)
	}
	testutil.AssertStatus(t, f.setRule(t, auth.SignInTwoStep, map[string]any{"scope": "team", "requirement": "2fa"}), http.StatusOK)

	rec := testutil.DoRequestWithRawToken(t, f.router, http.MethodGet, "/api/projects", nil, f.tok(f.manager, testID, "project_manager", auth.SignInPassword))
	testutil.AssertStatus(t, rec, http.StatusForbidden)
	if code := liveErrCode(rec); code != "sign_in_required" {
		t.Errorf("code = %q, want sign_in_required", code)
	}
}

// A member disabled in the organization, before or after its test
// organization is made, is disabled there too.
func TestIntegrationTestOrg_DisabledMemberStaysDisabled(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := context.Background()

	home := testutil.SeedTenant(t, q, "Home Org")
	testutil.SeedUserWithRole(t, q, home.ID, "owner@home.test", "pass", "owner")
	before := testutil.SeedUserWithRole(t, q, home.ID, "before@home.test", "pass", "linguist")
	after := testutil.SeedUserWithRole(t, q, home.ID, "after@home.test", "pass", "linguist")
	disable := func(userID int64) {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE memberships SET disabled_at = now(), disabled_reason = 'offboarded' WHERE user_id = $1 AND tenant_id = $2`, userID, home.ID); err != nil {
			t.Fatal(err)
		}
	}
	disable(before.ID)
	testID, err := auth.EnsureTestOrg(ctx, pool, home.ID)
	if err != nil {
		t.Fatal(err)
	}
	disable(after.ID)

	for name, id := range map[string]int64{"before": before.ID, "after": after.ID} {
		m, err := q.GetMembership(ctx, db.GetMembershipParams{UserID: id, TenantID: testID})
		if err != nil || !m.DisabledAt.Valid {
			t.Errorf("disabled %s the test organization was made: %+v, %v", name, m, err)
		}
		rec := testutil.DoRequestWithRawToken(t, router, http.MethodGet, "/api/projects", nil, testutil.TestJWTWithRole(id, testID, "linguist"))
		if rec.Code != http.StatusForbidden || liveErrCode(rec) != "membership_disabled" {
			t.Errorf("disabled %s: GET /api/projects = %d %s, want 403 membership_disabled", name, rec.Code, liveErrCode(rec))
		}
	}
}

// A person removed or disabled in the organization leaves the work of its
// test organization too: their segment holds there end, their tasks go back
// to the queue and no step names them as default.
func TestIntegrationTestOrg_RemoveAndDisableReleaseItsWork(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	home := testutil.SeedTenant(t, q, "Home Org")
	owner := testutil.SeedUserWithRole(t, q, home.ID, "owner@home.test", "pass", "owner")
	removed := testutil.SeedUserWithRole(t, q, home.ID, "removed@home.test", "pass", "linguist")
	disabled := testutil.SeedUserWithRole(t, q, home.ID, "disabled@home.test", "pass", "linguist")
	testID, err := auth.EnsureTestOrg(context.Background(), pool, home.ID)
	if err != nil {
		t.Fatal(err)
	}
	work := map[int64]orgWork{
		removed.ID:  seedOrgWork(t, pool, q, testID, removed.ID),
		disabled.ID: seedOrgWork(t, pool, q, testID, disabled.ID),
	}
	holds := map[int64]int64{}
	for userID := range work {
		file := testutil.SeedFile(t, q, testutil.SeedProject(t, q, testID, fmt.Sprintf("Held %d", userID), "en", []string{"de"}).ID, "h.txt", db.FileFormatTxt)
		tr := testutil.SeedTranslation(t, q, testutil.SeedSegment(t, q, file.ID, "Hello", 0).ID, "de", db.TranslationStatusNeedsReview)
		testutil.SeedHold(t, q, testID, testutil.SeedJob(t, q, file.ID, "de").ID, tr.ID, userID)
		holds[userID] = tr.ID
	}

	testutil.AssertStatus(t, testutil.DoRequestWithRole(t, router, http.MethodDelete,
		fmt.Sprintf("/api/members/%d", removed.ID), nil, owner.ID, home.ID, "owner"), http.StatusNoContent)
	testutil.AssertStatus(t, testutil.DoRequestWithRole(t, router, http.MethodPost,
		fmt.Sprintf("/api/members/%d/disable", disabled.ID), nil, owner.ID, home.ID, "owner"), http.StatusOK)

	for userID, w := range work {
		if n := testutil.CountRows(t, pool, `SELECT count(*) FROM job_step_assignments WHERE id = $1 AND assigned_to = $2`, w.running, userID); n != 0 {
			t.Errorf("user %d keeps their running task in the test organization", userID)
		}
		if n := testutil.CountRows(t, pool, `SELECT count(*) FROM workflow_definition_steps WHERE id = $1 AND default_assignee = $2`, w.libraryStep, userID); n != 0 {
			t.Errorf("user %d stays a default assignee in the test organization", userID)
		}
		if n := testutil.CountRows(t, pool, `SELECT count(*) FROM translation_holds WHERE translation_id = $1`, holds[userID]); n != 0 {
			t.Errorf("user %d keeps their segment hold in the test organization", userID)
		}
	}
}
