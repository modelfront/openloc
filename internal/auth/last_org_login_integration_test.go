package auth_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// A sign-in with several orgs opens the org the person entered last, as long
// as they can still enter it; otherwise it shows the org picker.
func TestIntegrationLogin_OpensLastOrg(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := newSignupRouter(pool, nil, nil)
	ctx := context.Background()

	tenantA := testutil.SeedTenant(t, q, "LastOrgA")
	tenantB := testutil.SeedTenant(t, q, "LastOrgB")
	user := testutil.SeedUser(t, q, tenantA.ID, "lastorg@test.com", "hunter2boat")
	testutil.SeedMembership(t, q, user.ID, tenantB.ID, "admin")
	creds := map[string]string{"email": "lastorg@test.com", "password": "hunter2boat"}

	setLast := func(t *testing.T, tenantID int64) {
		t.Helper()
		if err := q.SetLastTenant(ctx, db.SetLastTenantParams{ID: user.ID, LastTenantID: &tenantID}); err != nil {
			t.Fatalf("SetLastTenant: %v", err)
		}
	}
	login := func(t *testing.T) map[string]any {
		t.Helper()
		status, body := do(t, router, http.MethodPost, "/api/auth/login", "", creds)
		if status != http.StatusOK {
			t.Fatalf("login: want 200, got %d (%v)", status, body)
		}
		return body
	}
	wantPicker := func(t *testing.T, body map[string]any) {
		t.Helper()
		if body["needs_org_selection"] != true {
			t.Fatalf("want the org picker, got %v", body)
		}
	}

	t.Run("opens the org entered last", func(t *testing.T) {
		setLast(t, tenantB.ID)
		body := login(t)
		if body["needs_org_selection"] != false {
			t.Fatalf("want a direct landing, got %v", body)
		}
		token, _ := body["token"].(string)
		claims, err := auth.ValidateToken(token, testutil.TestJWTSecret)
		if err != nil {
			t.Fatalf("token does not validate: %v", err)
		}
		if claims.TenantID != tenantB.ID || claims.Role != "admin" {
			t.Errorf("token for tenant %d role %q, want tenant %d role admin", claims.TenantID, claims.Role, tenantB.ID)
		}
	})

	t.Run("no org entered yet shows the picker", func(t *testing.T) {
		if _, err := pool.Exec(ctx, `UPDATE users SET last_tenant_id = NULL WHERE id = $1`, user.ID); err != nil {
			t.Fatalf("clear last tenant: %v", err)
		}
		wantPicker(t, login(t))
	})

	t.Run("disabled access to the last org shows the picker", func(t *testing.T) {
		setLast(t, tenantB.ID)
		if _, err := pool.Exec(ctx,
			`UPDATE memberships SET disabled_at = now(), disabled_reason = 'offboarded' WHERE user_id = $1 AND tenant_id = $2`,
			user.ID, tenantB.ID); err != nil {
			t.Fatalf("disable membership: %v", err)
		}
		wantPicker(t, login(t))
		if _, err := q.EnableMembership(ctx, db.EnableMembershipParams{UserID: user.ID, TenantID: tenantB.ID}); err != nil {
			t.Fatalf("enable membership: %v", err)
		}
	})

	t.Run("left the last org shows the picker", func(t *testing.T) {
		tenantC := testutil.SeedTenant(t, q, "LastOrgC")
		testutil.SeedMembership(t, q, user.ID, tenantC.ID, "owner")
		setLast(t, tenantC.ID)
		if err := q.DeleteMembership(ctx, db.DeleteMembershipParams{UserID: user.ID, TenantID: tenantC.ID}); err != nil {
			t.Fatalf("DeleteMembership: %v", err)
		}
		wantPicker(t, login(t))
	})

	// An invite accepted at sign-in opens the invited org, not the last one,
	// and the invited org becomes the last org.
	wantLanding := func(t *testing.T, body map[string]any, tenantID int64) {
		t.Helper()
		if body["needs_org_selection"] != false {
			t.Fatalf("want a direct landing, got %v", body)
		}
		token, _ := body["token"].(string)
		claims, err := auth.ValidateToken(token, testutil.TestJWTSecret)
		if err != nil {
			t.Fatalf("token does not validate: %v", err)
		}
		if claims.TenantID != tenantID {
			t.Errorf("token for tenant %d, want the invited org %d", claims.TenantID, tenantID)
		}
		u, err := q.GetUser(ctx, user.ID)
		if err != nil {
			t.Fatalf("GetUser: %v", err)
		}
		if u.LastTenantID == nil || *u.LastTenantID != tenantID {
			t.Errorf("last_tenant_id is not the invited org %d", tenantID)
		}
	}

	t.Run("an accepted member invite opens the invited org", func(t *testing.T) {
		setLast(t, tenantA.ID)
		inviting := testutil.SeedTenant(t, q, "LastOrgInviting")
		owner := testutil.SeedUser(t, q, inviting.ID, "owner@lastorg-inviting.test", "hunter2boat")
		seedInvite(t, q, inviting.ID, owner.ID, user.Email, auth.RoleAdmin, 24*time.Hour)
		wantLanding(t, login(t), inviting.ID)
	})

	t.Run("an accepted vendor-org invite opens the new vendor org", func(t *testing.T) {
		setLast(t, tenantA.ID)
		client := testutil.SeedTenant(t, q, "LastOrgClient")
		owner := testutil.SeedUser(t, q, client.ID, "owner@lastorg-client.test", "hunter2boat")
		seedVendorOrgInvite(t, q, client.ID, owner.ID, user.Email, "LastOrg Vendor")
		body := login(t)
		vendors := vendorOrgsOf(t, pool, client.ID)
		if len(vendors) != 1 {
			t.Fatalf("want 1 vendor org, got %d", len(vendors))
		}
		wantLanding(t, body, vendors[0].ID)
	})

	t.Run("an invite accepted at password reset opens the invited org", func(t *testing.T) {
		setLast(t, tenantA.ID)
		inviting := testutil.SeedTenant(t, q, "LastOrgResetInviting")
		owner := testutil.SeedUser(t, q, inviting.ID, "owner@lastorg-reset.test", "hunter2boat")
		seedInvite(t, q, inviting.ID, owner.ID, user.Email, auth.RoleAdmin, 24*time.Hour)
		raw, err := testutil.RandomToken()
		if err != nil {
			t.Fatalf("token: %v", err)
		}
		if _, err := q.CreatePasswordResetToken(ctx, db.CreatePasswordResetTokenParams{
			UserID: user.ID, TokenHash: auth.HashPAT(raw),
			ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
		}); err != nil {
			t.Fatalf("seed reset token: %v", err)
		}
		status, body := do(t, router, http.MethodPost, "/api/auth/reset-password", "", map[string]string{"token": raw, "password": "Hunter2-boat"})
		if status != http.StatusOK {
			t.Fatalf("reset: want 200, got %d (%v)", status, body)
		}
		wantLanding(t, body, inviting.ID)
	})
}

// A new account made from an invite link opens the link's org, even when a
// second invite for the same email is accepted with it.
func TestIntegrationAcceptInvite_OpensTheLinkOrg(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := newSignupRouter(pool, nil, nil)
	ctx := context.Background()
	b := testutil.SeedTenant(t, q, "AcceptLinkB")
	c := testutil.SeedTenant(t, q, "AcceptLinkC")
	ownerB := testutil.SeedUser(t, q, b.ID, "owner@acceptlink-b.test", "hunter2boat")
	ownerC := testutil.SeedUser(t, q, c.ID, "owner@acceptlink-c.test", "hunter2boat")
	const email = "acceptlink@test.com"
	seedInvite(t, q, c.ID, ownerC.ID, email, auth.RoleAdmin, 24*time.Hour)
	link := seedInvite(t, q, b.ID, ownerB.ID, email, auth.RoleAdmin, 24*time.Hour)

	status, body := do(t, router, http.MethodPost, "/api/auth/accept-invite", "", map[string]string{"token": link.Token, "password": "Hunter2-boat"})
	if status != http.StatusOK || body["needs_org_selection"] != false {
		t.Fatalf("accept: want a direct landing, got %d %v", status, body)
	}
	token, _ := body["token"].(string)
	claims, err := auth.ValidateToken(token, testutil.TestJWTSecret)
	if err != nil {
		t.Fatalf("token does not validate: %v", err)
	}
	if claims.TenantID != b.ID {
		t.Errorf("token for tenant %d, want the invite link's org %d", claims.TenantID, b.ID)
	}
	user, err := q.GetUserByEmail(ctx, email)
	if err != nil {
		t.Fatalf("GetUserByEmail: %v", err)
	}
	if user.LastTenantID == nil || *user.LastTenantID != b.ID {
		t.Errorf("last_tenant_id is not the invite link's org %d", b.ID)
	}
}

// A Google or Microsoft sign-in with several orgs opens the org entered last,
// with a token for it; with none entered yet it lands on the org picker.
func TestIntegrationOAuthSignIn_OpensLastOrg(t *testing.T) {
	o, cleanup := newOAuthEnv(t)
	defer cleanup()
	ctx := context.Background()
	a := testutil.SeedTenant(t, o.q, "OAuthLastA")
	b := testutil.SeedTenant(t, o.q, "OAuthLastB")
	user := testutil.SeedUserWithRole(t, o.q, a.ID, "oauthlast@test.com", "pw", auth.RoleOwner)
	testutil.SeedMembership(t, o.q, user.ID, b.ID, auth.RoleLinguist)

	rec := o.finishSignInRec(o.startSignIn(url.Values{}), user.Email)
	if got := rec.Header().Get("Location"); got != appBase+"/select-org" {
		t.Errorf("no org entered yet: landed on %q, want the picker", got)
	}

	if err := o.q.SetLastTenant(ctx, db.SetLastTenantParams{ID: user.ID, LastTenantID: &b.ID}); err != nil {
		t.Fatalf("SetLastTenant: %v", err)
	}
	rec = o.finishSignInRec(o.startSignIn(url.Values{}), user.Email)
	if got := rec.Header().Get("Location"); got != appBase+"/" {
		t.Errorf("last org set: landed on %q, want the app", got)
	}
	claims, err := auth.ValidateToken(cookieValue(rec, "openloc_token"), testutil.TestJWTSecret)
	if err != nil {
		t.Fatalf("session cookie does not validate: %v", err)
	}
	if claims.TenantID != b.ID || claims.Role != auth.RoleLinguist {
		t.Errorf("token for tenant %d role %q, want tenant %d role %s", claims.TenantID, claims.Role, b.ID, auth.RoleLinguist)
	}
}

// Listing orgs inside the app accepts a pending invite but keeps the last org:
// only a sign-in opens the invited org.
func TestIntegrationListOrgs_KeepsLastOrg(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := newSignupRouter(pool, nil, nil)
	ctx := context.Background()
	a := testutil.SeedTenant(t, q, "ListKeepA")
	b := testutil.SeedTenant(t, q, "ListKeepB")
	user := testutil.SeedUser(t, q, a.ID, "listkeep@test.com", "hunter2boat")
	owner := testutil.SeedUser(t, q, b.ID, "owner@listkeep-b.test", "hunter2boat")
	seedInvite(t, q, b.ID, owner.ID, user.Email, auth.RoleAdmin, 24*time.Hour)
	if err := q.SetLastTenant(ctx, db.SetLastTenantParams{ID: user.ID, LastTenantID: &a.ID}); err != nil {
		t.Fatalf("SetLastTenant: %v", err)
	}

	rec := testutil.DoRequest(t, router, http.MethodGet, "/api/auth/orgs", nil, user.ID, a.ID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if orgs := testutil.DecodeData[[]db.ListMembershipsWithTenantRow](t, rec); len(orgs) != 2 {
		t.Fatalf("want the invite accepted (2 orgs), got %d", len(orgs))
	}
	u, err := q.GetUser(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if u.LastTenantID == nil || *u.LastTenantID != a.ID {
		t.Errorf("last_tenant_id moved off the org in use %d", a.ID)
	}
}

// A Google or Microsoft sign-in from an invite link opens the link's org, even
// when another invite for the same email is accepted in the same sign-in.
func TestIntegrationOAuthSignIn_InviteLinkOrgWins(t *testing.T) {
	o, cleanup := newOAuthEnv(t)
	defer cleanup()
	ctx := context.Background()
	a := testutil.SeedTenant(t, o.q, "LinkWinsA")
	b := testutil.SeedTenant(t, o.q, "LinkWinsB")
	c := testutil.SeedTenant(t, o.q, "LinkWinsC")
	user := testutil.SeedUserWithRole(t, o.q, a.ID, "linkwins@test.com", "pw", auth.RoleOwner)
	ownerB := testutil.SeedUser(t, o.q, b.ID, "owner@linkwins-b.test", "pw")
	ownerC := testutil.SeedUser(t, o.q, c.ID, "owner@linkwins-c.test", "pw")
	link := seedInvite(t, o.q, b.ID, ownerB.ID, user.Email, auth.RoleAdmin, 24*time.Hour)
	seedInvite(t, o.q, c.ID, ownerC.ID, user.Email, auth.RoleAdmin, 24*time.Hour)
	if err := o.q.SetLastTenant(ctx, db.SetLastTenantParams{ID: user.ID, LastTenantID: &a.ID}); err != nil {
		t.Fatalf("SetLastTenant: %v", err)
	}

	rec := o.finishSignInRec(o.startSignIn(url.Values{"invite": {link.Token}}), user.Email)
	if got := rec.Header().Get("Location"); got != appBase+"/" {
		t.Fatalf("landed on %q, want the app", got)
	}
	claims, err := auth.ValidateToken(cookieValue(rec, "openloc_token"), testutil.TestJWTSecret)
	if err != nil {
		t.Fatalf("session cookie does not validate: %v", err)
	}
	if claims.TenantID != b.ID {
		t.Errorf("token for tenant %d, want the invite link's org %d", claims.TenantID, b.ID)
	}
	u, err := o.q.GetUser(ctx, user.ID)
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if u.LastTenantID == nil || *u.LastTenantID != b.ID {
		t.Errorf("last_tenant_id is not the invite link's org %d", b.ID)
	}
}
