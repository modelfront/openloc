package chat_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/ai"
	"openloc/internal/chat"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/tracker"
)

// reportFlowFixture is a chat whose Claude key lists four models, Sonnet the
// default, and whose model runs whatever the request names.
func reportFlowFixture(t *testing.T) *chatFixture {
	t.Helper()
	f := newChatFixture(t, nil)
	f.catalog.Set(f.tenantA.ID, ai.ProviderClaude, []ai.Model{
		{ID: "claude-sonnet-5-5", Label: "Sonnet 5.5"},
		{ID: "claude-haiku-4-5", Label: "Haiku 4.5"},
		{ID: "claude-opus-5-5", Label: "Opus 5.5"},
		{ID: "claude-fable-5", Label: "Fable 5"},
	})
	f.handler.SetLLMFactory(func(_, _, _, _ string) chat.LLM { return f.llm })
	return f
}

// playbookLine opens the playbook the system prompt carries during a report.
const playbookLine = "Earlier in this conversation the user started an issue report with you"

var loadReportPlaybook = []*chat.Turn{
	{StopReason: chat.StopToolUse, ToolCalls: []chat.ToolCall{
		{ID: "p1", Name: "get_playbook", Args: json.RawMessage(`{"name":"report-an-issue"}`)},
	}},
	{Text: "A smarter model is better for filing a ticket.", StopReason: "end_turn"},
}

type offeredModel struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Reply string `json:"reply"`
	Keep  bool   `json:"keep"`
}

// sendForOffer posts one message and returns the turn's outcome and the
// model offer it showed, nil for none.
func (f *chatFixture) sendForOffer(t *testing.T, body string) (turnOutcome, []offeredModel) {
	t.Helper()
	rec := f.do(t, "POST", "/api/chat", body, f.ownerA, f.tenantA.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("send: %d %s", rec.Code, rec.Body.String())
	}
	var offer []offeredModel
	events := sseEvents(t, rec.Body.String())
	for _, ev := range events {
		if ev.Name != "client_action" || ev.Data["action"] != "suggest_models" {
			continue
		}
		if offer != nil {
			t.Fatal("the turn showed the model offer twice")
		}
		raw, err := json.Marshal(ev.Data["models"])
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &offer); err != nil {
			t.Fatal(err)
		}
	}
	return turnOf(events), offer
}

// Loading the report playbook offers the vendor's best models that are not
// very expensive, the first recommended, and the current one to keep. Fable
// is never offered.
func TestIntegrationChatReportOffersTheBestModels(t *testing.T) {
	f := reportFlowFixture(t)
	f.llm.reset(loadReportPlaybook)
	_, offer := f.sendForOffer(t, `{"message":"the export is broken"}`)
	want := []offeredModel{
		{ID: "claude-opus-5-5", Label: "Opus 5.5 (recommended)", Reply: "Use Opus 5.5"},
		{ID: "claude-sonnet-5-5", Label: "Keep Sonnet 5.5", Reply: "Keep Sonnet 5.5", Keep: true},
	}
	if fmt.Sprint(offer) != fmt.Sprint(want) {
		t.Errorf("offer = %+v, want %+v", offer, want)
	}

	// Two models are better than Haiku: both are offered.
	f.llm.reset(loadReportPlaybook)
	_, offer = f.sendForOffer(t, `{"message":"the export is broken","model":"claude-haiku-4-5"}`)
	want = []offeredModel{
		{ID: "claude-opus-5-5", Label: "Opus 5.5 (recommended)", Reply: "Use Opus 5.5"},
		{ID: "claude-sonnet-5-5", Label: "Sonnet 5.5", Reply: "Use Sonnet 5.5"},
		{ID: "claude-haiku-4-5", Label: "Keep Haiku 4.5", Reply: "Keep Haiku 4.5", Keep: true},
	}
	if fmt.Sprint(offer) != fmt.Sprint(want) {
		t.Errorf("offer on Haiku = %+v, want %+v", offer, want)
	}
}

// No offer on the recommended model, nor on a very expensive model above it.
func TestIntegrationChatReportOffersNothingOnTheRecommendedModelOrABetterOne(t *testing.T) {
	f := reportFlowFixture(t)
	for _, model := range []string{"claude-opus-5-5", "claude-fable-5"} {
		f.llm.reset(loadReportPlaybook)
		if _, offer := f.sendForOffer(t, `{"message":"the export is broken","model":"`+model+`"}`); offer != nil {
			t.Errorf("offer on %s = %+v, want none", model, offer)
		}
	}
}

// While a report is being filed, the playbook is in the system prompt and
// the offer is not shown again, a drafted report included. A sent report
// ends the flow: the next report asks again.
func TestIntegrationChatReportFlowLastsUntilSent(t *testing.T) {
	f := reportFlowFixture(t)
	f.llm.reset(loadReportPlaybook)
	first, offer := f.sendForOffer(t, `{"message":"the export is broken"}`)
	convID := first.conversationID
	if offer == nil {
		t.Fatal("no offer on the first load")
	}
	if strings.Contains(f.llm.lastSystem(), playbookLine) {
		t.Error("the playbook was in the prompt before it loaded")
	}

	var drafted map[string]any
	next := func(message string, turns []*chat.Turn) []offeredModel {
		t.Helper()
		f.llm.reset(turns)
		turn, offer := f.sendForOffer(t, fmt.Sprintf(`{"conversation_id":%d,"message":%q}`, convID, message))
		drafted = turn.confirm
		return offer
	}
	draft := `{"kind":"bug","severity":"major","priority":"high","areas":["editor"],"title":"Export does nothing","description":"I click Export and nothing happens.","page":"/projects/1"}`
	// The model loads the playbook again, then drafts the report.
	offer = next("Keep Sonnet 5.5", []*chat.Turn{
		loadReportPlaybook[0],
		{StopReason: chat.StopToolUse, ToolCalls: []chat.ToolCall{{ID: "r1", Name: "openloc_report_issue", Args: json.RawMessage(draft)}}},
		{Text: "Have a look in the form.", StopReason: "end_turn"},
	})
	if offer != nil {
		t.Errorf("the offer showed again during the report: %+v", offer)
	}
	if drafted == nil {
		t.Fatal("the report was not drafted")
	}
	system := f.llm.lastSystem()
	if !strings.Contains(system, playbookLine) || !strings.Contains(system, `exactly the replies "Low", "Medium", "High"`) {
		t.Error("the playbook is not in the prompt while the report is filed")
	}
	if !strings.Contains(system, "When they have moved on to something else, answer normally") {
		t.Error("the prompt does not let the assistant leave the playbook when the user moves on")
	}

	// The drafted report is not sent: the flow goes on.
	if offer = next("High", []*chat.Turn{{Text: "ok", StopReason: "end_turn"}}); offer != nil {
		t.Errorf("an offer without a playbook load: %+v", offer)
	}
	if !strings.Contains(f.llm.lastSystem(), playbookLine) {
		t.Error("a drafted report ended the flow")
	}

	issue, err := f.svc.Create(context.Background(), tracker.Member{TenantID: f.tenantA.ID, UserID: f.ownerA.ID, Role: "owner"},
		tracker.NewIssue{Kind: "bug", Severity: "major", ReportedPriority: "high", Title: "Export does nothing", Description: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if rec := f.do(t, "POST", "/api/chat/issue-reported", fmt.Sprintf(`{"conversation_id":%d,"issue_id":%d}`, convID, issue.ID), f.ownerA, f.tenantA.ID); rec.Code != http.StatusOK {
		t.Fatalf("issue-reported: %d %s", rec.Code, rec.Body.String())
	}

	if offer = next("the import is broken too", loadReportPlaybook); offer == nil {
		t.Error("a new report after a sent one did not offer the models")
	}
	if strings.Contains(f.llm.seen[0].System, playbookLine) {
		t.Error("the playbook stayed in the prompt after the report was sent")
	}
}

// startReport loads the report playbook in a new conversation and returns it.
func (f *chatFixture) startReport(t *testing.T) int64 {
	t.Helper()
	f.llm.reset(loadReportPlaybook)
	turn, offer := f.sendForOffer(t, `{"message":"the export is broken"}`)
	if offer == nil {
		t.Fatal("no offer on the first load")
	}
	return turn.conversationID
}

// A report left unsent ends once its playbook load is older than the history
// the model sees: the playbook leaves the prompt and the next report offers
// the models again.
func TestIntegrationChatReportFlowEndsOutsideTheHistory(t *testing.T) {
	f := reportFlowFixture(t)
	convID := f.startReport(t)
	for i := 0; i < 30; i++ {
		role := []string{"user", "assistant"}[i%2]
		if _, err := f.q.InsertChatMessage(context.Background(), db.InsertChatMessageParams{
			ConversationID: convID, Role: role, Content: fmt.Sprintf("message %d", i),
		}); err != nil {
			t.Fatal(err)
		}
	}
	f.llm.reset(loadReportPlaybook)
	_, offer := f.sendForOffer(t, fmt.Sprintf(`{"conversation_id":%d,"message":"the import is broken"}`, convID))
	if strings.Contains(f.llm.seen[0].System, playbookLine) {
		t.Error("the playbook stayed in the prompt after its load left the history")
	}
	if offer == nil {
		t.Error("a new report did not offer the models")
	}
}

// A follow-up on a report already sent ends the flow too: the playbook loads
// for it, but no new report is sent.
func TestIntegrationChatReportFlowEndsOnAFollowUp(t *testing.T) {
	f := reportFlowFixture(t)
	issue, err := f.svc.Create(context.Background(), tracker.Member{TenantID: f.tenantA.ID, UserID: f.ownerA.ID, Role: "owner"},
		tracker.NewIssue{Kind: "bug", Severity: "major", ReportedPriority: "high", Title: "Export does nothing", Description: "x"})
	if err != nil {
		t.Fatal(err)
	}
	convID := f.startReport(t)
	f.llm.reset([]*chat.Turn{
		{StopReason: chat.StopToolUse, ToolCalls: []chat.ToolCall{{ID: "r1", Name: "openloc_reply_to_issue",
			Args: json.RawMessage(fmt.Sprintf(`{"issue_id":%d,"text":"It still happens."}`, issue.ID))}}},
		{Text: "Sent.", StopReason: "end_turn"},
	})
	f.sendForOffer(t, fmt.Sprintf(`{"conversation_id":%d,"message":"tell them it still happens","allow_writes":true}`, convID))
	if !strings.Contains(f.llm.lastSystem(), playbookLine) {
		t.Fatal("the playbook was not in the prompt during the follow-up")
	}

	f.llm.reset([]*chat.Turn{{Text: "ok", StopReason: "end_turn"}})
	f.sendForOffer(t, fmt.Sprintf(`{"conversation_id":%d,"message":"how many jobs do I have?"}`, convID))
	if strings.Contains(f.llm.lastSystem(), playbookLine) {
		t.Error("the playbook stayed in the prompt after the follow-up was sent")
	}
}

// A Claude list without a Sonnet runs the chat on the fallback default: the
// offer still recommends Opus and keeps the current one.
func TestIntegrationChatReportOfferWithoutASonnet(t *testing.T) {
	f := reportFlowFixture(t)
	f.catalog.Set(f.tenantA.ID, ai.ProviderClaude, []ai.Model{
		{ID: "claude-haiku-4-5", Label: "Haiku 4.5"},
		{ID: "claude-opus-5-5", Label: "Opus 5.5"},
	})
	f.llm.reset(loadReportPlaybook)
	_, offer := f.sendForOffer(t, `{"message":"the export is broken"}`)
	if len(offer) != 3 || offer[0].ID != "claude-opus-5-5" || offer[0].Label != "Opus 5.5 (recommended)" ||
		!offer[2].Keep || offer[2].ID != chat.FallbackModel {
		t.Errorf("offer = %+v, want Opus recommended, Haiku, then Keep on the default", offer)
	}
}

// Langdock ranks its own model ids, then the chat prefixes them.
func TestIntegrationChatReportOfferOnLangdock(t *testing.T) {
	f := reportFlowFixture(t)
	testutil.SeedAIAssistantToken(t, f.q, f.tenantA.ID, ai.ProviderLangdock, "Langdock", f.cipher, "https://api.langdock.com/openai/eu")
	f.catalog.Set(f.tenantA.ID, ai.ProviderLangdock, []ai.Model{
		{ID: "gpt-5", Label: "gpt-5"},
		{ID: "claude-sonnet-5-5", Label: "claude-sonnet-5-5"},
		{ID: "claude-opus-5-5", Label: "claude-opus-5-5"},
	})
	f.llm.reset(loadReportPlaybook)
	_, offer := f.sendForOffer(t, `{"message":"the export is broken","model":"langdock:gpt-5"}`)
	want := []offeredModel{
		{ID: "langdock:claude-opus-5-5", Label: "claude-opus-5-5 (recommended)", Reply: "Use claude-opus-5-5"},
		{ID: "langdock:claude-sonnet-5-5", Label: "claude-sonnet-5-5", Reply: "Use claude-sonnet-5-5"},
		{ID: "langdock:gpt-5", Label: "Keep gpt-5", Reply: "Keep gpt-5", Keep: true},
	}
	if fmt.Sprint(offer) != fmt.Sprint(want) {
		t.Errorf("offer = %+v, want %+v", offer, want)
	}
}

// Azure deployments rank by their base model, not by their name, and a
// deployment of a very expensive base model is not offered.
func TestIntegrationChatReportOfferOnAzure(t *testing.T) {
	f := reportFlowFixture(t)
	tok := testutil.SeedAIAssistantToken(t, f.q, f.tenantA.ID, ai.ProviderAzure, "Azure", f.cipher, "https://acme.openai.azure.com/openai")
	for _, d := range [][2]string{{"a-small", "gpt-5-mini"}, {"b-pro", "gpt-5.5-pro"}, {"c-old", "gpt-4.1"}, {"z-main", "gpt-5.5"}} {
		if err := f.q.InsertAIDeployment(context.Background(), db.InsertAIDeploymentParams{ConnectionID: tok.ConnectionID, Name: d[0], BaseModel: d[1]}); err != nil {
			t.Fatal(err)
		}
	}
	f.llm.reset(loadReportPlaybook)
	_, offer := f.sendForOffer(t, `{"message":"the export is broken","model":"azure:c-old"}`)
	want := []offeredModel{
		{ID: "azure:z-main", Label: "z-main (gpt-5.5) (recommended)", Reply: "Use z-main (gpt-5.5)"},
		{ID: "azure:a-small", Label: "a-small (gpt-5-mini)", Reply: "Use a-small (gpt-5-mini)"},
		{ID: "azure:c-old", Label: "Keep c-old (gpt-4.1)", Reply: "Keep c-old (gpt-4.1)", Keep: true},
	}
	if fmt.Sprint(offer) != fmt.Sprint(want) {
		t.Errorf("offer = %+v, want %+v", offer, want)
	}
}
