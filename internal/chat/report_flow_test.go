package chat

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
)

var testOffer = []ModelOption{
	{ID: "claude-opus-5-5", Label: "Opus 5.5 (recommended)", Reply: "Use Opus 5.5"},
	{ID: "claude-sonnet-5-5", Label: "Keep Sonnet 5.5", Reply: "Keep Sonnet 5.5", Keep: true},
}

// runReportPlaybook loads the report playbook twice in one turn and returns
// the events, the result and what the model saw after the first load.
func runReportPlaybook(t *testing.T, offer []ModelOption) ([]Event, *Result, string) {
	t.Helper()
	load := func(id string) ToolCall {
		return ToolCall{ID: id, Name: getPlaybookToolName, Args: json.RawMessage(`{"name":"report-an-issue"}`)}
	}
	llm := &fakeLLM{turns: []*Turn{
		{StopReason: StopToolUse, ToolCalls: []ToolCall{load("p1")}},
		{StopReason: StopToolUse, ToolCalls: []ToolCall{load("p2")}},
		{Text: "A smarter model is better for filing a ticket.", StopReason: "end_turn"},
	}}
	var events []Event
	opts := RunOptions{IssueReports: true, ModelOffer: offer}
	res, err := Run(context.Background(), llm, newFakeSession(), SystemPrompt{Stable: "sys"}, nil, opts, func(e Event) {
		events = append(events, e)
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	second := llm.requests[1].Messages
	return events, res, second[len(second)-1].ToolResults[0].Content
}

func modelOfferEvents(events []Event) []Event {
	var out []Event
	for _, e := range events {
		if e.Type == "client_action" && e.Action == "suggest_models" {
			out = append(out, e)
		}
	}
	return out
}

// Loading the report playbook shows the offer once, and tells the model to
// say one sentence and stop.
func TestRunOffersModelsOnReportPlaybook(t *testing.T) {
	events, res, toModel := runReportPlaybook(t, testOffer)
	offers := modelOfferEvents(events)
	if len(offers) != 1 {
		t.Fatalf("suggest_models events = %d, want 1: %+v", len(offers), offers)
	}
	if got := offers[0].Models; len(got) != 2 || got[0].ID != "claude-opus-5-5" || !got[1].Keep {
		t.Errorf("offered models = %+v", got)
	}
	if !strings.HasSuffix(toModel, modelOfferNote) {
		t.Errorf("the model was not told to stop after the offer: %q", toModel)
	}
	for _, c := range res.ToolCalls {
		if c.Name != getPlaybookToolName || c.Playbook != reportPlaybookName || !c.OK {
			t.Errorf("tool call summary = %+v, want the loaded playbook named", c)
		}
	}
}

func TestRunWithoutModelOfferShowsNone(t *testing.T) {
	events, _, toModel := runReportPlaybook(t, nil)
	if offers := modelOfferEvents(events); len(offers) != 0 {
		t.Errorf("suggest_models events = %+v, want none", offers)
	}
	if strings.Contains(toModel, modelOfferNote) {
		t.Errorf("the model was told about an offer nobody saw: %q", toModel)
	}
}

func TestReportFlowActive(t *testing.T) {
	row := func(calls ...ToolCallSummary) db.ChatMessage {
		raw, err := json.Marshal(calls)
		if err != nil {
			t.Fatal(err)
		}
		return db.ChatMessage{Role: "assistant", ToolCalls: raw}
	}
	loaded := ToolCallSummary{Name: getPlaybookToolName, OK: true, Playbook: reportPlaybookName}
	drafted := ToolCallSummary{Name: reportIssueToolName, OK: true, Preview: true}
	sent := ToolCallSummary{Name: reportIssueToolName, OK: true}
	failure := "Claude is having a problem right now."
	failed := slices.Repeat([]db.ChatMessage{{Role: "assistant", Error: &failure}}, maxHistoryMessages)
	for _, tc := range []struct {
		name string
		rows []db.ChatMessage
		want bool
	}{
		{"no playbook", []db.ChatMessage{{Role: "user", Content: "hi"}}, false},
		{"playbook loaded", []db.ChatMessage{row(loaded)}, true},
		{"another playbook", []db.ChatMessage{row(ToolCallSummary{Name: getPlaybookToolName, OK: true, Playbook: "demo"})}, false},
		{"a failed load", []db.ChatMessage{row(ToolCallSummary{Name: getPlaybookToolName, Playbook: reportPlaybookName})}, false},
		{"a drafted report is not sent", []db.ChatMessage{row(loaded), row(drafted)}, true},
		{"a sent report ends it", []db.ChatMessage{row(loaded, drafted), row(sent)}, false},
		{"a failed send does not", []db.ChatMessage{row(loaded), row(ToolCallSummary{Name: reportIssueToolName})}, true},
		{"a new report after a sent one", []db.ChatMessage{row(loaded), row(sent), row(loaded)}, true},
		{"an issue update ends it", []db.ChatMessage{row(loaded), row(ToolCallSummary{Name: "openloc_update_issue", OK: true})}, false},
		{"a reply ends it", []db.ChatMessage{row(loaded), row(ToolCallSummary{Name: "openloc_reply_to_issue", OK: true})}, false},
		{"answers end it", []db.ChatMessage{row(loaded), row(ToolCallSummary{Name: "openloc_answer_issue_questions", OK: true})}, false},
		{"a reply preview does not", []db.ChatMessage{row(loaded), row(ToolCallSummary{Name: "openloc_reply_to_issue", OK: true, Preview: true})}, true},
		{"the load left the history", append([]db.ChatMessage{row(loaded)}, make([]db.ChatMessage, maxHistoryMessages)...), false},
		{"the load is the oldest row replayed", append([]db.ChatMessage{row(loaded)}, make([]db.ChatMessage, maxHistoryMessages-1)...), true},
		{"failed turns take no place in the history", append([]db.ChatMessage{row(loaded)}, failed...), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := reportFlowActive(tc.rows); got != tc.want {
				t.Errorf("reportFlowActive = %v, want %v", got, tc.want)
			}
		})
	}
}
