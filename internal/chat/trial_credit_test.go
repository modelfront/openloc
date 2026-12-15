package chat

import (
	"context"
	"testing"

	"openloc/internal/ai"
	"openloc/internal/errtrack/errtracktest"
)

// A failure of the credit's model tells the team; a turn the user or a
// deploy cut does not, although its vendor error does not wrap the cut.
func TestReportCreditFailureSkipsACutTurn(t *testing.T) {
	rec := errtracktest.Install(t)
	vendorErr := &ai.ProviderError{Provider: ai.ProviderClaude, Kind: ai.ProviderErrUnreachable, Detail: "context canceled"}

	cut, cancel := context.WithCancel(context.Background())
	cancel()
	reportCreditFailure(cut, vendorErr)
	if n := len(rec.Notices()); n != 0 {
		t.Fatalf("a cut turn sent %d notices", n)
	}
	reportCreditFailure(context.Background(), vendorErr)
	if n := len(rec.Notices()); n != 1 {
		t.Fatalf("a failed turn sent %d notices, want 1", n)
	}
}
