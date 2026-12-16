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

// Gemini chat runs on its OpenAI-compatible surface, under the Gemini host:
// the request goes to /v1beta/openai/chat/completions with the key as a
// Bearer token, and streams back like OpenAI's.
func TestGeminiStream_UsesCompatibleEndpoint(t *testing.T) {
	var path, auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"Hallo\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()

	llm := defaultLLMFactory(ai.ProviderGemini, "gk-x", srv.URL, "gemini-2.5-flash")
	turn, err := llm.Stream(context.Background(), Request{Messages: []Message{{Role: "user", Text: "hi"}}}, nil)
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	if path != "/v1beta/openai/chat/completions" || auth != "Bearer gk-x" {
		t.Errorf("request went to %q with %q", path, auth)
	}
	if turn.Text != "Hallo" {
		t.Errorf("text = %q", turn.Text)
	}
}

// Gemini refuses a bad key with 400 and API_KEY_INVALID; the chat must still
// say the Gemini key was rejected.
func TestGeminiStream_BadKeyIsAuth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`[{"error":{"code":400,"message":"API key not valid.","status":"INVALID_ARGUMENT","details":[{"reason":"API_KEY_INVALID"}]}}]`))
	}))
	defer srv.Close()

	_, err := newGemini("bad", srv.URL, "gemini-2.5-flash").
		Stream(context.Background(), Request{Messages: []Message{{Role: "user", Text: "hi"}}}, nil)
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || pe.Kind != ai.ProviderErrAuth || pe.Provider != ai.ProviderGemini {
		t.Fatalf("want a Gemini auth error, got %v", err)
	}
}

func TestGeminiIsAChatProvider(t *testing.T) {
	if !adapterFor(ai.ProviderGemini) || !ai.HasAssistant(ai.ProviderGemini) {
		t.Error("Gemini must take assistant keys and have an adapter")
	}
	if providerForModel("gemini-2.5-pro") != ai.ProviderGemini {
		t.Error("a gemini model must route to the Gemini adapter")
	}
	if providerLabel(ai.ProviderGemini) != "Google Gemini" {
		t.Errorf("label = %q", providerLabel(ai.ProviderGemini))
	}
}

// Gemini 3 signs each tool call and refuses the next request when a past call
// comes back without its signature. The adapter carries it through the turn.
func TestGeminiStream_ToolCallKeepsItsSignature(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "text/event-stream")
		if calls == 1 {
			_, _ = w.Write([]byte(`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c1","extra_content":{"google":{"thought_signature":"sig-1"}},"function":{"name":"openloc_list_projects","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}` + "\n\ndata: [DONE]\n\n"))
			return
		}
		var body struct {
			Messages []struct {
				ToolCalls []struct {
					ExtraContent struct {
						Google struct {
							ThoughtSignature string `json:"thought_signature"`
						} `json:"google"`
					} `json:"extra_content"`
				} `json:"tool_calls"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode follow-up request: %v", err)
		}
		var signatures []string
		for _, m := range body.Messages {
			for _, tc := range m.ToolCalls {
				signatures = append(signatures, tc.ExtraContent.Google.ThoughtSignature)
			}
		}
		// Gemini 3 refuses a past call without its signature.
		if len(signatures) != 1 || signatures[0] != "sig-1" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":400,"message":"missing thought signature"}}`))
			return
		}
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"done\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()

	llm := newGemini("gk", srv.URL, "gemini-3-pro-preview")
	msgs := []Message{{Role: "user", Text: "list my projects"}}
	first, err := llm.Stream(context.Background(), Request{Messages: msgs}, nil)
	if err != nil || len(first.ToolCalls) != 1 {
		t.Fatalf("first turn: %v, calls %+v", err, first)
	}
	msgs = append(msgs,
		Message{Role: "assistant", ToolCalls: first.ToolCalls},
		Message{Role: "user", ToolResults: []ToolResult{{ID: "c1", Content: "[]"}}})
	second, err := llm.Stream(context.Background(), Request{Messages: msgs}, nil)
	if err != nil {
		t.Fatalf("the follow-up request must carry the signature back: %v", err)
	}
	if second.Text != "done" {
		t.Errorf("text = %q", second.Text)
	}
}

// An error frame inside a 200 stream carries a numeric code on Gemini's
// compatible endpoint. It must still end the turn with the provider's message,
// not be skipped as an unreadable frame.
func TestGeminiStream_MidStreamErrorWithNumericCode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(`data: {"error":{"code":500,"message":"boom","status":"INTERNAL"}}` + "\n\n"))
	}))
	defer srv.Close()

	_, err := newGemini("gk", srv.URL, "gemini-2.5-flash").
		Stream(context.Background(), Request{Messages: []Message{{Role: "user", Text: "hi"}}}, nil)
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || !strings.Contains(pe.Detail, "boom") {
		t.Fatalf("want a provider error carrying the message, got %v", err)
	}
}

// A 402 from Gemini's compatible endpoint is the account out of credit.
func TestGeminiStream_402IsQuota(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = w.Write([]byte(`[{"error":{"code":402,"message":"Your prepayment credits are depleted.","status":"RESOURCE_EXHAUSTED"}}]`))
	}))
	defer srv.Close()

	_, err := newGemini("gk", srv.URL, "gemini-2.5-flash").
		Stream(context.Background(), Request{Messages: []Message{{Role: "user", Text: "hi"}}}, nil)
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || pe.Kind != ai.ProviderErrQuota {
		t.Fatalf("want a quota error, got %v", err)
	}
}

// Gemini answers 429 both for too many requests and for a plan with no quota
// for the model; only the second stays until the plan changes.
func TestGeminiStream_429QuotaOrRateLimit(t *testing.T) {
	const quota = `[{"error":{"code":429,"message":"You exceeded your current quota, please check your plan and billing details.\\n* Quota exceeded for metric: generativelanguage.googleapis.com/generate_content_free_tier_requests, limit: %s, model: gemini-3-pro","status":"RESOURCE_EXHAUSTED"}}]`
	for limit, want := range map[string]string{"0": ai.ProviderErrQuota, "5": ai.ProviderErrRateLimit, "0.5": ai.ProviderErrRateLimit} {
		t.Run("limit "+limit, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(strings.Replace(quota, "%s", limit, 1)))
			}))
			defer srv.Close()

			_, err := newGemini("gk", srv.URL, "gemini-3-pro").
				Stream(context.Background(), Request{Messages: []Message{{Role: "user", Text: "hi"}}}, nil)
			var pe *ai.ProviderError
			if !errors.As(err, &pe) || pe.Kind != want {
				t.Fatalf("want %s, got %v", want, err)
			}
		})
	}
}
