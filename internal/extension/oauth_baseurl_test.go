package extension

import (
	"context"
	"errors"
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
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if len(rt.tokens) != 1 {
		t.Fatalf("cached %d tokens, want 1", len(rt.tokens))
	}
	for _, tok := range rt.tokens {
		if left := time.Until(tok.expires); left < noLifetimeTokenLife-time.Minute {
			t.Fatalf("cached for %v, want about %v", left, noLifetimeTokenLife)
		}
	}
}
