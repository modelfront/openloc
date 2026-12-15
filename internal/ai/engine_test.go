package ai

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"openloc/internal/aiusage"
	"openloc/internal/extension"
	"openloc/pkg/extsdk"
)

// An integration's failure becomes the ProviderError the pipeline and the
// handlers classify on: the module's kind, its vendor status and code, and
// unreachable when the vendor never answered.
func TestProviderError_MapsTheIntegrationsFailure(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name         string
		err          error
		kind, code   string
		status       int
		detailFromCE string
	}{
		{"auth", &extension.CallError{Kind: extsdk.ErrorAuth, VendorStatus: 401, Code: "invalid_api_key", Msg: "bad key"},
			ProviderErrAuth, "invalid_api_key", 401, "bad key"},
		{"quota", &extension.CallError{Kind: extsdk.ErrorQuota, VendorStatus: 429, Code: "insufficient_quota", Msg: "no credit"},
			ProviderErrQuota, "insufficient_quota", 429, "no credit"},
		{"rate limit", &extension.CallError{Kind: extsdk.ErrorRateLimit, VendorStatus: 429, Msg: "slow down"},
			ProviderErrRateLimit, "", 429, "slow down"},
		{"blocked prompt", &extension.CallError{Kind: extsdk.ErrorBlocked, VendorStatus: 200, Msg: "SAFETY"},
			ProviderErrBlocked, "", 200, "SAFETY"},
		{"no kind is a provider fault", &extension.CallError{VendorStatus: 500, Msg: "boom"},
			ProviderErrProvider, "", 500, "boom"},
		{"vendor never answered", &extension.CallError{VendorUnreachable: true, VendorStatus: 401, Msg: "dial tcp: refused"},
			ProviderErrUnreachable, "", 0, "dial tcp: refused"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var pe *ProviderError
			if !errors.As(providerError(ctx, ctx, ProviderOpenAI, tc.err), &pe) {
				t.Fatalf("want a *ProviderError for %v", tc.err)
			}
			if pe.Provider != ProviderOpenAI || pe.Kind != tc.kind || pe.Status != tc.status || pe.Code != tc.code || pe.Detail != tc.detailFromCE {
				t.Errorf("got %+v, want kind %q status %d code %q detail %q", *pe, tc.kind, tc.status, tc.code, tc.detailFromCE)
			}
			if pe.TimedOut {
				t.Error("only a request past its own deadline is a timeout")
			}
		})
	}

	// A host failure that is no vendor call stays what it is.
	plain := errors.New("module trapped")
	if got := providerError(ctx, ctx, ProviderOpenAI, plain); got != plain {
		t.Errorf("a non-vendor error = %v, want it unchanged", got)
	}
}

// A request that ran past its own deadline is a timeout the run sends once
// more; a canceled run stays a cancel, whatever the integration said.
func TestProviderError_TimeoutAndCancel(t *testing.T) {
	dctx, cancelD := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancelD()
	<-dctx.Done()
	var pe *ProviderError
	if err := providerError(context.Background(), dctx, ProviderClaude, dctx.Err()); !errors.As(err, &pe) || !pe.TimedOut || pe.Kind != ProviderErrUnreachable {
		t.Errorf("a request past its deadline = %v, want an unreachable ProviderError marked TimedOut", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := providerError(ctx, ctx, ProviderClaude, &extension.CallError{VendorUnreachable: true, Msg: "canceled"})
	if errors.As(err, &pe) {
		t.Errorf("a canceled run is not a provider failure: %v", err)
	}
}

type usageRecord struct {
	provider, model string
	u               aiusage.Usage
}

type recordingUsage struct {
	mu   sync.Mutex
	recs []usageRecord
}

func (r *recordingUsage) Record(_ context.Context, provider, model string, u aiusage.Usage) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.recs = append(r.recs, usageRecord{provider, model, u})
}

// Every answered request is counted in the ledger under its vendor and model,
// the cache tokens split out beside the input — a cut-off reply included,
// since the vendor bills it too.
func TestComplete_RecordsUsage(t *testing.T) {
	usage := extsdk.Usage{Input: 3050, Output: 7, CacheRead: 2000, CacheWrite: 1000}
	fe := &fakeEngines{reply: func(_ context.Context, _ string, in extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
		if in.Segments > 1 {
			return extsdk.CompleteResponse{Text: `{"results":{"1":{"id":"0","tar`, Finish: extsdk.FinishLength, Usage: usage}, nil
		}
		resp := textReply(targetsX(segsOf(t, in), in))
		resp.Usage = usage
		return resp, nil
	}}
	rec := &recordingUsage{}
	if _, err := newTestClient(fe).WithUsageRecorder(rec).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "k",
	}, texts("a", "b")); err != nil {
		t.Fatal(err)
	}
	want := aiusage.Usage{InputTokens: 3050, OutputTokens: 7, CacheReadTokens: 2000, CacheWriteTokens: 1000}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.recs) != 3 {
		t.Fatalf("want the cut-off batch and two retries recorded, got %d records", len(rec.recs))
	}
	for _, r := range rec.recs {
		if r.provider != ProviderClaude || r.model != "claude-sonnet-5" || r.u != want {
			t.Errorf("record = %+v, want claude/claude-sonnet-5 with %+v", r, want)
		}
	}
}
