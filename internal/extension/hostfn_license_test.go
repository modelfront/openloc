package extension

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"openloc/pkg/extsdk"
)

const leakLicense = "lic/+=9Zq"

func noLicense(t *testing.T, where, s string) {
	t.Helper()
	if strings.Contains(s, leakLicense) || strings.Contains(s, url.QueryEscape(leakLicense)) {
		t.Fatalf("%s leaks the license key: %q", where, s)
	}
}

// The license key fills its placeholder in the URL, headers and body of a
// request to an allowed host, and a vendor that echoes it does not hand it to
// the module.
func TestHTTP_LicenseKeyFilledAndRedacted(t *testing.T) {
	var gotQuery, gotHeader, gotBody string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery, gotHeader = r.URL.Query().Get("lic"), r.Header.Get("X-License")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("X-Echo", gotHeader)
		w.Write([]byte(`{"license":"` + gotHeader + `","escaped":"` + url.QueryEscape(gotHeader) + `"}`))
	}))
	defer srv.Close()
	env := &callEnv{extID: "acme", token: leakToken, license: leakLicense,
		hosts: map[string]bool{hostOf(t, srv.URL): true}, client: srv.Client()}
	resp := env.do(context.Background(), extsdk.HTTPRequest{
		Method:  "POST",
		URL:     srv.URL + "/v?lic=" + extsdk.LicenseKeyPlaceholder,
		Headers: map[string]string{"X-License": extsdk.LicenseKeyPlaceholder},
		Body:    []byte(`{"license":"` + extsdk.LicenseKeyPlaceholder + `"}`),
	})
	if resp.Error != "" {
		t.Fatal(resp.Error)
	}
	if gotQuery != leakLicense || gotHeader != leakLicense || gotBody != `{"license":"`+leakLicense+`"}` {
		t.Fatalf("vendor got query %q, header %q, body %q; want the license key in each", gotQuery, gotHeader, gotBody)
	}
	noLicense(t, "response body", string(resp.Body))
	noLicense(t, "response header", resp.Headers["X-Echo"])
}

// The license key never goes to a host outside allowed_hosts, and its
// placeholder may not stand in the host.
func TestHTTP_LicenseKeyOnlyTowardAllowedHosts(t *testing.T) {
	called := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer srv.Close()
	env := &callEnv{extID: "acme", token: leakToken, license: leakLicense,
		hosts: map[string]bool{"api.example.com": true}, client: srv.Client()}
	resp := env.do(context.Background(), extsdk.HTTPRequest{Method: "GET", URL: srv.URL + "/v?lic=" + extsdk.LicenseKeyPlaceholder})
	if resp.Error == "" || called {
		t.Fatalf("a request to a host outside allowed_hosts went out (called=%v, err=%q)", called, resp.Error)
	}
	for _, raw := range []string{
		"https://" + extsdk.LicenseKeyPlaceholder + "/",
		"https://" + extsdk.LicenseKeyPlaceholder + ".example.com/",
	} {
		resp := env.do(context.Background(), extsdk.HTTPRequest{Method: "GET", URL: raw})
		if resp.Error == "" {
			t.Fatalf("%s: want a refusal", raw)
		}
		noLicense(t, "refusal for "+raw, resp.Error)
	}
}
