package apptest

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/api"
	"openloc/internal/notification"
	"openloc/internal/testutil"
)

// The addresses of NewTestRouterWithPortalHost's server.
const (
	AppHost    = "app.example.com"
	PortalHost = "portal.example.com"
)

// NewTestRouterWithPortalHost is NewTestRouter on a server whose Portal has a
// host of its own. sender may be nil.
func NewTestRouterWithPortalHost(pool *pgxpool.Pool, sender notification.Sender) chi.Router {
	return api.NewRouter(portalHostDeps(pool, sender))
}

// NewTestRouterWithPortalHostTerms is NewTestRouterWithPortalHost on a server
// that holds an organization until it accepts the Store Terms.
func NewTestRouterWithPortalHostTerms(pool *pgxpool.Pool) chi.Router {
	deps := portalHostDeps(pool, nil)
	deps.StoreTermsHold = true
	return api.NewRouter(deps)
}

func portalHostDeps(pool *pgxpool.Pool, sender notification.Sender) api.Deps {
	deps := testDeps(pool, nil, "", testutil.TestAICatalog(pool), nil)
	deps.BaseURL, deps.PortalHost = "https://"+AppHost, PortalHost
	deps.EmailSender = sender
	return deps
}

// DoOnHost sends a request to host with token ("" for none), as a bearer.
func DoOnHost(t testing.TB, r http.Handler, host, method, path string, body any, token string) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("DoOnHost: %v", err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	req.Host = host
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}
