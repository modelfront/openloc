package pipeline

import (
	"context"
	"strings"
	"testing"

	"openloc/internal/ai"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/mt"
)

// keyedMTService is a project whose MT engine spends the stored key tokenID,
// and whose engine fails with engineErr (nil translates).
func keyedMTService(t *testing.T, tokenID int64, engineErr error) (*Service, *mockQuerier) {
	t.Helper()
	mq := newMockQuerier()
	mq.addFileProject(1, 10, nil, "en", []string{"de"})
	mq.untranslated[1] = []db.ListUntranslatedByFileRow{
		{ID: 100, SegmentID: 1, TargetLanguage: "de", SourceText: "Hello"},
	}
	mq.vendorTokens[tokenID] = db.GetEngineVendorTokenRow{ID: tokenID, TenantID: 1, Provider: "deepl", ApiKeyEncrypted: "enc-key"}
	eng := mq.mtEngines[10]
	eng.TokenID = &tokenID
	mq.mtEngines[10] = eng
	engine := &failAfterNEngine{inner: prefixEngine{}, failAfterN: 0, err: engineErr}
	if engineErr == nil {
		engine.failAfterN = 1 << 30
	}
	svc := newService(mq, &passthroughTxRunner{q: mq}, nil,
		fixedEngine(engine)).
		SetTMSearch(mq, nil).SetAIProvider(nil, nil, identityDecryptor{})
	return svc, mq
}

// A vendor refusing the key marks that key, so Integrations can show it; a
// run that passes clears it; any other failure says nothing about the key.
func TestTranslateFile_RecordsWhatTheVendorSaidAboutTheKey(t *testing.T) {
	const tokenID = 77
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"rejected", &ai.ProviderError{Provider: "deepl", Status: 403, Kind: ai.ProviderErrAuth}, "The provider rejected this key (error 403)"},
		{"passed", nil, "ok"},
		{"outage", &ai.ProviderError{Provider: "deepl", Status: 503, Kind: ai.ProviderErrProvider}, ""},
		{"no credit", &ai.ProviderError{Provider: "deepl", Status: 456, Kind: ai.ProviderErrQuota}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, mq := keyedMTService(t, tokenID, tc.err)

			_, err := svc.TranslateFile(context.Background(), int64(1), 1, "en", "de", nil, FullPipeline)
			if (err != nil) != (tc.err != nil) {
				t.Fatalf("TranslateFile err = %v, want a failure: %v", err, tc.err != nil)
			}

			got := mq.keyStatusOf(tokenID)
			if tc.want == "" {
				if got != "" {
					t.Errorf("key status = %q, want nothing recorded", got)
				}
				return
			}
			if !strings.HasPrefix(got, tc.want) {
				t.Errorf("key status = %q, want %q", got, tc.want)
			}
		})
	}
}

// A key replaced while the run was out keeps its own status: the rejection
// was about the old key.
func TestTranslateFile_RejectionOfAReplacedKeyIsDropped(t *testing.T) {
	const tokenID = 77
	svc, mq := keyedMTService(t, tokenID, &ai.ProviderError{Provider: "deepl", Status: 401, Kind: ai.ProviderErrAuth})
	svc.engineFactory = func(context.Context, int64, string, string, string, map[string]any) (mt.Engine, error) {
		tok := mq.vendorTokens[tokenID]
		tok.ApiKeyEncrypted = "enc-new-key"
		mq.vendorTokens[tokenID] = tok
		return &failAfterNEngine{inner: prefixEngine{}, err: &ai.ProviderError{Provider: "deepl", Status: 401, Kind: ai.ProviderErrAuth}}, nil
	}

	if _, err := svc.TranslateFile(context.Background(), int64(1), 1, "en", "de", nil, FullPipeline); err == nil {
		t.Fatal("TranslateFile passed with a rejected key")
	}

	if got := mq.keyStatusOf(tokenID); got != "" {
		t.Errorf("the new key reads %q from a call made with the old one", got)
	}
}

// The AI step records the same for the LLM key it spends.
func TestRunAIStep_LLM_RejectedKeyIsMarked(t *testing.T) {
	fp := &fakePredictor{err: &ai.ProviderError{Provider: ai.ProviderOpenAI, Status: 401, Kind: ai.ProviderErrAuth, Code: "invalid_api_key"}}
	mq := newMockQuerier()
	mq.addFileProject(1, 10, nil, "en", []string{"de"})
	mq.setAIProviderConn(1, "openai", "sk-test")
	mq.addLLMAIStepJob(5, 1, 1, "de", "qe_ape", "LLM APE", "openai")
	filled := "Hallo"
	mq.preTranslated[1] = []db.ListPreTranslatedByFileRow{
		{ID: 100, SegmentID: 1, Position: 0, TargetLanguage: "de", SourceText: "Hello", ActiveText: &filled},
	}

	if _, err := newLLMAIStepService(mq, fp).RunAIStep(context.Background(), 1, 5, nil); err == nil {
		t.Fatal("RunAIStep passed with a rejected key")
	}

	want := "The provider rejected this key (error 401, invalid_api_key)."
	if got := mq.keyStatusOf(aiTokenID(1, "openai")); !strings.HasPrefix(got, want) {
		t.Errorf("key status = %q, want %q", got, want)
	}
}

// Text translation records the same for the key its engine spends.
func TestTranslateTextRows_RecordsWhatTheVendorSaidAboutTheKey(t *testing.T) {
	const tokenID = 77
	rows := []db.ListUntranslatedByFileRow{{ID: 1, SourceText: "Hello"}}
	in := TextInput{TenantID: 1, SettingsProfileID: 10, SourceLang: "en", TargetLang: "de"}

	svc, mq := keyedMTService(t, tokenID, &ai.ProviderError{Provider: "deepl", Status: 403, Kind: ai.ProviderErrAuth})
	if _, _, err := svc.translateTextRows(context.Background(), in, rows); err == nil {
		t.Fatal("translateTextRows passed with a rejected key")
	}
	if got := mq.keyStatusOf(tokenID); !strings.HasPrefix(got, "The provider rejected this key (error 403)") {
		t.Errorf("after a 403, key status = %q", got)
	}

	svc, mq = keyedMTService(t, tokenID, nil)
	if _, _, err := svc.translateTextRows(context.Background(), in, rows); err != nil {
		t.Fatalf("translateTextRows: %v", err)
	}
	if got := mq.keyStatusOf(tokenID); got != "ok" {
		t.Errorf("after a pass, key status = %q, want it cleared", got)
	}
}

// failingTranslator is an LLM that answers every batch with err.
type failingTranslator struct{ err error }

func (f failingTranslator) TranslateBatch(context.Context, ai.TranslateConfig, []ai.TranslateInput) ([]ai.TranslateResult, error) {
	return nil, f.err
}

// An MT preview through an AI engine records what the vendor said about the
// engine row's key.
func TestMTPreview_AIEngineRecordsWhatTheVendorSaidAboutTheKey(t *testing.T) {
	for _, tc := range []struct {
		name string
		tr   ai.Translator
		want string
	}{
		{"rejected", failingTranslator{&ai.ProviderError{Provider: "openai", Status: 401, Kind: ai.ProviderErrAuth}}, "The provider rejected this key (error 401)"},
		{"passed", &captureTranslator{}, "ok"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mq := newMockQuerier()
			mq.addFileProject(1, 10, nil, "en", []string{"de"})
			mq.setAIProviderConn(1, "openai", "sk-test")
			mq.addLLMAIEngine(50, 1, "en", "de", "openai", "Translate.", "gpt-4o")
			e := mq.aiEngines[50]
			e.Purpose = "mt"
			mq.aiEngines[50] = e
			aiEngineID, routerID := int64(50), int64(9000)
			mq.mtRouters[routerID] = db.MtRouter{ID: routerID, TenantID: 1, Name: "AI router", DefaultAiEngineID: &aiEngineID}
			sp := mq.settingsProfiles[mq.projects[10].SettingsProfileID]
			sp.MtRouterID = &routerID
			mq.settingsProfiles[mq.projects[10].SettingsProfileID] = sp
			svc := NewService(mq, &passthroughTxRunner{q: mq}, nil).SetTMSearch(mq, nil).SetAIProvider(tc.tr, nil, identityDecryptor{})

			_, err := svc.MTPreview(context.Background(), 1, 1, "en", "de", "Hello", "", 100)
			if (err != nil) != (tc.want != "ok") {
				t.Fatalf("MTPreview err = %v", err)
			}
			if got := mq.keyStatusOf(aiTokenID(1, "openai")); !strings.HasPrefix(got, tc.want) {
				t.Errorf("key status = %q, want %q", got, tc.want)
			}
		})
	}
}

// The extension AI step records a vendor refusing the key; a vendor that did
// not answer says nothing about the key.
func TestRunAIStep_ExtensionRecordsWhatTheVendorSaidAboutTheKey(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"rejected", &extension.CallError{Msg: "bad key", VendorStatus: 401}, "The provider rejected this key (error 401)"},
		{"unanswered", &extension.CallError{Msg: "timeout", VendorStatus: 401, VendorUnreachable: true}, ""},
		{"passed", nil, "ok"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mq := extStepJob("good")
			tokenID := extTokenID(1)
			mq.vendorTokens[tokenID] = db.GetEngineVendorTokenRow{ID: tokenID, TenantID: 1, Provider: "ext:mockqe", ApiKeyEncrypted: "enc-ext"}
			svc, _ := newExtStepService(mq, &fakeExtPredictor{err: tc.err, keyEnc: "enc-ext"})

			_, err := svc.RunAIStep(context.Background(), 1, 5, nil)
			if (err != nil) != (tc.err != nil) {
				t.Fatalf("RunAIStep err = %v", err)
			}
			got := mq.keyStatusOf(tokenID)
			if tc.want == "" && got != "" || !strings.HasPrefix(got, tc.want) {
				t.Errorf("key status = %q, want %q", got, tc.want)
			}
		})
	}
}
