package mcp_test

import (
	"context"
	"testing"

	db "openloc/internal/database/sqlcgen"
)

// Document context is set and read back over MCP like the other prompt
// fields, and an update that leaves it out puts the defaults back (the update
// replaces the whole prompt).
func TestIntegrationMCPAIPromptDocumentContext(t *testing.T) {
	f := newFixture(t)
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))

	var created struct {
		PromptID int64 `json:"prompt_id"`
	}
	if isErr, text := callTool(t, s, "openloc_create_ai_prompt", map[string]any{
		"name": "Context reviewer", "mode": "qe_ape", "text": "Judge.",
		"segment_context":  []string{"tm_match"},
		"document_context": "neighbors", "neighbor_count": 4, "tm_match_limit": 3,
	}, &created); isErr {
		t.Fatalf("create_ai_prompt failed: %s", text)
	}
	stored := func() db.AiPrompt {
		t.Helper()
		p, err := f.q.GetAIPrompt(context.Background(), db.GetAIPromptParams{ID: created.PromptID, TenantID: f.tenantA.ID})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := stored(); p.DocumentContext != "neighbors" || p.NeighborCount != 4 || p.TmMatchLimit != 3 {
		t.Fatalf("stored %q/%d/%d, want neighbors/4/3", p.DocumentContext, p.NeighborCount, p.TmMatchLimit)
	}

	var list struct {
		Prompts []struct {
			PromptID        int64  `json:"prompt_id"`
			DocumentContext string `json:"document_context"`
			NeighborCount   int    `json:"neighbor_count"`
			TMMatchLimit    int    `json:"tm_match_limit"`
		} `json:"prompts"`
	}
	if isErr, text := callTool(t, s, "openloc_list_ai_prompts", map[string]any{}, &list); isErr {
		t.Fatalf("list_ai_prompts failed: %s", text)
	}
	found := false
	for _, p := range list.Prompts {
		if p.PromptID == created.PromptID {
			found = true
			if p.DocumentContext != "neighbors" || p.NeighborCount != 4 || p.TMMatchLimit != 3 {
				t.Errorf("listed %q/%d/%d, want neighbors/4/3", p.DocumentContext, p.NeighborCount, p.TMMatchLimit)
			}
		}
	}
	if !found {
		t.Fatal("the created prompt is missing from the list")
	}

	if isErr, text := callTool(t, s, "openloc_update_ai_prompt", map[string]any{
		"prompt_id": created.PromptID, "name": "Context reviewer", "text": "Judge.",
		"document_context": "file", "tm_match_limit": 5,
	}, nil); isErr {
		t.Fatalf("update_ai_prompt failed: %s", text)
	}
	if p := stored(); p.DocumentContext != "file" || p.NeighborCount != 2 || p.TmMatchLimit != 5 {
		t.Errorf("after update %q/%d/%d, want file/2 (omitted, so the default)/5", p.DocumentContext, p.NeighborCount, p.TmMatchLimit)
	}

	if isErr, _ := callTool(t, s, "openloc_update_ai_prompt", map[string]any{
		"prompt_id": created.PromptID, "name": "Context reviewer", "text": "Judge.", "tm_match_limit": 9,
	}, nil); !isErr {
		t.Error("a TM-match count over 5 must be refused")
	}
}
