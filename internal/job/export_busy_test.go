package job_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"openloc/internal/auth"
	"openloc/internal/parser"
)

// A job export that finds the server busy reading other large files answers
// 503 with the message to try again, not a generic 500.
func TestIntegrationExport_BusyIs503(t *testing.T) {
	fx := newDetachFixture(t, &fakePipeline{exportErr: fmt.Errorf("reconstruct: %w", parser.ErrBusy)})

	r := chi.NewRouter()
	r.Get("/api/jobs/{jobID}/export", fx.h.HandleExport)
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/jobs/%d/export", fx.jobID), nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{TenantID: fx.tenant, UserID: fx.userID, Role: "owner"}))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "Try again in a moment") {
		t.Fatalf("job export while busy = %d %s, want 503 with the busy message", w.Code, w.Body.String())
	}
}

// The document preview rebuilds the file as the export does, so a busy
// server answers it the same way: 503 with the message to try again.
func TestIntegrationPreview_BusyIs503(t *testing.T) {
	fx := newDetachFixture(t, &fakePipeline{previewErr: fmt.Errorf("reconstruct: %w", parser.ErrBusy)})

	r := chi.NewRouter()
	r.Get("/api/jobs/{jobID}/preview", fx.h.HandlePreview)
	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/jobs/%d/preview", fx.jobID), nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{TenantID: fx.tenant, UserID: fx.userID, Role: "owner"}))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "Try again in a moment") {
		t.Fatalf("job preview while busy = %d %s, want 503 with the busy message", w.Code, w.Body.String())
	}
}
