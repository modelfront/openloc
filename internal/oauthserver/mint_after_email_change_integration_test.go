package oauthserver_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// A grant that began before the user's email changed mints no token pair and
// stores no code, as one older than a password change: the change ends the
// user's connected apps, and an exchange in flight must not bring one back.
func TestIntegrationMintRefusesAGrantOlderThanTheEmailChange(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, q, "MintEmailCo")
	user := testutil.SeedUser(t, q, tenant.ID, "mint@mint-email.test", "pw")
	changed := time.Now().Truncate(time.Second)
	if _, err := pool.Exec(ctx, `UPDATE users SET email_changed_at = $1 WHERE id = $2`, changed, user.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := q.CreateOAuthToken(ctx, mintParams(t, q, tenant.ID, user.ID, changed.Add(-time.Minute))); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("token pair for a grant from before the change: err = %v, want no row", err)
	}
	if _, err := q.CreateOAuthToken(ctx, mintParams(t, q, tenant.ID, user.ID, changed.Add(time.Minute))); err != nil {
		t.Errorf("token pair for a grant from after the change: %v", err)
	}

	client, err := q.CreateOAuthClient(ctx, db.CreateOAuthClientParams{
		ID: "dcr_" + uuid.NewString(), Kind: "dcr", Name: "App",
		RedirectUris: []byte(`["https://app.example.com/callback"]`),
	})
	if err != nil {
		t.Fatal(err)
	}
	store := func(granted time.Time) int64 {
		t.Helper()
		n, err := q.CreateOAuthCode(ctx, db.CreateOAuthCodeParams{
			CodeHash: "c-" + uuid.NewString(), ClientID: client.ID, UserID: user.ID, TenantID: tenant.ID,
			Scope: "read", RedirectUri: "https://app.example.com/callback", CodeChallenge: "challenge",
			ExpiresAt: ts(time.Now().Add(10 * time.Minute)), GrantedAt: ts(granted),
		})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := store(changed.Add(-time.Second)); n != 0 {
		t.Errorf("session from before the change stored %d codes, want 0", n)
	}
	if n := store(changed); n != 1 {
		t.Errorf("session from the second of the change stored %d codes, want 1", n)
	}
}
