package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openloc/internal/productdocs"
	"openloc/internal/publicapi"
)

func newTestDocsRouter(t *testing.T) http.Handler {
	t.Helper()
	docs, err := productdocs.Default()
	if err != nil {
		t.Fatal(err)
	}
	apiDocs, err := productdocs.API()
	if err != nil {
		t.Fatal(err)
	}
	spec, err := publicapi.LoadSpec()
	if err != nil {
		t.Fatal(err)
	}
	const base, docsHost, devHost = "https://app.example.com", "docs.example.com", "developer.example.com"
	return NewDocsRouter(DocsDeps{
		Docs: docs, APIDocs: apiDocs, APISpec: spec,
		DocPages: DocPages(base, docsHost, devHost, docs, apiDocs, spec),
		BaseURL:  base, DocsHost: docsHost, DeveloperHost: devHost,
		Environment: "production", Revision: "v1.2.3", ReleaseVersion: "v0.9.0",
		StoreDeveloperURL: "https://store.example.com/developer",
	})
}

func docsGet(t *testing.T, h http.Handler, host, path, bearer string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Host = host
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// The docs-only server answers the two documentation sites with no database,
// queue or storage behind it, and nothing of the app's API.
func TestDocsRouter_ServesOnlyTheDocumentation(t *testing.T) {
	h := newTestDocsRouter(t)

	cases := []struct {
		host, path string
		want       int
	}{
		{"docs.example.com", "/api/docs", http.StatusOK},
		{"docs.example.com", "/api/docs/search?q=project", http.StatusOK},
		{"docs.example.com", "/api/config", http.StatusOK},
		{"docs.example.com", "/robots.txt", http.StatusOK},
		{"docs.example.com", "/sitemap.xml", http.StatusOK},
		{"developer.example.com", "/api/api-docs", http.StatusOK},
		{"developer.example.com", "/api/api-docs/openapi.json", http.StatusOK},
		{"developer.example.com", "/sitemap.xml", http.StatusOK},
		{"pod-ip:8080", "/health", http.StatusOK},
		// The app's API does not exist here, on any host.
		{"docs.example.com", "/api/projects", http.StatusNotFound},
		{"docs.example.com", "/api/auth/me", http.StatusNotFound},
		{"docs.example.com", "/mcp", http.StatusNotFound},
		{"developer.example.com", "/api/v1/projects", http.StatusNotFound},
		{"pod-ip:8080", "/api/projects", http.StatusNotFound},
		{"pod-ip:8080", "/api/auth/login", http.StatusNotFound},
		// Each site keeps its one address.
		{"developer.example.com", "/api/docs", http.StatusNotFound},
		{"docs.example.com", "/api-docs", http.StatusMovedPermanently},
	}
	for _, c := range cases {
		if rec := docsGet(t, h, c.host, c.path, ""); rec.Code != c.want {
			t.Errorf("%s%s = %d, want %d (body %q)", c.host, c.path, rec.Code, c.want, rec.Body.String())
		}
	}
}

// Every reader is anonymous: a credential is ignored, never checked against a
// database the server does not have, and the pages are the all-role set.
func TestDocsRouter_EveryReaderIsAnonymous(t *testing.T) {
	h := newTestDocsRouter(t)
	anon := docsGet(t, h, "docs.example.com", "/api/docs", "")
	withToken := docsGet(t, h, "docs.example.com", "/api/docs", "not-a-real-token")
	if withToken.Code != http.StatusOK {
		t.Fatalf("with a token: %d %q", withToken.Code, withToken.Body.String())
	}
	if anon.Body.String() != withToken.Body.String() {
		t.Error("a request with a token got a different page tree than an anonymous one")
	}
}

// The SPA's bootstrap config tells it which site it is on and where the app
// is, and turns off everything that needs the app.
func TestDocsRouter_Config(t *testing.T) {
	h := newTestDocsRouter(t)
	rec := docsGet(t, h, "developer.example.com", "/api/config", "")
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	want := map[string]any{
		"version":             "v1.2.3",
		"release_version":     "v0.9.0",
		"app_url":             "https://app.example.com",
		"docs_url":            "https://docs.example.com",
		"docs_host":           false,
		"developer_url":       "https://developer.example.com",
		"developer_host":      true,
		"error_reporting":     false,
		"playground":          false,
		"issues":              false,
		"store_developer_url": "https://store.example.com/developer",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
	if robots := docsGet(t, h, "docs.example.com", "/robots.txt", "").Body.String(); !strings.Contains(robots, "Allow: /") {
		t.Errorf("robots.txt on the docs host = %q, want crawlers allowed", robots)
	}
}
