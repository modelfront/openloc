package extension_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openloc/internal/ai"
	"openloc/internal/extension"
	"openloc/internal/extension/exttest"
	"openloc/internal/file"
	"openloc/internal/secrets"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsdk"
)

// An organization's own ai_engine integration is a language model like a
// pre-installed one: its key lists the vendor's models, and an LLM
// translation engine and a QE+APE engine run on one of them with a prompt.
// It is not a reviewer: it has no predict, so the integration id is no model.
func TestIntegrationUploadedAIEngineIsALanguageModel(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	vendor := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/check":
			w.WriteHeader(http.StatusOK)
		case "/complete":
			// The mock integration forwards the request; answer every
			// segment of the batch with "Hallo".
			var req struct {
				User string `json:"user"`
			}
			var segs []struct {
				ID string `json:"id"`
			}
			if json.NewDecoder(r.Body).Decode(&req) != nil || json.Unmarshal([]byte(req.User), &segs) != nil {
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			// One answer object serves both contracts: a translation's
			// target and a review's verdict.
			results := make([]map[string]any, len(segs))
			for i, sg := range segs {
				results[i] = map[string]any{
					"id": sg.ID, "target": "Hallo",
					"approved": false, "score": 40, "postedit": "Hallo Welt",
					"postedit_approved": true, "postedit_score": 95, "comment": nil,
				}
			}
			text, _ := json.Marshal(map[string]any{"results": results})
			_ = json.NewEncoder(w).Encode(extsdk.CompleteResponse{Text: string(text), Finish: extsdk.FinishStop})
		case "/models":
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []extsdk.Model{
				{ID: "acme-large", Label: "Acme Large", StructuredOutput: true},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer vendor.Close()

	store := file.NewMemoryStore()
	router := apptest.NewTestRouterWithExtensions(pool, store, vendor.Client())
	tenant := testutil.SeedTenant(t, q, "ModelCo")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@model.test", "pass", "owner")
	do := func(method, path string, body any) *httptest.ResponseRecorder {
		return testutil.DoRequestWithRole(t, router, method, path, body, owner.ID, tenant.ID, "owner")
	}
	type idResp struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	created := func(rec *httptest.ResponseRecorder) int64 {
		t.Helper()
		testutil.AssertStatus(t, rec, http.StatusCreated)
		var out idResp
		testutil.DecodeJSON(t, rec, &out)
		return out.Data.ID
	}

	rec := testutil.DoFileUploadWithRole(t, router, "/api/ai/extensions", "mockai.zip", string(exttest.AIZip(t, nil)), owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	conn := created(do(http.MethodPost, "/api/ai/vendors/ext:mockai/connections", map[string]any{"name": "Acme", "base_url": vendor.URL}))
	tok := created(do(http.MethodPost, "/api/ai/vendors/ext:mockai/tokens", map[string]any{"name": "Main", "api_key": "k-1", "connection_id": conn}))

	// The key lists the vendor's models.
	rec = do(http.MethodGet, "/api/ai/vendors", nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var vendors struct {
		Data []struct {
			Provider string `json:"provider"`
			Models   []struct {
				ID string `json:"id"`
			} `json:"models"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &vendors)
	var models []string
	for _, v := range vendors.Data {
		if v.Provider == "ext:mockai" {
			for _, m := range v.Models {
				models = append(models, m.ID)
			}
		}
	}
	if len(models) != 1 || models[0] != "acme-large" {
		t.Fatalf("models of ext:mockai = %v, want [acme-large]", models)
	}

	mtPrompt := created(do(http.MethodPost, "/api/ai/prompts", map[string]any{"name": "Translate", "prompt_text": "Translate this", "out_text": true}))
	qePrompt := created(do(http.MethodPost, "/api/ai/prompts", map[string]any{"name": "Review", "prompt_text": "Rate this", "out_status": true}))

	// An LLM translation engine and a QE+APE engine on one of its models.
	for _, c := range []struct {
		purpose string
		prompt  int64
	}{{"mt", mtPrompt}, {"qe_ape", qePrompt}} {
		rec = do(http.MethodPost, "/api/ai/engines", map[string]any{
			"name": "Acme " + c.purpose, "purpose": c.purpose,
			"rows": []map[string]any{{"token_id": tok, "model": "acme-large", "system_prompt_id": c.prompt}},
		})
		testutil.AssertStatus(t, rec, http.StatusCreated)
	}

	// The integration id is a reviewer's model, and this one does not review.
	rec = do(http.MethodPost, "/api/ai/engines", map[string]any{
		"name": "As a reviewer", "purpose": "qe_ape",
		"rows": []map[string]any{{"token_id": tok, "model": "mockai"}},
	})
	testutil.AssertStatus(t, rec, http.StatusBadRequest)

	// A run on it writes its prompt and sends it through the integration.
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatal(err)
	}
	engines := extension.NewService(q, store, enc, extension.NewRuntime(vendor.Client(), nil))
	out, err := ai.NewEngineClient(engines, nil).TranslateBatch(context.Background(), ai.TranslateConfig{
		TenantID: tenant.ID, Provider: "ext:mockai", Model: "acme-large", APIKey: "k-1", BaseURL: vendor.URL,
		PromptText: "Translate this", SourceLang: "en", TargetLang: "de",
	}, []ai.TranslateInput{{ID: "1", Text: "Hello"}})
	if err != nil {
		t.Fatalf("translate on ext:mockai: %v", err)
	}
	if len(out) != 1 || out[0].Text != "Hallo" {
		t.Fatalf("translations = %+v, want [Hallo]", out)
	}

	// A QE+APE run reviews through it too.
	verdicts, err := ai.NewEngineClient(engines, nil).PredictBatch(context.Background(), ai.PredictConfig{
		TenantID: tenant.ID, Provider: "ext:mockai", Model: "acme-large", APIKey: "k-1", BaseURL: vendor.URL,
		PromptText: "Rate this", SourceLang: "en", TargetLang: "de", Mode: ai.ModeQEAPE,
	}, []ai.PredictInput{{ID: "1", Source: "Hello world", Translation: "Hallo"}})
	if err != nil {
		t.Fatalf("predict on ext:mockai: %v", err)
	}
	if len(verdicts) != 1 || verdicts[0].Approved || verdicts[0].Postedit == nil || *verdicts[0].Postedit != "Hallo Welt" ||
		verdicts[0].PosteditApproved == nil || !*verdicts[0].PosteditApproved {
		t.Fatalf("verdicts = %+v, want a rejected original with an approved postedit Hallo Welt", verdicts)
	}

	// Another organization has no such integration: its run reads as not
	// installed, which the pipeline reports as such.
	other := testutil.SeedTenant(t, q, "OtherCo")
	_, err = ai.NewEngineClient(engines, nil).TranslateBatch(context.Background(), ai.TranslateConfig{
		TenantID: other.ID, Provider: "ext:mockai", Model: "acme-large", APIKey: "k-1", BaseURL: vendor.URL,
		PromptText: "Translate this", SourceLang: "en", TargetLang: "de",
	}, []ai.TranslateInput{{ID: "1", Text: "Hello"}})
	if !errors.Is(err, extension.ErrNotInstalled) {
		t.Fatalf("translate for another organization: err = %v, want ErrNotInstalled", err)
	}
}

// An integration with qe and ai_engine is both: a row whose model is its id
// reviews with predict and keeps no prompt, a row on a listed model is a
// language model and needs a prompt.
func TestIntegrationReviewingLanguageModelTakesBothRows(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	vendor := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/check":
			w.WriteHeader(http.StatusOK)
		case "/models":
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []extsdk.Model{{ID: "acme-large"}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer vendor.Close()

	store := file.NewMemoryStore()
	router := apptest.NewTestRouterWithExtensions(pool, store, vendor.Client())
	tenant := testutil.SeedTenant(t, q, "BothCo")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@both.test", "pass", "owner")
	do := func(method, path string, body any) *httptest.ResponseRecorder {
		return testutil.DoRequestWithRole(t, router, method, path, body, owner.ID, tenant.ID, "owner")
	}
	created := func(rec *httptest.ResponseRecorder) int64 {
		t.Helper()
		testutil.AssertStatus(t, rec, http.StatusCreated)
		var out struct {
			Data struct {
				ID int64 `json:"id"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &out)
		return out.Data.ID
	}

	manifest := []byte(`{"id":"mixai","name":"Mix AI","version":"1.0.0","api_version":1,
		"capabilities":["ai_engine","qe"],
		"settings":[{"key":"token","label":"API token","secret":true},{"key":"base_url","label":"Endpoint"}],
		"allowed_hosts":["{settings.base_url}"],"entry":"extension.wasm"}`)
	rec := testutil.DoFileUploadWithRole(t, router, "/api/ai/extensions", "mixai.zip", string(exttest.AIZip(t, manifest)), owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	conn := created(do(http.MethodPost, "/api/ai/vendors/ext:mixai/connections", map[string]any{"name": "Mix", "base_url": vendor.URL}))
	tok := created(do(http.MethodPost, "/api/ai/vendors/ext:mixai/tokens", map[string]any{"name": "Main", "api_key": "k-1", "connection_id": conn}))
	prompt := created(do(http.MethodPost, "/api/ai/prompts", map[string]any{"name": "Review", "prompt_text": "Rate this", "out_status": true}))

	// The reviewer row: its prompt is dropped, its model is the id.
	rec = do(http.MethodPost, "/api/ai/engines", map[string]any{
		"name": "Mix reviewer", "purpose": "qe_ape",
		"rows": []map[string]any{{"token_id": tok, "model": "mixai", "system_prompt_id": prompt}},
	})
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var reviewer struct {
		Data struct {
			Rows []struct {
				SystemPromptID *int64 `json:"system_prompt_id"`
			} `json:"rows"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &reviewer)
	if len(reviewer.Data.Rows) != 1 || reviewer.Data.Rows[0].SystemPromptID != nil {
		t.Fatalf("reviewer rows = %+v, want one row with no prompt", reviewer.Data.Rows)
	}

	// The language-model row keeps its prompt; without one it is refused.
	rec = do(http.MethodPost, "/api/ai/engines", map[string]any{
		"name": "Mix model", "purpose": "qe_ape",
		"rows": []map[string]any{{"token_id": tok, "model": "acme-large", "system_prompt_id": prompt}},
	})
	testutil.AssertStatus(t, rec, http.StatusCreated)
	rec = do(http.MethodPost, "/api/ai/engines", map[string]any{
		"name": "Mix model, no prompt", "purpose": "qe_ape",
		"rows": []map[string]any{{"token_id": tok, "model": "acme-large"}},
	})
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "select a system prompt") {
		t.Fatalf("body = %s, want the missing-prompt message", rec.Body.String())
	}
}
