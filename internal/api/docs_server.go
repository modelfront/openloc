package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"openloc/internal/docseo"
	"openloc/internal/httputil"
	"openloc/internal/productdocs"
	"openloc/internal/publicapi"
)

// mountDocs serves the user help at /api/docs and the API guides at
// /api/api-docs, with the API's OpenAPI document. A nil index leaves its route
// unmounted. auth runs before the handlers: the app passes its optional
// sign-in, so a signed-in caller gets the pages for their role; without it
// every caller gets the pages every role may read. Rate-limited per IP like
// the other unauthenticated routes, one budget for both sets.
func mountDocs(r chi.Router, docs, apiDocs *productdocs.Index, spec *publicapi.Spec, auth ...func(http.Handler) http.Handler) {
	limiter := httputil.NewRateLimiter(10, 40)
	mount := func(path string, idx *productdocs.Index, extra func(chi.Router)) {
		h := productdocs.NewHandler(idx)
		r.Route(path, func(r chi.Router) {
			r.Use(limiter.Middleware)
			r.Use(auth...)
			if extra != nil {
				extra(r)
			}
			// Static routes before the slug catch-all.
			r.Get("/search", h.HandleSearch)
			r.Get("/assets/*", h.HandleAsset)
			r.Get("/", h.HandleTree)
			r.Get("/*", h.HandlePage)
		})
	}
	if docs != nil {
		mount("/api/docs", docs, nil)
	}
	if apiDocs != nil {
		mount("/api/api-docs", apiDocs, func(r chi.Router) {
			// The endpoint reference reads the customer API's OpenAPI document
			// here, without a key. /api/v1/openapi.json, for API clients, keeps
			// the key and the per-key limit.
			if spec != nil {
				r.Get("/openapi.json", spec.ServeHTTP)
			}
		})
	}
}

// withDocSiteConfig adds to /api/config the app's address, for links from the
// documentation hosts, and each documentation site's one address (empty when
// it stays at /docs or /api-docs) with whether this request came in on it.
// BASE_URL need not match the address the app is served on, so which site a
// request came in on is decided here, from the request's host.
func withDocSiteConfig(r *http.Request, baseURL, docsHost, developerHost string, cfg map[string]any) map[string]any {
	cfg["app_url"] = baseURL
	cfg["docs_url"] = httputil.HostOrigin(baseURL, docsHost)
	cfg["docs_host"] = onHost(r, docsHost)
	cfg["developer_url"] = httputil.HostOrigin(baseURL, developerHost)
	cfg["developer_host"] = onHost(r, developerHost)
	return cfg
}

func handleHealth(w http.ResponseWriter, _ *http.Request) {
	httputil.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// DocsDeps is what the docs-only server (`server docs`) needs: the embedded
// documentation and the two hosts. No database, queue, storage or secret.
type DocsDeps struct {
	Docs     *productdocs.Index
	APIDocs  *productdocs.Index
	APISpec  *publicapi.Spec
	DocPages *docseo.Sites
	// BaseURL is the app's address, where the docs' "sign in" and app links
	// go; the documentation hosts take its scheme and port.
	BaseURL              string
	DocsHost             string
	DeveloperHost        string
	DeveloperHostAliases []string
	TrustedProxyHops     int
	Environment          string
	Revision             string
	// ReleaseVersion is the public release this build is (v0.2.0); empty when unset.
	ReleaseVersion string
	// StoreDeveloperURL is the Store's developer portal, which the API docs
	// link to; empty when the server names no Store.
	StoreDeveloperURL string
}

// NewDocsRouter serves the documentation sites alone, from the binary's
// embedded pages: their API, /api/config, /health, robots.txt and the
// sitemap. Every reader is anonymous, so the pages are the ones every role may
// read. Every other API path is a 404. The caller mounts the SPA after it.
func NewDocsRouter(d DocsDeps) chi.Router {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(httputil.ClientIP(d.TrustedProxyHops))
	useCoreMiddleware(r)
	r.Use(docSitesOnly(d.BaseURL, docSites(d.DocsHost, d.DeveloperHost, d.DeveloperHostAliases)))
	docHosts := []string{d.DocsHost, d.DeveloperHost}
	r.Use(blockCrawlers(docHosts))

	r.Get("/health", handleHealth)
	r.Get("/api/config", func(w http.ResponseWriter, r *http.Request) {
		httputil.JSON(w, http.StatusOK, withDocSiteConfig(r, d.BaseURL, d.DocsHost, d.DeveloperHost, map[string]any{
			"version":             d.Revision,
			"release_version":     d.ReleaseVersion,
			"environment":         d.Environment,
			"error_reporting":     false,
			"playground":          false,
			"issues":              false,
			"issues_team":         false,
			"llm_log":             false,
			"store_developer_url": d.StoreDeveloperURL,
		}))
	})
	r.Get("/robots.txt", robotsTxt(d.BaseURL, docHosts))
	r.Get("/sitemap.xml", sitemapXML(d.DocPages))
	mountDocs(r, d.Docs, d.APIDocs, d.APISpec)

	r.Handle("/api/*", http.NotFoundHandler())
	r.Handle("/mcp", http.NotFoundHandler())
	r.Handle("/oauth/*", http.NotFoundHandler())
	return r
}
