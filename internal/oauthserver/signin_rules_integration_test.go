package oauthserver_test

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"openloc/internal/auth"
	"openloc/internal/oauthserver"
)

// Connecting an app follows the organization's sign-in rules: a session that
// does not meet them gets no code.
func TestIntegrationOAuthConsentFollowsSignInRules(t *testing.T) {
	f := newFixture(t)
	if _, err := f.pool.Exec(t.Context(), "INSERT INTO sign_in_rules (tenant_id, scope, requirement) VALUES ($1, 'org', '2fa')", f.tenantA.ID); err != nil {
		t.Fatal(err)
	}
	approve := func(method string) string {
		tok, err := auth.GenerateTokenSince(auth.NewSession(context.Background(), method), f.owner.ID, f.tenantA.ID, "owner", jwtSecret, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		session := map[string]string{"Authorization": "Bearer " + tok}
		q := url.Values{
			"client_id": {f.clientID}, "redirect_uri": {f.redirect},
			"response_type": {"code"}, "scope": {"read"},
			"code_challenge": {oauthserver.PKCEChallengeForTest(verifier)}, "code_challenge_method": {"S256"},
		}
		m := csrfRe.FindStringSubmatch(f.do("GET", "/oauth/authorize?"+q.Encode(), nil, session).Body.String())
		if m == nil {
			t.Fatal("no consent form")
		}
		form := cloneValues(q)
		form.Set("csrf", m[1])
		form.Set("decision", "approve")
		form.Set("tenant_id", fmt.Sprint(f.tenantA.ID))
		return f.do("POST", "/oauth/authorize", strings.NewReader(form.Encode()), session).Header().Get("Location")
	}
	if loc := approve(auth.SignInPassword); !strings.Contains(loc, "error=access_denied") {
		t.Fatalf("password session got %q, want access_denied", loc)
	}
	if loc := approve(auth.SignInTwoStep); !strings.Contains(loc, "code=") {
		t.Fatalf("two-step session got %q, want a code", loc)
	}
}
