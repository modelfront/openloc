package chat_test

import (
	"net/http"
	"strings"
	"testing"

	"openloc/internal/chat"
	"openloc/internal/testutil"
)

// The chat lists a Langdock key's models as langdock:-qualified ids, so a
// model of the same name at OpenAI or Anthropic stays apart, and runs a turn
// on the key's region endpoint. Tenant B, with no Langdock key, gets no
// turn.
func TestIntegrationChatLangdockModels(t *testing.T) {
	f := newChatFixture(t, []*chat.Turn{{Text: "ok", StopReason: "end_turn"}})
	const base = "https://api.langdock.com/openai/eu"
	testutil.SeedAIAssistantToken(t, f.q, f.tenantA.ID, "langdock", "Chat", f.cipher, base)

	rec := f.do(t, "GET", "/api/chat/models", "", f.ownerA, f.tenantA.ID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	body := rec.Body.String()
	for _, id := range []string{"langdock:mistral-large-latest", "langdock:claude-sonnet-4-6-default", "langdock:gpt-5-mini"} {
		if !strings.Contains(body, `"provider":"langdock","id":"`+id+`"`) {
			t.Errorf("picker lacks %s: %s", id, body)
		}
	}
	if strings.Contains(body, "text-embedding") {
		t.Errorf("picker lists a model that generates no text: %s", body)
	}

	var gotProvider, gotBase, gotModel string
	f.handler.SetLLMFactory(func(provider, _, baseURL, model string) chat.LLM {
		gotProvider, gotBase, gotModel = provider, baseURL, model
		return f.llm
	})
	rec = f.do(t, "POST", "/api/chat", `{"message":"q","model":"langdock:mistral-large-latest"}`, f.ownerA, f.tenantA.ID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if gotProvider != "langdock" || gotBase != base || gotModel != "langdock:mistral-large-latest" {
		t.Errorf("factory got %s %s %s, want langdock on the key's region", gotProvider, gotBase, gotModel)
	}

	for _, model := range []string{"langdock:not-listed", "langdock:", "mistral-large-latest"} {
		rec = f.do(t, "POST", "/api/chat", `{"message":"q","model":"`+model+`"}`, f.ownerA, f.tenantA.ID)
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
	}
	// Tenant B holds no Langdock key: the turn is refused before any call.
	gotProvider = ""
	rec = f.do(t, "POST", "/api/chat", `{"message":"q","model":"langdock:mistral-large-latest"}`, f.ownerB, f.tenantB.ID)
	testutil.AssertStatus(t, rec, http.StatusPreconditionFailed)
	if gotProvider != "" {
		t.Error("a tenant without a Langdock key must not reach the model")
	}
}
