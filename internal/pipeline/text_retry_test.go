package pipeline

import (
	"context"
	"errors"
	"testing"

	"openloc/internal/ai"
)

// A provider error that passes (an outage, a rate limit) is tried again, up
// to textRetries more times; a rejected key, any other error, and a
// cancelled request stop at once.
func TestRetryPassing(t *testing.T) {
	outage := &ai.ProviderError{Provider: "openai", Status: 503, Kind: ai.ProviderErrProvider}
	limited := &ai.ProviderError{Provider: "openai", Status: 429, Kind: ai.ProviderErrRateLimit}
	badKey := &ai.ProviderError{Provider: "openai", Status: 401, Kind: ai.ProviderErrAuth}
	for _, tc := range []struct {
		name      string
		failures  int
		err       error
		ctx       func() context.Context
		wantCalls int
		wantErr   bool
	}{
		{"recovers after one outage", 1, outage, context.Background, 2, false},
		{"gives up after the retries", 10, outage, context.Background, textRetries + 1, true},
		{"recovers after a rate limit", 1, limited, context.Background, 2, false},
		{"a rejected key is not retried", 10, badKey, context.Background, 1, true},
		{"another error is not retried", 10, errors.New("parse reply"), context.Background, 1, true},
		{"a cancelled request is not retried", 10, outage, func() context.Context {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			return ctx
		}, 1, true},
	} {
		calls := 0
		got, err := retryPassing(tc.ctx(), 0, func() (string, error) {
			calls++
			if calls <= tc.failures {
				return "", tc.err
			}
			return "ok", nil
		})
		if calls != tc.wantCalls || (err != nil) != tc.wantErr {
			t.Errorf("%s: %d calls, err %v; want %d calls, err %v", tc.name, calls, err, tc.wantCalls, tc.wantErr)
		}
		if err != nil && !errors.Is(err, tc.err) {
			t.Errorf("%s: err %v, want the call's own error", tc.name, err)
		}
		if err == nil && got != "ok" {
			t.Errorf("%s: got %q", tc.name, got)
		}
	}
}
