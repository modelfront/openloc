package chat

import (
	"context"
	"encoding/json"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// The tool_end event tells the browser whether the call changed data, so the
// panel can refetch what is on screen once the turn ends. A write is an MCP
// tool without the readOnlyHint annotation that ran and succeeded; a read,
// a failed write, a confirm preview and a chat-layer tool are not.
func TestRunToolEndMarksWrites(t *testing.T) {
	preview := &sdk.CallToolResult{
		Content: []sdk.Content{&sdk.TextContent{Text: "preview"}},
		StructuredContent: map[string]any{
			"status":        "needs_confirmation",
			"confirm_token": "1.abc",
			"expires_at":    "2026-12-10T00:00:00Z",
			"preview":       map[string]any{"summary": "Delete palette", "effects": []string{"gone"}},
		},
	}
	failed := &sdk.CallToolResult{
		Content: []sdk.Content{&sdk.TextContent{Text: "segment is locked"}},
		IsError: true,
	}
	session := &fakeSession{
		tools: []*sdk.Tool{
			{Name: "openloc_list_comments", Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}, InputSchema: map[string]any{"type": "object"}},
			{Name: "openloc_resolve_comment", Annotations: &sdk.ToolAnnotations{}, InputSchema: map[string]any{"type": "object"}},
			{Name: "openloc_unannotated_write", InputSchema: map[string]any{"type": "object"}},
			{Name: "openloc_save_draft", Annotations: &sdk.ToolAnnotations{}, InputSchema: map[string]any{"type": "object"}},
			{Name: "openloc_delete_custom_palette", Annotations: &sdk.ToolAnnotations{DestructiveHint: ptr(true)}, InputSchema: map[string]any{"type": "object"}},
		},
		results: map[string]*sdk.CallToolResult{
			"openloc_list_comments":         textResult(`{"comments":[]}`),
			"openloc_resolve_comment":       textResult(`{"ok":true}`),
			"openloc_unannotated_write":     textResult(`{"ok":true}`),
			"openloc_save_draft":            failed,
			"openloc_delete_custom_palette": preview,
		},
	}
	call := func(id, name string) ToolCall {
		return ToolCall{ID: id, Name: name, Args: json.RawMessage(`{}`)}
	}
	llm := &fakeLLM{turns: []*Turn{
		{StopReason: StopToolUse, ToolCalls: []ToolCall{
			call("1", "openloc_list_comments"),
			call("2", "openloc_resolve_comment"),
			call("3", "openloc_unannotated_write"),
			call("4", "openloc_save_draft"),
			call("5", "openloc_delete_custom_palette"),
			{ID: "6", Name: navigateToolName, Args: json.RawMessage(`{"page":"projects"}`)},
		}},
		{Text: "Done.", StopReason: "end_turn"},
	}}
	ends := map[string]Event{}
	if _, err := Run(context.Background(), llm, session, SystemPrompt{Stable: "sys"}, nil, RunOptions{AllowWrites: true}, func(e Event) {
		if e.Type == "tool_end" {
			ends[e.Tool] = e
		}
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	want := map[string]bool{
		"openloc_list_comments":         false,
		"openloc_resolve_comment":       true,
		"openloc_unannotated_write":     true,
		"openloc_save_draft":            false,
		"openloc_delete_custom_palette": false,
		navigateToolName:                false,
	}
	for tool, w := range want {
		e, ok := ends[tool]
		if !ok {
			t.Fatalf("no tool_end for %s: %+v", tool, ends)
		}
		if e.Write != w {
			t.Errorf("tool_end %s: write = %v, want %v", tool, e.Write, w)
		}
	}

	// On the wire a read carries no write field at all.
	raw, err := json.Marshal(ends["openloc_list_comments"])
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if _, has := m["write"]; has {
		t.Errorf("read tool_end carries write: %s", raw)
	}
	raw, err = json.Marshal(ends["openloc_resolve_comment"])
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if m["write"] != true {
		t.Errorf("write tool_end on the wire = %s", raw)
	}
}

func ptr[T any](v T) *T { return &v }
