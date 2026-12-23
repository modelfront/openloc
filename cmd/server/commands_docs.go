package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"openloc/internal/api"
	"openloc/internal/appstore"
	"openloc/internal/config"
	"openloc/internal/docseo"
	"openloc/internal/errtrack"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/productdocs"
	"openloc/internal/publicapi"
)

// docSet is the embedded documentation, parsed once at startup.
type docSet struct {
	docs    *productdocs.Index
	apiDocs *productdocs.Index
	spec    *publicapi.Spec
	pages   *docseo.Sites // the sites' pages as plain HTML, for crawlers
}

// loadDocs parses the user help, the API guides and the API's OpenAPI
// document. On failure it also returns the log action naming the part that
// failed.
func loadDocs(cfg config.Config) (docSet, string, error) {
	docs, err := productdocs.Default()
	if err != nil {
		return docSet{}, "startup-docs-invalid", fmt.Errorf("user documentation: %w", err)
	}
	apiDocs, err := productdocs.API()
	if err != nil {
		return docSet{}, "startup-api-docs-invalid", fmt.Errorf("API guides: %w", err)
	}
	spec, err := publicapi.LoadSpec()
	if err != nil {
		return docSet{}, "startup-api-spec-invalid", fmt.Errorf("API specification: %w", err)
	}
	pages := api.DocPages(cfg.BaseURL, cfg.DocsHost, cfg.DeveloperHost, docs, apiDocs, spec)
	return docSet{docs, apiDocs, spec, pages}, "", nil
}

// newDocsHandler is the docs-only server: the documentation sites and the SPA
// that shows them, from the binary and STATIC_DIR alone.
func newDocsHandler(cfg config.Config) (http.Handler, error) {
	if cfg.DocsHost == "" && cfg.DeveloperHost == "" {
		return nil, errors.New("set DOCS_HOST, DEVELOPER_HOST or both: they name the sites this server answers")
	}
	if err := cfg.ValidateDocHosts(); err != nil {
		return nil, err
	}
	if httputil.HostOrigin(cfg.BaseURL, "example.com") == "" {
		return nil, errors.New("BASE_URL must be the app's absolute URL: the docs link to it, and the sites take its scheme and port")
	}
	if cfg.StaticDir == "" {
		return nil, errors.New("set STATIC_DIR to the built frontend: it draws the pages")
	}
	set, _, err := loadDocs(cfg)
	if err != nil {
		return nil, err
	}
	r := api.NewDocsRouter(api.DocsDeps{
		Docs: set.docs, APIDocs: set.apiDocs, APISpec: set.spec, DocPages: set.pages,
		BaseURL: cfg.BaseURL, DocsHost: cfg.DocsHost, DeveloperHost: cfg.DeveloperHost, DeveloperHostAliases: cfg.DeveloperHostAliases,
		TrustedProxyHops: cfg.TrustedProxyHops, Environment: cfg.Environment, Revision: cfg.Revision, ReleaseVersion: cfg.ReleaseVersion,
		StoreDeveloperURL: appstore.DeveloperURL(cfg.AppStoreURL),
	})
	addSPAHandler(r, cfg.StaticDir, set.pages)
	return r, nil
}

// docsShutdownTimeout is how long in-flight requests get on SIGTERM. Doc
// pages answer in milliseconds; this only covers a slow client.
const docsShutdownTimeout = 10 * time.Second

// runDocs serves the documentation sites until SIGINT or SIGTERM.
func runDocs(cfg config.Config, stdout io.Writer) error {
	h, err := newDocsHandler(cfg)
	if err != nil {
		return err
	}
	logging.Init(logging.Options{
		ECS:         logging.ECSEnabled(cfg.ECSLogging),
		Version:     cfg.Revision,
		Environment: cfg.Environment,
	})
	flushNotices := errtrack.Init(errtrack.Options{
		APIKey:      cfg.HoneybadgerAPIKey,
		Environment: cfg.Environment,
		Revision:    cfg.Revision,
	})
	defer flushNotices()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	srv := &http.Server{Addr: ":" + cfg.Port, Handler: h, ReadHeaderTimeout: 10 * time.Second}
	served := make(chan error, 1)
	go func() { served <- srv.ListenAndServe() }()
	fmt.Fprintf(stdout, "serving the documentation sites (%s %s) on :%s\n", cfg.DocsHost, cfg.DeveloperHost, cfg.Port)

	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), docsShutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
