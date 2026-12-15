package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"time"

	"golang.org/x/oauth2"
)

// Test-only shims so the external auth_test package can drive the membership
// materialization seam (unexported) without a Google token exchange. Compiled
// only in test builds.

func (h *Handler) MaterializeMembershipsForTest(ctx context.Context, userID int64, email, inviteToken string) {
	h.materializeMemberships(ctx, userID, email, inviteToken)
}

func (h *Handler) HasJoinableOrgForTest(ctx context.Context, email, inviteToken string) bool {
	return h.hasJoinableOrg(ctx, email, inviteToken)
}

// OAuthCallbackForTest is the Google callback with the provider's answer
// replaced: the token exchange still runs against cfg, and the account the
// provider verified is email.
func (h *Handler) OAuthCallbackForTest(cfg *oauth2.Config, relay OAuthRelay, email string) http.HandlerFunc {
	return h.ProviderCallbackForTest("google", cfg, relay, email)
}

// ProviderCallbackForTest is the real Google or Microsoft callback (its
// path, name and sign-in method) with only the provider's answer replaced.
func (h *Handler) ProviderCallbackForTest(provider string, cfg *oauth2.Config, relay OAuthRelay, email string) http.HandlerFunc {
	p := googleProvider
	if provider == "microsoft" {
		p = microsoftProvider
	}
	p.fetch = func(context.Context, *oauth2.Config, *oauth2.Token) (*oauthUser, error) {
		return &oauthUser{Email: email, Name: "Provider Name"}, nil
	}
	return h.oauthCallback(func() *oauth2.Config { return cfg }, relay, p)
}

// SetupCookieForTest is the setup cookie the setup page would set, with the
// given expiry.
func (h *Handler) SetupCookieForTest(orgName, provider string, expires time.Time) *http.Cookie {
	rec := httptest.NewRecorder()
	if err := h.setSetupCookie(rec, httptest.NewRequest(http.MethodPost, "/", nil), orgName, provider, expires); err != nil {
		panic(err)
	}
	return rec.Result().Cookies()[0]
}
