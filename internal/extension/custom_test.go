package extension

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/pkg/extsdk"
	"openloc/pkg/extsign"
)

// withCustom sets the custom settings until the test ends.
func withCustom(t *testing.T, s CustomSettings) {
	t.Helper()
	prev := Custom()
	ConfigureCustom(s)
	t.Cleanup(func() { ConfigureCustom(prev) })
}

// safeBuffer is a bytes.Buffer safe for the logger and the test at once.
type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// captureLogs sends the process log to a buffer until the test ends.
func captureLogs(t *testing.T) *safeBuffer {
	t.Helper()
	buf := &safeBuffer{}
	prev := logging.L()
	logging.Init(logging.Options{ECS: true, Writer: buf, Level: slog.LevelDebug})
	t.Cleanup(func() { logging.SetLogger(prev) })
	return buf
}

// customCall is a local predict call of mockqe as a custom integration of
// organization 1.
func customCall(p Package, targets ...string) Call {
	rows := make([]extsdk.PredictRow, len(targets))
	for i, tg := range targets {
		rows[i] = extsdk.PredictRow{ID: "1", Source: "s", Target: tg}
	}
	c := predictCall(p, "tok", "", rows...)
	c.TenantID, c.Custom = 1, true
	return c
}

func TestInstalled_Custom(t *testing.T) {
	sideloaded := db.Extension{Tier: extsign.TierSideloaded}
	cases := []struct {
		name string
		inst Installed
		want bool
	}{
		{"uploaded", Installed{Row: sideloaded}, true},
		{"verified", Installed{Row: db.Extension{Tier: extsign.TierVerified}}, false},
		{"pre-installed", Installed{Row: sideloaded, Server: true}, false},
		{"from the Store", Installed{Row: sideloaded, Store: true}, false},
	}
	for _, c := range cases {
		if got := c.inst.Custom(); got != c.want {
			t.Errorf("%s: Custom() = %v, want %v", c.name, got, c.want)
		}
	}
	svc := &Service{}
	if !svc.call(cases[0].inst, extsdk.FuncPredict, Secrets{}, "", nil).Custom {
		t.Error("the call of an uploaded integration is not marked custom")
	}
	if svc.call(cases[1].inst, extsdk.FuncPredict, Secrets{}, "", nil).Custom {
		t.Error("the call of a verified integration is marked custom")
	}
}

// Dev mode logs a custom module's own error text and its output; without it,
// or for any other module, neither reaches the log. The error's LogMessage,
// which error reports carry, never holds the module's text.
func TestInvoke_DevModeLogsModuleTextAndOutput(t *testing.T) {
	p := mockPackage(t)
	cases := []struct {
		name         string
		dev, custom  bool
		wantInTheLog bool
	}{
		{"dev mode, custom", true, true, true},
		{"dev mode off", false, true, false},
		{"dev mode, not custom", true, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withCustom(t, CustomSettings{DevMode: tc.dev})
			logs := captureLogs(t)
			rt := NewRuntime(nil, nil)

			c := customCall(p, "PRINT:hello-output")
			c.Custom = tc.custom
			if err := rt.Invoke(context.Background(), c, nil); err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"out hello-output", "err hello-output"} {
				if got := strings.Contains(logs.String(), want); got != tc.wantInTheLog {
					t.Errorf("log has %q: %v, want %v\n%s", want, got, tc.wantInTheLog, logs)
				}
			}

			c = customCall(p, "ERROR:module-says-why")
			c.Custom = tc.custom
			err := rt.Invoke(context.Background(), c, nil)
			var ce *CallError
			if !errors.As(err, &ce) {
				t.Fatalf("err = %v, want a CallError", err)
			}
			if got := strings.Contains(logs.String(), "module-says-why"); got != tc.wantInTheLog {
				t.Errorf("log has the module's error text: %v, want %v\n%s", got, tc.wantInTheLog, logs)
			}
			if reported := logging.SafeErrorMessage(err); strings.Contains(reported, "module-says-why") {
				t.Errorf("the error's LogMessage %q carries the module's text", reported)
			}
		})
	}
}

// A manifest may list a host without a dot, such as localhost, only in dev
// mode.
func TestValidate_HostWithoutDotNeedsDevMode(t *testing.T) {
	m := validManifest()
	m.AllowedHosts = []string{"localhost:8080"}
	m.Settings[1].Default = "http://localhost:8080"
	withCustom(t, CustomSettings{})
	if err := Validate(&m); err == nil {
		t.Fatal("localhost and an http default accepted without dev mode")
	}
	withCustom(t, CustomSettings{DevMode: true})
	if err := Validate(&m); err != nil {
		t.Fatalf("dev mode: %v", err)
	}
}

// Without dev mode, the refusal of a host without a dot names the setting
// that allows it, so a developer knows what to turn on.
func TestValidate_HostWithoutDotNamesDevMode(t *testing.T) {
	m := validManifest()
	m.AllowedHosts = []string{"localhost"}
	withCustom(t, CustomSettings{})
	err := Validate(&m)
	if err == nil || !strings.Contains(err.Error(), "EXTENSION_DEV_MODE=on") {
		t.Fatalf("err = %v, want it to name EXTENSION_DEV_MODE=on", err)
	}
}

// In dev mode a custom module reaches a local vendor over plain http; without
// dev mode, or for any other module, the call is refused.
func TestInvoke_DevModeReachesLocalHTTPVendor(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		_, _ = w.Write([]byte(`{"rows":[]}`))
	}))
	defer srv.Close()
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	base := "http://localhost:" + port
	p := mockPackage(t)

	cases := []struct {
		name        string
		dev, custom bool
		wantCalled  bool
	}{
		{"dev mode, custom", true, true, true},
		{"dev mode off", false, true, false},
		{"dev mode, not custom", true, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withCustom(t, CustomSettings{DevMode: tc.dev})
			mu.Lock()
			calls = 0
			mu.Unlock()
			c := predictCall(p, "tok", base, extsdk.PredictRow{ID: "1", Target: "x"})
			c.TenantID, c.Custom = 1, tc.custom
			err := NewRuntime(nil, nil).Invoke(context.Background(), c, nil)
			mu.Lock()
			called := calls > 0
			mu.Unlock()
			if called != tc.wantCalled || (err == nil) != tc.wantCalled {
				t.Fatalf("called = %v, err = %v; want called %v", called, err, tc.wantCalled)
			}
		})
	}
}

// A refused dial tells the module "address not allowed", never the address
// the host resolved the name to.
func TestInvoke_DialErrorHidesTheAddress(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	p := mockPackage(t)
	err = NewRuntime(nil, nil).Invoke(context.Background(),
		predictCall(p, "tok", "https://localhost:"+port, extsdk.PredictRow{ID: "1", Target: "x"}), nil)
	var ce *CallError
	if !errors.As(err, &ce) {
		t.Fatalf("err = %v, want a CallError", err)
	}
	if !strings.Contains(ce.Msg, "address not allowed") {
		t.Errorf("msg = %q, want \"address not allowed\"", ce.Msg)
	}
	for _, addr := range []string{"127.0.0.1", "::1", "non-public"} {
		if strings.Contains(ce.Msg, addr) {
			t.Errorf("msg = %q names the resolved address", ce.Msg)
		}
	}
}

// hideAddress keeps a failed dial's text free of the resolved address.
func TestHideAddress(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = (&http.Client{}).Get("http://localhost:" + port + "/x")
	if err == nil {
		t.Fatal("the closed port answered")
	}
	got := hideAddress(err).Error()
	if !strings.Contains(got, "could not connect") || strings.Contains(got, "127.0.0.1") || strings.Contains(got, "[::1]") {
		t.Fatalf("hideAddress = %q, want \"could not connect\" without the resolved address", got)
	}
	other := errors.New("other")
	if hideAddress(other) != other {
		t.Fatal("an error that is no dial error changed")
	}
}

// Without dev mode a custom module cannot reach a private address, also
// over https; with dev mode only a custom module can.
func TestInvoke_PrivateAddressNeedsDevModeAndCustom(t *testing.T) {
	called := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer srv.Close()
	p := mockPackage(t)
	for _, tc := range []struct {
		name        string
		dev, custom bool
	}{
		{"custom, dev mode off", false, true},
		{"not custom, dev mode on", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withCustom(t, CustomSettings{DevMode: tc.dev})
			called = false
			c := predictCall(p, "tok", srv.URL, extsdk.PredictRow{ID: "1", Target: "x"})
			c.TenantID, c.Custom = 1, tc.custom
			err := NewRuntime(nil, nil).Invoke(context.Background(), c, nil)
			var ce *CallError
			if !errors.As(err, &ce) || !strings.Contains(ce.Msg, "address not allowed") {
				t.Fatalf("err = %v, want the refusal of the private address", err)
			}
			if called {
				t.Fatal("the private address was called")
			}
		})
	}
}

// A network error that is no dial error, such as a reset connection, also
// reaches the module without the addresses.
func TestHideAddress_ReadError(t *testing.T) {
	err := &url.Error{Op: "Post", URL: "https://api.example.com/x", Err: &net.OpError{
		Op: "read", Net: "tcp",
		Source: &net.TCPAddr{IP: net.ParseIP("10.1.2.3"), Port: 5555},
		Addr:   &net.TCPAddr{IP: net.ParseIP("203.0.113.7"), Port: 443},
		Err:    syscall.ECONNRESET,
	}}
	got := hideAddress(err).Error()
	if !strings.Contains(got, "connection failed") || strings.Contains(got, "10.1.2.3") || strings.Contains(got, "203.0.113.7") {
		t.Fatalf("hideAddress = %q, want \"connection failed\" without the addresses", got)
	}
}

// In dev mode one runtime keeps a module compiled twice: the same zip runs
// custom in one organization, with its output logged, and verified in
// another, without.
func TestInvoke_DevModeCapturesOnlyTheCustomCallOfOneZip(t *testing.T) {
	p := mockPackage(t)
	withCustom(t, CustomSettings{DevMode: true})
	for _, customFirst := range []bool{true, false} {
		logs := captureLogs(t)
		rt := NewRuntime(nil, nil)
		order := []bool{customFirst, !customFirst}
		for _, custom := range order {
			text := "trusted-line"
			if custom {
				text = "custom-line"
			}
			c := customCall(p, "PRINT:"+text)
			c.Custom = custom
			if err := rt.Invoke(context.Background(), c, nil); err != nil {
				t.Fatal(err)
			}
		}
		if !strings.Contains(logs.String(), "out custom-line") {
			t.Errorf("custom first %v: the custom call's output is not in the log\n%s", customFirst, logs)
		}
		if strings.Contains(logs.String(), "trusted-line") {
			t.Errorf("custom first %v: the verified call's output reached the log\n%s", customFirst, logs)
		}
	}
}
