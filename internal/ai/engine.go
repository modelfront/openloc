package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"openloc/internal/aiusage"
	"openloc/internal/extension"
	"openloc/internal/llmdebug"
	"openloc/internal/trialcredit"
	"openloc/pkg/extsdk"
)

// The vendors are integrations (internal/extension): a module puts the
// neutral request into the vendor's wire format and reads the answer back.
// Everything around the one request stays here: prompts, batches, retries,
// the answer schema, the key limit, usage and key status.

// Engines runs the AI engine integrations. *extension.Service implements it.
type Engines interface {
	Complete(ctx context.Context, tenantID int64, provider string, key extension.EngineKey, in extsdk.CompleteRequest, log llmdebug.Entry) (extsdk.CompleteResponse, error)
	Models(ctx context.Context, tenantID int64, provider string, key extension.EngineKey, deployments []extsdk.Deployment) ([]extsdk.Model, error)
	CheckSettings(ctx context.Context, tenantID int64, provider, model, baseModel string, settings map[string]any) (string, error)
	CheckEngineKey(ctx context.Context, tenantID int64, provider string, key extension.EngineKey) error
	IsOwnLanguageModel(ctx context.Context, tenantID int64, provider string) (bool, error)
}

// request is one completion call's messages.
type request struct {
	system string
	// context is the document-context message, "" when the run sends none.
	context string
	// cacheContext marks context as worth caching: it repeats on every request
	// of the run.
	cacheContext bool
	user         string
}

// errOutputCapReached is a reply the provider stopped at the output token cap:
// its text is cut off, so it is no answer for any segment of the batch.
var errOutputCapReached = errors.New("reply stopped at the output token cap")

// errReplyBlocked is a reply the provider withheld for its content (a safety
// or recitation stop). Like a cut-off reply it answers none of the batch, so
// each segment is asked for again on its own, once, and only the one the
// provider keeps blocking stays empty. A blocked prompt is not this error: it
// ends the run (ProviderErrBlocked). The wrapped text is the provider's reason
// code, never segment text.
var errReplyBlocked = errors.New("reply blocked by the provider")

// complete sends one request to the provider's integration and returns the
// model's text, errOutputCapReached when the reply was cut off, or
// errReplyBlocked when the provider withheld it.
func (t *EngineClient) complete(ctx context.Context, cc callConfig, req request) (string, error) {
	onCredit := cc.provider == trialcredit.Provider
	if t.engines == nil && !onCredit {
		return "", errors.New("AI engines are not configured")
	}
	if strings.TrimSpace(cc.model) == "" {
		return "", fmt.Errorf("%s call without a model", cc.provider)
	}
	// Before each request, not once per run: a long run stops at the limit.
	if err := t.limits.Check(ctx, cc.tenantID, aiusage.MetaFromContext(ctx).TokenID, cc.model); err != nil {
		return "", KeyLimitError(cc.provider, err)
	}
	schema, err := json.Marshal(ResultsSchema(cc.mode, max(cc.segments, 1)))
	if err != nil {
		return "", err
	}
	maxTokens := cc.maxTokens
	if maxTokens <= 0 {
		maxTokens = batchMaxTokens(1)
	}
	in := extsdk.CompleteRequest{
		Model: cc.model, BaseModel: cc.baseModel, System: req.system,
		Document: req.context, CacheDocument: req.cacheContext, User: req.user,
		MaxTokens: maxTokens, Segments: max(cc.segments, 1),
		ModelSettings: cc.settings.wire(), Schema: schema,
	}
	log := llmdebug.Entry{
		Kind: cc.kind, Provider: cc.provider, Model: cc.model, System: req.system,
		Context: req.context, User: req.user, Segments: cc.segments, Retry: cc.retry,
	}
	dctx, cancel := context.WithTimeout(ctx, t.deadline(max(cc.segments, 1), req.context != ""))
	defer cancel()
	var resp extsdk.CompleteResponse
	if onCredit {
		resp, err = t.completeOnCredit(dctx, cc.tenantID, in)
	} else {
		resp, err = t.engines.Complete(dctx, cc.tenantID, cc.provider,
			extension.EngineKey{Token: cc.apiKey, BaseURL: cc.baseURL, KeyHint: keyHint(cc.apiKey)}, in, log)
	}
	if err != nil {
		return "", providerError(ctx, dctx, cc.provider, err)
	}
	t.recordUsage(ctx, cc.provider, cc.model, aiusage.Usage{
		InputTokens: int64(resp.Usage.Input), OutputTokens: int64(resp.Usage.Output),
		CacheReadTokens: int64(resp.Usage.CacheRead), CacheWriteTokens: int64(resp.Usage.CacheWrite),
	})
	switch resp.Finish {
	case extsdk.FinishLength:
		return "", errOutputCapReached
	case extsdk.FinishBlocked:
		return "", fmt.Errorf("%w: %s", errReplyBlocked, resp.Reason)
	}
	return strings.TrimSpace(resp.Text), nil
}

// providerError maps an integration's failure to a ProviderError, so the
// callers keep one vocabulary: the module's error kind, or unreachable when
// the vendor did not answer. A request that ran past its own deadline is a
// timeout, sent once more by the run; a canceled run stays a cancel.
func providerError(ctx, dctx context.Context, provider string, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("%s: request failed: %w", provider, err)
	}
	if errors.Is(dctx.Err(), context.DeadlineExceeded) {
		return &ProviderError{Provider: provider, Kind: ProviderErrUnreachable, Detail: "no answer before the deadline", TimedOut: true}
	}
	var ce *extension.CallError
	if !errors.As(err, &ce) {
		return err
	}
	if ce.VendorUnreachable {
		return &ProviderError{Provider: provider, Kind: ProviderErrUnreachable, Detail: ce.Msg}
	}
	kind := ce.Kind
	if kind == "" {
		kind = ProviderErrProvider
	}
	return &ProviderError{Provider: provider, Status: ce.VendorStatus, Kind: kind, Detail: ce.Msg, Code: ce.Code}
}
