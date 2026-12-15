package chat_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/ai"
	"openloc/internal/chat"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/trialcredit"
)

// usageLLM is the credit's model: each call reports 1M input and 100k
// output tokens, US$4.50 at the test prices.
type usageLLM struct {
	inner   chat.LLM
	onUsage func(int64, int64)
}

func (u *usageLLM) Stream(ctx context.Context, req chat.Request, onDelta func(string)) (*chat.Turn, error) {
	defer u.onUsage(1_000_000, 100_000)
	return u.inner.Stream(ctx, req, onDelta)
}

func creditFixture(t *testing.T) (*chatFixture, *trialcredit.Service) {
	t.Helper()
	f := newChatFixture(t, []*chat.Turn{{Text: "Hello from the credit", StopReason: "end_turn"}})
	svc := testutil.TestTrialCredit(t, f.q)
	f.handler.SetTrialCredit(svc)
	f.handler.SetCreditLLMFactory(func(onUsage func(int64, int64)) chat.LLM { return &usageLLM{inner: f.llm, onUsage: onUsage} })
	return f, svc
}

func errorEvent(t *testing.T, body string) string {
	t.Helper()
	for _, ev := range sseEvents(t, body) {
		if ev.Name == "error" {
			return ev.Data["error"].(string)
		}
	}
	t.Fatalf("no error event: %s", body)
	return ""
}

// With no key of its own and the credit on, the organization's Assistant
// runs on the credit's one model, whatever model the browser asks for, and
// each call is counted; used up, the chat says so.
func TestIntegrationChatTrialCredit_RunsCountsAndStops(t *testing.T) {
	f, svc := creditFixture(t)
	ctx := context.Background()
	testutil.SeedSharedTrial(t, f.q, f.tenantB.ID, 1000)
	if _, err := svc.SetOn(ctx, f.tenantB.ID, f.ownerB.ID, true); err != nil {
		t.Fatal(err)
	}

	rec := f.do(t, "GET", "/api/chat/models", "", f.ownerB, f.tenantB.ID)
	var models struct {
		Data []chat.ChatModel `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &models); err != nil {
		t.Fatal(err)
	}
	if len(models.Data) != 1 || models.Data[0].ID != svc.Model() || !models.Data[0].Selectable {
		t.Fatalf("models = %+v", models.Data)
	}

	rec = f.do(t, "POST", "/api/chat", `{"message":"hello","model":"gpt-4o"}`, f.ownerB, f.tenantB.ID)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Hello from the credit") {
		t.Fatalf("send: %d %s", rec.Code, rec.Body.String())
	}
	if st, _ := svc.Status(ctx, f.tenantB.ID); st.SpentCents != 450 {
		t.Fatalf("spent = %d cents, want 450", st.SpentCents)
	}

	svc.Count(ctx, f.tenantB.ID, 10_000_000, 0)
	rec = f.do(t, "POST", "/api/chat", `{"message":"again"}`, f.ownerB, f.tenantB.ID)
	if rec.Code != http.StatusPreconditionFailed || !strings.Contains(rec.Body.String(), "trial_ai_credit_used_up") {
		t.Fatalf("used up: %d %s", rec.Code, rec.Body.String())
	}
}

// A failure at Bedrock is ours: the user reads the credit's text. On the
// organization's own key, which wins over an active credit, a key error
// says the key may go.
func TestIntegrationChatTrialCredit_Errors(t *testing.T) {
	f, svc := creditFixture(t)
	ctx := context.Background()
	for _, tn := range []struct{ tenant, user int64 }{{f.tenantA.ID, f.ownerA.ID}, {f.tenantB.ID, f.ownerB.ID}} {
		testutil.SeedSharedTrial(t, f.q, tn.tenant, 1000)
		if _, err := svc.SetOn(ctx, tn.tenant, tn.user, true); err != nil {
			t.Fatal(err)
		}
	}
	f.llm.err = &ai.ProviderError{Provider: ai.ProviderClaude, Kind: ai.ProviderErrAuth, Status: 403}

	rec := f.do(t, "POST", "/api/chat", `{"message":"hello"}`, f.ownerB, f.tenantB.ID)
	if got := errorEvent(t, rec.Body.String()); got != "The trial AI credit is not available right now. Try again, or add your own key." {
		t.Errorf("credit failure: %q", got)
	}

	rec = f.do(t, "GET", "/api/chat/models", "", f.ownerA, f.tenantA.ID)
	if strings.Contains(rec.Body.String(), svc.Model()) {
		t.Errorf("own key: the credit's model is listed: %s", rec.Body.String())
	}
	rec = f.do(t, "POST", "/api/chat", `{"message":"hello"}`, f.ownerA, f.tenantA.ID)
	if got := errorEvent(t, rec.Body.String()); !strings.HasPrefix(got, "Your Claude assistant key was rejected") ||
		!strings.HasSuffix(got, ", or remove the key to use the trial AI credit.") {
		t.Errorf("own key failure: %q", got)
	}
}

// The credit is read again before each model call: a turn whose spend
// reaches the limit stops there and keeps what it did, so turns running at
// the same time pass the limit by at most the call each is in. Once the
// trial ends, a send says the credit has ended.
func TestIntegrationChatTrialCredit_StopsBetweenCallsAndEnds(t *testing.T) {
	f, svc := creditFixture(t)
	ctx := context.Background()
	// US$4: the first call (US$4.50) uses it up.
	testutil.SeedSharedTrial(t, f.q, f.tenantB.ID, 400)
	if _, err := svc.SetOn(ctx, f.tenantB.ID, f.ownerB.ID, true); err != nil {
		t.Fatal(err)
	}
	f.llm.reset([]*chat.Turn{
		{Text: "Opening projects.", StopReason: chat.StopToolUse, ToolCalls: []chat.ToolCall{{ID: "t1", Name: "navigate_to", Args: json.RawMessage(`{"path":"/projects"}`)}}},
		{Text: "never sent", StopReason: "end_turn"},
	})
	rec := f.do(t, "POST", "/api/chat", `{"message":"show my projects"}`, f.ownerB, f.tenantB.ID)
	events := sseEvents(t, rec.Body.String())
	convID := turnOf(events).conversationID
	if len(f.llm.seen) != 1 || convID == 0 {
		t.Fatalf("calls = %d, no done event: %s", len(f.llm.seen), rec.Body.String())
	}
	for _, ev := range events {
		if ev.Name == "error" {
			t.Fatalf("the turn failed instead of stopping: %v", ev.Data)
		}
	}
	msgs, err := f.q.ListChatMessages(ctx, db.ListChatMessagesParams{ConversationID: convID, TenantID: f.tenantB.ID, UserID: f.ownerB.ID})
	if err != nil || len(msgs) != 2 {
		t.Fatalf("saved %d messages (err %v), want 2", len(msgs), err)
	}
	if saved := msgs[1].Content; !strings.Contains(saved, "Opening projects.") || !strings.Contains(saved, "the trial AI credit is no longer available") || strings.Contains(saved, "never sent") {
		t.Errorf("saved answer: %q", saved)
	}

	if _, err := f.pool.Exec(ctx, `UPDATE shared_org_access SET access_ends_at = now() - interval '1 hour' WHERE tenant_id = $1`, f.tenantB.ID); err != nil {
		t.Fatal(err)
	}
	rec = f.do(t, "POST", "/api/chat", `{"message":"again"}`, f.ownerB, f.tenantB.ID)
	if rec.Code != http.StatusPreconditionFailed || !strings.Contains(rec.Body.String(), "trial_ai_credit_ended") {
		t.Fatalf("ended: %d %s", rec.Code, rec.Body.String())
	}
}
