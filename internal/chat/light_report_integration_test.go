package chat_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openloc/internal/auth"
	"openloc/internal/chat"
	"openloc/internal/tracker"
)

// lightRule is a line of the rules for a question or feedback.
const lightRule = "at most 80 words of your own"

const feedbackDraft = `{"kind":"feedback","areas":["editor"],"title":"The editor is slow on long files","description":"The editor takes ten seconds to open job 34. I would like it faster."}`

var draftFeedback = []*chat.Turn{
	{StopReason: chat.StopToolUse, ToolCalls: []chat.ToolCall{{ID: "r1", Name: "openloc_report_issue", Args: json.RawMessage(feedbackDraft)}}},
	{Text: "Have a look at the card.", StopReason: "end_turn"},
}

// An offer's reply and the "Give feedback" button's words never bring the
// model offer, also when the model loads the report playbook against its rules.
func TestIntegrationChatLightReportNeverOffersAModel(t *testing.T) {
	f := reportFlowFixture(t)
	for _, message := range []string{
		"Ask the support team",
		"Send feedback",
		"My feedback for the support team: the editor is slow on long files",
	} {
		f.llm.reset(loadReportPlaybook)
		if _, offer := f.sendForOffer(t, fmt.Sprintf(`{"message":%q}`, message)); offer != nil {
			t.Errorf("%q showed the model offer: %+v", message, offer)
		}
	}
}

// Feedback is drafted without the playbook: the card carries the whole text
// and no priority. While the browser says the card waits, its rules stay in
// the prompt and no model is offered, whatever the model loads. Once it is
// sent, a report of a problem offers the models again.
func TestIntegrationChatLightDraftKeepsItsRulesUntilSent(t *testing.T) {
	f := reportFlowFixture(t)
	f.llm.reset(draftFeedback)
	first, offer := f.sendForOffer(t, `{"message":"the editor is slow on long files, tell the team"}`)
	convID := first.conversationID
	if offer != nil {
		t.Errorf("the draft showed the model offer: %+v", offer)
	}
	if first.confirm == nil {
		t.Fatal("the feedback was not drafted")
	}
	args, _ := first.confirm["args"].(map[string]any)
	if args["kind"] != "feedback" || args["description"] != "The editor takes ten seconds to open job 34. I would like it faster." {
		t.Errorf("card args = %v, want the feedback and its whole text", args)
	}
	if summary, _ := first.confirm["summary"].(string); !strings.Contains(summary, "The editor is slow on long files") || !strings.Contains(summary, "Feedback") {
		t.Errorf("card summary = %q, want the title and the kind", first.confirm["summary"])
	}
	if len(f.fake.Issues()) != 0 {
		t.Fatal("the draft was sent without the user")
	}
	if strings.Contains(f.llm.seen[0].System, playbookLine) || !strings.Contains(f.llm.seen[0].System, lightRule) {
		t.Error("the first turn's prompt does not carry the rules for feedback alone")
	}

	// The user asks for a change; the model loads the playbook against its rules.
	f.llm.reset(loadReportPlaybook)
	if _, offer = f.sendForOffer(t, fmt.Sprintf(`{"conversation_id":%d,"message":"make it shorter","plain_draft_waiting":true}`, convID)); offer != nil {
		t.Errorf("a waiting draft showed the model offer: %+v", offer)
	}
	if !strings.Contains(f.llm.seen[0].System, lightRule) {
		t.Error("the rules for feedback left the prompt while the draft waits")
	}

	issue, err := f.svc.Create(context.Background(), tracker.Member{TenantID: f.tenantA.ID, UserID: f.ownerA.ID, Role: "owner"},
		tracker.NewIssue{Kind: "feedback", Title: "The editor is slow on long files", Description: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if rec := f.do(t, "POST", "/api/chat/issue-reported", fmt.Sprintf(`{"conversation_id":%d,"issue_id":%d}`, convID, issue.ID), f.ownerA, f.tenantA.ID); rec.Code != http.StatusOK {
		t.Fatalf("issue-reported: %d %s", rec.Code, rec.Body.String())
	}
	f.llm.reset(loadReportPlaybook)
	if _, offer = f.sendForOffer(t, fmt.Sprintf(`{"conversation_id":%d,"message":"the export is broken, report it"}`, convID)); offer == nil {
		t.Error("a report after the sent feedback did not offer the models")
	}
	if strings.Contains(f.llm.seen[0].System, playbookLine) {
		t.Error("the sent feedback left the report playbook in the prompt")
	}
}

// A cancelled card no longer waits, so the browser stops saying so: a report
// of a problem in the same conversation offers the models.
func TestIntegrationChatLightDraftCancelledOffersTheModels(t *testing.T) {
	f := reportFlowFixture(t)
	f.llm.reset(draftFeedback)
	first, _ := f.sendForOffer(t, `{"message":"the editor is slow on long files, tell the team"}`)
	if first.confirm == nil {
		t.Fatal("the feedback was not drafted")
	}
	f.llm.reset(loadReportPlaybook)
	if _, offer := f.sendForOffer(t, fmt.Sprintf(`{"conversation_id":%d,"message":"the export is broken, report it"}`, first.conversationID)); offer == nil {
		t.Error("a report after a cancelled draft did not offer the models")
	}
}

// A platform operator viewing an organization sends no reports: the assistant
// is not told it may report, offers no question or feedback, and lists no
// report playbook.
func TestIntegrationChatNoIssueReportsInAnOperatorSession(t *testing.T) {
	f := newChatFixture(t, []*chat.Turn{{Text: "ok", StopReason: "end_turn"}})
	send := func(impersonated bool) string {
		t.Helper()
		f.llm.reset([]*chat.Turn{{Text: "ok", StopReason: "end_turn"}})
		req := ownerRequest("POST", "/api/chat", `{"message":"hi"}`, f.ownerA, f.tenantA.ID)
		claims, _ := auth.ClaimsFromContext(req.Context())
		claims.Impersonated = impersonated
		rec := httptest.NewRecorder()
		f.router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("send: %d %s", rec.Code, rec.Body.String())
		}
		return f.llm.seen[0].FullSystem()
	}
	if own := send(false); !strings.Contains(own, lightRule) || !strings.Contains(own, "report-an-issue") {
		t.Fatal("a member's prompt lacks the report rules")
	}
	operator := send(true)
	for _, never := range []string{lightRule, "Send feedback", "openloc_report_issue", "report-an-issue"} {
		if strings.Contains(operator, never) {
			t.Errorf("an operator session's prompt says %q", never)
		}
	}
}
