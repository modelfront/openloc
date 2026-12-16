package chat_test

import (
	"context"
	"testing"

	"openloc/internal/ai"
	"openloc/internal/chat"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// A new key is tried on the model the chat would start on: the newest Sonnet
// for Claude, the vendor's first model elsewhere, and for Azure a deployment
// of the key's own connection.
func TestIntegrationCheckKeyAsksTheModelTheChatStartsOn(t *testing.T) {
	f := newChatFixture(t, nil)
	ctx := context.Background()
	asked := ""
	f.handler.SetLLMFactory(func(_, _, _, model string) chat.LLM {
		asked = model
		return f.llm
	})
	// Two Azure resources: the key goes on the second one.
	tokA := testutil.SeedAIAssistantToken(t, f.q, f.tenantA.ID, "azure", "a", f.cipher, "https://one.openai.azure.com/openai")
	tokB := testutil.SeedAIAssistantToken(t, f.q, f.tenantA.ID, "azure", "b", f.cipher, "https://two.openai.azure.com/openai")
	for _, d := range []struct {
		tok  db.AiVendorToken
		name string
	}{{tokA, "first-resource"}, {tokB, "second-resource"}} {
		if _, err := f.pool.Exec(ctx, `INSERT INTO ai_deployments (connection_id, name, base_model) VALUES ($1, $2, 'gpt-5')`, d.tok.ConnectionID, d.name); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		provider   string
		connection int64
		want       string
	}{
		{"claude", 0, "claude-sonnet-5"},
		{"gemini", 0, "gemini-3-pro-preview"},
		{"langdock", 0, "langdock:gpt-5-mini"},
		{"azure", tokB.ConnectionID, "azure:second-resource"},
		// No deployment is declared yet: nothing to ask, and the key passes.
		{"azure", -1, ""},
	} {
		asked = ""
		f.llm.reset(nil)
		err := f.handler.CheckKey(ctx, ai.AssistantKey{TenantID: f.tenantA.ID, Provider: tc.provider, APIKey: "k", ConnectionID: tc.connection})
		if err != nil || asked != tc.want {
			t.Errorf("%s: asked %q, err %v; want %q", tc.provider, asked, err, tc.want)
		}
		// A vendor SDK's own retries would use up the model's time.
		for _, req := range f.llm.seen {
			if !req.NoRetry {
				t.Errorf("%s: the check left the vendor's retries on", tc.provider)
			}
		}
	}
}
