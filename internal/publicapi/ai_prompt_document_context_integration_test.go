package publicapi_test

import (
	"fmt"
	"net/http"
	"testing"

	"openloc/internal/publicapi"
	"openloc/internal/testutil"
)

// The /api/v1 prompt takes and returns the document-context fields, a replace
// without them puts the defaults back, and out-of-range values are a 400.
func TestIntegrationV1_AIPromptDocumentContext(t *testing.T) {
	q, router, cleanup := newRouter(t)
	defer cleanup()
	f := newFixture(t, q, router, "AIDocContext")
	c := f.client
	admin := f.key(t, "admin")

	rec := c.do(http.MethodPost, "/api/v1/ai/prompts", map[string]any{
		"name": "Context MT", "mode": "mt", "prompt_text": "Translate.",
		"document_context": "neighbors", "neighbor_count": 4, "tm_match_limit": 3,
	}, admin)
	wantStatus(t, rec, http.StatusCreated)
	p := testutil.DecodeData[publicapi.AIPrompt](t, rec)
	if p.DocumentContext != "neighbors" || p.NeighborCount != 4 || p.TMMatchLimit != 3 {
		t.Fatalf("created %q/%d/%d, want neighbors/4/3", p.DocumentContext, p.NeighborCount, p.TMMatchLimit)
	}
	path := fmt.Sprintf("/api/v1/ai/prompts/%d", p.ID)

	rec = c.do(http.MethodGet, "/api/v1/ai/prompts", nil, admin)
	wantStatus(t, rec, http.StatusOK)
	listed := false
	for _, got := range testutil.DecodeData[[]publicapi.AIPrompt](t, rec) {
		if got.ID == p.ID {
			listed = true
			if got.DocumentContext != "neighbors" || got.NeighborCount != 4 || got.TMMatchLimit != 3 {
				t.Errorf("listed %q/%d/%d, want neighbors/4/3", got.DocumentContext, got.NeighborCount, got.TMMatchLimit)
			}
		}
	}
	if !listed {
		t.Fatal("the created prompt is missing from the list")
	}

	rec = c.do(http.MethodPut, path, map[string]any{"name": "Context MT", "mode": "mt", "prompt_text": "Translate."}, admin)
	wantStatus(t, rec, http.StatusOK)
	if got := testutil.DecodeData[publicapi.AIPrompt](t, rec); got.DocumentContext != "none" || got.NeighborCount != 2 || got.TMMatchLimit != 1 {
		t.Errorf("after a replace without them %q/%d/%d, want none/2/1", got.DocumentContext, got.NeighborCount, got.TMMatchLimit)
	}

	rec = c.do(http.MethodPut, path, map[string]any{"name": "Context MT", "mode": "mt", "prompt_text": "x", "document_context": "everything"}, admin)
	wantStatus(t, rec, http.StatusBadRequest)
	rec = c.do(http.MethodPost, "/api/v1/ai/prompts", map[string]any{"name": "Bad", "mode": "mt", "prompt_text": "x", "neighbor_count": 11}, admin)
	wantStatus(t, rec, http.StatusBadRequest)
}
