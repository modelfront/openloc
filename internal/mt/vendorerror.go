package mt

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"openloc/internal/ai"
	"openloc/internal/extension"
	"openloc/pkg/extsdk"
)

// maxVendorDetail caps the vendor text kept on an error.
const maxVendorDetail = 300

// integrationError classifies a failed integration call, so the pipeline can
// tell a problem the user fixes (key, quota, rate limit) from a vendor
// outage. Detail is the integration's own text: Error() shows it, while
// LogMessage — what logs and errtrack notices carry — never does, because a
// vendor can echo the request, and the request is segment text.
//
// ctx is the caller's context and callCtx the one the call ran under: a
// caller's cancel (a user's Stop, a deleted job) keeps its cause in the chain,
// so the run reads as stopped; callCtx running out alone is a vendor that did
// not answer in time.
func integrationError(ctx, callCtx context.Context, provider string, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("%s: request failed: %w", provider, err)
	}
	if callCtx.Err() != nil {
		return &ai.ProviderError{Provider: provider, Kind: ai.ProviderErrUnreachable, TimedOut: true,
			Detail: fmt.Sprintf("no answer within %s", mtTimeout)}
	}
	var ce *extension.CallError
	if !errors.As(err, &ce) {
		return err
	}
	if ce.VendorUnreachable {
		return &ai.ProviderError{Provider: provider, Kind: ai.ProviderErrUnreachable, Detail: capDetail(ce.Msg)}
	}
	return &ai.ProviderError{Provider: provider, Status: ce.VendorStatus, Kind: providerKind(ce.Kind), Detail: capDetail(ce.Msg)}
}

// providerKind maps an integration's error kind onto the provider error's.
func providerKind(kind string) string {
	switch kind {
	case extsdk.ErrorAuth:
		return ai.ProviderErrAuth
	case extsdk.ErrorRateLimit:
		return ai.ProviderErrRateLimit
	case extsdk.ErrorQuota:
		return ai.ProviderErrQuota
	case extsdk.ErrorBlocked:
		return ai.ProviderErrBlocked
	}
	return ai.ProviderErrProvider
}

// capDetail trims the vendor's text to maxVendorDetail bytes, on a rune
// boundary.
func capDetail(detail string) string {
	detail = strings.TrimSpace(detail)
	if len(detail) <= maxVendorDetail {
		return detail
	}
	cut := maxVendorDetail
	for cut > 0 && !utf8.RuneStart(detail[cut]) {
		cut--
	}
	return detail[:cut] + "…"
}
