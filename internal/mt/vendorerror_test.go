package mt

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"openloc/internal/ai"
	"openloc/internal/errtrack"
	"openloc/internal/errtrack/errtracktest"
	"openloc/internal/extension"
	"openloc/pkg/extsdk"
)

// failingEngine is an engine for provider whose integration fails with err.
func failingEngine(provider string, err error) Engine {
	return newIntegrationEngine(provider, 1, &fakeIntegration{
		translate: func(context.Context, string, string, string, []string) ([]string, error) { return nil, err },
	})
}

func translateOne(ctx context.Context, e Engine) error {
	_, err := e.Translate(ctx, TranslateRequest{SourceLang: "en", TargetLang: "de", Texts: []string{"Hello"}})
	return err
}

// An integration's error kind becomes the provider error's, so the pipeline
// can tell a problem the user fixes (key, quota, rate limit) from a vendor
// outage.
func TestIntegrationErrorKinds(t *testing.T) {
	cases := []struct {
		provider string
		ce       extension.CallError
		want     string
	}{
		{ai.ProviderDeepL, extension.CallError{Kind: extsdk.ErrorAuth, VendorStatus: 403}, ai.ProviderErrAuth},
		{ai.ProviderDeepL, extension.CallError{Kind: extsdk.ErrorQuota, VendorStatus: 456}, ai.ProviderErrQuota},
		{ai.ProviderDeepL, extension.CallError{Kind: extsdk.ErrorRateLimit, VendorStatus: 429}, ai.ProviderErrRateLimit},
		{ai.ProviderGoogle, extension.CallError{Kind: extsdk.ErrorBlocked, VendorStatus: 400}, ai.ProviderErrBlocked},
		{ai.ProviderGoogle, extension.CallError{Kind: extsdk.ErrorProvider, VendorStatus: 500}, ai.ProviderErrProvider},
		// The host failed before the module answered: no kind.
		{ai.ProviderGoogle, extension.CallError{}, ai.ProviderErrProvider},
		{ai.ProviderDeepL, extension.CallError{VendorUnreachable: true}, ai.ProviderErrUnreachable},
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("%s %s %d", c.provider, c.ce.Kind, c.ce.VendorStatus), func(t *testing.T) {
			ce := c.ce
			ce.Msg = "vendor says no"
			err := translateOne(context.Background(), failingEngine(c.provider, fmt.Errorf("exchange: %w", &ce)))
			var pe *ai.ProviderError
			if !errors.As(err, &pe) {
				t.Fatalf("want *ai.ProviderError, got %T: %v", err, err)
			}
			if pe.Provider != c.provider || pe.Status != c.ce.VendorStatus || pe.Kind != c.want || pe.Detail != "vendor says no" {
				t.Errorf("got %+v, want provider %q status %d kind %q", pe, c.provider, c.ce.VendorStatus, c.want)
			}
		})
	}
}

// The vendor's text is capped, without splitting a character.
func TestIntegrationErrorCapsTheDetail(t *testing.T) {
	err := translateOne(context.Background(), failingEngine(ai.ProviderDeepL,
		&extension.CallError{Kind: extsdk.ErrorProvider, Msg: strings.Repeat("é", maxVendorDetail)}))
	var pe *ai.ProviderError
	if !errors.As(err, &pe) {
		t.Fatalf("want *ai.ProviderError, got %v", err)
	}
	body := strings.TrimSuffix(pe.Detail, "…")
	if len(body) > maxVendorDetail || !strings.HasSuffix(pe.Detail, "…") || !strings.HasPrefix(body, "éé") || strings.ToValidUTF8(body, "?") != body {
		t.Errorf("detail not capped cleanly: %d bytes", len(pe.Detail))
	}
}

// A user's Stop cancels the run's context mid-request; the error must still
// read as a cancellation, or the run is recorded as failed instead of stopped.
func TestIntegrationCanceledStaysCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	e := newIntegrationEngine(ai.ProviderDeepL, 1, &fakeIntegration{
		translate: func(ctx context.Context, _, _, _ string, _ []string) ([]string, error) {
			cancel()
			return nil, fmt.Errorf("extension deepl: translate: %w", ctx.Err())
		},
	})
	err := translateOne(ctx, e)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled in the chain, got %T: %v", err, err)
	}
	var pe *ai.ProviderError
	if errors.As(err, &pe) {
		t.Errorf("a cancel read as a provider failure: %v", pe)
	}
}

// The call runs under its own deadline; a vendor still silent at it is
// unreachable and timed out, while the caller's context is untouched.
func TestIntegrationCallHasADeadline(t *testing.T) {
	var deadline time.Time
	e := newIntegrationEngine(ai.ProviderDeepL, 1, &fakeIntegration{
		translate: func(ctx context.Context, _, _, _ string, _ []string) ([]string, error) {
			deadline, _ = ctx.Deadline()
			return nil, fmt.Errorf("extension deepl: translate: %w", context.DeadlineExceeded)
		},
	})
	err := translateOne(context.Background(), e)
	if deadline.IsZero() || time.Until(deadline) > mtTimeout {
		t.Fatalf("call deadline %v, want at most %v from now", deadline, mtTimeout)
	}
	// The fake returned a deadline error while the call's own context is still
	// live, so this is not a timeout of the call: the error passes through.
	var pe *ai.ProviderError
	if errors.As(err, &pe) {
		t.Errorf("an error that is no timeout of the call read as one: %v", pe)
	}

	expired, cancel := context.WithTimeout(context.Background(), 0)
	defer cancel()
	err = integrationError(context.Background(), expired, ai.ProviderDeepL, context.DeadlineExceeded)
	if !errors.As(err, &pe) || pe.Kind != ai.ProviderErrUnreachable || !pe.TimedOut {
		t.Errorf("the call's own deadline: got %v, want an unreachable, timed-out provider error", err)
	}
}

// A vendor body can echo the segment text it was sent, and errtrack notices go
// to a third party, so the notice carries the status and never the body.
func TestIntegrationErrorBodyStaysOutOfErrtrackNotice(t *testing.T) {
	const marker = "SEGMENT-TEXT-MARKER"
	rec := errtracktest.Install(t)
	err := translateOne(context.Background(), failingEngine(ai.ProviderDeepL,
		&extension.CallError{Kind: extsdk.ErrorProvider, VendorStatus: 400, Msg: "bad text " + marker}))
	err = fmt.Errorf("translate batch: %w", err)

	errtrack.Capture(context.Background(), err, errtrack.CaptureOptions{
		Class: errtrack.ClassWorkerTaskFail, Message: "task failed", Subsystem: "worker", Event: "translate",
	})

	msg := rec.One(t).ErrorMessage
	if strings.Contains(msg, marker) {
		t.Errorf("vendor body reached the notice: %q", msg)
	}
	if !strings.Contains(msg, "task failed: translate batch: deepl provider provider (status 400)") {
		t.Errorf("notice lost its context: %q", msg)
	}
}
