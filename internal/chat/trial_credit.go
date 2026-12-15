package chat

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"openloc/internal/ai"
	"openloc/internal/errtrack"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/trialcredit"
)

// SetTrialCredit turns on the trial AI credit (nil: none): an organization
// with no Assistant key of its own runs the Assistant on the credit's model
// while the credit is active.
func (h *Handler) SetTrialCredit(c *trialcredit.Service) {
	h.credit = c
	if c != nil {
		h.newCreditLLM = func(onUsage func(int64, int64)) LLM { return newBedrock(c.AWS(), c.Model(), onUsage) }
	}
}

// SetCreditLLMFactory replaces how the credit's model client is built.
// Tests inject fakes here.
func (h *Handler) SetCreditLLMFactory(f func(onUsage func(inputTokens, outputTokens int64)) LLM) {
	h.newCreditLLM = f
}

// creditUnavailable is what the user reads when the credit's model fails.
const creditUnavailable = "The trial AI credit is not available right now. Try again, or add your own key."

// turn is the model a turn runs on and the key it spends: the
// organization's own, or the trial AI credit.
type turn struct {
	model, provider, apiKey, baseURL string
	use                              ai.KeyUse
	credit                           bool
}

// turnModel picks the turn's model and key, the one check of the credit a
// message gets. It answers the refusal itself and returns false.
func (h *Handler) turnModel(w http.ResponseWriter, r *http.Request, tenantID int64, requested string) (turn, bool) {
	ctx := r.Context()
	credit, err := h.creditStatus(ctx, tenantID)
	if err != nil {
		logging.Error(ctx, err, "trial AI credit not read", "chat-trial-ai-credit-read-failed")
		httputil.ServerError(w, "load", "the trial AI credit")
		return turn{}, false
	}
	switch {
	case credit != nil && credit.Active():
		// The credit runs one model: the requested one is ignored.
		return turn{model: h.credit.Model(), provider: ai.ProviderClaude, credit: true}, true
	case credit != nil && credit.UsedUp():
		httputil.ErrorCode(w, http.StatusPreconditionFailed, "trial_ai_credit_used_up", "The trial AI credit is used up.")
		return turn{}, false
	case credit != nil && credit.Ended():
		httputil.ErrorCode(w, http.StatusPreconditionFailed, "trial_ai_credit_ended", "The trial AI credit has ended.")
		return turn{}, false
	}

	model, ok, err := h.validateModel(ctx, tenantID, requested)
	if err != nil {
		logging.Error(ctx, err, "chat model check failed", "chat-validate-model-failed")
		httputil.ServerError(w, "check", "chat model")
		return turn{}, false
	}
	if !ok {
		httputil.BadRequest(w, "model is not available for chat — pick one from /api/chat/models")
		return turn{}, false
	}
	// The tenant's own key for the SELECTED model's vendor. Missing
	// key is a setup problem, not an error — 412 with a stable code the FE maps
	// to a settings link.
	provider := providerForModel(model)
	apiKey, baseURL, use, err := h.tenantVendorKey(ctx, tenantID, provider)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// The code stays `no_claude_key` for wire compatibility with the FE.
			httputil.ErrorCode(w, http.StatusPreconditionFailed, "no_claude_key",
				fmt.Sprintf("No %s assistant key is configured — add one under Integrations → %s · Assistant.", providerLabel(provider), providerLabel(provider)))
			return turn{}, false
		}
		logging.Error(ctx, err, "chat provider key load failed", "chat-key-load-failed")
		httputil.ServerError(w, "load", "AI provider key")
		return turn{}, false
	}
	return turn{model: model, provider: provider, apiKey: apiKey, baseURL: baseURL, use: use}, true
}

// turnLLM builds the turn's model client; on the credit, each call's cost
// is counted.
func (h *Handler) turnLLM(ctx context.Context, tenantID int64, t turn) LLM {
	if t.credit {
		return creditLLM{
			LLM: h.newCreditLLM(func(in, out int64) { h.credit.Count(ctx, tenantID, in, out) }),
			active: func(ctx context.Context) (bool, error) {
				st, err := h.credit.Status(ctx, tenantID)
				return st.Active(), err
			},
		}
	}
	return h.newLLM(t.provider, t.apiKey, t.baseURL, t.model)
}

// errCreditGone ends a credit turn whose credit stopped being active between
// two model calls: the limit reached, the trial ended, or it was turned off.
var errCreditGone = errors.New("trial AI credit no longer active")

// creditLLM reads the credit again before each model call, so turns that
// run at the same time stop once the spend reaches the limit: each passes
// it by at most the model call it is in.
type creditLLM struct {
	LLM
	active func(ctx context.Context) (bool, error)
}

func (c creditLLM) Stream(ctx context.Context, req Request, onDelta func(string)) (*Turn, error) {
	active, err := c.active(ctx)
	if err != nil {
		return nil, fmt.Errorf("read trial AI credit: %w", err)
	}
	if !active {
		return nil, errCreditGone
	}
	return c.LLM.Stream(ctx, req, onDelta)
}

// reportCreditFailure tells the team when the credit's model fails: the
// AWS account is ours, and every trial on the server reads the same error.
// A turn the user or a deploy cut is no failure: turnCtx is done then, and
// the vendor error that reports the cut does not wrap the context's.
func reportCreditFailure(turnCtx context.Context, err error) {
	if turnCtx.Err() != nil {
		return
	}
	errtrack.Capture(turnCtx, err, errtrack.CaptureOptions{Class: errtrack.ClassDependencyDegraded,
		Message: "trial AI credit model call failed", Subsystem: "chat", Event: "trial-ai-credit"})
}

// turnErrorText is what the user reads when a turn fails. A vendor's error
// on the credit is ours; on the organization's own key, while the credit is
// active, it says the key may go.
func (h *Handler) turnErrorText(ctx context.Context, tenantID int64, t turn, err error) string {
	var pe *ai.ProviderError
	vendorErr := errors.As(err, &pe)
	if t.credit && vendorErr {
		return creditUnavailable
	}
	text := userFacingLLMError(err)
	if !t.credit && vendorErr && h.credit != nil {
		st, serr := h.credit.Status(ctx, tenantID)
		if serr != nil {
			logging.Warn(ctx, serr, "trial AI credit not read", "chat-trial-ai-credit-read-failed")
		} else if st.Active() {
			text = strings.TrimSuffix(text, ".") + ", or remove the key to use the trial AI credit."
		}
	}
	return text
}

// creditStatus is the trial AI credit of an organization with no Assistant
// key of its own; nil when it has one, or the server offers no credit.
func (h *Handler) creditStatus(ctx context.Context, tenantID int64) (*trialcredit.Status, error) {
	if h.credit == nil {
		return nil, nil
	}
	connected, err := h.connectedProviders(ctx, tenantID)
	if err != nil || len(connected) > 0 {
		return nil, err
	}
	st, err := h.credit.Status(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	return &st, nil
}

// creditModels is the picker while the credit is active: its one model.
// nil otherwise.
func (h *Handler) creditModels(ctx context.Context, tenantID int64) ([]ChatModel, error) {
	credit, err := h.creditStatus(ctx, tenantID)
	if err != nil || credit == nil || !credit.Active() {
		return nil, err
	}
	return []ChatModel{{Provider: ai.ProviderClaude, ID: h.credit.Model(), Label: "Claude · trial AI credit",
		Connected: true, Selectable: true, Default: true}}, nil
}
