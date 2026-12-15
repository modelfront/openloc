package api_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openloc/internal/mtdefaults"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// The mock engine's vendor route is unauthenticated, so production never
// mounts it; elsewhere it answers with the mock translation.
func TestIntegrationMockMTRoute_OutsideProductionOnly(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	post := func(t *testing.T) *httptest.ResponseRecorder {
		t.Helper()
		router := apptest.NewTestRouter(pool)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, mtdefaults.MockVendorPath+"/translate",
			strings.NewReader(`{"target":"de","texts":["Hello"]}`)))
		return w
	}

	t.Run("production", func(t *testing.T) {
		t.Setenv("ENV", "production")
		if w := post(t); w.Code != http.StatusNotFound {
			t.Fatalf("production: %d %s, want 404", w.Code, w.Body)
		}
	})
	t.Run("development", func(t *testing.T) {
		t.Setenv("ENV", "development")
		w := post(t)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"[DE] Hello"`) {
			t.Fatalf("development: %d %s, want 200 with [DE] Hello", w.Code, w.Body)
		}
	})
}
