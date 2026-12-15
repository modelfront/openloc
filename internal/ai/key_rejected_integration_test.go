package ai_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-chi/chi/v5"

	"openloc/internal/ai"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// rejectedKeyFixture is a tenant with one key of provider. A Claude key's
// integration refuses it while reject is set and lists models otherwise; a
// DeepL key is never called by the page, so only what a test records shows.
// The key sits on a local endpoint that accepts every key, so a live DeepL
// check never leaves the machine.
type rejectedKeyFixture struct {
	q        db.Querier
	provider string
	router   chi.Router
	catalog  *ai.Catalog
	tenant   db.Tenant
	owner    db.User
	token    db.AiVendorToken
	reject   atomic.Bool
}

func newRejectedKeyFixture(t *testing.T, provider string) *rejectedKeyFixture {
	t.Helper()
	return newRejectedKeyFixtureAt(t, provider, "")
}

// newRejectedKeyFixtureAt is newRejectedKeyFixture with the key on base; ""
// is a local stub that answers 200.
func newRejectedKeyFixtureAt(t *testing.T, provider, base string) *rejectedKeyFixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	f := &rejectedKeyFixture{q: q, provider: provider}
	f.catalog = testutil.TestAICatalogWith(pool, newModelEngines(func(extension.EngineKey) bool { return f.reject.Load() }))
	f.router = apptest.NewTestRouterWithCatalog(pool, nil, "", f.catalog)
	f.tenant = testutil.SeedTenant(t, q, "RejectedKey")
	f.owner = testutil.SeedUserWithRole(t, q, f.tenant.ID, "owner@rejected.test", "pass", "owner")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	if base == "" {
		base = srv.URL
	}
	f.token = testutil.SeedAIVendorTokenBase(t, q, f.tenant.ID, provider, "prod", "ENC(whatever)", base)
	return f
}

type keyState struct {
	RejectedAt     string `json:"rejected_at"`
	RejectedReason string `json:"rejected_reason"`
}

// keyState reads the token as the Integrations page does, and the raw body.
func (f *rejectedKeyFixture) keyState(t *testing.T) (keyState, string) {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, f.router, "GET", "/api/ai/vendors", nil, f.owner.ID, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct {
		Data []struct {
			Tokens []struct {
				ID int64 `json:"id"`
				keyState
			} `json:"tokens"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	for _, v := range resp.Data {
		for _, tk := range v.Tokens {
			if tk.ID == f.token.ID {
				return tk.keyState, rec.Body.String()
			}
		}
	}
	t.Fatalf("token %d missing from the vendor list", f.token.ID)
	return keyState{}, ""
}

// markRejected records a rejection the way a failed call does.
func (f *rejectedKeyFixture) markRejected(t *testing.T) {
	t.Helper()
	ai.NoteKeyResult(context.Background(), f.q, f.use(), &ai.ProviderError{Status: 401, Kind: ai.ProviderErrAuth})
	if s, _ := f.keyState(t); s.RejectedAt == "" {
		t.Fatal("the rejection was not recorded")
	}
}

// storedCiphertext is the key as stored now, after an edit replaced it.
func (f *rejectedKeyFixture) storedCiphertext(t *testing.T) string {
	t.Helper()
	tok, err := f.q.GetVendorToken(context.Background(), db.GetVendorTokenParams{ID: f.token.ID, TenantID: f.tenant.ID})
	if err != nil {
		t.Fatalf("load token: %v", err)
	}
	return tok.ApiKeyEncrypted
}

func (f *rejectedKeyFixture) use() ai.KeyUse {
	return ai.KeyUse{TenantID: f.tenant.ID, TokenID: f.token.ID, Ciphertext: f.token.ApiKeyEncrypted}
}

// A key the vendor refuses shows as rejected on Integrations, with a reason
// that never quotes the vendor; once the vendor accepts it again, it does not.
func TestIntegrationRejectedKeyShowsOnIntegrations(t *testing.T) {
	f := newRejectedKeyFixture(t, "claude")
	f.reject.Store(true)

	s, body := f.keyState(t)
	if s.RejectedAt == "" {
		t.Fatal("a key the vendor answers 401 to is not marked rejected")
	}
	if want := "The provider rejected this key (error 401)."; !strings.HasPrefix(s.RejectedReason, want) {
		t.Errorf("rejected_reason = %q, want it to start with %q", s.RejectedReason, want)
	}
	if strings.Contains(body, "acme-corp") || strings.Contains(body, "invalid x-api-key") {
		t.Errorf("the vendor's error body reached the client: %s", body)
	}

	f.reject.Store(false)
	f.catalog.Forget(f.tenant.ID, "claude")
	if s, _ := f.keyState(t); s.RejectedAt != "" || s.RejectedReason != "" {
		t.Errorf("a key the vendor accepts again still reads rejected: %+v", s)
	}
}

// A failure that is not about the key leaves the key's status alone.
func TestIntegrationOtherFailuresLeaveTheKeyAlone(t *testing.T) {
	f := newRejectedKeyFixture(t, "deepl")
	f.markRejected(t)

	for _, err := range []error{
		&ai.ProviderError{Status: 503, Kind: ai.ProviderErrProvider},
		&ai.ProviderError{Kind: ai.ProviderErrUnreachable},
		errors.New("context deadline exceeded"),
	} {
		ai.NoteKeyResult(context.Background(), f.q, f.use(), err)
	}
	if s, _ := f.keyState(t); s.RejectedAt == "" {
		t.Error("an outage cleared the key's rejection")
	}
}

// Another tenant can neither clear this tenant's rejection through a passing
// call nor through an endpoint change of its own.
func TestIntegrationAnotherTenantCannotClearTheRejection(t *testing.T) {
	f := newRejectedKeyFixture(t, "deepl")
	other := testutil.SeedTenant(t, f.q, "OtherTenant")
	f.markRejected(t)

	ai.NoteKeyResult(context.Background(), f.q,
		ai.KeyUse{TenantID: other.ID, TokenID: f.token.ID, Ciphertext: f.token.ApiKeyEncrypted}, nil)
	if err := f.q.ClearConnectionTokensRejected(context.Background(), db.ClearConnectionTokensRejectedParams{
		ConnectionID: f.token.ConnectionID, TenantID: other.ID,
	}); err != nil {
		t.Fatalf("clear connection: %v", err)
	}

	if s, _ := f.keyState(t); s.RejectedAt == "" {
		t.Error("another tenant cleared this tenant's rejection")
	}
}

// A call can only mark its own tenant's key, and only the key it was made
// with: a key replaced since then keeps its own status.
func TestIntegrationKeyStatusIsScopedToTheKeyUsed(t *testing.T) {
	f := newRejectedKeyFixture(t, "deepl")
	other := testutil.SeedTenant(t, f.q, "OtherTenant")
	rejected := &ai.ProviderError{Status: 401, Kind: ai.ProviderErrAuth}

	ai.NoteKeyResult(context.Background(), f.q,
		ai.KeyUse{TenantID: other.ID, TokenID: f.token.ID, Ciphertext: f.token.ApiKeyEncrypted}, rejected)
	ai.NoteKeyResult(context.Background(), f.q,
		ai.KeyUse{TenantID: f.tenant.ID, TokenID: f.token.ID, Ciphertext: "ENC(an older key)"}, rejected)

	if s, _ := f.keyState(t); s.RejectedAt != "" {
		t.Errorf("another tenant or an older key marked this key rejected: %+v", s)
	}
}

// A new key is checked live, and a changed endpoint or a move to another
// connection makes the last verdict stale: each clears a recorded rejection.
// A rename checks nothing and keeps it.
func TestIntegrationKeyOrEndpointChangeClearsTheRejection(t *testing.T) {
	f := newRejectedKeyFixture(t, "deepl")
	path := "/api/ai/vendors/deepl/"

	f.markRejected(t)
	tokenPath := path + "tokens/" + strconv.FormatInt(f.token.ID, 10)
	rec := testutil.DoRequestWithRole(t, f.router, "PATCH", tokenPath,
		map[string]any{"name": "renamed"}, f.owner.ID, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if s, _ := f.keyState(t); s.RejectedAt == "" {
		t.Error("renaming the key cleared the rejection without checking the key")
	}
	rec = testutil.DoRequestWithRole(t, f.router, "PATCH", tokenPath,
		map[string]any{"name": "renamed", "api_key": "a-new-key"}, f.owner.ID, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if s, _ := f.keyState(t); s.RejectedAt != "" {
		t.Errorf("a new key, checked live, still reads rejected: %+v", s)
	}
	f.token.ApiKeyEncrypted = f.storedCiphertext(t)

	f.markRejected(t)
	rec = testutil.DoRequestWithRole(t, f.router, "POST", path+"connections",
		map[string]any{"name": "gateway", "base_url": "https://gateway.example.com"}, f.owner.ID, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var conn struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &conn)
	rec = testutil.DoRequestWithRole(t, f.router, "PATCH", tokenPath,
		map[string]any{"name": "renamed", "connection_id": conn.Data.ID}, f.owner.ID, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if s, _ := f.keyState(t); s.RejectedAt != "" {
		t.Errorf("a key moved to another endpoint still reads rejected: %+v", s)
	}
	f.token.ConnectionID = conn.Data.ID

	f.markRejected(t)
	rec = testutil.DoRequestWithRole(t, f.router, "PATCH", path+"connections/"+strconv.FormatInt(f.token.ConnectionID, 10),
		map[string]any{"name": "renamed"}, f.owner.ID, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if s, _ := f.keyState(t); s.RejectedAt == "" {
		t.Error("renaming the connection cleared the rejection; only a new endpoint should")
	}
	rec = testutil.DoRequestWithRole(t, f.router, "PATCH", path+"connections/"+strconv.FormatInt(f.token.ConnectionID, 10),
		map[string]any{"base_url": "https://other-gateway.example.com"}, f.owner.ID, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if s, _ := f.keyState(t); s.RejectedAt != "" {
		t.Errorf("a key on a new endpoint still reads rejected: %+v", s)
	}
}

// OpenAI's model list for a key on an Azure endpoint is a fixed table, read
// with no vendor call, so it says nothing about the key: it keeps a
// rejection a real call recorded.
func TestIntegrationAListWithoutAVendorCallKeepsTheRejection(t *testing.T) {
	f := newRejectedKeyFixtureAt(t, "openai", "https://acme.openai.azure.com/openai")
	f.markRejected(t)
	f.catalog.Forget(f.tenant.ID, "openai")

	if s, _ := f.keyState(t); s.RejectedAt == "" {
		t.Error("a model list read from a fixed table cleared the key's rejection")
	}
}
