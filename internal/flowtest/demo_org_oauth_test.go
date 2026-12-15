package flowtest

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

var demoConsentCSRF = regexp.MustCompile(`name="csrf" value="([^"]+)"`)

// A demo visit cannot connect an app: the consent screen is refused and an
// approval writes no authorization code into the demo organization.
func TestIntegrationDemoOrgCannotAuthorizeOAuthApps(t *testing.T) {
	f := newDemoFixture(t)
	assertOAuthConsentRefused(t, f.router, f.pool, f.enter(t), f.demo.ID, "Playground")
}

// assertOAuthConsentRefused registers a client, then checks that the session
// token can neither open the consent screen nor approve it (403 naming
// phrase), and that no authorization code was written for tenantID.
func assertOAuthConsentRefused(t *testing.T, router http.Handler, pool *pgxpool.Pool, token string, tenantID int64, phrase string) {
	t.Helper()
	reg := httptest.NewRequest(http.MethodPost, "/oauth/register",
		strings.NewReader(`{"client_name":"Claude","redirect_uris":["https://claude.ai/api/mcp/auth_callback"]}`))
	reg.Header.Set("Content-Type", "application/json")
	regRec := httptest.NewRecorder()
	router.ServeHTTP(regRec, reg)
	var client struct {
		ClientID string `json:"client_id"`
	}
	if err := json.Unmarshal(regRec.Body.Bytes(), &client); err != nil || client.ClientID == "" {
		t.Fatalf("register client: %d %s", regRec.Code, regRec.Body.String())
	}

	sum := sha256.Sum256([]byte("demo-verifier-0123456789-0123456789-0123456789"))
	params := url.Values{
		"client_id": {client.ClientID}, "redirect_uri": {"https://claude.ai/api/mcp/auth_callback"},
		"response_type": {"code"}, "state": {"s"}, "scope": {"write"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
	}
	send := func(req *http.Request) *httptest.ResponseRecorder {
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	consent := send(httptest.NewRequest(http.MethodGet, "/oauth/authorize?"+params.Encode(), nil))
	if consent.Code != http.StatusForbidden || !strings.Contains(consent.Body.String(), phrase) {
		t.Errorf("consent screen = %d, want 403 naming %q", consent.Code, phrase)
	}

	// The approval, with the CSRF value the consent page handed out if it
	// rendered, is refused the same way.
	form := url.Values{}
	for k, v := range params {
		form[k] = v
	}
	if m := demoConsentCSRF.FindStringSubmatch(consent.Body.String()); m != nil {
		form.Set("csrf", m[1])
	}
	form.Set("decision", "approve")
	form.Set("tenant_id", fmt.Sprint(tenantID))
	post := httptest.NewRequest(http.MethodPost, "/oauth/authorize", strings.NewReader(form.Encode()))
	post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	approve := send(post)
	if approve.Code != http.StatusForbidden || !strings.Contains(approve.Body.String(), phrase) {
		t.Errorf("approval = %d %s, want 403 naming %q", approve.Code, approve.Header().Get("Location"), phrase)
	}

	var codes int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM oauth_auth_codes WHERE tenant_id = $1`, tenantID).Scan(&codes); err != nil {
		t.Fatal(err)
	}
	if codes != 0 {
		t.Errorf("%d authorization codes written, want 0", codes)
	}
}
