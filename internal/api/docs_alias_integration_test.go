package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"openloc/internal/api"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// The app's router sends every path on an old name of the API docs' host to
// the same path and query on DEVELOPER_HOST.
func TestIntegrationRouter_DeveloperHostAlias(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := api.NewRouter(api.Deps{
		Queries:              db.New(pool),
		DB:                   pool,
		JWTSecret:            testutil.TestJWTSecret,
		BaseURL:              "https://app.example.com",
		DeveloperHost:        "developers.example.com",
		DeveloperHostAliases: []string{"developer.example.com"},
	})
	req := httptest.NewRequest(http.MethodGet, "/endpoints/getJob?tab=go", nil)
	req.Host = "developer.example.com"
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if want := "https://developers.example.com/endpoints/getJob?tab=go"; rec.Code != http.StatusMovedPermanently || rec.Header().Get("Location") != want {
		t.Errorf("old host = %d to %q, want 301 to %q", rec.Code, rec.Header().Get("Location"), want)
	}
}
