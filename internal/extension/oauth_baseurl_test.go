package extension

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/pkg/extsdk"
)

// A token URL may start with the endpoint the admin saved, for content
// systems where every account has its own address; it then needs base_url
// in settings and allowed_hosts, and a path after it.
func TestValidate_AuthTokenURLOnBaseURL(t *testing.T) {
	withBase := func() extsdk.Manifest {
		m := validConnector()
		m.Settings = append(m.Settings, extsdk.Setting{Key: extsdk.SettingBaseURL, Label: "Address"})
		m.AllowedHosts = []string{BaseURLHost}
		m.Auth = &extsdk.Auth{Type: extsdk.AuthOAuthClientCredentials, TokenURL: BaseURLHost + "/oauth/tokens", ClientIDField: "repository"}
		return m
	}
	cases := []struct {
		name    string
		mutate  func(*extsdk.Manifest)
		wantErr string
	}{
		{"valid", func(*extsdk.Manifest) {}, ""},
		{"no path", func(m *extsdk.Manifest) { m.Auth.TokenURL = BaseURLHost }, "path"},
		{"glued to the host", func(m *extsdk.Manifest) { m.Auth.TokenURL = BaseURLHost + ".evil.example/token" }, "path"},
		{"base_url not allowed", func(m *extsdk.Manifest) { m.AllowedHosts = []string{"api.example.com"} }, "allowed_hosts"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := withBase()
			tc.mutate(&m)
			err := Validate(&m)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("want valid, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

// The host trades the secret at the saved endpoint's token path.
func TestInvoke_OAuthTokenURLOnBaseURL(t *testing.T) {
	f := newFakeTokenServer(t)
	c := oauthCall(t, f)
	c.Manifest.Auth.TokenURL = BaseURLHost + "/token"
	if err := NewRuntime(f.srv.Client(), nil).Invoke(context.Background(), c, nil); err != nil {
		t.Fatal(err)
	}
	if f.issued.Load() != 1 || len(f.gotTokens) != 1 || f.gotTokens[0] != "access-1" {
		t.Fatalf("issued %d tokens, vendor got %v; want access-1 from the saved address", f.issued.Load(), f.gotTokens)
	}
}

// With no endpoint saved there is no token address: the call fails before
// any request, and says what is missing.
func TestInvoke_OAuthTokenURLOnBaseURLMissing(t *testing.T) {
	f := newFakeTokenServer(t)
	c := oauthCall(t, f)
	c.Manifest.Auth.TokenURL = BaseURLHost + "/token"
	c.BaseURL = ""
	err := NewRuntime(f.srv.Client(), nil).Invoke(context.Background(), c, nil)
	var ce *CallError
	if !errors.As(err, &ce) || !strings.Contains(ce.Msg, "no endpoint is saved") {
		t.Fatalf("err = %v, want a CallError about the missing address", err)
	}
	if f.issued.Load() != 0 {
		t.Fatal("asked for a token with no address saved")
	}
}

// Two connections with the same client id and secret but different saved
// addresses (two organizations' Zendesk accounts) each get their own token
// from their own address; neither token reaches the other account.
func TestInvoke_OAuthTokenPerAddress(t *testing.T) {
	a, b := newFakeTokenServer(t), newFakeTokenServer(t)
	rt := NewRuntime(a.srv.Client(), nil)
	for _, f := range []*fakeTokenServer{a, b} {
		c := oauthCall(t, f)
		c.Manifest.Auth.TokenURL = BaseURLHost + "/token"
		if err := rt.Invoke(context.Background(), c, nil); err != nil {
			t.Fatal(err)
		}
	}
	if a.issued.Load() != 1 || b.issued.Load() != 1 {
		t.Fatalf("tokens issued: a %d, b %d; want one each", a.issued.Load(), b.issued.Load())
	}
	if len(a.gotTokens) != 1 || len(b.gotTokens) != 1 || a.gotTokens[0] != "access-1" || b.gotTokens[0] != "access-1" {
		t.Fatalf("a got %v, b got %v; want each its own server's token", a.gotTokens, b.gotTokens)
	}
}

// A token server that states no lifetime: the token is kept until the
// vendor refuses it, not asked for again every minute, since such a token
// often lives until it is revoked and each new one stays valid too.
func TestInvoke_OAuthNoLifetimeIsCachedLong(t *testing.T) {
	f := newFakeTokenServer(t)
	f.expiresIn = -1 // the answer has no expires_in
	rt := NewRuntime(f.srv.Client(), nil)
	if err := rt.Invoke(context.Background(), oauthCall(t, f), nil); err != nil {
		t.Fatal(err)
	}
	rt.tokens.mu.Lock()
	defer rt.tokens.mu.Unlock()
	if len(rt.tokens.m) != 1 {
		t.Fatalf("cached %d tokens, want 1", len(rt.tokens.m))
	}
	for _, tok := range rt.tokens.m {
		if left := time.Until(tok.expires); left < noLifetimeTokenLife-time.Minute {
			t.Fatalf("cached for %v, want about %v", left, noLifetimeTokenLife)
		}
	}
}

// A token request to the saved address that finds no token server there
// (a 404 or 405, a redirect, a page with no token) says the address is
// wrong; a refusal (400) blames the secret. With a fixed token address,
// nothing blames the address the admin set.
func TestInvoke_OAuthWrongAddress(t *testing.T) {
	status := func(code int, body string) func(http.ResponseWriter) {
		return func(w http.ResponseWriter) { w.WriteHeader(code); fmt.Fprint(w, body) }
	}
	cases := []struct {
		name   string
		answer func(http.ResponseWriter)
		onBase bool
		want   bool
	}{
		{"404", status(http.StatusNotFound, "not found"), true, true},
		{"405", status(http.StatusMethodNotAllowed, ""), true, true},
		{"302 with nowhere to go", status(http.StatusFound, ""), true, true},
		{"a page with no token", status(http.StatusOK, "<html>Sign in</html>"), true, true},
		{"200 with no token", status(http.StatusOK, "{}"), true, true},
		{"the secret refused", status(http.StatusBadRequest, `{"error":"invalid_client"}`), true, false},
		{"404 on a fixed token address", status(http.StatusNotFound, ""), false, false},
		{"no token on a fixed token address", status(http.StatusOK, "{}"), false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeTokenServer(t)
			f.answer = tc.answer
			c := oauthCall(t, f)
			if tc.onBase {
				c.Manifest.Auth.TokenURL = BaseURLHost + "/token"
			}
			err := NewRuntime(f.srv.Client(), nil).Invoke(context.Background(), c, nil)
			var ce *CallError
			if !errors.As(err, &ce) {
				t.Fatalf("err = %v, want a CallError", err)
			}
			if ce.WrongAddress != tc.want {
				t.Errorf("WrongAddress = %v, want %v (%s)", ce.WrongAddress, tc.want, ce.Msg)
			}
			if tc.name == "the secret refused" && ce.Msg != "the client ID or secret was refused" {
				t.Errorf("Msg = %q, want the secret refused", ce.Msg)
			}
		})
	}
}
