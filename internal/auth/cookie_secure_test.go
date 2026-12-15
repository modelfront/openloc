package auth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"golang.org/x/oauth2"
)

// The session and OAuth-state cookies are Secure when the app is served over
// HTTPS and not on plain-HTTP local dev. Setting and clearing a cookie use the
// same attributes, or a browser keeps the old one.
func TestCookiesSecureOverHTTPS(t *testing.T) {
	for _, tc := range []struct {
		name    string
		baseURL string
		tls     bool
		secure  bool
	}{
		{"https deployment", "https://app.example.com", false, true},
		{"https deployment, upper case", "HTTPS://app.example.com", false, true},
		{"local dev", "http://localhost:9040", false, false},
		{"TLS request on a plain base URL", "http://localhost:9040", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &Handler{baseURL: tc.baseURL}
			origin := "http://localhost"
			if tc.tls {
				origin = "https://localhost"
			}
			req := httptest.NewRequest("POST", origin+"/api/auth/logout", nil)
			byName := func(rec *httptest.ResponseRecorder, name string) *http.Cookie {
				t.Helper()
				for _, c := range rec.Result().Cookies() {
					if c.Name == name {
						return c
					}
				}
				t.Fatalf("no %s cookie set", name)
				return nil
			}

			set := httptest.NewRecorder()
			h.setTokenCookie(set, req, "tok")
			cleared := httptest.NewRecorder()
			h.HandleLogout(cleared, req)
			stateSet, stateCleared := oauthStateRoundTrip(t, h, origin)
			for _, pair := range [][2]*http.Cookie{
				{byName(set, cookieName), byName(cleared, cookieName)},
				{stateSet, stateCleared},
			} {
				s, c := pair[0], pair[1]
				if s.Secure != tc.secure || c.Secure != tc.secure {
					t.Errorf("%s: Secure set=%v cleared=%v, want %v", s.Name, s.Secure, c.Secure, tc.secure)
				}
				if s.Path != c.Path || s.HttpOnly != c.HttpOnly || s.SameSite != c.SameSite || !s.HttpOnly {
					t.Errorf("%s: set %+v and clear %+v differ or are not HttpOnly", s.Name, s, c)
				}
				if c.MaxAge >= 0 {
					t.Errorf("%s: clear MaxAge = %d, want < 0", c.Name, c.MaxAge)
				}
			}
		})
	}
}

// oauthStateRoundTrip runs the real Google sign-in start and callback and
// returns the state cookie the start sets and the one the callback clears it
// with. The provider's token endpoint is a stub that refuses the code, so the
// callback stops right after it checked and cleared the state.
func oauthStateRoundTrip(t *testing.T, h *Handler, origin string) (set, cleared *http.Cookie) {
	t.Helper()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
	}))
	t.Cleanup(provider.Close)
	cfg := GoogleOAuthConfig("client", "secret", h.baseURL)
	cfg.Endpoint = oauth2.Endpoint{AuthURL: provider.URL + "/auth", TokenURL: provider.URL + "/token"}
	relay := NewOAuthRelay(h.baseURL, "", "")

	start := httptest.NewRecorder()
	h.HandleGoogleLogin(func() *oauth2.Config { return cfg }, relay)(start, httptest.NewRequest("GET", origin+"/api/auth/google", nil))
	set = cookieNamed(t, start, oauthStateCookie)

	q := url.Values{"code": {"code"}, "state": {set.Value}}
	req := httptest.NewRequest("GET", origin+"/api/auth/google/callback?"+q.Encode(), nil)
	req.AddCookie(&http.Cookie{Name: oauthStateCookie, Value: set.Value})
	done := httptest.NewRecorder()
	h.HandleGoogleCallback(func() *oauth2.Config { return cfg }, relay)(done, req)
	return set, cookieNamed(t, done, oauthStateCookie)
}

func cookieNamed(t *testing.T, rec *httptest.ResponseRecorder, name string) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("no %s cookie set", name)
	return nil
}
