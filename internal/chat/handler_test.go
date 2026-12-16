package chat

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"openloc/internal/ai"
)

func TestUserFacingLLMErrorUsesCompleteSentences(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"authentication", &ai.ProviderError{Provider: ai.ProviderClaude, Kind: ai.ProviderErrAuth}, "Your Claude assistant key was rejected — remove it and add a new one under Integrations → Claude · Assistant."},
		{"quota", &ai.ProviderError{Provider: ai.ProviderClaude, Kind: ai.ProviderErrQuota}, "Your Claude account has no credit or quota left for this model. Check the plan and billing there, or pick another model."},
		{"key limit", &ai.ProviderError{Provider: ai.ProviderClaude, Kind: ai.ProviderErrKeyLimit}, "Your Claude assistant key reached its monthly token limit. It works again on the 1st (UTC), or when an owner or admin raises the limit under Integrations → Claude · Assistant."},
		{"model limit", &ai.ProviderError{Provider: ai.ProviderClaude, Kind: ai.ProviderErrKeyLimit, Model: "claude-opus-5-5"}, "Your Claude assistant key reached its monthly token limit for claude-opus-5-5. Pick another model, or wait for the 1st (UTC), or ask an owner or admin to raise the limit under Integrations → Claude · Assistant."},
		{"rate limit", &ai.ProviderError{Provider: ai.ProviderClaude, Kind: ai.ProviderErrRateLimit}, "Claude is limiting requests for your key. Wait a minute and try again. If it stays, check the plan and billing there, or pick another model."},
		{"unreachable", &ai.ProviderError{Provider: ai.ProviderClaude, Kind: ai.ProviderErrUnreachable}, "Could not reach Claude — check your network and try again."},
		// The message must name the vendor that actually failed, so a GPT-4o
		// user is not told to reconnect a Claude key.
		{"openai auth", &ai.ProviderError{Provider: ai.ProviderOpenAI, Kind: ai.ProviderErrAuth}, "Your OpenAI assistant key was rejected — remove it and add a new one under Integrations → OpenAI · Assistant."},
		{"openai rate limit", &ai.ProviderError{Provider: ai.ProviderOpenAI, Kind: ai.ProviderErrRateLimit}, "OpenAI is limiting requests for your key. Wait a minute and try again. If it stays, check the plan and billing there, or pick another model."},
		{"vendor down", &ai.ProviderError{Provider: ai.ProviderGemini, Kind: ai.ProviderErrProvider, Status: 503}, "Google Gemini is having a problem right now. Try again in a few minutes."},
		{"vendor refuses", &ai.ProviderError{Provider: ai.ProviderGemini, Kind: ai.ProviderErrProvider, Status: 400}, "Google Gemini did not accept the request (error 400). Try again, or pick another model."},
		{"provider fallback", &ai.ProviderError{}, "AI returned an error. Try again, or pick another model."},
		{"timeout", context.DeadlineExceeded, "This question took too long to answer — try a narrower one."},
		// The shutdown drain cancels the turn context while the client is still
		// connected — the one cancellation a user can see.
		// Wrapped, because Run's error path wraps the context error.
		{"cancelled by drain", fmt.Errorf("llm call: %w", context.Canceled), "This answer was interrupted — please try again."},
		{"unknown", errors.New("boom"), "Something went wrong answering this — try again."},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := userFacingLLMError(tt.err); got != tt.want {
				t.Fatalf("userFacingLLMError() = %q, want %q", got, tt.want)
			}
		})
	}
}
