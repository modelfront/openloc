package chat_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"openloc/internal/ai"
	"openloc/internal/chat"
)

// A failed answer's message is stored with the conversation, so it is there
// after a reload. The model never reads it.
func TestIntegrationChatKeepsTheErrorOfAFailedTurn(t *testing.T) {
	f := newChatFixture(t, nil)
	f.llm.err = &ai.ProviderError{Provider: ai.ProviderClaude, Status: 429, Kind: ai.ProviderErrQuota}
	rec := f.do(t, "POST", "/api/chat", `{"message":"hello"}`, f.ownerA, f.tenantA.ID)
	var convID int64
	shown := ""
	for _, ev := range sseEvents(t, rec.Body.String()) {
		switch ev.Name {
		case "start":
			convID = int64(ev.Data["conversation_id"].(float64))
		case "error":
			shown, _ = ev.Data["error"].(string)
		}
	}
	if convID == 0 || shown == "" {
		t.Fatalf("no start or no error event: %s", rec.Body.String())
	}

	rec = f.do(t, "GET", fmt.Sprintf("/api/chat/conversations/%d/messages", convID), "", f.ownerA, f.tenantA.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("messages = %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
			Error   string `json:"error"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Data) != 2 || resp.Data[1].Role != "assistant" || resp.Data[1].Content != "" || resp.Data[1].Error != shown {
		t.Fatalf("stored messages = %+v, want the question and the error %q", resp.Data, shown)
	}

	f.llm.err = nil
	f.llm.reset([]*chat.Turn{{Text: "Hi.", StopReason: "end_turn"}})
	f.do(t, "POST", "/api/chat", fmt.Sprintf(`{"message":"again","conversation_id":%d}`, convID), f.ownerA, f.tenantA.ID)
	if len(f.llm.seen) != 1 {
		t.Fatalf("model calls = %d, want 1", len(f.llm.seen))
	}
	for _, m := range f.llm.seen[0].Messages {
		if m.Role != "user" {
			t.Errorf("the model read the failed answer: %+v", m)
		}
	}
}
