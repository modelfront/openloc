package auth_test

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"testing"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

func accountGone(t *testing.T, q db.Querier, u db.User) bool {
	t.Helper()
	_, err := q.GetUser(context.Background(), u.ID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("get user %d: %v", u.ID, err)
	}
	return errors.Is(err, pgx.ErrNoRows)
}

func accountKept(t *testing.T, q db.Querier, u db.User) bool {
	t.Helper()
	got, err := q.GetUser(context.Background(), u.ID)
	return err == nil && got.Email == u.Email && got.IsActive
}

// The owner's delete takes the accounts of the people who belong to no other
// organization, the owner's own included; a person in another organization
// and a platform admin keep theirs. The erased owner's sign-in then fails
// like any unknown address, and their session ends.
func TestIntegrationDeleteTenant_OwnerDeleteErasesPeople(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	org := testutil.SeedTenant(t, q, "Closing Co")
	other := testutil.SeedTenant(t, q, "Staying Co")
	owner := testutil.SeedUserWithRole(t, q, org.ID, "owner@closing.example", "owner-pass", "owner")
	onlyHere := testutil.SeedIdentity(t, q, "only@closing.example")
	testutil.SeedMembership(t, q, onlyHere.ID, org.ID, "linguist")
	elsewhere := testutil.SeedIdentity(t, q, "both@closing.example")
	testutil.SeedMembership(t, q, elsewhere.ID, org.ID, "linguist")
	testutil.SeedMembership(t, q, elsewhere.ID, other.ID, "linguist")
	ops := testutil.SeedIdentity(t, q, "ops@example.com")
	testutil.SeedMembership(t, q, ops.ID, org.ID, "admin")
	router := newSignupRouter(pool, []string{"OPS@example.com"}, &fakeSender{})

	testutil.AssertStatus(t, testutil.DoRequestWithRole(t, router, http.MethodDelete,
		"/api/tenants/current", nil, owner.ID, org.ID, "owner"), http.StatusAccepted)

	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM tenants WHERE id = $1`, org.ID); n != 0 {
		t.Fatalf("organization rows after the delete = %d, want 0", n)
	}
	for name, u := range map[string]db.User{"owner": owner, "member of no other org": onlyHere} {
		if !accountGone(t, q, u) {
			t.Errorf("%s: expected the account erased", name)
		}
	}
	for name, u := range map[string]db.User{"member of another org": elsewhere, "platform admin": ops} {
		if !accountKept(t, q, u) {
			t.Errorf("%s: expected the account kept as it was", name)
		}
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM tenant_delete_people`); n != 0 {
		t.Errorf("%d people still listed, want 0", n)
	}
	if status, body := do(t, router, http.MethodPost, "/api/auth/login", "", map[string]string{
		"email": owner.Email, "password": "owner-pass",
	}); status != http.StatusUnauthorized {
		t.Errorf("sign-in of the erased owner: expected 401, got %d (%v)", status, body)
	}
	if status, body := do(t, router, http.MethodGet, "/api/auth/me", testutil.IdentityJWT(owner.ID), nil); status != http.StatusUnauthorized {
		t.Errorf("the erased owner's session: expected 401, got %d (%v)", status, body)
	}
}

// An operator's "log in as" session never deletes the organization, neither
// as itself nor as the owner: the organization stays as it is and nobody is
// listed for erasing. The owner's own delete still goes through.
func TestIntegrationDeleteTenant_RefusesImpersonation(t *testing.T) {
	e := newPlatformDeleteEnv(t)
	member := testutil.SeedIdentity(t, e.q, "member@example.com")
	testutil.SeedMembership(t, e.q, member.ID, e.org.ID, "linguist")
	ownerID := strconv.FormatInt(e.owner.ID, 10)

	code, body := do(t, e.r, http.MethodPost, orgURL(e.org.ID)+"/login", e.opToken, nil)
	if code != http.StatusOK {
		t.Fatalf("log in as the org: %d (%v)", code, body)
	}
	asOrg, _ := body["token"].(string)
	code, body = do(t, e.r, http.MethodPost, orgURL(e.org.ID)+"/users/"+ownerID+"/login", e.opToken, nil)
	if code != http.StatusOK {
		t.Fatalf("log in as the owner: %d (%v)", code, body)
	}
	data, _ := body["data"].(map[string]any)
	asOwner, _ := data["token"].(string)

	for _, c := range []struct{ name, token string }{
		{"operator as the owner", asOwner},
		{"operator in the org", asOrg},
	} {
		name, token := c.name, c.token
		if token == "" {
			t.Fatalf("%s: no token", name)
		}
		if code, body := do(t, e.r, http.MethodDelete, "/api/tenants/current", token, nil); code != http.StatusForbidden {
			t.Errorf("%s: expected 403, got %d (%v)", name, code, body)
		}
		if got := e.status(t, e.org.ID); got != "approved" {
			t.Errorf("%s: organization status = %q, want approved", name, got)
		}
		if n := testutil.CountRows(t, e.pool, `SELECT count(*) FROM tenant_delete_people`); n != 0 {
			t.Errorf("%s: %d people listed, want 0", name, n)
		}
	}

	if code, body := do(t, e.r, http.MethodDelete, "/api/tenants/current",
		testutil.TestJWTWithRole(e.owner.ID, e.org.ID, "owner"), nil); code != http.StatusAccepted {
		t.Errorf("the owner's own delete: expected 202, got %d (%v)", code, body)
	}
}
