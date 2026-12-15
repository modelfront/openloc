package oauthserver_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/oauthserver"
	"openloc/internal/testutil"
)

func ts(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

// mintParams is a token pair for (tenant, user) whose grant began at granted.
func mintParams(t *testing.T, q db.Querier, tenantID, userID int64, granted time.Time) db.CreateOAuthTokenParams {
	t.Helper()
	client, err := q.CreateOAuthClient(context.Background(), db.CreateOAuthClientParams{
		ID: "dcr_" + uuid.NewString(), Kind: "dcr", Name: "App",
		RedirectUris: []byte(`["https://app.example.com/callback"]`),
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	return db.CreateOAuthTokenParams{
		FamilyID: pgtype.UUID{Bytes: uuid.New(), Valid: true}, ClientID: client.ID,
		UserID: userID, TenantID: tenantID, Scope: "read",
		AccessTokenHash: "a-" + uuid.NewString(), RefreshTokenHash: "r-" + uuid.NewString(),
		AccessExpiresAt: ts(now.Add(time.Hour)), RefreshExpiresAt: ts(now.Add(24 * time.Hour)),
		GrantedAt: ts(granted),
	}
}

// A grant that began before the user's password changed mints nothing; one
// that began after it, or for a user who never changed it, mints.
func TestIntegrationMintRefusesAGrantOlderThanThePassword(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, q, "MintCo")
	user := testutil.SeedUser(t, q, tenant.ID, "mint@mint.test", "pw")
	changed := time.Now().Truncate(time.Millisecond)

	if _, err := q.CreateOAuthToken(ctx, mintParams(t, q, tenant.ID, user.ID, changed.Add(-time.Minute))); err != nil {
		t.Fatalf("no password change yet: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET password_changed_at = $1 WHERE id = $2`, changed, user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateOAuthToken(ctx, mintParams(t, q, tenant.ID, user.ID, changed.Add(-time.Minute))); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("grant from before the change: err = %v, want no row", err)
	}
	if _, err := q.CreateOAuthToken(ctx, mintParams(t, q, tenant.ID, user.ID, changed.Add(time.Minute))); err != nil {
		t.Fatalf("grant from after the change: %v", err)
	}
}

// A mint that meets a password reset in progress waits for it and then mints
// nothing: the reset's revoke and the new pair cannot pass each other.
func TestIntegrationMintWaitsForAResetInProgress(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, q, "MintRaceCo")
	user := testutil.SeedUser(t, q, tenant.ID, "race@mint.test", "pw")
	params := mintParams(t, q, tenant.ID, user.ID, time.Now().Add(-time.Minute))

	reset, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer reset.Rollback(ctx)
	if _, err := reset.Exec(ctx, `UPDATE users SET password_changed_at = now() WHERE id = $1`, user.ID); err != nil {
		t.Fatal(err)
	}

	minted := make(chan error, 1)
	go func() {
		_, err := q.CreateOAuthToken(ctx, params)
		minted <- err
	}()

	// The mint is queued behind the reset's row lock.
	deadline := time.Now().Add(15 * time.Second)
	for {
		var waiting int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting == 1 {
			break
		}
		select {
		case err := <-minted:
			t.Fatalf("the mint did not wait for the reset: err = %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the mint never queued behind the reset")
		}
		time.Sleep(5 * time.Millisecond)
	}

	if err := reset.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-minted:
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("mint after the reset committed: err = %v, want no row", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the mint never returned")
	}
	var live int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM oauth_tokens WHERE user_id = $1`, user.ID).Scan(&live); err != nil {
		t.Fatal(err)
	}
	if live != 0 {
		t.Fatalf("tokens after the reset = %d, want 0", live)
	}
}

// Rotating a pair that was revoked since it was read revokes nothing, which
// tells the caller to mint nothing.
func TestIntegrationRevokeReportsAnAlreadyRevokedPair(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, q, "RotateCo")
	user := testutil.SeedUser(t, q, tenant.ID, "rotate@mint.test", "pw")
	row, err := q.CreateOAuthToken(ctx, mintParams(t, q, tenant.ID, user.ID, time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	if n, err := q.RevokeOAuthToken(ctx, row.ID); err != nil || n != 1 {
		t.Fatalf("first revoke = %d, %v; want 1", n, err)
	}
	if n, err := q.RevokeOAuthToken(ctx, row.ID); err != nil || n != 0 {
		t.Fatalf("second revoke = %d, %v; want 0", n, err)
	}
}

// waitForOneLockWaiter returns once one session of the test database waits
// on a lock; early ends the wait when the request returned without waiting.
func waitForOneLockWaiter(t *testing.T, pool *pgxpool.Pool, early <-chan struct{}) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		var waiting int
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting == 1 {
			return
		}
		select {
		case <-early:
			t.Fatal("the request did not wait for the open transaction")
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the request never queued behind the open transaction")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A consent approved while a password reset is in progress waits for it and
// stores no code: the grant has the session's issue time, which is older than
// the new password, although the approval itself is newer.
func TestIntegrationConsentWaitsForAResetInProgress(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	old := time.Now().Add(-time.Minute)
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, auth.Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt: jwt.NewNumericDate(old), ExpiresAt: jwt.NewNumericDate(old.Add(time.Hour)),
		},
		TenantID: f.tenantA.ID, UserID: f.owner.ID, Role: "owner", Scope: auth.ScopeTenant,
	}).SignedString([]byte(jwtSecret))
	if err != nil {
		t.Fatal(err)
	}
	session := map[string]string{"Authorization": "Bearer " + tok}

	q := url.Values{
		"client_id": {f.clientID}, "redirect_uri": {f.redirect},
		"response_type": {"code"}, "state": {"xyz"}, "scope": {"read"},
		"code_challenge": {oauthserver.PKCEChallengeForTest(verifier)}, "code_challenge_method": {"S256"},
	}
	page := f.do("GET", "/oauth/authorize?"+q.Encode(), nil, session)
	m := csrfRe.FindStringSubmatch(page.Body.String())
	if page.Code != http.StatusOK || m == nil {
		t.Fatalf("consent GET: %d", page.Code)
	}
	form := cloneValues(q)
	form.Set("csrf", m[1])
	form.Set("decision", "approve")
	form.Set("tenant_id", fmt.Sprint(f.tenantA.ID))

	reset, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer reset.Rollback(ctx)
	if _, err := reset.Exec(ctx, `UPDATE users SET password_changed_at = now() - interval '10 seconds' WHERE id = $1`, f.owner.ID); err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	var rec *httptest.ResponseRecorder
	go func() {
		defer close(done)
		rec = f.do("POST", "/oauth/authorize", strings.NewReader(form.Encode()), session)
	}()
	waitForOneLockWaiter(t, f.pool, done)
	if err := reset.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("the consent never returned")
	}

	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil || rec.Code != http.StatusFound || loc.Query().Get("error") != "access_denied" || loc.Query().Get("code") != "" {
		t.Errorf("consent after the reset: %d %s, want a redirect with error=access_denied and no code", rec.Code, rec.Header().Get("Location"))
	}
	var codes int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM oauth_auth_codes WHERE user_id = $1`, f.owner.ID).Scan(&codes); err != nil {
		t.Fatal(err)
	}
	if codes != 0 {
		t.Errorf("codes stored = %d, want 0", codes)
	}
}

// A refresh whose pair is revoked between its lookup and its rotation mints
// no successor.
func TestIntegrationRefreshOfAPairRevokedMeanwhileMintsNothing(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	tp, _ := f.exchange(f.authorize("read", f.tenantA.ID), verifier)

	revoke, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer revoke.Rollback(ctx)
	if _, err := revoke.Exec(ctx, `UPDATE oauth_tokens SET revoked_at = now() WHERE user_id = $1`, f.owner.ID); err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	var rec *httptest.ResponseRecorder
	go func() {
		defer close(done)
		rec = f.do("POST", "/oauth/token", strings.NewReader(url.Values{
			"grant_type": {"refresh_token"}, "refresh_token": {tp.Refresh}, "client_id": {f.clientID},
		}.Encode()), nil)
	}()
	waitForOneLockWaiter(t, f.pool, done)
	if err := revoke.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("the refresh never returned")
	}

	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_grant") {
		t.Errorf("refresh of a pair revoked meanwhile: %d %s, want 400 invalid_grant", rec.Code, rec.Body.String())
	}
	var pairs int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM oauth_tokens WHERE user_id = $1`, f.owner.ID).Scan(&pairs); err != nil {
		t.Fatal(err)
	}
	if pairs != 1 {
		t.Errorf("pairs for the user = %d, want 1 (no successor)", pairs)
	}
}

// A code is stored only for a session that began no earlier than the user's
// password; a session from the same second as the change counts as after it,
// since a session's issue time has whole seconds.
func TestIntegrationCodeRefusesASessionOlderThanThePassword(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, q, "CodeCo")
	user := testutil.SeedUser(t, q, tenant.ID, "code@mint.test", "pw")
	client, err := q.CreateOAuthClient(ctx, db.CreateOAuthClientParams{
		ID: "dcr_" + uuid.NewString(), Kind: "dcr", Name: "App",
		RedirectUris: []byte(`["https://app.example.com/callback"]`),
	})
	if err != nil {
		t.Fatal(err)
	}
	second := time.Now().Truncate(time.Second)
	if _, err := pool.Exec(ctx, `UPDATE users SET password_changed_at = $1 WHERE id = $2`, second.Add(300*time.Millisecond), user.ID); err != nil {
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
	if n := store(second.Add(-time.Second)); n != 0 {
		t.Errorf("session from before the change stored %d codes, want 0", n)
	}
	if n := store(second); n != 1 {
		t.Errorf("session from the second of the change stored %d codes, want 1", n)
	}
}

// After the user's password changes, the token endpoint gives no pair for a
// code or a refresh token from before it, even when nothing revoked them.
func TestIntegrationOAuthTokenEndpointRefusesGrantsOlderThanThePassword(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	tp, _ := f.exchange(f.authorize("read", f.tenantA.ID), verifier)
	code := f.authorize("read", f.tenantA.ID)

	// The grants began an hour ago and the password changed half an hour ago,
	// so only the stored grant time can refuse them: the present is after both.
	for _, stmt := range []string{
		`UPDATE oauth_tokens SET granted_at = now() - interval '1 hour' WHERE user_id = $1`,
		`UPDATE oauth_auth_codes SET granted_at = now() - interval '1 hour' WHERE user_id = $1`,
		`UPDATE users SET password_changed_at = now() - interval '30 minutes' WHERE id = $1`,
	} {
		if _, err := f.pool.Exec(ctx, stmt, f.owner.ID); err != nil {
			t.Fatal(err)
		}
	}

	rec := f.do("POST", "/oauth/token", strings.NewReader(url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {tp.Refresh}, "client_id": {f.clientID},
	}.Encode()), nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_grant") {
		t.Errorf("refresh after the password change: %d %s, want 400 invalid_grant", rec.Code, rec.Body.String())
	}
	if _, rec := f.exchange(code, verifier); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_grant") {
		t.Errorf("code exchange after the password change: %d %s, want 400 invalid_grant", rec.Code, rec.Body.String())
	}
	var live int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM oauth_tokens WHERE user_id = $1 AND revoked_at IS NULL`, f.owner.ID).Scan(&live); err != nil {
		t.Fatal(err)
	}
	if live != 0 {
		t.Errorf("live pairs after the password change = %d, want 0", live)
	}
}
