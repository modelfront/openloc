package testutil

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/ai"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/oauthserver"
)

// TestJWTSecret is the fixed JWT secret used in integration tests.
const TestJWTSecret = "test-secret-do-not-use-in-production"

// TestAISecretsKey encrypts provider API keys in tests. Shared so the router
// and the model catalog derive the same AES key — different keys would make
// every stored token undecryptable and every model list silently empty.
const TestAISecretsKey = "test-ai-secrets-key"

// TestJWT generates a valid JWT for the given user and tenant.
// Defaults to role "owner" for backwards compatibility with existing tests.
func TestJWT(userID, tenantID int64) string {
	return TestJWTWithRole(userID, tenantID, "owner")
}

// TestJWTWithRole generates a valid JWT with a specific role.
func TestJWTWithRole(userID, tenantID int64, role string) string {
	token, err := auth.GenerateToken(userID, tenantID, role, TestJWTSecret, time.Hour)
	if err != nil {
		panic("testutil: failed to generate test JWT: " + err.Error())
	}
	return token
}

// TestJWTSignedIn is TestJWTWithRole for a session signed in with method
// (auth.SignInPassword, auth.SignInTwoStep, auth.SignInGoogle, ...), for the
// sign-in rules.
func TestJWTSignedIn(userID, tenantID int64, role, method string) string {
	token, err := auth.GenerateTokenSince(auth.NewSession(context.Background(), method), userID, tenantID, role, TestJWTSecret, time.Hour)
	if err != nil {
		panic("testutil: failed to generate test JWT: " + err.Error())
	}
	return token
}

// AuthHeader returns a Bearer token header value for the given user and tenant.
func AuthHeader(userID, tenantID int64) string {
	return "Bearer " + TestJWT(userID, tenantID)
}

// IdentityJWT generates an identity-scoped token (no org selected) — the shape
// a user holds before/without an org, used by the org picker + self-serve
// signup.
func IdentityJWT(userID int64) string {
	token, err := auth.GenerateIdentityToken(userID, TestJWTSecret)
	if err != nil {
		panic("testutil: failed to generate identity JWT: " + err.Error())
	}
	return token
}

// IdentityAuthHeader returns a Bearer header carrying an identity-scoped token.
func IdentityAuthHeader(userID int64) string {
	return "Bearer " + IdentityJWT(userID)
}

// AuthHeaderWithRole returns a Bearer token header with a specific role.
func AuthHeaderWithRole(userID, tenantID int64, role string) string {
	return "Bearer " + TestJWTWithRole(userID, tenantID, role)
}

// SeedAPIToken creates a personal access token for the given user in
// the given org and returns the PLAINTEXT token, which is the only thing a
// client can present. Mirrors what HandleCreateAPIToken does, so tests exercise
// the same hash-and-store path the product uses.
//
// capability is "read" or "write"; lifetime is a positive duration (pass a
// negative one to seed an already-expired token).
func SeedAPIToken(t testing.TB, q db.Querier, tenantID, userID int64, capability string, lifetime time.Duration) string {
	t.Helper()
	raw, hash, prefix, err := auth.GeneratePAT()
	if err != nil {
		t.Fatalf("testutil: generate PAT: %v", err)
	}
	if _, err := q.CreateAPIToken(context.Background(), db.CreateAPITokenParams{
		TenantID:   tenantID,
		UserID:     userID,
		Name:       "test-token",
		TokenHash:  hash,
		Prefix:     prefix,
		Capability: capability,
		ExpiresAt:  pgtype.Timestamptz{Time: time.Now().Add(lifetime), Valid: true},
	}); err != nil {
		t.Fatalf("testutil: create api token: %v", err)
	}
	return raw
}

// SeedOAuthToken stores an OAuth grant for (tenant, user) with the given
// scope ("read" | "write") from a client named "ChatGPT", and returns the raw
// access token — the credential Claude or ChatGPT presents on /mcp.
func SeedOAuthToken(t testing.TB, q db.Querier, tenantID, userID int64, scope string) string {
	t.Helper()
	ctx := context.Background()
	client, err := q.CreateOAuthClient(ctx, db.CreateOAuthClientParams{
		ID: "dcr_" + uuid.NewString(), Kind: "dcr", Name: "ChatGPT",
		RedirectUris: []byte(`["https://chatgpt.com/connector_platform_oauth_redirect"]`),
	})
	if err != nil {
		t.Fatalf("testutil: create oauth client: %v", err)
	}
	access, accessHash, err := oauthserver.GenerateAccessToken()
	if err != nil {
		t.Fatalf("testutil: generate oauth token: %v", err)
	}
	now := time.Now()
	if _, err := q.CreateOAuthToken(ctx, db.CreateOAuthTokenParams{
		FamilyID:         pgtype.UUID{Bytes: uuid.New(), Valid: true},
		ClientID:         client.ID,
		UserID:           userID,
		TenantID:         tenantID,
		Scope:            scope,
		AccessTokenHash:  accessHash,
		RefreshTokenHash: "seed-refresh-" + uuid.NewString(),
		AccessExpiresAt:  pgtype.Timestamptz{Time: now.Add(time.Hour), Valid: true},
		RefreshExpiresAt: pgtype.Timestamptz{Time: now.Add(24 * time.Hour), Valid: true},
		GrantedAt:        pgtype.Timestamptz{Time: now, Valid: true},
	}); err != nil {
		t.Fatalf("testutil: create oauth token: %v", err)
	}
	return access
}

// FakeKeyLoader reports a usable credential for every token row the tenant has
// at a vendor, without decrypting any of them. Seeded tokens carry opaque
// placeholder ciphertext, so the real loader would reject them — and "which keys
// does this tenant have" is all the catalog needs to answer.
type FakeKeyLoader struct{ q db.Querier }

func (l FakeKeyLoader) KeysFor(ctx context.Context, tenantID int64, provider string) ([]ai.Credential, error) {
	rows, err := l.q.ListVendorTokenKeys(ctx, db.ListVendorTokenKeysParams{TenantID: tenantID, Provider: provider})
	if err != nil || len(rows) == 0 {
		return nil, ai.ErrNoCredential
	}
	out := make([]ai.Credential, len(rows))
	for i, row := range rows {
		out[i] = ai.Credential{TokenID: row.ID, APIKey: "test-key", BaseURL: row.BaseUrl, Ciphertext: row.ApiKeyEncrypted}
	}
	return out, nil
}

// TestAICatalog is the model catalog the test router wires: real cache, fake
// integrations (FakeEngines). A tenant that connected a key sees models; one
// that hasn't sees none, the same as production.
func TestAICatalog(pool *pgxpool.Pool) *ai.Catalog {
	return TestAICatalogWith(pool, &FakeEngines{})
}

// TestAICatalogWith is TestAICatalog with a caller-supplied integrations double.
func TestAICatalogWith(pool *pgxpool.Pool, engines ai.Engines) *ai.Catalog {
	return ai.NewCatalog(engines, FakeKeyLoader{q: db.New(pool)}, ai.DefaultModelLimit).WithKeyStatus(db.New(pool))
}
