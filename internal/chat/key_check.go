package chat

import (
	"context"
	"errors"
	"net/http"
	"time"

	"openloc/internal/ai"
	db "openloc/internal/database/sqlcgen"
)

// The live check of an assistant key before it is saved. A vendor lists its
// models also for an account that may run none of them (no billing, no
// quota), so only an answer shows that the assistant will work.

const (
	// keyCheckTimeout bounds the whole check: it runs while the person waits
	// for the key to be added.
	keyCheckTimeout = 45 * time.Second
	// keyCheckModelTimeout bounds one model, so that a slow one leaves time to
	// ask the next.
	keyCheckModelTimeout = 12 * time.Second
	// keyCheckMaxModels is how many models are asked before the key is
	// refused. A free plan may run only the smaller ones, further down the
	// list.
	keyCheckMaxModels = ai.DefaultModelLimit
	// keyCheckMaxTokens is enough for any model to answer or to stop at the
	// cap, which is an answer too.
	keyCheckMaxTokens = 64
)

// CheckKey asks the models of a key that is not saved yet for a short answer,
// the one the chat starts on first, until one answers. The error is the first
// model's. A key with no model to ask passes: an Azure resource gets its
// deployments after its key.
func (h *Handler) CheckKey(ctx context.Context, k ai.AssistantKey) error {
	ctx, cancel := context.WithTimeout(ctx, keyCheckTimeout)
	defer cancel()
	models, err := h.keyCheckModels(ctx, k)
	if err != nil {
		return err
	}
	req := Request{
		System:    "Answer with one word.",
		Messages:  []Message{{Role: "user", Text: "Say OK."}},
		MaxTokens: keyCheckMaxTokens,
		NoRetry:   true,
	}
	return firstAnswer(ctx, models[:min(len(models), keyCheckMaxModels)], keyCheckModelTimeout, func(ctx context.Context, model string) error {
		_, err := h.newLLM(k.Provider, k.APIKey, k.BaseURL, model).Stream(ctx, req, func(string) {})
		return err
	})
}

// firstAnswer asks the models in order until one answers, each for at most
// perModel, and returns the first model's error when none does.
func firstAnswer(ctx context.Context, models []string, perModel time.Duration, ask func(context.Context, string) error) error {
	var first error
	for _, model := range models {
		err := askInTime(ctx, model, perModel, ask)
		if err == nil {
			return nil
		}
		if first == nil {
			first = err
		}
		if ctx.Err() != nil || sameForEveryModel(err) {
			break
		}
	}
	return first
}

// askInTime is one ask with a deadline. Running past it is its own failure:
// the vendor took the request, so its address is right.
func askInTime(ctx context.Context, model string, limit time.Duration, ask func(context.Context, string) error) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	err := ask(ctx, model)
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &ai.ProviderError{Kind: ai.ProviderErrUnreachable, Detail: "no answer before the deadline", TimedOut: true}
	}
	return err
}

// sameForEveryModel reports a failure another model would not change: the
// vendor out of reach, or the key itself refused. A 403 or a slow answer can
// be about one model.
func sameForEveryModel(err error) bool {
	var pe *ai.ProviderError
	if !errors.As(err, &pe) {
		return true
	}
	return pe.Kind == ai.ProviderErrUnreachable && !pe.TimedOut || pe.Status == http.StatusUnauthorized
}

// keyCheckModels is the chat model ids k reaches, in the order the picker
// falls back on them (defaultModel, then its list).
func (h *Handler) keyCheckModels(ctx context.Context, k ai.AssistantKey) ([]string, error) {
	var models []ai.Model
	if k.Provider == ai.ProviderAzure {
		rows, err := h.q.ListAIDeployments(ctx, k.TenantID)
		if err != nil {
			return nil, err
		}
		models = azurePickerModels(deploymentsOn(rows, k.ConnectionID))
	} else {
		var err error
		if models, err = h.catalog.KeyModels(ctx, k.TenantID, k.Provider, k.APIKey, k.BaseURL); err != nil {
			return nil, err
		}
	}
	var ids []string
	if k.Provider == ai.ProviderLangdock {
		models = withLangdockPrefix(models)
	}
	def := ""
	if k.Provider == ai.ProviderClaude {
		if def = newestSonnet(models); def != "" {
			ids = append(ids, def)
		}
	}
	for _, m := range models {
		if m.ID != def {
			ids = append(ids, m.ID)
		}
	}
	return ids, nil
}

// deploymentsOn is the deployments declared on one connection.
func deploymentsOn(rows []db.ListAIDeploymentsRow, connectionID int64) []ai.Deployment {
	var out []ai.Deployment
	for _, d := range rows {
		if d.ConnectionID == connectionID {
			out = append(out, ai.Deployment{Name: d.Name, BaseModel: d.BaseModel})
		}
	}
	return out
}
