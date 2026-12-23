package extension

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openloc/pkg/extsdk"
)

func TestValidate_Auth(t *testing.T) {
	withAuth := func() extsdk.Manifest {
		m := validConnector()
		m.Auth = &extsdk.Auth{Type: extsdk.AuthOAuthClientCredentials, TokenURL: "https://api.example.com/token", ClientIDField: "repository"}
		return m
	}
	cases := []struct {
		name    string
		mutate  func(*extsdk.Manifest)
		wantErr string
	}{
		{"valid", func(*extsdk.Manifest) {}, ""},
		{"unknown type", func(m *extsdk.Manifest) { m.Auth.Type = "jwt" }, "auth.type"},
		{"http token url", func(m *extsdk.Manifest) { m.Auth.TokenURL = "http://api.example.com/token" }, "https"},
		{"token host not allowed", func(m *extsdk.Manifest) { m.Auth.TokenURL = "https://ims.example.org/token" }, "allowed_hosts"},
		{"user info in token url", func(m *extsdk.Manifest) { m.Auth.TokenURL = "https://u:p@api.example.com/token" }, "allowed_hosts"},
		{"client id field missing", func(m *extsdk.Manifest) { m.Auth.ClientIDField = "client_id" }, "must name a config field"},
		{"client id field optional", func(m *extsdk.Manifest) { m.Auth.ClientIDField = "source_paths" }, "required config field"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := withAuth()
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

// fakeTokenServer answers /token with a new access token per request and
// /check (the mock module's vendor call) by recording the token it got.
type fakeTokenServer struct {
	srv       *httptest.Server
	issued    atomic.Int32
	expiresIn int // < 0: the answer has no expires_in
	refuse    bool
	// answer, when set, is the token server's whole answer.
	answer    func(http.ResponseWriter)
	gotTokens []string
	gotForm   map[string]string
	revoked   map[string]bool // access tokens the vendor refuses with 401
	echo      string          // text the vendor puts in every answer
}

const oauthSecret = "client-s3cr3t/+="

func newFakeTokenServer(t *testing.T) *fakeTokenServer {
	f := &fakeTokenServer{expiresIn: 86400, revoked: map[string]bool{}}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			if err := r.ParseForm(); err != nil {
				t.Errorf("token form: %v", err)
			}
			f.gotForm = map[string]string{}
			for k := range r.PostForm {
				f.gotForm[k] = r.PostForm.Get(k)
			}
			if f.answer != nil {
				f.answer(w)
				return
			}
			if f.refuse {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprintf(w, `{"error":"invalid_client","secret":%q}`, r.PostForm.Get("client_secret"))
				return
			}
			n := f.issued.Add(1)
			if f.expiresIn < 0 {
				fmt.Fprintf(w, `{"access_token":"access-%d","token_type":"bearer"}`, n)
				return
			}
			fmt.Fprintf(w, `{"access_token":"access-%d","token_type":"bearer","expires_in":%d}`, n, f.expiresIn)
			return
		}
		tok := r.URL.Query().Get("token")
		f.gotTokens = append(f.gotTokens, tok)
		w.Header().Set("X-Echo", f.echo)
		if f.revoked[tok] {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprintf(w, `{"error":"revoked %s"}`, f.echo)
			return
		}
		fmt.Fprintf(w, `{"rows":[],"echo":%q}`, f.echo)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func oauthCall(t *testing.T, f *fakeTokenServer) Call {
	t.Helper()
	c := predictCall(mockPackage(t), oauthSecret, f.srv.URL, extsdk.PredictRow{ID: "1", Source: "a", Target: "b"})
	c.Manifest.Auth = &extsdk.Auth{Type: extsdk.AuthOAuthClientCredentials, TokenURL: f.srv.URL + "/token", ClientIDField: "client_id", Scope: "read write"}
	c.ClientID = "client-1"
	return c
}

// The vendor gets the access token, the token server gets the client id and
// secret, and the module and the debug record get neither.
func TestInvoke_OAuthTradesTheSecretForAnAccessToken(t *testing.T) {
	f := newFakeTokenServer(t)
	rec := &captureRec{}
	rt := NewRuntime(f.srv.Client(), rec)
	if err := rt.Invoke(context.Background(), oauthCall(t, f), nil); err != nil {
		t.Fatal(err)
	}
	if len(f.gotTokens) != 1 || f.gotTokens[0] != "access-1" {
		t.Fatalf("vendor got tokens %v, want [access-1]", f.gotTokens)
	}
	want := map[string]string{"grant_type": "client_credentials", "client_id": "client-1", "client_secret": oauthSecret, "scope": "read write"}
	for k, v := range want {
		if f.gotForm[k] != v {
			t.Fatalf("token form %s = %q, want %q", k, f.gotForm[k], v)
		}
	}
	if len(rec.entries) != 1 {
		t.Fatalf("recorded %d vendor calls, want 1", len(rec.entries))
	}
	if e := rec.entries[0]; strings.Contains(e.URL+e.RequestBody+e.ResponseBody, "access-1") {
		t.Fatalf("debug record holds the access token: %+v", e)
	}
}

// A vendor that echoes the client secret or the access token hands neither
// back: not in the call's error, not in the debug record.
func TestInvoke_OAuthEchoedSecretsAreRedacted(t *testing.T) {
	f := newFakeTokenServer(t)
	f.echo = oauthSecret + " access-1"
	rec := &captureRec{}
	rt := NewRuntime(f.srv.Client(), rec)
	f.revoked["access-1"] = true
	err := rt.Invoke(context.Background(), oauthCall(t, f), nil)
	var ce *CallError
	if !errors.As(err, &ce) {
		t.Fatalf("err = %v, want the vendor's refusal", err)
	}
	if len(rec.entries) != 1 {
		t.Fatalf("recorded %d vendor calls, want 1", len(rec.entries))
	}
	for where, text := range map[string]string{"error": ce.Msg, "debug record": rec.entries[0].ResponseBody} {
		if strings.Contains(text, oauthSecret) || strings.Contains(text, "access-1") {
			t.Fatalf("%s leaks a secret: %q", where, text)
		}
	}
	if !strings.Contains(rec.entries[0].ResponseBody, "REDACTED REDACTED") {
		t.Fatalf("debug record = %q, want both echoed secrets redacted", rec.entries[0].ResponseBody)
	}
}

// A token the vendor refuses before it expires is dropped, so the next call
// gets a new one instead of failing until the old one would have expired.
func TestInvoke_OAuthRevokedTokenIsRenewed(t *testing.T) {
	f := newFakeTokenServer(t)
	rt := NewRuntime(f.srv.Client(), nil)
	c := oauthCall(t, f)
	f.revoked["access-1"] = true
	var ce *CallError
	if err := rt.Invoke(context.Background(), c, nil); !errors.As(err, &ce) || ce.VendorStatus != http.StatusUnauthorized || !ce.TokenRefused {
		t.Fatalf("err = %+v, want the vendor's 401 marked as a refused token", err)
	}
	if err := rt.Invoke(context.Background(), c, nil); err != nil {
		t.Fatalf("the call after a revoked token: %v", err)
	}
	if got := strings.Join(f.gotTokens, ","); got != "access-1,access-2" {
		t.Fatalf("vendor got tokens %s, want a new one after the 401", got)
	}
}

// A cached token the vendor no longer takes (an expired session the token
// server gave no lifetime for) is traded for a new one within the same
// call, which then succeeds: the user never sees the expiry.
func TestInvoke_OAuthExpiredCachedTokenIsRenewedInTheCall(t *testing.T) {
	f := newFakeTokenServer(t)
	rt := NewRuntime(f.srv.Client(), nil)
	c := oauthCall(t, f)
	if err := rt.Invoke(context.Background(), c, nil); err != nil {
		t.Fatal(err)
	}
	f.revoked["access-1"] = true
	if err := rt.Invoke(context.Background(), c, nil); err != nil {
		t.Fatalf("a call with an expired cached token: %v, want it to get a new token and succeed", err)
	}
	if got := strings.Join(f.gotTokens, ","); got != "access-1,access-1,access-2" {
		t.Fatalf("vendor got tokens %s, want the expired one once, then a new one", got)
	}
	// A new token refused at once is a real refusal: no second retry.
	f.revoked["access-2"], f.revoked["access-3"] = true, true
	var ce *CallError
	if err := rt.Invoke(context.Background(), c, nil); !errors.As(err, &ce) || !ce.TokenRefused {
		t.Fatalf("err = %+v, want the refusal after one retry", err)
	}
	if n := f.issued.Load(); n != 3 {
		t.Fatalf("issued %d tokens, want 3: one retry, never a loop", n)
	}
}

// A 401 on a manifest without auth is the vendor refusing the saved key,
// which a retry cannot fix: it is not marked as a refused access token.
func TestInvoke_NoAuth401IsNotATokenRefusal(t *testing.T) {
	f := newFakeTokenServer(t)
	rt := NewRuntime(f.srv.Client(), nil)
	c := oauthCall(t, f)
	c.Manifest.Auth = nil
	f.revoked[oauthSecret] = true
	var ce *CallError
	if err := rt.Invoke(context.Background(), c, nil); !errors.As(err, &ce) || ce.VendorStatus != http.StatusUnauthorized || ce.TokenRefused {
		t.Fatalf("err = %+v, want the vendor's 401 not marked as a refused token", err)
	}
	if got := strings.Join(f.gotTokens, ","); got != oauthSecret || f.issued.Load() != 0 {
		t.Fatalf("vendor got %q and %d tokens were issued, want the saved key and none", got, f.issued.Load())
	}
}

// A second call reuses the token; once it is about to expire, a new one is
// fetched.
func TestInvoke_OAuthCachesUntilExpiry(t *testing.T) {
	f := newFakeTokenServer(t)
	rt := NewRuntime(f.srv.Client(), nil)
	c := oauthCall(t, f)
	for range 2 {
		if err := rt.Invoke(context.Background(), c, nil); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.issued.Load(); n != 1 {
		t.Fatalf("issued %d tokens for two calls, want 1", n)
	}
	rt.tokens.mu.Lock()
	for k, tok := range rt.tokens.m {
		tok.expires = time.Now().Add(-time.Second)
		rt.tokens.m[k] = tok
	}
	rt.tokens.mu.Unlock()
	if err := rt.Invoke(context.Background(), c, nil); err != nil {
		t.Fatal(err)
	}
	if n := f.issued.Load(); n != 2 || f.gotTokens[2] != "access-2" {
		t.Fatalf("issued %d, vendor got %v; want a fresh token after expiry", n, f.gotTokens)
	}

	// A new secret is a new cache entry, never the old token.
	c.Token = "rotated-secret"
	if err := rt.Invoke(context.Background(), c, nil); err != nil {
		t.Fatal(err)
	}
	if n := f.issued.Load(); n != 3 {
		t.Fatalf("issued %d after a secret change, want 3", n)
	}
}

// A token that lives shorter than the renewal margin is still cached for a
// minute, never zero.
func TestInvoke_OAuthShortLifeIsCachedBriefly(t *testing.T) {
	f := newFakeTokenServer(t)
	f.expiresIn = 10
	rt := NewRuntime(f.srv.Client(), nil)
	c := oauthCall(t, f)
	if err := rt.Invoke(context.Background(), c, nil); err != nil {
		t.Fatal(err)
	}
	rt.tokens.mu.Lock()
	defer rt.tokens.mu.Unlock()
	if len(rt.tokens.m) != 1 {
		t.Fatalf("cached %d tokens, want 1", len(rt.tokens.m))
	}
	for _, tok := range rt.tokens.m {
		if left := time.Until(tok.expires); left < 50*time.Second || left > minTokenLife {
			t.Fatalf("cached for %v, want about %v", left, minTokenLife)
		}
	}
}

// A refused secret is a CallError with the 4xx status and no secret in it,
// and the module never runs.
func TestInvoke_OAuthRefusedSecret(t *testing.T) {
	f := newFakeTokenServer(t)
	f.refuse = true
	rt := NewRuntime(f.srv.Client(), nil)
	err := rt.Invoke(context.Background(), oauthCall(t, f), nil)
	var ce *CallError
	if !errors.As(err, &ce) {
		t.Fatalf("err = %v, want a CallError", err)
	}
	if ce.VendorStatus != http.StatusBadRequest || ce.Msg != "the client ID or secret was refused" {
		t.Fatalf("CallError = %+v", ce)
	}
	if strings.Contains(err.Error(), oauthSecret) {
		t.Fatalf("error leaks the secret: %v", err)
	}
	if len(f.gotTokens) != 0 {
		t.Fatalf("module called the vendor after a refusal: %v", f.gotTokens)
	}
}

// The token URL must be an allowed host even if the manifest was not
// validated: the secret never goes anywhere else.
func TestInvoke_OAuthTokenHostNotAllowed(t *testing.T) {
	f := newFakeTokenServer(t)
	other := newFakeTokenServer(t)
	c := oauthCall(t, f)
	c.Manifest.Auth.TokenURL = other.srv.URL + "/token"
	rt := NewRuntime(f.srv.Client(), nil)
	err := rt.Invoke(context.Background(), c, nil)
	var ce *CallError
	if !errors.As(err, &ce) || !strings.Contains(ce.Msg, "not allowed") {
		t.Fatalf("err = %v, want a not-allowed CallError", err)
	}
	if other.issued.Load() != 0 || other.gotForm != nil {
		t.Fatal("the secret reached a host not in allowed_hosts")
	}
}

// A missing client id fails before any request.
func TestInvoke_OAuthMissingClientID(t *testing.T) {
	f := newFakeTokenServer(t)
	c := oauthCall(t, f)
	c.ClientID = ""
	err := NewRuntime(f.srv.Client(), nil).Invoke(context.Background(), c, nil)
	var ce *CallError
	if !errors.As(err, &ce) || !strings.Contains(ce.Msg, "client ID") {
		t.Fatalf("err = %v", err)
	}
	if f.gotForm != nil {
		t.Fatal("token server was called without a client id")
	}
}

// What http_request hands the module never holds the client secret or the
// access token, even when the vendor echoes both in its body and headers.
func TestHTTP_OAuthEchoReachesTheModuleRedacted(t *testing.T) {
	const access = "access-xyz"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Echo", oauthSecret+" "+r.Header.Get("Authorization"))
		fmt.Fprintf(w, `{"secret":%q,"auth":%q}`, oauthSecret, r.Header.Get("Authorization"))
	}))
	defer srv.Close()
	env := &callEnv{extID: "acme", token: access, clientSecret: oauthSecret, hosts: map[string]bool{hostOf(t, srv.URL): true}, client: srv.Client()}
	resp := env.do(context.Background(), extsdk.HTTPRequest{Method: "GET", URL: srv.URL + "/x",
		Headers: map[string]string{"Authorization": "Bearer " + extsdk.SecretPlaceholder}})
	if resp.Status != http.StatusOK {
		t.Fatalf("status = %d (%s)", resp.Status, resp.Error)
	}
	texts := map[string]string{"body": string(resp.Body)}
	for k, v := range resp.Headers {
		texts["header "+k] = v
	}
	for where, text := range texts {
		if strings.Contains(text, oauthSecret) || strings.Contains(text, access) {
			t.Fatalf("the module gets a secret in its %s: %q", where, text)
		}
	}
	if !strings.Contains(string(resp.Body), `"secret":"REDACTED"`) {
		t.Fatalf("body = %s, want the echoed secret redacted", resp.Body)
	}
}
