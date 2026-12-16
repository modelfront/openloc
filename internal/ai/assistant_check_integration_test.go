package ai_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"openloc/internal/ai"
	"openloc/internal/chat"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// assistantModels answers for the models in good and fails with err on every
// other; it records the models asked.
type assistantModels struct {
	mu    sync.Mutex
	good  []string
	err   error
	asked []string
}

type assistantModel struct {
	*assistantModels
	model string
}

func (m assistantModel) Stream(_ context.Context, _ chat.Request, onDelta func(string)) (*chat.Turn, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.asked = append(m.asked, m.model)
	if slices.Contains(m.good, m.model) {
		onDelta("OK")
		return &chat.Turn{Text: "OK", StopReason: "end_turn"}, nil
	}
	return nil, m.err
}

// The vendor lists models for a key whose account cannot run one (no billing,
// no quota). Adding such a key for the assistant is refused with the reason,
// and nothing is saved; an engine key is not asked to chat.
func TestIntegrationAssistantKeyMustAnswer(t *testing.T) {
	const vendorText = "acme-corp billing account 42"
	geminiErr := func(kind string, status int) error {
		return &ai.ProviderError{Provider: ai.ProviderGemini, Kind: kind, Status: status, Detail: vendorText}
	}
	// The models testutil.FakeEngines lists for Gemini, in order.
	gemini := []string{"gemini-3-pro-preview", "gemini-2.5-pro", "gemini-2.5-flash"}
	cases := []struct {
		name     string
		purpose  string
		good     []string
		err      error
		wantText string // "" = the key is saved
		asked    []string
	}{
		{"no quota", "assistant", nil, geminiErr(ai.ProviderErrQuota, 429),
			"Google Gemini knows this key, but its account has no credit or quota to run a model. Check the plan and billing there, then add the key again.", gemini},
		{"rate limited", "assistant", nil, geminiErr(ai.ProviderErrRateLimit, 429),
			"Google Gemini is limiting requests for this key. Wait a minute and try again. If it stays, check the plan and billing of the account.", gemini},
		{"vendor error", "assistant", nil, geminiErr(ai.ProviderErrProvider, 400),
			"Google Gemini did not answer a test message with this key (error 400). Check the plan and billing of the account.", gemini},
		{"vendor down", "assistant", nil, geminiErr(ai.ProviderErrProvider, 503),
			"Google Gemini is having a problem right now. Try again in a few minutes.", gemini},
		{"not allowed to run models", "assistant", nil, geminiErr(ai.ProviderErrAuth, 401),
			"Google Gemini knows this key, but does not let it run a model. Check what the key is allowed to do.", gemini[:1]},
		{"unreachable", "assistant", nil, geminiErr(ai.ProviderErrUnreachable, 0),
			"Could not reach Google Gemini. Check the endpoint address and try again.", gemini[:1]},
		{"too slow", "assistant", nil, &ai.ProviderError{Provider: ai.ProviderGemini, Kind: ai.ProviderErrUnreachable, TimedOut: true},
			"Google Gemini did not answer in time. Try again in a few minutes.", gemini},
		{"error inside the answer", "assistant", nil, geminiErr(ai.ProviderErrProvider, 0),
			"Google Gemini did not answer a test message with this key. Try again in a few minutes.", gemini},
		{"one model answers", "assistant", gemini[2:], geminiErr(ai.ProviderErrQuota, 429), "", gemini},
		{"the first model answers", "assistant", gemini[:1], geminiErr(ai.ProviderErrQuota, 429), "", gemini[:1]},
		{"engine key", "engine", nil, geminiErr(ai.ProviderErrQuota, 429), "", nil},
	}
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			models := &assistantModels{good: tc.good, err: tc.err}
			router := apptest.NewTestRouterWithChatLLM(pool, func(_, _, _, model string) chat.LLM { return assistantModel{models, model} })
			tenant := testutil.SeedTenant(t, q, "Check "+tc.name)
			owner := testutil.SeedUserWithRole(t, q, tenant.ID, strings.ReplaceAll(tc.name, " ", "-")+"@check.test", "pass", "owner")
			do := func(path string, body any) *httptest.ResponseRecorder {
				return testutil.DoRequestWithRole(t, router, "POST", "/api/ai/vendors/gemini/"+path, body, owner.ID, tenant.ID, "owner")
			}
			rec := do("connections", map[string]any{"name": "Default"})
			testutil.AssertStatus(t, rec, http.StatusCreated)
			var conn struct {
				Data struct {
					ID int64 `json:"id"`
				} `json:"data"`
			}
			testutil.DecodeJSON(t, rec, &conn)

			rec = do("tokens", map[string]any{"api_key": "AIza-test", "connection_id": conn.Data.ID, "purpose": tc.purpose})
			saved, err := q.ListVendorTokens(t.Context(), tenant.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantText == "" {
				testutil.AssertStatus(t, rec, http.StatusCreated)
				if len(saved) != 1 {
					t.Errorf("%d keys saved, want 1", len(saved))
				}
			} else {
				testutil.AssertStatus(t, rec, http.StatusBadRequest)
				if !strings.Contains(rec.Body.String(), tc.wantText) || !strings.Contains(rec.Body.String(), `"api_key"`) {
					t.Errorf("answer = %s, want %q on api_key", rec.Body.String(), tc.wantText)
				}
				if strings.Contains(rec.Body.String(), "acme-corp") {
					t.Errorf("the vendor's words reached the client: %s", rec.Body.String())
				}
				if len(saved) != 0 {
					t.Errorf("a key that cannot answer was saved")
				}
			}
			if !slices.Equal(models.asked, tc.asked) {
				t.Errorf("asked %v, want %v", models.asked, tc.asked)
			}
		})
	}
}

// A new key on an existing assistant key passes the same check; a refused one
// leaves the old key in place.
func TestIntegrationAssistantKeyMustAnswerWhenReplaced(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	models := &assistantModels{err: &ai.ProviderError{Provider: ai.ProviderGemini, Kind: ai.ProviderErrQuota, Status: 429}}
	router := apptest.NewTestRouterWithChatLLM(pool, func(_, _, _, model string) chat.LLM { return assistantModel{models, model} })
	tenant := testutil.SeedTenant(t, q, "Replace key")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "replace@check.test", "pass", "owner")
	tok := testutil.SeedAIAssistantToken(t, q, tenant.ID, "gemini", "old", "old-ciphertext", "")

	rec := testutil.DoRequestWithRole(t, router, "PATCH", fmt.Sprintf("/api/ai/vendors/gemini/tokens/%d", tok.ID),
		map[string]any{"name": "Default", "api_key": "AIza-new"}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "no credit or quota") || !strings.Contains(rec.Body.String(), `"api_key"`) {
		t.Errorf("answer = %s, want the quota reason on api_key", rec.Body.String())
	}
	var stored string
	if err := pool.QueryRow(t.Context(), `SELECT api_key_encrypted FROM ai_vendor_tokens WHERE id = $1`, tok.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != tok.ApiKeyEncrypted {
		t.Error("the refused key replaced the old one")
	}
}
