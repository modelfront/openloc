package chat

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"openloc/internal/ai"
)

// A Claude account with no credit left is told so in the assistant, as in
// AI translation and review, not told the provider "returned an error".
func TestAnthropicNoCreditIsQuota(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"Your credit balance is too low to access the Anthropic API. Please go to Plans & Billing to upgrade or purchase credits."}}`))
	}))
	defer srv.Close()

	claude := NewAnthropic("sk-ant-test", srv.URL, "claude-test")
	_, err := claude.Stream(context.Background(), Request{Messages: []Message{{Role: "user", Text: "hi"}}}, func(string) {})
	var pe *ai.ProviderError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v, want a provider error", err)
	}
	if pe.Kind != ai.ProviderErrQuota {
		t.Errorf("kind = %q, want %q", pe.Kind, ai.ProviderErrQuota)
	}
}
