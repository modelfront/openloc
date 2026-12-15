package chat_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/chat"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// The chat lists, as azure:-qualified ids, the deployments on the connection of
// the Azure key chat spends, and runs a turn on that resource. A deployment of
// another connection, or of another tenant, is not selectable.
func TestIntegrationChatAzureDeployments(t *testing.T) {
	f := newChatFixture(t, []*chat.Turn{{Text: "ok", StopReason: "end_turn"}})
	ctx := context.Background()
	const base = "https://acme.openai.azure.com/openai"
	chatTok := testutil.SeedAIAssistantToken(t, f.q, f.tenantA.ID, "azure", "Chat", f.cipher, base)
	otherTok := testutil.SeedAIAssistantToken(t, f.q, f.tenantA.ID, "azure", "Batch", f.cipher, "https://batch.openai.azure.com/openai")
	for _, d := range []struct {
		conn       int64
		name, base string
	}{{chatTok.ConnectionID, "prod-gpt5", "gpt-5"}, {otherTok.ConnectionID, "batch-only", "gpt-4o"}} {
		if err := f.q.InsertAIDeployment(ctx, db.InsertAIDeploymentParams{ConnectionID: d.conn, Name: d.name, BaseModel: d.base}); err != nil {
			t.Fatal(err)
		}
	}

	rec := f.do(t, "GET", "/api/chat/models", "", f.ownerA, f.tenantA.ID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	body := rec.Body.String()
	if !strings.Contains(body, `"provider":"azure","id":"azure:prod-gpt5"`) || !strings.Contains(body, `"id":"azure:prod-gpt5","label":"prod-gpt5 (gpt-5)","connected":true,"selectable":true`) {
		t.Errorf("picker lacks the chat key's deployment as a selectable azure: id: %s", body)
	}
	if strings.Contains(body, "batch-only") {
		t.Errorf("picker lists a deployment the chat key's resource does not serve: %s", body)
	}

	var gotProvider, gotBase, gotModel string
	f.handler.SetLLMFactory(func(provider, _, baseURL, model string) chat.LLM {
		gotProvider, gotBase, gotModel = provider, baseURL, model
		return f.llm
	})
	rec = f.do(t, "POST", "/api/chat", `{"message":"q","model":"azure:prod-gpt5"}`, f.ownerA, f.tenantA.ID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if gotProvider != "azure" || gotBase != base || gotModel != "azure:prod-gpt5" {
		t.Errorf("factory got %s %s %s, want azure on the chat key's resource", gotProvider, gotBase, gotModel)
	}

	for _, model := range []string{"azure:batch-only", "azure:missing", "azure:"} {
		rec = f.do(t, "POST", "/api/chat", `{"message":"q","model":"`+model+`"}`, f.ownerA, f.tenantA.ID)
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
	}
	// Tenant B holds no Azure key, so tenant A's deployment is not B's to pick.
	rec = f.do(t, "POST", "/api/chat", `{"message":"q","model":"azure:prod-gpt5"}`, f.ownerB, f.tenantB.ID)
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
}
