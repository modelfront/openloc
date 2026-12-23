package portalhost

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// BASE_URL may end in a slash; the origins never do.
func TestNew_TrimsTheSlash(t *testing.T) {
	h := New("https://app.example.com/", "portal.example.com")
	if h.App != "https://app.example.com" || h.Portal != "https://portal.example.com" {
		t.Errorf("App %q, Portal %q", h.App, h.Portal)
	}
}

func TestHosts(t *testing.T) {
	type want struct {
		origin           string
		portal, teamApp  bool
		customer, member string
	}
	const app, portal = "https://app.example.com:8443", "https://portal.example.com:8443"
	for _, c := range []struct {
		name, portalHost, host string
		want                   want
	}{
		{"one host", "", "app.example.com", want{app, false, false, app, app}},
		{"one host, another name", "", "portal.example.com", want{app, false, false, app, app}},
		{"the app's host", "portal.example.com", "app.example.com", want{app, false, true, portal, app}},
		{"the Portal's host", "portal.example.com", "portal.example.com", want{portal, true, false, portal, app}},
		{"the Portal's host, any case and port", "Portal.Example.com", "PORTAL.example.com:99", want{portal, true, false, portal, app}},
		{"a forged host", "portal.example.com", "evil.example.net", want{app, false, true, portal, app}},
		{"a host that only starts like the Portal's", "portal.example.com", "portal.example.com.evil.net", want{app, false, true, portal, app}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := New(app, c.portalHost)
			var got want
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Host = c.host
			h.Mark(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got = want{h.Of(r.Context()), OnPortal(r.Context()), OnTeamApp(r.Context()), h.ForCustomer(true), h.ForCustomer(false)}
			})).ServeHTTP(httptest.NewRecorder(), req)
			if got != c.want {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
