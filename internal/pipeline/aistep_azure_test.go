package pipeline

import (
	"context"
	"testing"

	"openloc/internal/ai"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/mt"
)

// azureAIStep is an LLM AI step on an Azure key whose connection (7) lists the
// row's deployment ("test-model") when listed is true.
func azureAIStep(t *testing.T, listed bool) (*mockQuerier, *fakePredictor) {
	t.Helper()
	mq := newMockQuerier()
	mq.addFileProject(1, 10, nil, "en", []string{"de"})
	mq.setAIProviderConn(1, ai.ProviderAzure, "az-key")
	tok := mq.vendorTokens[aiTokenID(1, ai.ProviderAzure)]
	tok.ConnectionID, tok.BaseUrl = 7, "https://acme.openai.azure.com/openai"
	mq.vendorTokens[tok.ID] = tok
	if listed {
		mq.aiDeployments["7:test-model"] = db.GetAIDeploymentRow{Name: "test-model", BaseModel: "gpt-5"}
	}
	mq.addLLMAIStepJob(5, 1, 1, "de", "qe_ape", "LLM APE", ai.ProviderAzure)
	mt := "Hallo"
	mq.preTranslated[1] = []db.ListPreTranslatedByFileRow{
		{ID: 100, SegmentID: 1, Position: 0, TargetLanguage: "de", SourceText: "Hello", ActiveText: &mt},
	}
	return mq, &fakePredictor{}
}

// An Azure row runs its deployment, with the model that deployment runs
// alongside, so the request is shaped for that model.
func TestRunAIStep_LLM_AzureSendsDeploymentAndBaseModel(t *testing.T) {
	mq, fp := azureAIStep(t, true)
	if _, err := newLLMAIStepService(mq, fp).RunAIStep(context.Background(), 1, 5, nil); err != nil {
		t.Fatalf("RunAIStep: %v", err)
	}
	if len(fp.gotCfgs) != 1 {
		t.Fatalf("expected one predict call, got %d", len(fp.gotCfgs))
	}
	cfg := fp.gotCfgs[0]
	if cfg.Provider != ai.ProviderAzure || cfg.Model != "test-model" || cfg.BaseModel != "gpt-5" || cfg.BaseURL != "https://acme.openai.azure.com/openai" {
		t.Errorf("config = provider %q model %q base %q url %q, want azure test-model gpt-5 on the resource",
			cfg.Provider, cfg.Model, cfg.BaseModel, cfg.BaseURL)
	}
}

// A deployment the connection no longer lists cannot be shaped, so nothing is
// sent.
func TestRunAIStep_LLM_AzureUnlistedDeploymentSkips(t *testing.T) {
	mq, fp := azureAIStep(t, false)
	res, err := newLLMAIStepService(mq, fp).RunAIStep(context.Background(), 1, 5, nil)
	if err != nil {
		t.Fatalf("expected a skip, got: %v", err)
	}
	if res.SkipReason != PhaseSkipNoProvider || len(fp.gotCfgs) != 0 {
		t.Errorf("skip = %q, calls = %d; want a no_provider skip and no call", res.SkipReason, len(fp.gotCfgs))
	}
}

// fakeTranslator records the AI-as-MT configs it is called with.
type fakeTranslator struct{ gotCfgs []ai.TranslateConfig }

func (f *fakeTranslator) TranslateBatch(_ context.Context, cfg ai.TranslateConfig, rows []ai.TranslateInput) ([]ai.TranslateResult, error) {
	f.gotCfgs = append(f.gotCfgs, cfg)
	return make([]ai.TranslateResult, len(rows)), nil
}

// An Azure AI-as-MT engine translates through its deployment, with the model
// that deployment runs alongside.
func TestResolveAIMTEngine_AzureSendsDeploymentAndBaseModel(t *testing.T) {
	mq, _ := azureAIStep(t, true)
	const engineID = 901 // addLLMAIStepJob's engine
	e := mq.aiEngines[engineID]
	e.Purpose = "mt"
	mq.aiEngines[engineID] = e
	ft := &fakeTranslator{}
	svc := NewService(mq, &passthroughTxRunner{q: mq}, nil).SetAIProvider(ft, nil, identityDecryptor{})

	engine, _, _, _, _, err := svc.resolveAIMTEngine(context.Background(), 1, engineID, "en", "de", nil)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if _, err := engine.Translate(context.Background(), mt.TranslateRequest{SourceLang: "en", TargetLang: "de", Texts: []string{"Hello"}}); err != nil {
		t.Fatalf("translate: %v", err)
	}
	if len(ft.gotCfgs) != 1 {
		t.Fatalf("expected one translate call, got %d", len(ft.gotCfgs))
	}
	if cfg := ft.gotCfgs[0]; cfg.Provider != ai.ProviderAzure || cfg.Model != "test-model" || cfg.BaseModel != "gpt-5" {
		t.Errorf("config = %s %s %s, want azure test-model gpt-5", cfg.Provider, cfg.Model, cfg.BaseModel)
	}
}
