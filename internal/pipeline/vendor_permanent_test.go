package pipeline

import (
	"context"
	"strings"
	"testing"

	"openloc/internal/ai"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// providerFailures are the vendor failures a queued run can meet, with whether
// a retry can get past each one. A rejected key and an empty account stay
// until the user changes them; the others pass on their own.
var providerFailures = []struct {
	name      string
	err       *ai.ProviderError
	permanent bool
	reason    string
}{
	{"rejected key", &ai.ProviderError{Provider: ai.ProviderOpenAI, Status: 401, Kind: ai.ProviderErrAuth}, true, "rejected the API key"},
	{"no credit", &ai.ProviderError{Provider: ai.ProviderOpenAI, Status: 429, Kind: ai.ProviderErrQuota}, true, "no credit left"},
	{"key limit", &ai.ProviderError{Provider: ai.ProviderOpenAI, Kind: ai.ProviderErrKeyLimit}, true, "monthly token limit"},
	{"rate limit", &ai.ProviderError{Provider: ai.ProviderOpenAI, Status: 429, Kind: ai.ProviderErrRateLimit}, false, "limiting requests"},
	{"outage", &ai.ProviderError{Provider: ai.ProviderOpenAI, Status: 503, Kind: ai.ProviderErrProvider}, false, "having a problem right now"},
	{"unreachable", &ai.ProviderError{Provider: ai.ProviderOpenAI, Kind: ai.ProviderErrUnreachable}, false, "Could not reach"},
}

// Pre-translation whose MT engine has a rejected key or no credit fails for
// good on its first attempt, with the reason; a failure that passes is left
// for the worker to retry.
func TestTranslateFile_MTFailuresNoRetryFixesArePermanent(t *testing.T) {
	for _, tc := range providerFailures {
		t.Run(tc.name, func(t *testing.T) {
			mq := newMockQuerier()
			mq.addFileProject(1, 10, nil, "en", []string{"de"})
			mq.untranslated[1] = []db.ListUntranslatedByFileRow{
				{ID: 100, SegmentID: 1, TargetLanguage: "de", SourceText: "Hello"},
			}
			engine := &failAfterNEngine{inner: prefixEngine{}, failAfterN: 0, err: tc.err}
			svc := newService(mq, &passthroughTxRunner{q: mq}, nil,
				fixedEngine(engine)).SetTMSearch(mq, nil)

			_, err := svc.TranslateFile(context.Background(), int64(1), 1, "en", "de", nil, FullPipeline)

			if !IsMTFailure(err) || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("err = %v, want an MT failure saying %q", err, tc.reason)
			}
			if got := IsPermanent(err); got != tc.permanent {
				t.Errorf("IsPermanent = %v, want %v", got, tc.permanent)
			}
		})
	}
}

// The AI step follows the same rule, and a permanent failure keeps the
// message the user reads.
func TestRunAIStep_LLM_FailuresNoRetryFixesArePermanent(t *testing.T) {
	for _, tc := range providerFailures {
		t.Run(tc.name, func(t *testing.T) {
			fp := &fakePredictor{err: tc.err}
			mq := newMockQuerier()
			mq.addFileProject(1, 10, nil, "en", []string{"de"})
			mq.setAIProviderConn(1, "openai", "sk-test")
			mq.addLLMAIStepJob(5, 1, 1, "de", "qe_ape", "LLM APE", "openai")
			filled := "Hallo"
			mq.preTranslated[1] = []db.ListPreTranslatedByFileRow{
				{ID: 100, SegmentID: 1, Position: 0, TargetLanguage: "de", SourceText: "Hello", ActiveText: &filled},
			}

			_, err := newLLMAIStepService(mq, fp).RunAIStep(context.Background(), 1, 5, nil)

			if err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("err = %v, want a failure saying %q", err, tc.reason)
			}
			if got := IsPermanent(err); got != tc.permanent {
				t.Errorf("IsPermanent = %v, want %v", got, tc.permanent)
			}
			if tc.permanent {
				if msg, ok := httputil.AsClientError(err); !ok || !strings.Contains(msg, tc.reason) {
					t.Errorf("a permanent failure is still the user's to read: client error = %q, %v", msg, ok)
				}
			}
		})
	}
}
