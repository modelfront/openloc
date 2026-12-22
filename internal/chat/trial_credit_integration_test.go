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
	if _, err := svc.SetOn(ctx, f.tenantB.ID, f.ownerB.ID, trialcredit.Assistant, true); err != nil {
		t.Fatal(err)
	}

	rec := f.do(t, "GET", "/api/chat/models", "", f.ownerB, f.tenantB.ID)
	var models struct {
		Data []chat.ChatModel `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &models); err != nil {
		t.Fatal(err)
	}
	if len(models.Data) != 1 || models.Data[0].ID != "trial-ai-credit" || !models.Data[0].Selectable {
		t.Fatalf("models = %+v", models.Data)
	}

	rec = f.do(t, "POST", "/api/chat", `{"message":"hello","model":"gpt-4o"}`, f.ownerB, f.tenantB.ID)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Hello from the credit") {
		t.Fatalf("send: %d %s", rec.Code, rec.Body.String())
	}
	if st, _ := svc.Status(ctx, f.tenantB.ID); st.Assistant.SpentCents != 450 {
		t.Fatalf("spent = %d cents, want 450", st.Assistant.SpentCents)
	}

	svc.Count(ctx, f.tenantB.ID, trialcredit.Assistant, 10_000_000, 0)
	rec = f.do(t, "POST", "/api/chat", `{"message":"again"}`, f.ownerB, f.tenantB.ID)
	if rec.Code != http.StatusPreconditionFailed || !strings.Contains(rec.Body.String(), "trial_ai_credit_used_up") {
		t.Fatalf("used up: %d %s", rec.Code, rec.Body.String())
	}
}

// With a key of its own and the credit on, the organization has both in the
// model list: a message runs on its own key unless the credit's model is
// picked, and only that spends the credit.
func TestIntegrationChatTrialCredit_BesideAnOwnKey(t *testing.T) {
	f, svc := creditFixture(t)
	ctx := context.Background()
	testutil.SeedSharedTrial(t, f.q, f.tenantA.ID, 1000)
	models := func() []chat.ChatModel {
		t.Helper()
		rec := f.do(t, "GET", "/api/chat/models", "", f.ownerA, f.tenantA.ID)
		var r struct {
			Data []chat.ChatModel `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		return r.Data
	}
	own := models()
	if len(own) == 0 {
		t.Fatal("the own key lists no models")
	}
	for _, m := range own {
		if m.ID == chat.CreditModelID {
			t.Fatal("the credit's model is listed while the credit is off")
		}
	}
	send := func(model string) (int, string) {
		t.Helper()
		f.llm.reset([]*chat.Turn{{Text: "Hello", StopReason: "end_turn"}})
		rec := f.do(t, "POST", "/api/chat", `{"message":"hello","model":"`+model+`"}`, f.ownerA, f.tenantA.ID)
		return rec.Code, rec.Body.String()
	}
	spent := func() int64 {
		t.Helper()
		st, err := svc.Status(ctx, f.tenantA.ID)
		if err != nil {
			t.Fatal(err)
		}
		return st.Assistant.SpentCents
	}
	refused := func(why string) {
		t.Helper()
		before := spent()
		code, body := send(chat.CreditModelID)
		if code != http.StatusConflict || !strings.Contains(body, "trial_ai_credit_unavailable") || !strings.Contains(body, why+" Pick another model.") || spent() != before {
			t.Errorf("credit picked: %d %s, want 409 %q", code, body, why)
		}
	}
	refused("The trial AI credit is off.")
	if _, err := svc.SetOn(ctx, f.tenantA.ID, f.ownerA.ID, trialcredit.Assistant, true); err != nil {
		t.Fatal(err)
	}
	both := models()
	if len(both) != len(own)+1 {
		t.Fatalf("models = %+v, want the own ones and the credit's", both)
	}
	if last := both[len(both)-1]; last.ID != chat.CreditModelID || !last.Selectable || last.Default {
		t.Errorf("last model = %+v, want the credit's, selectable and not the default", last)
	}

	if code, body := send(""); code != http.StatusOK || !strings.Contains(body, "Hello") || spent() != 0 {
		t.Fatalf("no model picked: %d, spent %d cents, want the own key: %s", code, spent(), body)
	}
	if code, body := send(chat.CreditModelID); code != http.StatusOK || !strings.Contains(body, "Hello") || spent() != 450 {
		t.Fatalf("credit picked: %d, spent %d cents, want 450: %s", code, spent(), body)
	}

	// Used up: the own key keeps working, and no answer says a key is missing.
	svc.Count(ctx, f.tenantA.ID, trialcredit.Assistant, 10_000_000, 0)
	refused("The trial AI credit is used up.")
	if code, body := send(""); code != http.StatusOK || !strings.Contains(body, "Hello") {
		t.Errorf("own key after the credit: %d %s", code, body)
	}
	if got := models(); len(got) != len(own) {
		t.Errorf("used up: models = %+v, want only the own ones", got)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE shared_org_access SET access_ends_at = now() - interval '1 hour' WHERE tenant_id = $1`, f.tenantA.ID); err != nil {
		t.Fatal(err)
	}
	refused("The trial AI credit has ended.")
}

// A failure at Bedrock is ours: the user reads the credit's text. An error
// on the organization's own key names the credit it could use instead.
func TestIntegrationChatTrialCredit_Errors(t *testing.T) {
	f, svc := creditFixture(t)
	ctx := context.Background()
	for _, tn := range []struct{ tenant, user int64 }{{f.tenantA.ID, f.ownerA.ID}, {f.tenantB.ID, f.ownerB.ID}} {
		testutil.SeedSharedTrial(t, f.q, tn.tenant, 1000)
		if _, err := svc.SetOn(ctx, tn.tenant, tn.user, trialcredit.Assistant, true); err != nil {
			t.Fatal(err)
		}
	}
	f.llm.err = &ai.ProviderError{Provider: ai.ProviderClaude, Kind: ai.ProviderErrAuth, Status: 403}

	rec := f.do(t, "POST", "/api/chat", `{"message":"hello"}`, f.ownerB, f.tenantB.ID)
	if got := errorEvent(t, rec.Body.String()); got != "The trial AI credit is not available right now. Try again, or add your own key." {
		t.Errorf("credit failure: %q", got)
	}

	for _, tc := range []struct {
		name, model, prefix, suffix string
		on                          bool
	}{
		{"own key, credit on", "", "Your Claude assistant key was rejected", ". You can also pick the trial AI credit in the model menu.", true},
		{"own key, credit off", "", "Your Claude assistant key was rejected", ". An owner or admin can also turn on the trial AI credit.", false},
		{"credit picked beside an own key", chat.CreditModelID, "The trial AI credit is not available right now.", " Try again, or pick another model.", true},
	} {
		if _, err := svc.SetOn(ctx, f.tenantA.ID, f.ownerA.ID, trialcredit.Assistant, tc.on); err != nil {
			t.Fatal(err)
		}
		rec = f.do(t, "POST", "/api/chat", `{"message":"hello","model":"`+tc.model+`"}`, f.ownerA, f.tenantA.ID)
		if got := errorEvent(t, rec.Body.String()); !strings.HasPrefix(got, tc.prefix) || !strings.HasSuffix(got, tc.suffix) {
			t.Errorf("%s: %q", tc.name, got)
		}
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
	if _, err := svc.SetOn(ctx, f.tenantB.ID, f.ownerB.ID, trialcredit.Assistant, true); err != nil {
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
