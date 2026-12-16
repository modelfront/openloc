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

// SetTrialCredit turns on the trial AI credit (nil: none). While the credit
// is active, the Assistant of an organization with no key of its own runs on
// the credit's model; beside an own key, that model is one more to pick.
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

// CreditModelID is the credit's row in the picker, the same on every server:
// a Bedrock id would change with the server's model.
const CreditModelID = "trial-ai-credit"

// creditUnavailable is what the user reads when the credit's model fails.
const creditUnavailable = "The trial AI credit is not available right now."

// turn is the model a turn runs on and the key it spends: the
// organization's own, or the trial AI credit.
type turn struct {
	model, provider, apiKey, baseURL string
	use                              ai.KeyUse
	credit                           bool
	ownKey                           bool
}

// turnModel picks the turn's model and key, the one check of the credit a
// message gets. It answers the refusal itself and returns false.
func (h *Handler) turnModel(w http.ResponseWriter, r *http.Request, tenantID int64, requested string) (turn, bool) {
	ctx := r.Context()
	connected, err := h.connectedProviders(ctx, tenantID)
	if err != nil {
		logging.Error(ctx, err, "chat provider list failed", "chat-list-providers-failed")
		httputil.ServerError(w, "load", "AI provider key")
		return turn{}, false
	}
	ownKey := len(connected) > 0
	// With no own key the credit is all there is, whatever model is asked for.
	if picked := h.credit != nil && requested == CreditModelID; picked || !ownKey {
		credit, err := h.credit.Status(ctx, tenantID)
		if err != nil {
			logging.Error(ctx, err, "trial AI credit not read", "chat-trial-ai-credit-read-failed")
			httputil.ServerError(w, "load", "the trial AI credit")
			return turn{}, false
		}
		switch {
		case credit.Active():
			return turn{model: h.credit.Model(), provider: ai.ProviderClaude, credit: true, ownKey: ownKey}, true
		case ownKey:
			httputil.ErrorCode(w, http.StatusConflict, "trial_ai_credit_unavailable", creditGoneText(credit)+" Pick another model.")
			return turn{}, false
		case credit.UsedUp():
			httputil.ErrorCode(w, http.StatusPreconditionFailed, "trial_ai_credit_used_up", creditGoneText(credit))
			return turn{}, false
		case credit.Ended():
			httputil.ErrorCode(w, http.StatusPreconditionFailed, "trial_ai_credit_ended", creditGoneText(credit))
			return turn{}, false
		}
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
	return turn{model: model, provider: provider, apiKey: apiKey, baseURL: baseURL, use: use, ownKey: ownKey}, true
}

// creditGoneText says why the credit runs no turn.
func creditGoneText(st trialcredit.Status) string {
	switch {
	case st.UsedUp():
		return "The trial AI credit is used up."
	case st.Ended():
		return "The trial AI credit has ended."
	}
	return "The trial AI credit is off."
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
// on the credit is ours; on the organization's own key, it names the credit
// the organization could use instead.
func (h *Handler) turnErrorText(ctx context.Context, tenantID int64, t turn, err error) string {
	var pe *ai.ProviderError
	vendorErr := errors.As(err, &pe)
	if t.credit && vendorErr {
		if t.ownKey {
			return creditUnavailable + " Try again, or pick another model."
		}
		return creditUnavailable + " Try again, or add your own key."
	}
	text := userFacingLLMError(err)
	if !t.credit && vendorErr && h.credit != nil {
		st, serr := h.credit.Status(ctx, tenantID)
		if serr != nil {
			logging.Warn(ctx, serr, "trial AI credit not read", "chat-trial-ai-credit-read-failed")
		} else if st.Active() {
			text = strings.TrimSuffix(text, ".") + ". You can also pick the trial AI credit in the model menu."
		} else if st.Offered && !st.On {
			text = strings.TrimSuffix(text, ".") + ". An owner or admin can also turn on the trial AI credit."
		}
	}
	return text
}

// creditModels is the credit's row in the picker while the credit is active,
// the default when the organization has no Assistant key of its own; none
// otherwise.
func (h *Handler) creditModels(ctx context.Context, tenantID int64, ownKey bool) ([]ChatModel, error) {
	credit, err := h.credit.Status(ctx, tenantID)
	if err != nil || !credit.Active() {
		return nil, err
	}
	return []ChatModel{{Provider: ai.ProviderClaude, ID: CreditModelID, Label: "Claude · trial AI credit",
		Connected: true, Selectable: true, Default: !ownKey}}, nil
}
