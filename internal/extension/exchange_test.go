package extension

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"openloc/internal/extension/exttest"
	"openloc/pkg/extsdk"
)

func mtPackage(t *testing.T) Package {
	t.Helper()
	p, err := ReadPackage(exttest.MTZip(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func translateCall(p Package, tenant int64, baseURL string, texts ...string) Call {
	return Call{
		TenantID: tenant, Manifest: p.Manifest, Wasm: p.load, SHA256: p.SHA256, Function: extsdk.FuncTranslate,
		Token: "tok-secret", BaseURL: baseURL,
		Input: extsdk.TranslateRequest{
			Context: extsdk.Context{SourceLang: "en", TargetLang: "de", Settings: map[string]string{extsdk.SettingBaseURL: baseURL}},
			Format:  extsdk.FormatPlain, Texts: texts,
		},
	}
}

// fakeMT answers /translate with each text upper-cased, and the "seen" field
// of a LEAK? request as the one text.
func fakeMT(t *testing.T, handle func(w http.ResponseWriter, r *http.Request) bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if handle != nil && handle(w, r) {
			return
		}
		var body struct {
			Texts []string `json:"texts"`
			Seen  *string  `json:"seen"`
		}
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &body); err != nil {
			t.Errorf("vendor body: %v", err)
		}
		out := make([]string, len(body.Texts))
		for i, s := range body.Texts {
			out[i] = strings.ToUpper(s)
		}
		if body.Seen != nil {
			out = []string{"seen:" + *body.Seen}
		}
		_ = json.NewEncoder(w).Encode(extsdk.TranslateResponse{Texts: out})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func testRuntime(srv *httptest.Server, perOrg, max int) *Runtime {
	return NewRuntime(srv.Client(), nil).WithSandboxes(NewSandboxes(perOrg, max))
}

func translate(t *testing.T, rt *Runtime, c Call) (extsdk.TranslateResponse, error) {
	t.Helper()
	var out extsdk.TranslateResponse
	err := rt.Exchange(context.Background(), c, &out)
	return out, err
}

func TestExchange_Translates(t *testing.T) {
	var auth string
	srv := fakeMT(t, func(w http.ResponseWriter, r *http.Request) bool { auth = r.Header.Get("Authorization"); return false })
	rec := &captureRec{}
	rt := NewRuntime(srv.Client(), rec).WithSandboxes(NewSandboxes(4, 10))
	out, err := translate(t, rt, translateCall(mtPackage(t), 1, srv.URL, "hello", "world"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(out.Texts, ",") != "HELLO,WORLD" {
		t.Fatalf("texts = %v", out.Texts)
	}
	if auth != "Bearer tok-secret" {
		t.Fatalf("vendor got Authorization %q", auth)
	}
	if len(rec.entries) != 1 || strings.Contains(rec.entries[0].URL+rec.entries[0].RequestBody, "tok-secret") {
		t.Fatalf("debug record = %+v, want one entry without the key", rec.entries)
	}
}

// The vendor request of an exchange goes through the checks of http_request,
// and the module cannot send one of its own.
func TestExchange_NetworkChecks(t *testing.T) {
	called := false
	srv := fakeMT(t, func(http.ResponseWriter, *http.Request) bool { called = true; return false })
	p := mtPackage(t)

	t.Run("host not allowed", func(t *testing.T) {
		q := p
		q.Manifest.AllowedHosts = []string{"api.example.com"}
		_, err := translate(t, testRuntime(srv, 4, 10), translateCall(q, 1, srv.URL, "x"))
		var ce *CallError
		if !errors.As(err, &ce) || !strings.Contains(ce.Msg, "not in allowed_hosts") || ce.Kind != extsdk.ErrorProvider {
			t.Fatalf("err = %v, want an allowed_hosts refusal", err)
		}
	})
	t.Run("plain http", func(t *testing.T) {
		plainCalled := false
		plain := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { plainCalled = true }))
		defer plain.Close()
		q := p
		q.Manifest.AllowedHosts = []string{strings.TrimPrefix(plain.URL, "http://")}
		c := translateCall(q, 1, "", "x")
		c.Input = extsdk.TranslateRequest{Context: extsdk.Context{Settings: map[string]string{extsdk.SettingBaseURL: plain.URL}}, Texts: []string{"x"}}
		_, err := translate(t, testRuntime(srv, 4, 10), c)
		if err == nil || !strings.Contains(err.Error(), "not in allowed_hosts") || plainCalled {
			t.Fatalf("err = %v, called = %v; want the allowed host refused over plain http", err, plainCalled)
		}
	})
	t.Run("redirect", func(t *testing.T) {
		redirect := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://other.example.com/steal", http.StatusTemporaryRedirect)
		}))
		defer redirect.Close()
		_, err := translate(t, testRuntime(redirect, 4, 10), translateCall(p, 1, redirect.URL, "x"))
		if err == nil || !strings.Contains(err.Error(), "not in allowed_hosts") {
			t.Fatalf("err = %v, want the redirect refused", err)
		}
	})
	t.Run("http_request inside", func(t *testing.T) {
		_, err := translate(t, testRuntime(srv, 4, 10), translateCall(p, 1, srv.URL, "HTTP"))
		if err == nil || !strings.Contains(err.Error(), errNoHTTPInExchange) {
			t.Fatalf("err = %v, want http_request refused", err)
		}
	})
	if called {
		t.Fatal("a refused request reached the vendor")
	}
}

// What one call leaves in a sandbox is readable by the organization's next
// call, never by another organization's.
func TestExchange_OrganizationsNeverShareASandbox(t *testing.T) {
	srv := fakeMT(t, nil)
	p := mtPackage(t)
	rt := testRuntime(srv, 4, 10)
	if _, err := translate(t, rt, translateCall(p, 1, srv.URL, "text of organization A")); err != nil {
		t.Fatal(err)
	}
	out, err := translate(t, rt, translateCall(p, 2, srv.URL, "LEAK?"))
	if err != nil {
		t.Fatal(err)
	}
	if out.Texts[0] != "seen:" {
		t.Fatalf("organization B read %q", out.Texts[0])
	}
	out, err = translate(t, rt, translateCall(p, 1, srv.URL, "LEAK?"))
	if err != nil {
		t.Fatal(err)
	}
	if out.Texts[0] != "seen:text of organization A" {
		t.Fatalf("organization A's own sandbox read %q, want it reused", out.Texts[0])
	}
}

// leaked is what the organization's next call reads from its sandbox: ""
// after the sandbox was thrown away.
func leaked(t *testing.T, rt *Runtime, p Package, base string) string {
	t.Helper()
	out, err := translate(t, rt, translateCall(p, 1, base, "LEAK?"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimPrefix(out.Texts[0], "seen:")
}

func TestExchange_ThrowAwayRules(t *testing.T) {
	srv := fakeMT(t, nil)
	p := mtPackage(t)

	t.Run("above its memory", func(t *testing.T) {
		rt := testRuntime(srv, 1, 10)
		if _, err := translate(t, rt, translateCall(p, 1, srv.URL, "GROW:20")); err != nil {
			t.Fatal(err)
		}
		if got := leaked(t, rt, p, srv.URL); got != "" {
			t.Fatalf("a sandbox above %d MB was reused (read %q)", sandboxMaxMemory>>20, got)
		}
		if got := leaked(t, rt, p, srv.URL); got != "LEAK?" {
			t.Fatalf("a small sandbox was not reused (read %q)", got)
		}
	})
	t.Run("crash", func(t *testing.T) {
		rt := testRuntime(srv, 1, 10)
		if _, err := translate(t, rt, translateCall(p, 1, srv.URL, "CRASH")); err == nil {
			t.Fatal("a crash returned no error")
		}
		if got := leaked(t, rt, p, srv.URL); got != "" {
			t.Fatalf("a crashed sandbox was reused (read %q)", got)
		}
	})
	t.Run("timeout", func(t *testing.T) {
		rt := testRuntime(srv, 1, 10)
		rt.stepTimeout = 200 * time.Millisecond
		if _, err := translate(t, rt, translateCall(p, 1, srv.URL, "SPIN")); err == nil || !strings.Contains(err.Error(), "timed out") {
			t.Fatalf("err = %v, want a timeout", err)
		}
		rt.stepTimeout = exchangeStepTimeout
		if got := leaked(t, rt, p, srv.URL); got != "" {
			t.Fatalf("a timed-out sandbox was reused (read %q)", got)
		}
	})
	t.Run("idle", func(t *testing.T) {
		rt := testRuntime(srv, 1, 10)
		if _, err := translate(t, rt, translateCall(p, 1, srv.URL, "before")); err != nil {
			t.Fatal(err)
		}
		rt.sandboxes.dropIdle(time.Now().Add(sandboxIdleTTL + time.Second))
		if s := rt.sandboxes.Stats(); s.Alive != 0 {
			t.Fatalf("alive = %d after the idle time, want 0", s.Alive)
		}
		if got := leaked(t, rt, p, srv.URL); got != "" {
			t.Fatalf("an idle sandbox was reused (read %q)", got)
		}
	})
	t.Run("update", func(t *testing.T) {
		rt := testRuntime(srv, 1, 10)
		if _, err := translate(t, rt, translateCall(p, 1, srv.URL, "version 1")); err != nil {
			t.Fatal(err)
		}
		// A new version: the same code with a custom section appended.
		q := p
		q.Wasm = append(slices.Clone(p.Wasm), 0x00, 0x03, 0x01, 'x', 'y')
		sum := sha256.Sum256(q.Wasm)
		q.SHA256 = hex.EncodeToString(sum[:])
		out, err := translate(t, rt, translateCall(q, 1, srv.URL, "LEAK?"))
		if err != nil {
			t.Fatal(err)
		}
		if out.Texts[0] != "seen:" {
			t.Fatalf("the updated integration ran in an old sandbox (read %q)", out.Texts[0])
		}
		if s := rt.sandboxes.Stats(); s.Alive != 1 {
			t.Fatalf("alive = %d, want the old sandbox closed", s.Alive)
		}
	})
}

func TestExchange_ErrorKinds(t *testing.T) {
	srv := fakeMT(t, func(w http.ResponseWriter, r *http.Request) bool {
		var body struct{ Texts []string }
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		switch body.Texts[0] {
		case "401":
			w.WriteHeader(http.StatusUnauthorized)
		case "429":
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
		case "418":
			w.WriteHeader(http.StatusTeapot)
		default:
			return false
		}
		return true
	})
	p := mtPackage(t)
	rt := testRuntime(srv, 4, 10)
	for _, tc := range []struct {
		text, kind string
		retry      time.Duration
	}{
		{"401", extsdk.ErrorAuth, 0},
		{"429", extsdk.ErrorRateLimit, 7 * time.Second},
		{"418", extsdk.ErrorProvider, 0}, // a plain error: the kind comes from the status
	} {
		_, err := translate(t, rt, translateCall(p, 1, srv.URL, tc.text))
		var ce *CallError
		if !errors.As(err, &ce) || ce.Kind != tc.kind || ce.RetryAfter != tc.retry || ce.VendorUnreachable {
			t.Errorf("%s: err = %#v, want kind %s, retry %s", tc.text, err, tc.kind, tc.retry)
		}
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := "https://" + ln.Addr().String()
	_ = ln.Close()
	_, err = translate(t, NewRuntime(&http.Client{}, nil).WithSandboxes(NewSandboxes(4, 10)), translateCall(p, 1, closed, "x"))
	var ce *CallError
	if !errors.As(err, &ce) || !ce.VendorUnreachable || ce.Kind != "" {
		t.Fatalf("err = %#v, want VendorUnreachable", err)
	}
}

func TestModuleError_StatusTable(t *testing.T) {
	for status, kind := range map[int]string{401: extsdk.ErrorAuth, 403: extsdk.ErrorAuth, 429: extsdk.ErrorRateLimit, 500: extsdk.ErrorProvider, 0: extsdk.ErrorProvider} {
		if got := moduleError("plain", status).Kind; got != kind {
			t.Errorf("status %d: kind %q, want %q", status, got, kind)
		}
	}
	e := moduleError(extsdk.EncodeError(&extsdk.Error{Kind: extsdk.ErrorQuota, Message: "out of credit"}), 429)
	if e.Kind != extsdk.ErrorQuota || e.Msg != "out of credit" {
		t.Fatalf("structured = %+v", e)
	}
}

// The vendor request ends at the caller's deadline, and never runs past the
// host's maximum.
func TestExchange_VendorRequestDeadline(t *testing.T) {
	release := make(chan struct{})
	srv := fakeMT(t, func(http.ResponseWriter, *http.Request) bool { <-release; return true })
	defer close(release)
	p := mtPackage(t)

	rt := testRuntime(srv, 4, 10)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := rt.Exchange(ctx, translateCall(p, 1, srv.URL, "slow"), nil)
	if err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("err = %v after %s, want the caller's deadline", err, time.Since(start))
	}

	// The host maximum ends a vendor that does not answer: the vendor is
	// unreachable, not refused by the host.
	rt.exchangeTimeout = 300 * time.Millisecond
	start = time.Now()
	err = rt.Exchange(context.Background(), translateCall(p, 1, srv.URL, "slow"), nil)
	var ce *CallError
	if !errors.As(err, &ce) || !ce.VendorUnreachable || ce.Kind != "" || time.Since(start) > 5*time.Second {
		t.Fatalf("err = %+v after %s, want an unreachable vendor at the host maximum", err, time.Since(start))
	}
}

// An exchange runs in the calling organization's set; without one it is
// refused before anything starts.
func TestExchange_NeedsTheOrganization(t *testing.T) {
	called := false
	srv := fakeMT(t, func(http.ResponseWriter, *http.Request) bool { called = true; return false })
	rt := testRuntime(srv, 4, 10)
	_, err := translate(t, rt, translateCall(mtPackage(t), 0, srv.URL, "x"))
	if err == nil || called || rt.sandboxes.Stats().Alive != 0 {
		t.Fatalf("err = %v, vendor called = %v, alive = %d; want a refusal before any sandbox or request",
			err, called, rt.sandboxes.Stats().Alive)
	}
}

// An access token the vendor refuses before it expires is dropped, so the
// next exchange gets a new one.
func TestExchange_OAuthRevokedTokenIsRenewed(t *testing.T) {
	var issued int
	var got []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			issued++
			fmt.Fprintf(w, `{"access_token":"access-%d","token_type":"bearer","expires_in":86400}`, issued)
			return
		}
		auth := r.Header.Get("Authorization")
		got = append(got, auth)
		if auth == "Bearer access-1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(extsdk.TranslateResponse{Texts: []string{"X"}})
	}))
	defer srv.Close()
	c := translateCall(mtPackage(t), 1, srv.URL, "x")
	c.Manifest.Auth = &extsdk.Auth{Type: extsdk.AuthOAuthClientCredentials, TokenURL: srv.URL + "/token", ClientIDField: "client_id"}
	c.ClientID = "client-1"
	rt := testRuntime(srv, 4, 10)

	_, err := translate(t, rt, c)
	var ce *CallError
	if !errors.As(err, &ce) || ce.VendorStatus != http.StatusUnauthorized || !ce.TokenRefused {
		t.Fatalf("err = %+v, want the vendor's 401 marked as a refused token", err)
	}
	if _, err := translate(t, rt, c); err != nil {
		t.Fatalf("the exchange after a revoked token: %v", err)
	}
	if strings.Join(got, ",") != "Bearer access-1,Bearer access-2" {
		t.Fatalf("vendor got %v, want a new token after the 401", got)
	}
}

func TestExchange_Complete(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(extsdk.CompleteResponse{Text: "ok", Finish: extsdk.FinishStop, Usage: extsdk.Usage{Input: 10, Output: 2, CacheRead: 4}})
	}))
	defer srv.Close()
	p, err := ReadPackage(exttest.AIZip(t, nil))
	if err != nil {
		t.Fatal(err)
	}
	var out extsdk.CompleteResponse
	err = testRuntime(srv, 4, 10).Exchange(context.Background(), Call{
		TenantID: 1, Manifest: p.Manifest, Wasm: p.load, SHA256: p.SHA256, Function: extsdk.FuncComplete, Token: "tok-secret", BaseURL: srv.URL,
		Input: extsdk.CompleteRequest{Context: extsdk.Context{Settings: map[string]string{extsdk.SettingBaseURL: srv.URL}}, Model: "m", User: "u", MaxTokens: 100},
	}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if out.Text != "ok" || out.Usage.CacheRead != 4 {
		t.Fatalf("out = %+v", out)
	}
}

// benchmarkExchange translates a batch of 50 texts of 200 characters against
// a vendor that answers at once; fresh drops the sandbox after every call.
func benchmarkExchange(b *testing.B, fresh bool) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Texts []string }
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_ = json.NewEncoder(w).Encode(extsdk.TranslateResponse{Texts: body.Texts})
	}))
	defer srv.Close()
	p, err := ReadPackage(exttest.MTZip(b, nil))
	if err != nil {
		b.Fatal(err)
	}
	rt := NewRuntime(srv.Client(), nil).WithSandboxes(NewSandboxes(4, 10))
	texts := make([]string, 50)
	for i := range texts {
		texts[i] = strings.Repeat("x", 200)
	}
	c := translateCall(p, 1, srv.URL, texts...)
	if err := rt.Exchange(context.Background(), c, nil); err != nil { // compile once
		b.Fatal(err)
	}
	b.ResetTimer()
	for range b.N {
		if fresh {
			rt.sandboxes.dropIdle(time.Now().Add(time.Hour))
		}
		if err := rt.Exchange(context.Background(), c, nil); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkExchange_ReusedSandbox(b *testing.B) { benchmarkExchange(b, false) }
func BenchmarkExchange_NewSandbox(b *testing.B)    { benchmarkExchange(b, true) }
