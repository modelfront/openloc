package auth_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// A password reset disconnects the user's connected apps in every org: each
// signs in again. Access keys the user made by hand, and other people's
// connected apps, stay.
func TestPasswordReset_RevokesTheUsersConnectedApps(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	sender := &fakeSender{}
	router := newSignupRouter(pool, nil, sender)
	tenant := testutil.SeedTenant(t, q, "Reset Apps Corp")
	other := testutil.SeedTenant(t, q, "Reset Apps Other")
	user := testutil.SeedUser(t, q, tenant.ID, "apps@reset-apps.test", "old-password-1")
	testutil.SeedMembership(t, q, user.ID, other.ID, "linguist")
	colleague := testutil.SeedUser(t, q, tenant.ID, "colleague@reset-apps.test", "pw-colleague-1")

	testutil.SeedOAuthToken(t, q, tenant.ID, user.ID, "write")
	testutil.SeedOAuthToken(t, q, other.ID, user.ID, "read")
	testutil.SeedOAuthToken(t, q, tenant.ID, colleague.ID, "write")
	testutil.SeedAPIToken(t, q, tenant.ID, user.ID, "write", time.Hour)
	client, err := q.CreateOAuthClient(ctx, db.CreateOAuthClientParams{
		ID: "dcr_" + uuid.NewString(), Kind: "dcr", Name: "App",
		RedirectUris: []byte(`["https://app.example.com/callback"]`),
	})
	if err != nil {
		t.Fatal(err)
	}
	for hash, userID := range map[string]int64{"code-user": user.ID, "code-colleague": colleague.ID} {
		if n, err := q.CreateOAuthCode(ctx, db.CreateOAuthCodeParams{
			CodeHash: hash, ClientID: client.ID, UserID: userID, TenantID: tenant.ID, Scope: "read",
			RedirectUri: "https://app.example.com/callback", CodeChallenge: "challenge",
			ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(10 * time.Minute), Valid: true},
			GrantedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
		}); err != nil || n != 1 {
			t.Fatalf("seed code: %d, %v", n, err)
		}
	}
	codes := func(userID int64) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM oauth_auth_codes WHERE user_id = $1`, userID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	live := func(table string, userID int64) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE user_id = $1 AND revoked_at IS NULL`, userID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if got := live("oauth_tokens", user.ID); got != 2 {
		t.Fatalf("connected apps before the reset = %d, want 2", got)
	}

	if status, _ := do(t, router, "POST", "/api/auth/forgot-password", "", map[string]string{"email": "apps@reset-apps.test"}); status != http.StatusOK {
		t.Fatalf("forgot: %d", status)
	}
	sender.mu.Lock()
	match := resetLinkRe.FindStringSubmatch(sender.sent[0].Body)
	sender.mu.Unlock()
	if match == nil {
		t.Fatal("no reset link in the email")
	}
	if status, body := do(t, router, "POST", "/api/auth/reset-password", "", map[string]string{
		"token": match[1], "password": "new-password-9",
	}); status != http.StatusOK {
		t.Fatalf("reset: %d (%v)", status, body)
	}

	if got := live("oauth_tokens", user.ID); got != 0 {
		t.Errorf("connected apps after the reset = %d, want 0", got)
	}
	if got := live("oauth_tokens", colleague.ID); got != 1 {
		t.Errorf("a colleague's connected apps = %d, want 1", got)
	}
	if got := live("api_tokens", user.ID); got != 1 {
		t.Errorf("the user's access keys = %d, want 1", got)
	}
	if got := codes(user.ID); got != 0 {
		t.Errorf("the user's unredeemed codes = %d, want 0", got)
	}
	if got := codes(colleague.ID); got != 1 {
		t.Errorf("a colleague's unredeemed codes = %d, want 1", got)
	}
}
