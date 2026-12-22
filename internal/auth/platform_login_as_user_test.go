package auth_test

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// loginAsUserEnv is an approved org with an owner and a linguist, and a
// platform operator who belongs to none of it.
type loginAsUserEnv struct {
	r         chi.Router
	pool      *pgxpool.Pool
	q         db.Querier
	tenantID  int64
	linguist  db.User
	operator  db.User
	opToken   string
	orgPrefix string
}

func newLoginAsUserEnv(t *testing.T) loginAsUserEnv {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	r := newSignupRouter(pool, []string{"ops@example.com"}, &fakeSender{})

	owner := testutil.SeedIdentity(t, q, "owner@acmecorp.com")
	if code, _ := do(t, r, "POST", "/api/auth/orgs", testutil.IdentityJWT(owner.ID), map[string]any{"accept_store_terms": true}); code != http.StatusCreated {
		t.Fatalf("signup failed: %d", code)
	}
	domain := "acmecorp.com"
	tenant, err := q.GetTenantByDomain(context.Background(), &domain)
	if err != nil {
		t.Fatalf("get tenant: %v", err)
	}
	if _, err := q.SetTenantStatus(context.Background(), db.SetTenantStatusParams{ID: tenant.ID, Status: "approved"}); err != nil {
		t.Fatalf("approve: %v", err)
	}
	linguist := testutil.SeedIdentity(t, q, "linguist@acmecorp.com")
	testutil.SeedMembership(t, q, linguist.ID, tenant.ID, "linguist")
	operator := testutil.SeedIdentity(t, q, "ops@example.com")
	return loginAsUserEnv{
		r: r, pool: pool, q: q, tenantID: tenant.ID, linguist: linguist, operator: operator,
		opToken:   testutil.IdentityJWT(operator.ID),
		orgPrefix: "/api/platform/orgs/" + strconv.FormatInt(tenant.ID, 10),
	}
}

func (e loginAsUserEnv) loginURL(userID int64) string {
	return e.orgPrefix + "/users/" + strconv.FormatInt(userID, 10) + "/login"
}

// loginAs logs the operator in as userID and returns the session token.
func (e loginAsUserEnv) loginAs(t *testing.T, userID int64) string {
	t.Helper()
	code, body := do(t, e.r, "POST", e.loginURL(userID), e.opToken, nil)
	if code != http.StatusOK {
		t.Fatalf("login as user %d: %d (%v)", userID, code, body)
	}
	data, _ := body["data"].(map[string]any)
	token, _ := data["token"].(string)
	if token == "" {
		t.Fatal("expected a token in the response")
	}
	return token
}

func meData(t *testing.T, r chi.Router, token string) map[string]any {
	t.Helper()
	code, body := do(t, r, "GET", "/api/auth/me", token, nil)
	me, _ := body["data"].(map[string]any)
	if code != http.StatusOK || me == nil {
		t.Fatalf("/me: %d (%v)", code, body)
	}
	return me
}

// The operator lists an org's members and picks one to log in as.
func TestPlatformOrgMembers(t *testing.T) {
	e := newLoginAsUserEnv(t)
	stranger := testutil.SeedIdentity(t, e.q, "random@somewhere.com")
	if code, _ := do(t, e.r, "GET", e.orgPrefix+"/members", testutil.IdentityJWT(stranger.ID), nil); code != http.StatusForbidden {
		t.Fatalf("non-operator: expected 403, got %d", code)
	}

	code, body := do(t, e.r, "GET", e.orgPrefix+"/members?q=linguist", e.opToken, nil)
	if code != http.StatusOK {
		t.Fatalf("list members: %d (%v)", code, body)
	}
	rows, _ := body["data"].([]any)
	if len(rows) != 1 {
		t.Fatalf("expected the one matching member, got %v", body["data"])
	}
	row := rows[0].(map[string]any)
	if int64(row["id"].(float64)) != e.linguist.ID || row["email"] != "linguist@acmecorp.com" || row["role"] != "linguist" {
		t.Errorf("unexpected member row: %v", row)
	}

	if code, _ := do(t, e.r, "GET", "/api/platform/orgs/999999/members", e.opToken, nil); code != http.StatusNotFound {
		t.Errorf("unknown org: expected 404, got %d", code)
	}
}

// Logging in as a member gives the operator that member's session: their id,
// their live role, their access. The operator stays recorded in the token.
func TestPlatformLoginAsUser(t *testing.T) {
	e := newLoginAsUserEnv(t)
	stranger := testutil.SeedIdentity(t, e.q, "random@somewhere.com")
	if code, _ := do(t, e.r, "POST", e.loginURL(e.linguist.ID), testutil.IdentityJWT(stranger.ID), nil); code != http.StatusForbidden {
		t.Fatalf("non-operator: expected 403, got %d", code)
	}

	token := e.loginAs(t, e.linguist.ID)
	me := meData(t, e.r, token)
	if int64(me["id"].(float64)) != e.linguist.ID || me["email"] != "linguist@acmecorp.com" ||
		me["role"] != "linguist" || int64(me["tenant_id"].(float64)) != e.tenantID {
		t.Errorf("expected the linguist's session in the org, got %v", me)
	}
	if me["impersonating"] != true || me["impersonating_user"] != true || me["is_platform_admin"] != false {
		t.Errorf("expected the impersonation flags, got %v", me)
	}

	// The linguist's role applies: the manager-only member list is refused.
	if code, _ := do(t, e.r, "GET", "/api/members", token, nil); code != http.StatusForbidden {
		t.Errorf("linguist session reached a manager route: %d", code)
	}
	// The live role applies, as for the member's own session.
	if err := e.q.UpdateMembershipRole(context.Background(), db.UpdateMembershipRoleParams{UserID: e.linguist.ID, TenantID: e.tenantID, Role: "project_manager"}); err != nil {
		t.Fatalf("promote: %v", err)
	}
	if code, _ := do(t, e.r, "GET", "/api/members", token, nil); code != http.StatusOK {
		t.Errorf("promoted member: expected 200 on the manager route, got %d", code)
	}
	if me := meData(t, e.r, token); me["role"] != "project_manager" {
		t.Errorf("/me should report the live role, got %v", me["role"])
	}

	// The platform surface stays closed.
	if code, _ := do(t, e.r, "GET", "/api/platform/orgs", token, nil); code != http.StatusForbidden {
		t.Errorf("platform route: expected 403, got %d", code)
	}

	// The session ends with the membership, on every route: never an identity
	// session that reaches the member's other orgs.
	other := testutil.SeedTenant(t, e.q, "Other Org")
	testutil.SeedMembership(t, e.q, e.linguist.ID, other.ID, "owner")
	if err := e.q.DeleteMembership(context.Background(), db.DeleteMembershipParams{UserID: e.linguist.ID, TenantID: e.tenantID}); err != nil {
		t.Fatalf("remove member: %v", err)
	}
	for _, path := range []string{"/api/projects", "/api/auth/me", "/api/auth/orgs"} {
		if code, body := do(t, e.r, "GET", path, token, nil); code != http.StatusUnauthorized || errCode(body) != "membership_ended" {
			t.Errorf("removed member, GET %s: expected 401 membership_ended, got %d (%v)", path, code, body)
		}
	}
}

// The session never reaches past the org: no other org, no profile change, no
// lasting credential in the member's name.
func TestPlatformLoginAsUser_StaysInTheOrg(t *testing.T) {
	e := newLoginAsUserEnv(t)
	other := testutil.SeedTenant(t, e.q, "Other Org")
	testutil.SeedMembership(t, e.q, e.linguist.ID, other.ID, "owner")
	token := e.loginAs(t, e.linguist.ID)

	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/auth/orgs", nil},
		{"POST", "/api/auth/orgs/" + strconv.FormatInt(other.ID, 10) + "/select", nil},
		{"POST", "/api/auth/orgs", map[string]any{"accept_store_terms": true}},
		{"PATCH", "/api/auth/me", map[string]any{"name": "Changed"}},
		{"POST", "/api/api-tokens", map[string]any{"name": "mine", "capability": "read"}},
	} {
		if code, body := do(t, e.r, c.method, c.path, token, c.body); code != http.StatusForbidden {
			t.Errorf("%s %s: expected 403, got %d (%v)", c.method, c.path, code, body)
		}
	}
	if u, err := e.q.GetUser(context.Background(), e.linguist.ID); err != nil || u.Name != "linguist@acmecorp.com" {
		t.Errorf("the member's profile changed: %v %v", u.Name, err)
	}
}

// Exit returns the operator to their own identity.
func TestPlatformLoginAsUser_Exit(t *testing.T) {
	e := newLoginAsUserEnv(t)
	token := e.loginAs(t, e.linguist.ID)

	code, body := do(t, e.r, "POST", "/api/auth/impersonation/exit", token, nil)
	if code != http.StatusOK {
		t.Fatalf("exit: %d (%v)", code, body)
	}
	data, _ := body["data"].(map[string]any)
	back, _ := data["token"].(string)
	me := meData(t, e.r, back)
	if int64(me["id"].(float64)) != e.operator.ID || me["needs_org_selection"] != true || me["impersonating"] == true {
		t.Errorf("expected the operator's own identity, got %v", me)
	}

	// A session that is not an impersonation has nothing to exit.
	if code, _ := do(t, e.r, "POST", "/api/auth/impersonation/exit", e.opToken, nil); code != http.StatusConflict {
		t.Errorf("own session: expected 409, got %d", code)
	}
}

func TestPlatformLoginAsUser_Refusals(t *testing.T) {
	e := newLoginAsUserEnv(t)
	// A member of another org, through this org's address.
	outsider := testutil.SeedIdentity(t, e.q, "outsider@example.org")
	elsewhere := testutil.SeedTenant(t, e.q, "Elsewhere")
	testutil.SeedMembership(t, e.q, outsider.ID, elsewhere.ID, "owner")
	if code, body := do(t, e.r, "POST", e.loginURL(outsider.ID), e.opToken, nil); code != http.StatusNotFound || body["data"] != nil {
		t.Errorf("member of another org: expected 404 and no token, got %d (%v)", code, body)
	}
	// A deactivated member.
	if _, err := e.pool.Exec(context.Background(), `UPDATE users SET is_active = false WHERE id = $1`, e.linguist.ID); err != nil {
		t.Fatal(err)
	}
	if code, body := do(t, e.r, "POST", e.loginURL(e.linguist.ID), e.opToken, nil); code != http.StatusNotFound || body["data"] != nil {
		t.Errorf("deactivated member: expected 404 and no token, got %d (%v)", code, body)
	}
	if _, err := e.pool.Exec(context.Background(), `UPDATE users SET is_active = true WHERE id = $1`, e.linguist.ID); err != nil {
		t.Fatal(err)
	}
	// The operator's own account: the org switcher is the way in.
	testutil.SeedMembership(t, e.q, e.operator.ID, e.tenantID, "admin")
	if code, body := do(t, e.r, "POST", e.loginURL(e.operator.ID), e.opToken, nil); code != http.StatusConflict || errCode(body) != "self" {
		t.Errorf("self: expected 409 self, got %d (%v)", code, body)
	}
	// The demo organization: the Playground is entered from the org switcher.
	if _, err := e.pool.Exec(context.Background(), `UPDATE tenants SET kind = 'demo' WHERE id = $1`, e.tenantID); err != nil {
		t.Fatal(err)
	}
	if code, body := do(t, e.r, "POST", e.loginURL(e.linguist.ID), e.opToken, nil); code != http.StatusConflict || errCode(body) != "demo_org" {
		t.Errorf("demo org: expected 409 demo_org, got %d (%v)", code, body)
	}
	if _, err := e.pool.Exec(context.Background(), `UPDATE tenants SET kind = 'customer' WHERE id = $1`, e.tenantID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.q.SetTenantStatus(context.Background(), db.SetTenantStatusParams{ID: e.tenantID, Status: "suspended"}); err != nil {
		t.Fatalf("suspend: %v", err)
	}
	if code, body := do(t, e.r, "POST", e.loginURL(e.linguist.ID), e.opToken, nil); code != http.StatusConflict || errCode(body) != "org_not_active" {
		t.Errorf("suspended org: expected 409 org_not_active, got %d (%v)", code, body)
	}
}

// The session continues the operator's sign-in: the operator's password change
// ends it, the member's does not.
func TestPlatformLoginAsUser_FollowsTheOperatorsPassword(t *testing.T) {
	e := newLoginAsUserEnv(t)
	token := e.loginAs(t, e.linguist.ID)
	ctx := context.Background()

	if _, err := e.pool.Exec(ctx, `UPDATE users SET password_changed_at = now() + interval '1 hour' WHERE id = $1`, e.linguist.ID); err != nil {
		t.Fatal(err)
	}
	if code, body := do(t, e.r, "GET", "/api/auth/me", token, nil); code != http.StatusOK {
		t.Errorf("after the member's password changed: expected 200, got %d (%v)", code, body)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE users SET password_changed_at = now() + interval '1 hour' WHERE id = $1`, e.operator.ID); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/projects", "/api/auth/me"} {
		if code, body := do(t, e.r, "GET", path, token, nil); code != http.StatusUnauthorized || errCode(body) != "session_ended" {
			t.Errorf("after the operator's password changed, GET %s: expected 401 session_ended, got %d (%v)", path, code, body)
		}
	}
}
