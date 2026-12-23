package extension

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openloc/pkg/extsdk"
)

func signInManifest(login string, hosts ...string) extsdk.Manifest {
	return extsdk.Manifest{
		Capabilities: []string{extsdk.CapabilityCMS}, AllowedHosts: append(hosts, BaseURLHost),
		SignIn: &extsdk.SignIn{
			AuthorizePath: "/authorize", TokenPath: "/token", BaseURLField: "instance_url",
			Logins: []extsdk.Login{{Label: "Production", URL: login}},
		},
	}
}

func TestValidateSignIn(t *testing.T) {
	good := func() extsdk.Manifest { return signInManifest("https://login.example.com", "login.example.com") }
	if err := validateSignIn(good()); err != nil {
		t.Fatalf("a good sign_in is refused: %v", err)
	}
	for name, c := range map[string]struct {
		edit func(*extsdk.Manifest)
		want string
	}{
		"not a connector":                     {func(m *extsdk.Manifest) { m.Capabilities = []string{extsdk.CapabilityQE} }, "only for a cms_connector"},
		"path without a slash":                {func(m *extsdk.Manifest) { m.SignIn.TokenPath = "token" }, "sign_in.token_path"},
		"path with a query":                   {func(m *extsdk.Manifest) { m.SignIn.AuthorizePath = "/a?b=c" }, "sign_in.authorize_path"},
		"no logins":                           {func(m *extsdk.Manifest) { m.SignIn.Logins = nil }, "at least one login"},
		"login with no label":                 {func(m *extsdk.Manifest) { m.SignIn.Logins[0].Label = " " }, "needs a label"},
		"http login":                          {func(m *extsdk.Manifest) { m.SignIn.Logins[0].URL = "http://login.example.com" }, "https address"},
		"login host not listed":               {func(m *extsdk.Manifest) { m.SignIn.Logins[0].URL = "https://other.example.com" }, "must be listed in allowed_hosts"},
		"address field without base_url host": {func(m *extsdk.Manifest) { m.AllowedHosts = []string{"login.example.com"} }, "sign_in.base_url_field"},
	} {
		m := good()
		c.edit(&m)
		if err := validateSignIn(m); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

// The token server's answers: only a refused grant loses the sign-in, no
// error carries the answer's text, and the account address must be a plain
// https one.
func TestRefreshToken(t *testing.T) {
	var status int
	var body string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if status == http.StatusFound {
			w.Header().Set("Location", "/elsewhere")
		}
		w.WriteHeader(status)
		if _, err := w.Write([]byte(body)); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	rt := NewRuntime(srv.Client(), nil)
	m := signInManifest(srv.URL)
	refresh := func(login string) (SignInTokens, error) {
		return rt.RefreshToken(context.Background(), m, login, "client", "old-refresh")
	}

	status, body = 200, `{"access_token":"a","refresh_token":"r","instance_url":"https://Acme.example.com/"}`
	tok, err := refresh(srv.URL)
	if err != nil || tok.AccessToken != "a" || tok.RefreshToken != "r" || tok.BaseURL != "https://acme.example.com" {
		t.Errorf("tokens = %+v, %v", tok, err)
	}
	status, body = 400, `{"error":"invalid_grant","error_description":"old-refresh"}`
	if _, err := refresh(srv.URL); !errors.Is(err, ErrSignInLost) {
		t.Errorf("invalid_grant: %v, want ErrSignInLost", err)
	}
	for name, c := range map[string]struct {
		status int
		body   string
		want   string
	}{
		"another error":      {400, `{"error":"invalid_client","error_description":"old-refresh"}`, "answered 400"},
		"server error":       {503, `old-refresh`, "answered 503"},
		"redirect":           {302, ``, "answered 302"},
		"no token":           {200, `{}`, "no access token"},
		"no account address": {200, `{"access_token":"a"}`, "no usable account address"},
		"http address":       {200, `{"access_token":"a","instance_url":"http://acme.example.com"}`, "no usable account address"},
	} {
		status, body = c.status, c.body
		_, err := refresh(srv.URL)
		if err == nil || errors.Is(err, ErrSignInLost) || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "old-refresh") {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	if _, err := refresh("https://evil.example.com"); err == nil || !strings.Contains(err.Error(), "not one the integration lists") {
		t.Errorf("an unlisted login: %v", err)
	}
}

// fakeTokens is a signed-in connection's token source: renewing moves on to
// the next token.
type fakeTokens struct {
	id     string
	n      int
	renews int
}

func (f *fakeTokens) Token(_ context.Context, renew bool) (string, error) {
	if renew {
		f.n++
		f.renews++
	}
	return fmt.Sprintf("signed-in-%d", f.n), nil
}

func (f *fakeTokens) LimitKey() string { return f.id }

// A signed-in connection's token the vendor refuses is renewed within the
// call, once: a new token refused too is a real refusal.
func TestInvoke_SignInTokenIsRenewedOnceInTheCall(t *testing.T) {
	f := newFakeTokenServer(t)
	rt := NewRuntime(f.srv.Client(), nil)
	src := &fakeTokens{id: "1"}
	c := oauthCall(t, f)
	c.Token, c.ClientID, c.Tokens = "", "", src
	f.revoked["signed-in-0"] = true
	if err := rt.Invoke(context.Background(), c, nil); err != nil {
		t.Fatalf("a call with a refused token: %v, want it to renew and succeed", err)
	}
	if got := strings.Join(f.gotTokens, ","); got != "signed-in-0,signed-in-1" {
		t.Fatalf("vendor got tokens %s, want the refused one, then the renewed one", got)
	}
	f.revoked["signed-in-1"], f.revoked["signed-in-2"] = true, true
	var ce *CallError
	if err := rt.Invoke(context.Background(), c, nil); !errors.As(err, &ce) || !ce.TokenRefused {
		t.Fatalf("err = %+v, want the refusal after one retry", err)
	}
	if src.renews != 2 || f.issued.Load() != 0 {
		t.Fatalf("renewed %d times with %d manifest tokens, want 2 and none", src.renews, f.issued.Load())
	}
}

// Each signed-in connection has its own requests_per_second; two calls of one
// connection share it.
func TestLimiterFor_SignedInConnectionsAreApart(t *testing.T) {
	rt := NewRuntime(nil, nil)
	limiter := func(c Call) any {
		c.Manifest.ID, c.Manifest.Limits.RequestsPerSecond = "acme", 5
		return rt.limiterFor(c)
	}
	one := limiter(Call{Tokens: &fakeTokens{id: "1"}})
	if limiter(Call{Tokens: &fakeTokens{id: "1"}}) != one {
		t.Error("two calls of one connection do not share a limit")
	}
	if limiter(Call{Tokens: &fakeTokens{id: "2"}}) == one {
		t.Error("two connections share one limit")
	}
	if limiter(Call{Token: "1"}) == one {
		t.Error("a key shares a signed-in connection's limit")
	}
}
