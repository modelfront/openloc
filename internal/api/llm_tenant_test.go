package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"openloc/internal/auth"
	"openloc/internal/llmdebug"
)

// A provider call made while serving an org's request is recorded for that
// org: attachIdentity puts the tenant on the LLM call log's context.
func TestAttachIdentityStampsTheOrgOnLLMCalls(t *testing.T) {
	var got llmdebug.Meta
	h := attachIdentityHandler(Deps{}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = llmdebug.MetaFromContext(r.Context())
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/thing", nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{TenantID: 42, UserID: 7, Role: "owner"}))
	h.ServeHTTP(httptest.NewRecorder(), req)
	if got.TenantID != 42 {
		t.Errorf("tenant on the LLM call context = %d, want 42", got.TenantID)
	}

	got = llmdebug.Meta{}
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/thing", nil))
	if got.TenantID != 0 {
		t.Errorf("a request without claims stamped tenant %d", got.TenantID)
	}
}
