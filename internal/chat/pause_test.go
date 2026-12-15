package chat

import (
	"context"
	"encoding/json"
	"testing"
)

func offers(req Request, name string) bool { return offered(req.Tools, name) }

// A turn sent from a support page offers the screenshot ask, and its button
// reaches the browser; the recording ask is left out there.
func TestRunOffersScreenshotAskOnSupportPage(t *testing.T) {
	llm := &fakeLLM{turns: []*Turn{
		{StopReason: StopToolUse, ToolCalls: []ToolCall{{
			ID: "shot", Name: screenshotToolName, Args: json.RawMessage(`{"reason":"to show the issue list"}`),
		}}},
	}}
	var asked bool
	opts := RunOptions{IssueReports: true, PagePath: "/platform/issues/378"}
	if _, err := Run(context.Background(), llm, newFakeSession(), SystemPrompt{Stable: "sys"}, nil, opts, func(e Event) {
		asked = asked || (e.Type == "client_action" && e.Action == "ask_screenshot")
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !offers(llm.requests[0], screenshotToolName) {
		t.Fatal("screenshot ask not offered on a support page")
	}
	if offers(llm.requests[0], repeatToolName) {
		t.Fatal("recording ask offered on a support page")
	}
	if !asked {
		t.Fatal("no ask_screenshot action reached the browser")
	}
}

// Once the assistant takes the user from a support page to an app page, the
// next step offers the recording ask too.
func TestRunOffersRecordingAskAfterLeavingSupportPage(t *testing.T) {
	llm := &fakeLLM{turns: []*Turn{
		{StopReason: StopToolUse, ToolCalls: []ToolCall{{
			ID: "nav", Name: navigateToolName, Args: json.RawMessage(`{"page":"projects"}`),
		}}},
		{StopReason: StopToolUse, ToolCalls: []ToolCall{{
			ID: "rec", Name: repeatToolName, Args: json.RawMessage(`{"reason":"to see the steps"}`),
		}}},
	}}
	var asked bool
	opts := RunOptions{IssueReports: true, PagePath: "/platform/issues/378"}
	if _, err := Run(context.Background(), llm, newFakeSession(), SystemPrompt{Stable: "sys"}, nil, opts, func(e Event) {
		asked = asked || (e.Type == "client_action" && e.Action == "ask_repeat")
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(llm.requests) < 2 || !offers(llm.requests[1], repeatToolName) {
		t.Fatal("recording ask not offered after navigating to the Projects page")
	}
	if !asked {
		t.Fatal("no ask_repeat action reached the browser")
	}
}

// The docs open in a new tab, so the user stays on the support page: a
// navigation there leaves the recording ask off.
func TestRunKeepsRecordingAskOffAfterOpeningDocsFromSupportPage(t *testing.T) {
	for page, path := range map[string]string{"docs": "/docs", "api_docs": "/api-docs"} {
		llm := &fakeLLM{turns: []*Turn{
			{StopReason: StopToolUse, ToolCalls: []ToolCall{{
				ID: "nav", Name: navigateToolName, Args: json.RawMessage(`{"page":"` + page + `"}`),
			}}},
			{Text: "done", StopReason: "end_turn"},
		}}
		var navigated bool
		opts := RunOptions{IssueReports: true, PagePath: "/platform/issues"}
		if _, err := Run(context.Background(), llm, newFakeSession(), SystemPrompt{Stable: "sys"}, nil, opts, func(e Event) {
			navigated = navigated || (e.Action == "navigate" && e.Path == path)
		}); err != nil {
			t.Fatalf("Run: %v", err)
		}
		if !navigated || len(llm.requests) < 2 {
			t.Fatalf("%s: no navigation to %s before the second step", page, path)
		}
		if offers(llm.requests[1], repeatToolName) {
			t.Fatalf("%s: recording ask offered while the user is still on the support page", page)
		}
	}
}
