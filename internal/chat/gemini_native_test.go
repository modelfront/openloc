package chat

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openloc/internal/ai"
)

// geminiNativeServer serves streamGenerateContent SSE frames and records the
// last request.
func geminiNativeServer(t *testing.T, status int, frames []string) (*httptest.Server, *http.Request, *map[string]any) {
	t.Helper()
	got := &http.Request{}
	body := map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = *r.Clone(context.Background())
		body = map[string]any{}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(frames[0]))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, f := range frames {
			_, _ = w.Write([]byte("data: " + f + "\r\n\r\n"))
		}
	}))
	t.Cleanup(srv.Close)
	return srv, got, &body
}

// A Gemini model on Langdock chats through Langdock's Google route with
// Google's own API: Langdock serves no OpenAI-compatible surface for Gemini.
// Text streams as it arrives; a function call comes back as a tool call that
// keeps its thought signature, which Gemini needs again on the next request.
func TestLangdockChat_GeminiStreamsOnGoogleRoute(t *testing.T) {
	srv, got, body := geminiNativeServer(t, http.StatusOK, []string{
		`{"candidates":[{"content":{"role":"model","parts":[{"text":"Let me "}]}}]}`,
		`{"candidates":[{"content":{"role":"model","parts":[{"text":"check."}]}}]}`,
		`{"candidates":[{"content":{"role":"model","parts":[{"functionCall":{"name":"openloc_list_jobs","args":{"project_id":4}},"thoughtSignature":"sig-1"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":120,"candidatesTokenCount":20,"thoughtsTokenCount":10}}`,
	})
	llm := defaultLLMFactory(ai.ProviderLangdock, "ld-x", srv.URL+"/openai/eu", langdockModelPrefix+"gemini-4-argon")
	var deltas []string
	turn, err := llm.Stream(context.Background(), Request{
		System:    "sys",
		Messages:  []Message{{Role: "user", Text: "jobs?"}},
		Tools:     []ToolDef{{Name: "openloc_list_jobs", Description: "d", InputSchema: json.RawMessage(`{"type":"object","properties":{"project_id":{"type":"integer"}}}`)}},
		MaxTokens: 500,
	}, func(d string) { deltas = append(deltas, d) })
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if got.URL.Path != "/google/eu/v1beta/models/gemini-4-argon:streamGenerateContent" || got.URL.Query().Get("alt") != "sse" {
		t.Errorf("request went to %s", got.URL)
	}
	if a := got.Header.Get("Authorization"); a != "Bearer ld-x" {
		t.Errorf("Authorization = %q", a)
	}
	if strings.Join(deltas, "") != "Let me check." || turn.Text != "Let me check." {
		t.Errorf("text: deltas %q, turn %q", deltas, turn.Text)
	}
	if turn.StopReason != StopToolUse || len(turn.ToolCalls) != 1 {
		t.Fatalf("want one tool call, got %+v", turn)
	}
	call := turn.ToolCalls[0]
	if call.Name != "openloc_list_jobs" || call.ID == "" || string(call.Args) != `{"project_id":4}` {
		t.Errorf("call = %+v", call)
	}
	if turn.InputTokens != 120 || turn.OutputTokens != 30 {
		t.Errorf("usage in %d out %d", turn.InputTokens, turn.OutputTokens)
	}
	b := *body
	if si := mustJSONString(t, b["systemInstruction"]); !strings.Contains(si, "sys") {
		t.Errorf("systemInstruction = %s", si)
	}
	if tools := mustJSONString(t, b["tools"]); !strings.Contains(tools, `"functionDeclarations"`) || !strings.Contains(tools, `"parametersJsonSchema"`) {
		t.Errorf("tools = %s", tools)
	}
	if cfg := mustJSONString(t, b["generationConfig"]); !strings.Contains(cfg, `"maxOutputTokens":500`) {
		t.Errorf("generationConfig = %s", cfg)
	}

	// The next request replays the call with its signature and answers it.
	_, err = llm.Stream(context.Background(), Request{
		Messages: []Message{
			{Role: "user", Text: "jobs?"},
			{Role: "assistant", Text: "Let me check.", ToolCalls: []ToolCall{call}},
			{Role: "user", ToolResults: []ToolResult{{ID: call.ID, Content: "3 jobs"}}},
		},
	}, nil)
	if err != nil {
		t.Fatalf("second Stream: %v", err)
	}
	contents := mustJSONString(t, (*body)["contents"])
	for _, want := range []string{`"role":"model"`, `"thoughtSignature":"sig-1"`, `"functionCall":{"args":{"project_id":4},"name":"openloc_list_jobs"}`, `"functionResponse":{"name":"openloc_list_jobs","response":{"content":"3 jobs"}}`} {
		if !strings.Contains(contents, want) {
			t.Errorf("history misses %s: %s", want, contents)
		}
	}
}

// A refused key on Langdock's Google route reads as a rejected Langdock key.
func TestLangdockChat_GeminiBadKeyIsAuth(t *testing.T) {
	srv, _, _ := geminiNativeServer(t, http.StatusUnauthorized, []string{`{"message":"Invalid API key"}`})
	_, err := defaultLLMFactory(ai.ProviderLangdock, "bad", srv.URL+"/openai/eu", langdockModelPrefix+"gemini-4-argon").
		Stream(context.Background(), Request{Messages: []Message{{Role: "user", Text: "hi"}}}, nil)
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || pe.Kind != ai.ProviderErrAuth || pe.Provider != ai.ProviderLangdock {
		t.Fatalf("want a Langdock auth error, got %v", err)
	}
}

// A stream that ends without a finish reason was cut off, not answered.
func TestLangdockChat_GeminiStreamWithoutFinishIsUnreachable(t *testing.T) {
	srv, _, _ := geminiNativeServer(t, http.StatusOK, []string{
		`{"candidates":[{"content":{"role":"model","parts":[{"text":"Half an ans"}]}}]}`,
	})
	_, err := defaultLLMFactory(ai.ProviderLangdock, "ld-x", srv.URL+"/openai/eu", langdockModelPrefix+"gemini-4-argon").
		Stream(context.Background(), Request{Messages: []Message{{Role: "user", Text: "hi"}}}, nil)
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || pe.Kind != ai.ProviderErrUnreachable {
		t.Fatalf("want an unreachable error, got %v", err)
	}
}

func mustJSONString(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
