package ai_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/ai"
	"openloc/internal/testutil"
	"openloc/internal/trialcredit"
)

// A failure of the credit's model is classified by what happened, is never the
// customer's to fix, and puts no text of the vendor's in the logs: it can
// repeat the request, which holds customer segments.
func TestIntegrationCreditFailures(t *testing.T) {
	const echoed = "Confidential source text"
	for _, tc := range []struct {
		name, kind string
		serve      http.HandlerFunc
	}{
		{"rate limit", ai.ProviderErrRateLimit, func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"message":"`+echoed+`"}`, http.StatusTooManyRequests)
		}},
		{"server error", ai.ProviderErrProvider, func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"message":"`+echoed+`"}`, http.StatusInternalServerError)
		}},
		{"exception inside the stream", ai.ProviderErrProvider, func(w http.ResponseWriter, _ *http.Request) {
			testutil.WriteBedrockException(w, "validationException", echoed)
		}},
		{"no answer", ai.ProviderErrUnreachable, func(http.ResponseWriter, *http.Request) {
			panic(http.ErrAbortHandler)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool, q, cleanup := testutil.SetupTestDB(t)
			defer cleanup()
			acme := testutil.SeedTenant(t, q, "Acme")
			owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
			testutil.SeedSharedTrial(t, q, acme.ID, 1000)
			credit := testutil.FakeBedrockHTTP(t, q, tc.serve)
			if _, err := credit.SetOn(t.Context(), acme.ID, owner.ID, trialcredit.Translation, true); err != nil {
				t.Fatal(err)
			}
			engines := &testutil.FakeEngines{}
			client := ai.NewEngineClient(engines, testutil.TestAICatalogWith(pool, engines)).WithCredit(credit)
			_, err := client.TranslateBatch(t.Context(), ai.TranslateConfig{
				TenantID: acme.ID, Provider: trialcredit.Provider, Model: trialcredit.Provider,
				PromptText: "Translate.", SourceLang: "en", TargetLang: "fr",
			}, []ai.TranslateInput{{ID: "1", Text: echoed}})
			var pe *ai.ProviderError
			if !errors.As(err, &pe) || pe.Kind != tc.kind || pe.Provider != trialcredit.Provider {
				t.Fatalf("err = %v, want kind %s", err, tc.kind)
			}
			if pe.UserFixable() {
				t.Error("the failure is the customer's to fix")
			}
			if strings.Contains(pe.LogMessage(), echoed) {
				t.Errorf("the log message repeats the vendor's text: %s", pe.LogMessage())
			}
		})
	}
}

// A server without the credit refuses an engine on it, and sends nothing.
func TestCreditEngineWithoutTheCredit(t *testing.T) {
	engines := &testutil.FakeEngines{}
	client := ai.NewEngineClient(engines, nil).WithCredit(nil)
	_, err := client.TranslateBatch(t.Context(), ai.TranslateConfig{
		TenantID: 1, Provider: trialcredit.Provider, Model: trialcredit.Provider, PromptText: "Translate.", SourceLang: "en", TargetLang: "fr",
	}, []ai.TranslateInput{{ID: "1", Text: "Hello"}})
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || pe.Kind != ai.ProviderErrCredit || pe.Detail != "The trial AI credit for translation is off." {
		t.Fatalf("err = %v, want the credit's refusal", err)
	}
	if n := len(engines.Calls()); n != 0 {
		t.Errorf("%d calls sent", n)
	}
}
