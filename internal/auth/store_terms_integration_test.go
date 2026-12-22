package auth_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// acceptedBy is the user of tenantID's Store Terms record; 0 when it has
// none.
func acceptedBy(t *testing.T, pool *pgxpool.Pool, tenantID int64) int64 {
	t.Helper()
	var userID int64
	err := pool.QueryRow(context.Background(),
		`SELECT COALESCE(max(user_id), 0) FROM store_terms_acceptances WHERE tenant_id = $1`, tenantID).Scan(&userID)
	if err != nil {
		t.Fatal(err)
	}
	return userID
}

// refusedForTheTick: a 400 that names the Store Terms box.
func refusedForTheTick(code int, body string) bool {
	return code == http.StatusBadRequest && strings.Contains(body, `"field":"`+auth.FieldAcceptStoreTerms+`"`)
}

// First-run setup needs the tick, with a password and with a provider; with
// it the owner's yes is the organization's record.
func TestStoreTerms_SetupNeedsTheTick(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := newSetupRouter(pool, tempEnvFile(t), "")

	noTick := map[string]any{"org_name": "Acme", "name": "Ada", "email": "ada@example.com", "password": "first-run-pass"}
	if rec := send(t, router, "POST", "/api/auth/setup", noTick); !refusedForTheTick(rec.Code, rec.Body.String()) {
		t.Fatalf("setup without the tick: %d %s", rec.Code, rec.Body)
	}
	noTickProvider := map[string]any{"org_name": "Acme", "provider": "google", "client_id": "id.apps.example.com", "client_secret": "s"}
	rec := send(t, router, "POST", "/api/auth/setup/provider", noTickProvider)
	if !refusedForTheTick(rec.Code, rec.Body.String()) || responseCookie(rec, "openloc_setup") != nil {
		t.Fatalf("provider setup without the tick: %d %s", rec.Code, rec.Body)
	}
	if n := testutil.CountRows(t, pool, customerOrgs); n != 0 {
		t.Fatalf("an organization was made without the tick (%d)", n)
	}

	noTick["accept_store_terms"] = true
	testutil.AssertStatus(t, send(t, router, "POST", "/api/auth/setup", noTick), http.StatusOK)
	var tenantID, ownerID int64
	if err := pool.QueryRow(context.Background(), `SELECT m.tenant_id, m.user_id FROM memberships m
		JOIN users u ON u.id = m.user_id WHERE u.email = 'ada@example.com'`).Scan(&tenantID, &ownerID); err != nil {
		t.Fatal(err)
	}
	if got := acceptedBy(t, pool, tenantID); got != ownerID {
		t.Fatalf("Store Terms accepted by %d, want the owner %d", got, ownerID)
	}
}

// With Google or Microsoft, the tick rides the setup cookie through the
// provider's sign-in: the owner the provider verifies is the one who
// accepted.
func TestStoreTerms_ProviderSetupRecordsTheTick(t *testing.T) {
	s, cleanup := newSetupOAuth(t, http.StatusOK)
	defer cleanup()
	s.callback("ada@example.com", s.start(t))
	var tenantID, ownerID int64
	if err := s.pool.QueryRow(context.Background(), `SELECT m.tenant_id, m.user_id FROM memberships m
		JOIN users u ON u.id = m.user_id WHERE u.email = 'ada@example.com'`).Scan(&tenantID, &ownerID); err != nil {
		t.Fatal(err)
	}
	if got := acceptedBy(t, s.pool, tenantID); got != ownerID {
		t.Fatalf("Store Terms accepted by %d, want the owner %d", got, ownerID)
	}
}

// Sign-up needs the tick; with it the creator's yes is the organization's
// record. `server create-org` makes one without: it is held until its owner
// accepts.
func TestStoreTerms_SignUpNeedsTheTick(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r := newSignupRouter(pool, nil, &fakeSender{})
	user := testutil.SeedIdentity(t, q, "jane@acme-terms.example")

	code, body := do(t, r, "POST", "/api/auth/orgs", testutil.IdentityJWT(user.ID), map[string]any{})
	if code != http.StatusBadRequest || body["error"].(map[string]any)["field"] != auth.FieldAcceptStoreTerms {
		t.Fatalf("sign-up without the tick: %d %v", code, body)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM tenants WHERE domain = 'acme-terms.example'`); n != 0 {
		t.Fatalf("an organization was made without the tick (%d)", n)
	}

	code, body = do(t, r, "POST", "/api/auth/orgs", testutil.IdentityJWT(user.ID), map[string]any{"accept_store_terms": true})
	if code != http.StatusCreated {
		t.Fatalf("sign-up with the tick: %d %v", code, body)
	}
	tenantID := int64(body["tenant"].(map[string]any)["id"].(float64))
	if got := acceptedBy(t, pool, tenantID); got != user.ID {
		t.Fatalf("Store Terms accepted by %d, want the creator %d", got, user.ID)
	}

	cli, _, err := auth.CreateOrgWithOwner(context.Background(), pool, "Command Line", "cli@example.com", "cli-password-1")
	if err != nil {
		t.Fatal(err)
	}
	if got := acceptedBy(t, pool, cli.ID); got != 0 {
		t.Fatalf("an organization from the command line has a record (user %d)", got)
	}
}

// A vendor organization is made when its admin accepts the invitation, with
// no form to tick: it is held until that admin accepts on the held page.
func TestStoreTerms_VendorOrgFromAnInviteIsHeld(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	h := auth.NewHandler(q, pool, testutil.TestJWTSecret, "http://localhost:5173", true, nil, nil)
	client := testutil.SeedTenant(t, q, "Client Corp")
	owner := testutil.SeedUser(t, q, client.ID, "owner@client.test", "pass")
	inv := seedVendorOrgInvite(t, q, client.ID, owner.ID, "boss@vendor.test", "Vendor Co")
	user := testutil.SeedIdentity(t, q, "boss@vendor.test")
	h.MaterializeMembershipsForTest(testutil.Ctx(), user.ID, "boss@vendor.test", inv.Token)
	vendor := assertVendorOrgAccepted(t, pool, q, inv, user.ID)

	router := apptest.NewTestRouterWithStoreTerms(pool, file.NewMemoryStore(), true)
	rec := testutil.DoRequestWithRole(t, router, "GET", "/api/about", nil, user.ID, vendor.ID, auth.RoleAdmin)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"code":"store_terms_required"`) {
		t.Fatalf("the vendor admin before the yes: %d %s, want held", rec.Code, rec.Body)
	}
	testutil.AssertStatus(t, testutil.DoRequestWithRole(t, router, "POST", "/api/store-terms/accept", nil, user.ID, vendor.ID, auth.RoleAdmin), http.StatusOK)
	if got := acceptedBy(t, pool, vendor.ID); got != user.ID {
		t.Fatalf("Store Terms accepted by %d, want the vendor admin %d", got, user.ID)
	}
	rec = testutil.DoRequestWithRole(t, router, "GET", "/api/store-terms", nil, user.ID, vendor.ID, auth.RoleAdmin)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var st struct {
		Data struct {
			Accepted       bool `json:"accepted"`
			SignInRequired bool `json:"sign_in_required"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &st)
	if !st.Data.Accepted || st.Data.SignInRequired {
		t.Fatalf("the vendor org after the yes = %+v, want accepted and not held", st.Data)
	}
	// A route open to vendor orgs answers again.
	testutil.AssertStatus(t, testutil.DoRequestWithRole(t, router, "GET", "/api/languages", nil, user.ID, vendor.ID, auth.RoleAdmin), http.StatusOK)
}
