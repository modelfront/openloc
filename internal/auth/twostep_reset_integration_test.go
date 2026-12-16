package auth_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/notification"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// twoStepResetEnv is newCustomerOrg's two orgs on a server with two platform
// admins; operator is the first and belongs to neither org.
type twoStepResetEnv struct {
	customerOrg
	router   http.Handler
	pool     *pgxpool.Pool
	q        db.Querier
	outbox   *notification.Outbox
	operator db.User
}

func newTwoStepResetEnv(t *testing.T) *twoStepResetEnv {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	e := &twoStepResetEnv{customerOrg: newCustomerOrg(t, q), pool: pool, q: q}
	e.router, e.outbox = apptest.NewTestRouterWithNotifications(pool, nil, []string{"ops@example.com", "ops2@example.com"})
	e.operator = testutil.SeedIdentity(t, q, "ops@example.com")
	return e
}

// turnOn gives a person two-step sign-in with one backup code, in the database.
func (e *twoStepResetEnv) turnOn(t *testing.T, userID int64) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(), "UPDATE users SET totp_secret_encrypted = 'secret', totp_enabled_at = now() WHERE id = $1", userID); err != nil {
		t.Fatal(err)
	}
	if err := e.q.InsertRecoveryCodes(t.Context(), db.InsertRecoveryCodesParams{UserID: userID, CodeHashes: []string{"hash"}}); err != nil {
		t.Fatal(err)
	}
}

func (e *twoStepResetEnv) isOn(t *testing.T, userID int64) bool {
	t.Helper()
	var on bool
	if err := e.pool.QueryRow(t.Context(), "SELECT totp_enabled_at IS NOT NULL FROM users WHERE id = $1", userID).Scan(&on); err != nil {
		t.Fatal(err)
	}
	return on
}

func (e *twoStepResetEnv) orgReset(t *testing.T, actor db.User, tenantID int64, role string, target int64) *httptest.ResponseRecorder {
	t.Helper()
	return testutil.DoRequestWithRole(t, e.router, "POST", fmt.Sprintf("/api/members/%d/two-step/reset", target), nil, actor.ID, tenantID, role)
}

func (e *twoStepResetEnv) platformReset(t *testing.T, actor db.User, tenantID, target int64) *httptest.ResponseRecorder {
	t.Helper()
	return testutil.DoRequestWithRawToken(t, e.router, "POST",
		fmt.Sprintf("/api/platform/orgs/%d/users/%d/two-step/reset", tenantID, target), nil, testutil.IdentityJWT(actor.ID))
}

func (e *twoStepResetEnv) wantCode(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	testutil.AssertStatus(t, rec, status)
	if c := liveErrCode(rec); c != code {
		t.Errorf("code = %q, want %q", c, code)
	}
}

// wantPasswordSignsIn checks that the password alone gives a session, and
// that the person got the email about it.
func (e *twoStepResetEnv) wantPasswordSignsIn(t *testing.T, u db.User) {
	t.Helper()
	rec := testutil.DoRequestWithRawToken(t, e.router, "POST", "/api/auth/login", map[string]any{"email": u.Email, "password": "pw"}, "")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var login struct {
		Token        string `json:"token"`
		NeedsTwoStep bool   `json:"needs_two_step"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &login); err != nil {
		t.Fatal(err)
	}
	if login.NeedsTwoStep || login.Token == "" {
		t.Fatalf("password sign-in after the reset = %s, want a session and no code step", rec.Body.String())
	}
	if m := signInMethod(t, login.Token); m != auth.SignInPassword {
		t.Errorf("session method = %q, want password", m)
	}
	mails := e.outbox.For(u.Email)
	if len(mails) != 1 || !strings.Contains(mails[0].Subject, "Two-step sign-in") || !strings.Contains(mails[0].Body, "/settings") {
		t.Errorf("emails to the person = %+v, want one about two-step sign-in with a link to Settings", mails)
	}
}

func (e *twoStepResetEnv) memberShowsTwoStep(t *testing.T, userID int64) bool {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, e.router, "GET", fmt.Sprintf("/api/members/%d", userID), nil, e.owner.ID, e.tenant.ID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var m struct {
		TwoStepEnabled *bool `json:"two_step_enabled"`
	}
	decodeData(t, rec, &m)
	if m.TwoStepEnabled == nil {
		t.Fatalf("member detail has no two_step_enabled: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "secret") {
		t.Errorf("member detail shows the secret: %s", rec.Body.String())
	}
	return *m.TwoStepEnabled
}

// An admin turns off two-step sign-in of a member who set it up for real and
// lost it: their password alone signs in again, their old codes are gone, and
// they get an email.
func TestIntegrationTwoStepReset_ByOrgAdmin(t *testing.T) {
	e := newTwoStepResetEnv(t)
	f := &twoStepFixture{router: e.router, pool: e.pool, org: e.tenant.ID, user: e.pm.ID, email: e.pm.Email}
	f.enable(t)
	if !e.memberShowsTwoStep(t, e.pm.ID) {
		t.Error("member detail: two_step_enabled = false before the reset")
	}

	testutil.AssertStatus(t, e.orgReset(t, e.admin, e.tenant.ID, auth.RoleAdmin, e.pm.ID), http.StatusNoContent)

	var left int64
	if err := e.pool.QueryRow(t.Context(), "SELECT count(*) FROM user_recovery_codes WHERE user_id = $1", e.pm.ID).Scan(&left); err != nil || left != 0 {
		t.Errorf("backup codes left = %d (%v), want 0", left, err)
	}
	if e.memberShowsTwoStep(t, e.pm.ID) {
		t.Error("member detail: two_step_enabled = true after the reset")
	}
	e.wantPasswordSignsIn(t, e.pm)

	// Nothing to reset now, and no second email.
	e.wantCode(t, e.orgReset(t, e.admin, e.tenant.ID, auth.RoleAdmin, e.pm.ID), http.StatusConflict, "two_step_off")
	if n := len(e.outbox.For(e.pm.Email)); n != 1 {
		t.Errorf("emails after a refused reset = %d, want 1", n)
	}
}

// The reset follows the rule of Disable access: an owner or admin, for a
// member whose role is below theirs, never for themselves, and only in their
// own org.
func TestIntegrationTwoStepReset_WhoMay(t *testing.T) {
	e := newTwoStepResetEnv(t)
	for _, c := range []struct {
		name   string
		actor  db.User
		tenant int64
		role   string
		target db.User
		want   int
	}{
		{"owner resets an admin", e.owner, e.tenant.ID, auth.RoleOwner, e.admin, http.StatusNoContent},
		{"admin resets a linguist", e.admin, e.tenant.ID, auth.RoleAdmin, e.linguist, http.StatusNoContent},
		{"admin resets a customer", e.admin, e.tenant.ID, auth.RoleAdmin, e.req, http.StatusNoContent},
		{"owner resets another owner", e.owner, e.tenant.ID, auth.RoleOwner, e.owner2, http.StatusForbidden},
		{"admin resets another admin", e.admin, e.tenant.ID, auth.RoleAdmin, e.admin2, http.StatusForbidden},
		{"admin resets an owner", e.admin, e.tenant.ID, auth.RoleAdmin, e.owner, http.StatusForbidden},
		{"owner resets themselves", e.owner, e.tenant.ID, auth.RoleOwner, e.owner, http.StatusBadRequest},
		{"manager resets a linguist", e.pm, e.tenant.ID, auth.RoleProjectManager, e.linguist, http.StatusForbidden},
		{"linguist resets a linguist", e.linguist2, e.tenant.ID, auth.RoleLinguist, e.linguist, http.StatusForbidden},
		{"another org's owner", e.otherOwner, e.other.ID, auth.RoleOwner, e.linguist, http.StatusNotFound},
	} {
		t.Run(c.name, func(t *testing.T) {
			e.turnOn(t, c.target.ID)
			testutil.AssertStatus(t, e.orgReset(t, c.actor, c.tenant, c.role, c.target.ID), c.want)
			if got, want := e.isOn(t, c.target.ID), c.want != http.StatusNoContent; got != want {
				t.Errorf("two-step on = %v, want %v", got, want)
			}
		})
	}
}

// One account is shared by all the person's organizations: an org's admin
// cannot weaken it for another one, also not for one where the person's
// access is off. A platform admin can.
func TestIntegrationTwoStepReset_PersonInAnotherOrg(t *testing.T) {
	e := newTwoStepResetEnv(t)
	e.turnOn(t, e.linguist.ID)
	testutil.SeedMembership(t, e.q, e.linguist.ID, e.other.ID, auth.RoleLinguist)

	rec := e.orgReset(t, e.owner, e.tenant.ID, auth.RoleOwner, e.linguist.ID)
	e.wantCode(t, rec, http.StatusConflict, "account_used_elsewhere")
	if !strings.Contains(rec.Body.String(), "server administrator") {
		t.Errorf("message = %s, want it to name the server administrator", rec.Body.String())
	}
	if _, err := e.pool.Exec(t.Context(), "UPDATE memberships SET disabled_at = now(), disabled_reason = 'offboarded' WHERE user_id = $1 AND tenant_id = $2", e.linguist.ID, e.other.ID); err != nil {
		t.Fatal(err)
	}
	e.wantCode(t, e.orgReset(t, e.owner, e.tenant.ID, auth.RoleOwner, e.linguist.ID), http.StatusConflict, "account_used_elsewhere")
	if !e.isOn(t, e.linguist.ID) {
		t.Fatal("a refused reset turned two-step sign-in off")
	}
	if n := len(e.outbox.For(e.linguist.Email)); n != 0 {
		t.Errorf("emails after refused resets = %d, want 0", n)
	}

	testutil.AssertStatus(t, e.platformReset(t, e.operator, e.tenant.ID, e.linguist.ID), http.StatusNoContent)
	e.wantPasswordSignsIn(t, e.linguist)
}

// A platform admin's account reaches every organization: no org's admin
// resets it, even when that org is the only one they are in.
func TestIntegrationTwoStepReset_PlatformAdminAccount(t *testing.T) {
	e := newTwoStepResetEnv(t)
	testutil.SeedMembership(t, e.q, e.operator.ID, e.tenant.ID, auth.RoleLinguist)
	e.turnOn(t, e.operator.ID)
	e.wantCode(t, e.orgReset(t, e.owner, e.tenant.ID, auth.RoleOwner, e.operator.ID), http.StatusConflict, "account_used_elsewhere")
	if !e.isOn(t, e.operator.ID) {
		t.Error("an org's owner turned off a platform admin's two-step sign-in")
	}
}

// The org's own test organization holds the same people, so it is no other
// organization; inside it, people are not changed.
func TestIntegrationTwoStepReset_TestOrg(t *testing.T) {
	e := newTwoStepResetEnv(t)
	testID, err := auth.EnsureTestOrg(t.Context(), e.pool, e.tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	e.turnOn(t, e.linguist.ID)
	e.wantCode(t, e.orgReset(t, e.owner, testID, auth.RoleOwner, e.linguist.ID), http.StatusForbidden, "test_org_people")
	testutil.AssertStatus(t, e.orgReset(t, e.owner, e.tenant.ID, auth.RoleOwner, e.linguist.ID), http.StatusNoContent)
	if e.isOn(t, e.linguist.ID) {
		t.Error("two-step sign-in is still on")
	}
}

// A vendor org's admins reset their own members; the client's do not find them.
func TestIntegrationTwoStepReset_VendorOrg(t *testing.T) {
	e := newTwoStepResetEnv(t)
	vendor := testutil.SeedVendorTenant(t, e.q, e.tenant.ID, "Vendor Co")
	admin := testutil.SeedUserWithRole(t, e.q, vendor.ID, "admin@vendor.test", "pw", auth.RoleAdmin)
	lin := testutil.SeedUserWithRole(t, e.q, vendor.ID, "lin@vendor.test", "pw", auth.RoleLinguist)
	e.turnOn(t, lin.ID)
	testutil.AssertStatus(t, e.orgReset(t, e.owner, e.tenant.ID, auth.RoleOwner, lin.ID), http.StatusNotFound)
	testutil.AssertStatus(t, e.orgReset(t, admin, vendor.ID, auth.RoleAdmin, lin.ID), http.StatusNoContent)
	if e.isOn(t, lin.ID) {
		t.Error("two-step sign-in is still on")
	}
}

// The person joins another org while the reset runs: the reset waits for it
// and then sees it.
func TestIntegrationTwoStepReset_JoinAtTheSameMoment(t *testing.T) {
	e := newTwoStepResetEnv(t)
	e.turnOn(t, e.linguist.ID)
	join, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = join.Rollback(t.Context()) }()
	if err := db.New(join).CreateMembership(t.Context(), db.CreateMembershipParams{UserID: e.linguist.ID, TenantID: e.other.ID, Role: auth.RoleLinguist}); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- e.orgReset(t, e.owner, e.tenant.ID, auth.RoleOwner, e.linguist.ID) }()
	deadline := time.Now().Add(10 * time.Second)
	for waiting := 0; waiting == 0; time.Sleep(20 * time.Millisecond) {
		if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting == 0 && time.Now().After(deadline) {
			t.Fatal("the reset never waited for the join")
		}
	}
	if err := join.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.wantCode(t, <-done, http.StatusConflict, "account_used_elsewhere")
	if !e.isOn(t, e.linguist.ID) {
		t.Error("two-step sign-in was turned off for a person in another org")
	}
}

// The platform route: platform admins only, for a member of the org in the
// path, whatever their role there, and not for the platform admin's own account.
func TestIntegrationTwoStepReset_ByPlatformAdmin(t *testing.T) {
	e := newTwoStepResetEnv(t)
	e.turnOn(t, e.owner.ID)

	testutil.AssertStatus(t, e.platformReset(t, e.owner2, e.tenant.ID, e.owner.ID), http.StatusForbidden)
	testutil.AssertStatus(t, e.platformReset(t, e.operator, e.other.ID, e.owner.ID), http.StatusNotFound)
	if !e.isOn(t, e.owner.ID) {
		t.Fatal("a refused reset turned two-step sign-in off")
	}

	listed := func() bool {
		t.Helper()
		rec := testutil.DoRequestWithRawToken(t, e.router, "GET",
			fmt.Sprintf("/api/platform/orgs/%d/members?q=owner@main", e.tenant.ID), nil, testutil.IdentityJWT(e.operator.ID))
		testutil.AssertStatus(t, rec, http.StatusOK)
		var rows []map[string]any
		decodeData(t, rec, &rows)
		if len(rows) != 1 {
			t.Fatalf("members = %v, want the owner", rows)
		}
		on, ok := rows[0]["two_step_enabled"].(bool)
		if !ok {
			t.Fatalf("platform member has no two_step_enabled: %v", rows[0])
		}
		return on
	}
	if !listed() {
		t.Error("platform members: two_step_enabled = false before the reset")
	}
	testutil.AssertStatus(t, e.platformReset(t, e.operator, e.tenant.ID, e.owner.ID), http.StatusNoContent)
	if listed() {
		t.Error("platform members: two_step_enabled = true after the reset")
	}
	e.wantPasswordSignsIn(t, e.owner)
	e.wantCode(t, e.platformReset(t, e.operator, e.tenant.ID, e.owner.ID), http.StatusConflict, "two_step_off")

	testutil.SeedMembership(t, e.q, e.operator.ID, e.tenant.ID, auth.RoleLinguist)
	e.turnOn(t, e.operator.ID)
	e.wantCode(t, e.platformReset(t, e.operator, e.tenant.ID, e.operator.ID), http.StatusConflict, "self")
	if !e.isOn(t, e.operator.ID) {
		t.Error("a platform admin turned off their own two-step sign-in without a code")
	}
}

// A platform admin resets another platform admin's account too: nobody else
// could let a locked-out platform admin back in.
func TestIntegrationTwoStepReset_PlatformAdminResetsAnother(t *testing.T) {
	e := newTwoStepResetEnv(t)
	peer := testutil.SeedIdentity(t, e.q, "ops2@example.com")
	testutil.SeedMembership(t, e.q, peer.ID, e.tenant.ID, auth.RoleLinguist)
	e.turnOn(t, peer.ID)
	testutil.AssertStatus(t, e.platformReset(t, e.operator, e.tenant.ID, peer.ID), http.StatusNoContent)
	if e.isOn(t, peer.ID) {
		t.Error("a platform admin's reset left another platform admin's two-step sign-in on")
	}
}
