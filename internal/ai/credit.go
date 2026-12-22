package ai

import (
	"context"
	"errors"
	"io"
	"net"

	"openloc/internal/trialcredit"
	"openloc/pkg/extsdk"
)

// completeOnCredit is complete's call for an engine on the trial AI credit.
// The account at the model's vendor is ours, so a failure there is never
// classified as the customer's key or plan.
func (t *EngineClient) completeOnCredit(ctx context.Context, tenantID int64, in extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
	resp, err := t.credit.Complete(ctx, tenantID, in)
	var inactive *trialcredit.InactiveError
	switch {
	case err == nil:
		return resp, nil
	case errors.As(err, &inactive):
		return resp, &ProviderError{Provider: trialcredit.Provider, Kind: ProviderErrCredit, Detail: inactive.Error()}
	case ctx.Err() != nil:
		// The run was canceled, or the call passed its deadline: the caller
		// tells them apart.
		return resp, err
	case trialcredit.RateLimited(err):
		return resp, &ProviderError{Provider: trialcredit.Provider, Kind: ProviderErrRateLimit, Detail: err.Error()}
	case TransportError(err):
		return resp, &ProviderError{Provider: trialcredit.Provider, Kind: ProviderErrUnreachable, Detail: err.Error()}
	}
	return resp, &ProviderError{Provider: trialcredit.Provider, Kind: ProviderErrProvider, Detail: err.Error()}
}

// TransportError reports whether a call failed on the way: no connection, a
// timeout, or a reply that was cut. Its text is Go's own and has nothing of a
// response body, so it may be logged.
func TransportError(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) || errors.Is(err, io.ErrUnexpectedEOF)
}
