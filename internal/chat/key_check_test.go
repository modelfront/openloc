package chat

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"openloc/internal/ai"
)

func TestFirstAnswer(t *testing.T) {
	failure := func(kind string, status int) error { return &ai.ProviderError{Kind: kind, Status: status} }
	quota := failure(ai.ProviderErrQuota, 429)
	slow := errors.New("slow") // the model answers only after its time is up
	for _, tc := range []struct {
		name     string
		answers  []error // per model; nil = it answers
		asked    int
		wantKind string // "" = the key passes
		timedOut bool
	}{
		{"the error is the first model's", []error{quota, failure(ai.ProviderErrRateLimit, 429)}, 2, ai.ProviderErrQuota, false},
		{"a 403 is about one model", []error{failure(ai.ProviderErrAuth, 403), nil}, 2, "", false},
		{"a 401 is about the key", []error{failure(ai.ProviderErrAuth, 401), nil}, 1, ai.ProviderErrAuth, false},
		{"unreachable is about the vendor", []error{failure(ai.ProviderErrUnreachable, 0), nil}, 1, ai.ProviderErrUnreachable, false},
		{"a slow model leaves time for the next", []error{slow, nil}, 2, "", false},
		{"every model is slow", []error{slow, slow}, 2, ai.ProviderErrUnreachable, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var models []string
			for i := range tc.answers {
				models = append(models, fmt.Sprint(i))
			}
			var asked []string
			err := firstAnswer(t.Context(), models, 20*time.Millisecond, func(ctx context.Context, model string) error {
				answer := tc.answers[len(asked)]
				asked = append(asked, model)
				if answer == slow {
					<-ctx.Done()
					// What the adapters make of a request cut by its deadline.
					return classifyOpenAIErr(0, ctx.Err().Error())
				}
				return answer
			})
			if !slices.Equal(asked, models[:tc.asked]) {
				t.Errorf("asked %v, want %v", asked, models[:tc.asked])
			}
			if tc.wantKind == "" {
				if err != nil {
					t.Errorf("err = %v, want the key to pass", err)
				}
				return
			}
			var pe *ai.ProviderError
			if !errors.As(err, &pe) || pe.Kind != tc.wantKind || pe.TimedOut != tc.timedOut {
				t.Errorf("err = %#v, want kind %s, timed out %v", err, tc.wantKind, tc.timedOut)
			}
		})
	}
}

// An error inside a 200 stream comes from a vendor that was reached.
func TestErrorInsideTheStreamIsNotUnreachable(t *testing.T) {
	ask := Request{Messages: []Message{{Role: "user", Text: "x"}}}
	for _, tc := range []struct {
		name, frame, want string
		responses         bool
	}{
		{"chat, quota", `{"error":{"code":"insufficient_quota","message":"You exceeded your current quota"}}`, ai.ProviderErrQuota, false},
		{"chat, numeric code", `{"error":{"code":429,"message":"Too many requests"}}`, ai.ProviderErrRateLimit, false},
		{"chat, other", `{"error":{"code":"server_error","message":"The model failed"}}`, ai.ProviderErrProvider, false},
		{"responses, failed", `{"type":"response.failed","response":{"error":{"code":"server_error","message":"The model failed"}}}`, ai.ProviderErrProvider, true},
		{"responses, rate limit", `{"type":"response.failed","response":{"error":{"code":"rate_limit_exceeded","message":"Slow down"}}}`, ai.ProviderErrRateLimit, true},
		{"responses, error event", `{"type":"error","code":"insufficient_quota","message":"You exceeded your current quota"}`, ai.ProviderErrQuota, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, _, _ := responsesServer(t, http.StatusOK, []string{tc.frame})
			llm := responsesLLM(srv.URL, "gpt-6-sol")
			llm.responses = tc.responses
			_, err := llm.Stream(t.Context(), ask, nil)
			var pe *ai.ProviderError
			if !errors.As(err, &pe) || pe.Kind != tc.want {
				t.Errorf("err = %v, want kind %s", err, tc.want)
			}
		})
	}
	t.Run("gemini on langdock", func(t *testing.T) {
		srv, _, _ := geminiNativeServer(t, http.StatusOK, []string{`{"error":{"code":503,"message":"overloaded"}}`})
		_, err := defaultLLMFactory(ai.ProviderLangdock, "ld-x", srv.URL+"/openai/eu", langdockModelPrefix+"gemini-4-argon").Stream(t.Context(), ask, nil)
		var pe *ai.ProviderError
		if !errors.As(err, &pe) || pe.Kind != ai.ProviderErrProvider {
			t.Errorf("err = %v, want kind %s", err, ai.ProviderErrProvider)
		}
	})
	t.Run("claude", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"Overloaded\"}}\n\n")
		}))
		defer srv.Close()
		_, err := NewAnthropic("sk-x", srv.URL, "claude-sonnet-5").Stream(t.Context(), ask, func(string) {})
		var pe *ai.ProviderError
		if !errors.As(err, &pe) || pe.Kind != ai.ProviderErrProvider || pe.Status != 0 {
			t.Errorf("err = %#v, want a provider error with no status", err)
		}
	})
}

// With NoRetry a rate-limited Claude call fails at once, with the rate limit.
func TestAnthropicNoRetry(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprint(w, `{"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`)
	}))
	defer srv.Close()
	_, err := NewAnthropic("sk-x", srv.URL, "claude-sonnet-5").Stream(t.Context(),
		Request{Messages: []Message{{Role: "user", Text: "x"}}, NoRetry: true}, func(string) {})
	var pe *ai.ProviderError
	if calls != 1 || !errors.As(err, &pe) || pe.Kind != ai.ProviderErrRateLimit {
		t.Errorf("%d calls, err = %v; want one call and a rate limit", calls, err)
	}
}
