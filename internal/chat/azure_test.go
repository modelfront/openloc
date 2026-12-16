package chat

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"openloc/internal/ai"
)

// An Azure chat model is a qualified deployment id; the factory builds the
// OpenAI adapter on the resource with the bare deployment as the wire model.
func TestDefaultLLMFactory_AzureDeployment(t *testing.T) {
	llm, ok := defaultLLMFactory(ai.ProviderAzure, "az-key", "https://acme.openai.azure.com/openai", "azure:prod-gpt5").(*openaiLLM)
	if !ok {
		t.Fatalf("azure must use the OpenAI adapter, got %T", llm)
	}
	if llm.model != "prod-gpt5" || llm.provider != ai.ProviderAzure || !llm.responses {
		t.Errorf("adapter = model %q provider %q responses %v, want prod-gpt5 / azure / Responses API",
			llm.model, llm.provider, llm.responses)
	}
	if providerForModel("azure:gpt-5") != ai.ProviderAzure || providerForModel("gpt-5") != ai.ProviderOpenAI {
		t.Error("the azure: prefix, and only it, makes a chat model Azure's")
	}
}

// A rejected Azure key reads as Azure's, not OpenAI's, so the user is sent to
// the right key.
func TestOpenAIStream_AzureErrorsNameAzure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":{"message":"bad key"}}`, http.StatusUnauthorized)
	}))
	defer srv.Close()
	_, err := newOpenAIFor(ai.ProviderAzure, "az-key", srv.URL, "prod-gpt5").
		Stream(context.Background(), Request{Messages: []Message{{Role: "user", Text: "hi"}}}, func(string) {})
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || pe.Provider != ai.ProviderAzure || pe.Kind != ai.ProviderErrAuth {
		t.Fatalf("err = %v, want an Azure auth ProviderError", err)
	}
	if msg := userFacingLLMError(err); msg != "Your Microsoft Azure assistant key was rejected — remove it and add a new one under Integrations → Microsoft Azure · Assistant." {
		t.Errorf("user message = %q", msg)
	}
}
