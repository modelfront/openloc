package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"openloc/internal/portalhost"
)

// The app's routes answer only the app's own address, with cookies. The
// customer API answers any address but never with cookies, so a page
// elsewhere (a Figma plugin) can call it with an API key and never ride a
// signed-in browser session.
func TestCORSRules(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	h := corsRules(portalhost.New("https://app.example.com", ""))(ok)
	type want struct{ origin, credentials string }
	cases := []struct {
		name, method, path, origin string
		want                       want
	}{
		{"app route, own address", "GET", "/api/projects", "https://app.example.com", want{"https://app.example.com", "true"}},
		{"app route, other address", "GET", "/api/projects", "https://evil.example.com", want{"", ""}},
		{"app route preflight, null origin", "OPTIONS", "/api/projects", "null", want{"", ""}},
		{"customer API, null origin", "GET", "/api/v1/projects", "null", want{"*", ""}},
		{"customer API preflight, null origin", "OPTIONS", "/api/v1/jobs/1/export", "null", want{"*", ""}},
		{"customer API, other address", "GET", "/api/v1/projects", "https://evil.example.com", want{"*", ""}},
		{"not the customer API", "GET", "/api/v1x", "null", want{"", ""}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := httptest.NewRequest(c.method, c.path, nil)
			r.Header.Set("Origin", c.origin)
			if c.method == "OPTIONS" {
				r.Header.Set("Access-Control-Request-Method", "GET")
				r.Header.Set("Access-Control-Request-Headers", "Authorization")
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			got := want{rec.Header().Get("Access-Control-Allow-Origin"), rec.Header().Get("Access-Control-Allow-Credentials")}
			if got != c.want {
				t.Errorf("allow-origin %q, allow-credentials %q; want %q, %q", got.origin, got.credentials, c.want.origin, c.want.credentials)
			}
		})
	}
}

// With a host of its own, the Portal's pages call the Portal's host and the
// app's pages the app's, never each other's.
func TestCORSRules_PortalHost(t *testing.T) {
	hosts := portalhost.New("https://app.example.com", "portal.example.com")
	h := hosts.Mark(corsRules(hosts)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })))
	for _, c := range []struct {
		host, origin string
		allowed      bool
	}{
		{"app.example.com", "https://app.example.com", true},
		{"app.example.com", "https://portal.example.com", false},
		{"portal.example.com", "https://portal.example.com", true},
		{"portal.example.com", "https://app.example.com", false},
		{"portal.example.com", "https://evil.example.net", false},
	} {
		r := httptest.NewRequest(http.MethodGet, "/api/portal/config", nil)
		r.Host = c.host
		r.Header.Set("Origin", c.origin)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if got := rec.Header().Get("Access-Control-Allow-Origin") == c.origin; got != c.allowed {
			t.Errorf("%s from %s: allowed = %v, want %v", c.host, c.origin, got, c.allowed)
		}
	}
}
