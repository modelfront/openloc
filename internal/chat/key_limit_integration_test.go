package chat_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openloc/internal/aiusage"
	"openloc/internal/chat"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
	"openloc/internal/testutil"
)

// assistantKeyID is tenant A's assistant key.
func (f *chatFixture) assistantKeyID(t *testing.T) int64 {
	t.Helper()
	var id int64
	if err := f.pool.QueryRow(context.Background(), `
		SELECT t.id FROM ai_vendor_tokens t JOIN ai_vendors v ON v.id = t.vendor_id
		WHERE v.tenant_id = $1 AND t.purpose = 'assistant'`, f.tenantA.ID).Scan(&id); err != nil {
		t.Fatalf("find the assistant key: %v", err)
	}
	return id
}

// A turn's tokens are recorded on the assistant key it spent, as assistant
// use, so the key's limit counts them.
func TestIntegrationChatKeyLimit_TurnRecordedOnTheKey(t *testing.T) {
	f := newChatFixture(t, []*chat.Turn{{Text: "Hi.", StopReason: "end_turn", InputTokens: 900, OutputTokens: 40}})
	f.handler.SetKeyLimits(aiusage.NewLimiter(f.q, nil))
	keyID := f.assistantKeyID(t)

	rec := f.do(t, "POST", "/api/chat", `{"message":"hello"}`, f.ownerA, f.tenantA.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/chat = %d: %s", rec.Code, rec.Body.String())
	}
	var tokenID *int64
	var purpose, provider string
	var in, out int64
	if err := f.pool.QueryRow(context.Background(), `
		SELECT token_id, purpose, provider, input_tokens, output_tokens FROM ai_usage_events WHERE tenant_id = $1`,
		f.tenantA.ID).Scan(&tokenID, &purpose, &provider, &in, &out); err != nil {
		t.Fatalf("read usage: %v", err)
	}
	if tokenID == nil || *tokenID != keyID || purpose != "assistant" || provider != "claude" || in != 900 || out != 40 {
		t.Errorf("usage = key %v %s %s %d/%d, want key %d assistant claude 900/40", tokenID, purpose, provider, in, out, keyID)
	}
}

// A turn that fails after a finished model call still records that call's
// tokens on the key: the provider billed them.
func TestIntegrationChatKeyLimit_FailedTurnRecordsItsFinishedCalls(t *testing.T) {
	f := newChatFixture(t, []*chat.Turn{{
		StopReason: chat.StopToolUse, InputTokens: 700, OutputTokens: 30,
		ToolCalls: []chat.ToolCall{{ID: "t1", Name: "openloc_get_me", Args: json.RawMessage(`{}`)}},
	}})
	f.llm.failFrom = 2
	f.handler.SetKeyLimits(aiusage.NewLimiter(f.q, nil))
	keyID := f.assistantKeyID(t)

	f.do(t, "POST", "/api/chat", `{"message":"hello"}`, f.ownerA, f.tenantA.ID)
	if n := len(f.llm.seen); n != 2 {
		t.Fatalf("model called %d times, want 2 (the second fails)", n)
	}
	var in, out int64
	if err := f.pool.QueryRow(context.Background(), `
		SELECT coalesce(sum(input_tokens), 0), coalesce(sum(output_tokens), 0) FROM ai_usage_events WHERE token_id = $1`,
		keyID).Scan(&in, &out); err != nil {
		t.Fatalf("read usage: %v", err)
	}
	if in != 700 || out != 30 {
		t.Errorf("key usage = %d/%d, want the finished call's 700/30", in, out)
	}
}

// A turn whose client goes away while the model answers still records the
// call's tokens on the key: the provider billed them.
func TestIntegrationChatKeyLimit_TurnRecordedAfterTheClientLeft(t *testing.T) {
	f := newChatFixture(t, []*chat.Turn{{Text: "Hi.", StopReason: "end_turn", InputTokens: 500, OutputTokens: 20}})
	f.handler.SetKeyLimits(aiusage.NewLimiter(f.q, nil))
	keyID := f.assistantKeyID(t)
	req := ownerRequest("POST", "/api/chat", `{"message":"hello"}`, f.ownerA, f.tenantA.ID)
	ctx, cancel := context.WithCancel(req.Context())
	defer cancel()
	f.llm.onStream = cancel

	f.router.ServeHTTP(httptest.NewRecorder(), req.WithContext(ctx))
	var in, out int64
	if err := f.pool.QueryRow(context.Background(), `
		SELECT coalesce(sum(input_tokens), 0), coalesce(sum(output_tokens), 0) FROM ai_usage_events WHERE token_id = $1`,
		keyID).Scan(&in, &out); err != nil {
		t.Fatalf("read usage: %v", err)
	}
	if in != 500 || out != 20 {
		t.Errorf("key usage = %d/%d, want the call's 500/20", in, out)
	}
}

// At the key's limit the assistant answers 429 with the reason and never
// calls the model.
func TestIntegrationChatKeyLimit_RefusedAtTheLimit(t *testing.T) {
	f := newChatFixture(t, []*chat.Turn{{Text: "Hi.", StopReason: "end_turn"}})
	f.handler.SetKeyLimits(aiusage.NewLimiter(f.q, nil))
	keyID := f.assistantKeyID(t)
	if err := f.q.UpsertAIKeyLimit(context.Background(), db.UpsertAIKeyLimitParams{
		TokenID: keyID, TenantID: f.tenantA.ID, TokensLimit: ptr.To(int64(100)),
	}); err != nil {
		t.Fatalf("UpsertAIKeyLimit: %v", err)
	}
	if _, err := f.pool.Exec(context.Background(), `
		INSERT INTO ai_usage_events (tenant_id, purpose, provider, model, token_id, input_tokens, output_tokens)
		VALUES ($1, 'assistant', 'claude', 'm', $2, 10, 100)`, f.tenantA.ID, keyID); err != nil {
		t.Fatalf("seed usage: %v", err)
	}

	rec := f.do(t, "POST", "/api/chat", `{"message":"hello"}`, f.ownerA, f.tenantA.ID)
	if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), "ai_key_limit") ||
		!strings.Contains(rec.Body.String(), "monthly token limit") {
		t.Fatalf("POST /api/chat = %d %s, want 429 ai_key_limit about the monthly token limit", rec.Code, rec.Body.String())
	}
	if n := len(f.llm.seen); n != 0 {
		t.Errorf("model called %d times past the limit, want 0", n)
	}
}

// At a limit on the turn's model, or with the model off the key's list, the
// assistant answers 429 naming the model and never calls it; a limit on
// another model stops nothing.
func TestIntegrationChatKeyLimit_ModelLimit(t *testing.T) {
	const other = "some-other-model"
	for _, tc := range []struct {
		name   string
		models []string
		limits []int64 // 0 is no limit
		// refusal is a part of the 429's message; "" is a turn that runs.
		refusal string
	}{
		{"the turn's model at its limit", []string{chat.FallbackModel}, []int64{100}, "monthly token limit for " + chat.FallbackModel},
		{"another model at its limit", []string{other, chat.FallbackModel}, []int64{100, 0}, ""},
		{"the turn's model off the key's list", []string{other}, []int64{0}, chat.FallbackModel + " is not one of them"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChatFixture(t, []*chat.Turn{{Text: "Hi.", StopReason: "end_turn"}})
			f.handler.SetKeyLimits(aiusage.NewLimiter(f.q, nil))
			keyID := f.assistantKeyID(t)
			if err := f.q.InsertAIKeyModelLimits(context.Background(), db.InsertAIKeyModelLimitsParams{
				TokenID: keyID, TenantID: f.tenantA.ID, Models: tc.models, TokensLimits: tc.limits,
			}); err != nil {
				t.Fatalf("InsertAIKeyModelLimits: %v", err)
			}
			if _, err := f.pool.Exec(context.Background(), `
				INSERT INTO ai_usage_events (tenant_id, purpose, provider, model, token_id, input_tokens, output_tokens)
				VALUES ($1, 'assistant', 'claude', $2, $3, 10, 100)`, f.tenantA.ID, tc.models[0], keyID); err != nil {
				t.Fatalf("seed usage: %v", err)
			}

			rec := f.do(t, "POST", "/api/chat", `{"message":"hello"}`, f.ownerA, f.tenantA.ID)
			if tc.refusal == "" {
				if rec.Code == http.StatusTooManyRequests || len(f.llm.seen) == 0 {
					t.Fatalf("POST /api/chat = %d, model called %d times; want the turn to run", rec.Code, len(f.llm.seen))
				}
				return
			}
			if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), tc.refusal) {
				t.Fatalf("POST /api/chat = %d %s, want 429 saying %q", rec.Code, rec.Body.String(), tc.refusal)
			}
			if n := len(f.llm.seen); n != 0 {
				t.Errorf("model called %d times, want 0", n)
			}
		})
	}
}

// The Assistant names an Azure model "azure:<deployment>", but a key's list of
// models holds the deployment, as the limit form shows it: a turn on a ticked
// deployment runs, and its tokens count under the deployment.
func TestIntegrationChatKeyLimit_AzureDeploymentOnTheList(t *testing.T) {
	f := newChatFixture(t, []*chat.Turn{{Text: "ok", StopReason: "end_turn", InputTokens: 70, OutputTokens: 5}})
	f.handler.SetKeyLimits(aiusage.NewLimiter(f.q, nil))
	ctx := context.Background()
	tok := testutil.SeedAIAssistantToken(t, f.q, f.tenantA.ID, "azure", "Chat", f.cipher, "https://acme.openai.azure.com/openai")
	if err := f.q.InsertAIDeployment(ctx, db.InsertAIDeploymentParams{ConnectionID: tok.ConnectionID, Name: "prod-gpt5", BaseModel: "gpt-5"}); err != nil {
		t.Fatal(err)
	}
	if err := f.q.InsertAIKeyModelLimits(ctx, db.InsertAIKeyModelLimitsParams{
		TokenID: tok.ID, TenantID: f.tenantA.ID, Models: []string{"prod-gpt5"}, TokensLimits: []int64{0},
	}); err != nil {
		t.Fatalf("InsertAIKeyModelLimits: %v", err)
	}
	f.handler.SetLLMFactory(func(string, string, string, string) chat.LLM { return f.llm })

	rec := f.do(t, "POST", "/api/chat", `{"message":"q","model":"azure:prod-gpt5"}`, f.ownerA, f.tenantA.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/chat on a ticked deployment = %d %s, want 200", rec.Code, rec.Body.String())
	}
	var model string
	if err := f.pool.QueryRow(ctx, `SELECT model FROM ai_usage_events WHERE token_id = $1`, tok.ID).Scan(&model); err != nil {
		t.Fatalf("read the recorded turn: %v", err)
	}
	if model != "prod-gpt5" {
		t.Errorf("turn recorded under %q, want the deployment prod-gpt5", model)
	}
}
