package mcp_test

import (
	"context"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// An Azure key's models are the deployments its own connection lists: two
// keys on two resources list different models, and another tenant's
// deployments never show. A prompt preview for a deployment is shaped by the
// model that deployment runs, once the key is named.
func TestIntegrationMCPAzureDeployments(t *testing.T) {
	f := newFixture(t)
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	ctx := context.Background()

	seed := func(tenantID int64, name, base, deployment, baseModel string) int64 {
		tok := testutil.SeedAIVendorTokenBase(t, f.q, tenantID, "azure", name, "enc", base)
		if err := f.q.InsertAIDeployment(ctx, db.InsertAIDeploymentParams{
			ConnectionID: tok.ConnectionID, Name: deployment, BaseModel: baseModel,
		}); err != nil {
			t.Fatal(err)
		}
		return tok.ID
	}
	eu := seed(f.tenantA.ID, "EU", "https://eu.openai.azure.com/openai", "eu-gpt5", "gpt-5")
	us := seed(f.tenantA.ID, "US", "https://us.openai.azure.com/openai", "us-4o", "gpt-4o")
	other := seed(f.tenantB.ID, "Other", "https://other.openai.azure.com/openai", "b-only", "gpt-5")

	var conns struct {
		Connections []struct {
			TokenID int64    `json:"token_id"`
			Models  []string `json:"models"`
		} `json:"connections"`
	}
	if isErr, text := callTool(t, s, "openloc_list_ai_connections", map[string]any{}, &conns); isErr {
		t.Fatalf("list_ai_connections failed: %s", text)
	}
	models := map[int64][]string{}
	for _, c := range conns.Connections {
		models[c.TokenID] = c.Models
	}
	if got := models[eu]; len(got) != 1 || got[0] != "eu-gpt5" {
		t.Errorf("EU key models = %v, want [eu-gpt5]", got)
	}
	if got := models[us]; len(got) != 1 || got[0] != "us-4o" {
		t.Errorf("US key models = %v, want [us-4o]", got)
	}
	if len(conns.Connections) != 2 {
		t.Errorf("listed %d connections, want tenant A's 2 only", len(conns.Connections))
	}

	var preview struct {
		SchemaEnforced bool `json:"schema_enforced"`
	}
	if isErr, text := callTool(t, s, "openloc_preview_ai_prompt", map[string]any{
		"mode": "qe_ape", "text": "Review it.", "model": "eu-gpt5", "token_id": eu,
	}, &preview); isErr {
		t.Fatalf("preview_ai_prompt failed: %s", text)
	}
	if !preview.SchemaEnforced {
		t.Error("a deployment running gpt-5 takes a schema, so its preview must say so")
	}
	// The key's own connection does not list that deployment.
	if isErr, text := callTool(t, s, "openloc_preview_ai_prompt", map[string]any{
		"mode": "qe_ape", "text": "Review it.", "model": "us-4o", "token_id": eu,
	}, &preview); !isErr || !strings.Contains(text, "is not a deployment of that connection") {
		t.Errorf("a model the key's connection does not list must be refused, got error=%v %q", isErr, text)
	}
	// Another tenant's key is not one to resolve a deployment through.
	isErr, text := callTool(t, s, "openloc_preview_ai_prompt", map[string]any{
		"mode": "qe_ape", "text": "Review it.", "model": "b-only", "token_id": other,
	}, &preview)
	if !isErr || !strings.Contains(text, "not found") {
		t.Errorf("a preview through another tenant's key must be refused as not found, got error=%v %q", isErr, text)
	}
}
