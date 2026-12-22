package pipeline

import (
	"context"
	"testing"

	"openloc/internal/ai"
	"openloc/internal/extension"
	"openloc/internal/llmdebug"
	"openloc/pkg/extsdk"
)

// 32 bytes hex-encoded — a valid AES key for internal/secrets.
const testSecretsKey = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" // gitleaks:allow

func newBareService(t *testing.T) *Service {
	t.Helper()
	return NewService(nil, &passthroughTxRunner{}, nil)
}

// helloEngines is an AI integration that answers every completion with the
// German "Hallo" and counts the calls. (testutil.FakeEngines cannot be used
// here: testutil imports this package.)
type helloEngines struct{ calls int }

func (e *helloEngines) Complete(context.Context, int64, string, extension.EngineKey, extsdk.CompleteRequest, llmdebug.Entry) (extsdk.CompleteResponse, error) {
	e.calls++
	return extsdk.CompleteResponse{Text: `{"target": "Hallo"}`, Finish: extsdk.FinishStop}, nil
}

func (e *helloEngines) Models(context.Context, int64, string, extension.EngineKey, []extsdk.Deployment) ([]extsdk.Model, error) {
	return nil, nil
}

func (e *helloEngines) CheckSettings(context.Context, int64, string, string, string, map[string]any) (string, error) {
	return "", nil
}

func (e *helloEngines) CheckEngineKey(context.Context, int64, string, extension.EngineKey) error {
	return nil
}

// translateHello sends one segment through the service's wired AI translator.
func translateHello(t *testing.T, svc *Service) []ai.TranslateResult {
	t.Helper()
	if svc.aiTranslator == nil {
		t.Fatal("AI translator not wired — AI-as-MT would be unavailable")
	}
	got, err := svc.aiTranslator.TranslateBatch(context.Background(), ai.TranslateConfig{
		Provider: ai.ProviderOpenAI, Model: "gpt-4o", APIKey: "sk-test",
		PromptText: "Translate from <source_lang> to <target_lang>.", SourceLang: "en", TargetLang: "de",
	}, []ai.TranslateInput{{ID: "0", Text: "hello"}})
	if err != nil {
		t.Fatalf("TranslateBatch: %v", err)
	}
	return got
}

// The HTTP router and the worker both call ConfigureAI, so the translator it
// wires must run on the integrations it was given.
func TestConfigureAI_WiresTranslatorAndDecryptor(t *testing.T) {
	svc := newBareService(t)
	engines := &helloEngines{}

	dec, err := svc.ConfigureAI(testSecretsKey, engines, nil, nil, nil)
	if err != nil {
		t.Fatalf("ConfigureAI: %v", err)
	}
	if dec == nil {
		t.Error("decryptor must be returned so the caller can share it")
	}
	if svc.aiDecryptor == nil {
		t.Error("decryptor not set on the service — LLM rows cannot read their keys without it")
	}
	if svc.aiPredictor == nil {
		t.Error("predictor not set — LLM QE+APE would be unavailable")
	}

	got := translateHello(t, svc)
	if len(got) != 1 || got[0].Text != "Hallo" {
		t.Errorf("translation = %+v, want [Hallo]", got)
	}
	if engines.calls != 1 {
		t.Errorf("integrations got %d complete calls, want 1", engines.calls)
	}
}

func TestConfigureAI_MissingKeyLeavesAIUnwired(t *testing.T) {
	svc := newBareService(t)

	// An EMPTY key is what secrets.NewEncryptor rejects (it SHA-256s anything
	// non-empty into a valid AES key), and empty is the real-world case: the env
	// var unset in a deployment.
	if _, err := svc.ConfigureAI("", &helloEngines{}, nil, nil, nil); err == nil {
		t.Fatal("expected an error for a missing secrets key")
	}
	if svc.aiTranslator != nil || svc.aiPredictor != nil {
		t.Error("a bad key must leave the AI provider unwired")
	}
}

func (*helloEngines) IsOwnLanguageModel(context.Context, int64, string) (bool, error) {
	return false, nil
}
