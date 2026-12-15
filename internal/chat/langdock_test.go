package chat

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"openloc/internal/ai"
)

// langdockChatStub records the path, auth and body of the one request it gets,
// and answers with an empty stream.
func langdockChatStub(t *testing.T) (*httptest.Server, *http.Request, map[string]any) {
	t.Helper()
	got := &http.Request{}
	body := map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = *r.Clone(context.Background())
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		w.Header().Set("Content-Type", "text/event-stream")
		if r.URL.Path == "/anthropic/eu/v1/messages" {
			_, _ = io.WriteString(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"model\":\"x\",\"stop_reason\":null,\"usage\":{\"input_tokens\":1,\"output_tokens\":0}}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
			return
		}
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv, got, body
}

var hi = Request{Messages: []Message{{Role: "user", Text: "hi"}}, MaxTokens: 100}

// A non-Claude Langdock model streams through the OpenAI route without the
// parameters Langdock refuses.
func TestLangdockChat_OpenAIRoute(t *testing.T) {
	srv, got, body := langdockChatStub(t)
	llm := defaultLLMFactory(ai.ProviderLangdock, "ld-key", srv.URL+"/openai/eu", "langdock:mistral-large-latest")
	if _, err := llm.Stream(context.Background(), hi, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if got.URL.Path != "/openai/eu/v1/chat/completions" || got.Header.Get("Authorization") != "Bearer ld-key" {
		t.Fatalf("request = %s with %q", got.URL.Path, got.Header.Get("Authorization"))
	}
	if body["model"] != "mistral-large-latest" {
		t.Errorf("wire model = %v, want the bare id", body["model"])
	}
	if body["max_completion_tokens"] != float64(100) {
		t.Errorf("max_completion_tokens = %v", body["max_completion_tokens"])
	}
	for _, k := range []string{"n", "max_tokens", "stream_options"} {
		if _, ok := body[k]; ok {
			t.Errorf("body carries %q, which Langdock does not support", k)
		}
	}
}

// A Claude model on Langdock streams through the Anthropic route with a bearer
// token and without the top-level cache field Langdock refuses.
func TestLangdockChat_AnthropicRoute(t *testing.T) {
	// The operator's own Anthropic key in the environment must not travel to
	// Langdock beside the tenant's.
	t.Setenv("ANTHROPIC_API_KEY", "operator-key")
	srv, got, body := langdockChatStub(t)
	llm := defaultLLMFactory(ai.ProviderLangdock, "ld-key", srv.URL+"/openai/eu", "langdock:claude-sonnet-4-6-default")
	if _, err := llm.Stream(context.Background(), hi, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if got.URL.Path != "/anthropic/eu/v1/messages" {
		t.Fatalf("path = %q, want the Anthropic route", got.URL.Path)
	}
	if got.Header.Get("Authorization") != "Bearer ld-key" || got.Header.Get("X-Api-Key") != "" {
		t.Errorf("auth = %q / x-api-key %q, want the bearer token only", got.Header.Get("Authorization"), got.Header.Get("X-Api-Key"))
	}
	if body["model"] != "claude-sonnet-4-6-default" {
		t.Errorf("wire model = %v", body["model"])
	}
	if _, ok := body["cache_control"]; ok {
		t.Error("top-level cache_control is refused by Langdock")
	}
}

func TestProviderForModel_Langdock(t *testing.T) {
	if providerForModel("langdock:mistral-large-latest") != ai.ProviderLangdock ||
		providerForModel("langdock:claude-sonnet-5-5") != ai.ProviderLangdock {
		t.Error("the langdock: prefix makes a chat model Langdock's")
	}
}

// An error on Langdock's Anthropic route names Langdock, so the user is sent to
// the Langdock key, not the Claude one.
func TestLangdockChat_AnthropicErrorsNameLangdock(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid api key"}}`)
	}))
	defer srv.Close()
	_, err := defaultLLMFactory(ai.ProviderLangdock, "ld-key", srv.URL+"/openai/eu", "langdock:claude-sonnet-4-6-default").
		Stream(context.Background(), hi, func(string) {})
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || pe.Provider != ai.ProviderLangdock || pe.Kind != ai.ProviderErrAuth {
		t.Fatalf("err = %v, want a Langdock auth ProviderError", err)
	}
}
