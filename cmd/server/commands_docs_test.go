package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openloc/internal/config"
)

// `server docs` serves the documentation sites from the binary alone: the
// database address points nowhere and the pages are still there, the help
// page filled in for readers that run no JavaScript.
func TestDocsServer_NeedsNoDatabase(t *testing.T) {
	static, _ := writeAppStaticDir(t)
	cfg := config.Config{
		BaseURL:       "https://app.example.com",
		DocsHost:      "docs.example.com",
		DeveloperHost: "developer.example.com",
		// An old name of the API docs' host.
		DeveloperHostAliases: []string{"old-developer.example.com"},
		DatabaseURL:          "postgres://nobody@127.0.0.1:1/none",
		RedisAddr:            "127.0.0.1:1",
		StaticDir:            static,
	}
	h, err := newDocsHandler(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ host, path, want string }{
		{"docs.example.com", "/api/docs", `"slug"`},
		{"docs.example.com", "/", "<title>Docs · OpenLoc</title>"},
		{"developer.example.com", "/api/api-docs/openapi.json", `"openapi"`},
		{"developer.example.com", "/", "<title>API · OpenLoc</title>"},
	} {
		req := httptest.NewRequest(http.MethodGet, c.path, nil)
		req.Host = c.host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s%s = %d, want 200 containing %q; body starts %.200q", c.host, c.path, rec.Code, c.want, rec.Body.String())
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/endpoints/getJob?tab=go", nil)
	req.Host = "old-developer.example.com"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if want := "https://developer.example.com/endpoints/getJob?tab=go"; rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != want {
		t.Errorf("old host = %d to %q, want 301 to %q", rec.Code, rec.Header().Get("Location"), want)
	}
}

// Without a documentation host there is nothing to serve: the command says so
// instead of starting a server that answers nothing.
func TestDocsCommand_RefusesWithoutAHost(t *testing.T) {
	t.Setenv("DOCS_HOST", "")
	t.Setenv("DEVELOPER_HOST", "")
	var stdout, stderr bytes.Buffer
	handled, code := runCommand([]string{"docs"}, strings.NewReader(""), &stdout, &stderr)
	if !handled || code != 1 {
		t.Fatalf("handled=%v code=%d, want true 1 (stderr %q)", handled, code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "DOCS_HOST") {
		t.Errorf("stderr = %q, want it to name DOCS_HOST", stderr.String())
	}
}

// An alias naming DEVELOPER_HOST would redirect the API docs to themselves:
// the docs-only server refuses it as the app does.
func TestDocsCommand_RefusesAliasOfItself(t *testing.T) {
	t.Setenv("DOCS_HOST", "")
	t.Setenv("DEVELOPER_HOST", "developers.example.com")
	t.Setenv("DEVELOPER_HOST_ALIASES", "developers.example.com")
	var stdout, stderr bytes.Buffer
	handled, code := runCommand([]string{"docs"}, strings.NewReader(""), &stdout, &stderr)
	if !handled || code != 1 {
		t.Fatalf("handled=%v code=%d, want true 1 (stderr %q)", handled, code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "DEVELOPER_HOST_ALIASES") {
		t.Errorf("stderr = %q, want it to name DEVELOPER_HOST_ALIASES", stderr.String())
	}
}
