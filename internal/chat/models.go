package chat

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"openloc/internal/ai"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// chatProviders are the providers whose models the picker lists, in display
// order: the ones with an Assistant integration. Extensions are deliberately
// absent — they run QE+APE, not chat.
var chatProviders = ai.AssistantProviders

// adapterFor reports whether the chat runtime can actually DRIVE provider p.
// Claude, OpenAI, Azure and Gemini; a provider listed here must have an adapter wired in
// defaultLLMFactory. A vendor without one still contributes rows to the picker
// when the org holds its key, greyed and unselectable — the picker, validation
// and endpoint all key off this one function.
func adapterFor(p string) bool {
	return p == ai.ProviderClaude || p == ai.ProviderOpenAI || p == ai.ProviderAzure || p == ai.ProviderGemini || p == ai.ProviderLangdock
}

// azureModelPrefix qualifies an Azure deployment in a chat model id. A
// deployment is named by the resource owner and may well be "gpt-5", which
// would collide with OpenAI's model of that name in the picker.
const azureModelPrefix = "azure:"

// azureDeployment returns the deployment a chat model id names, and whether
// the id is an Azure one.
func azureDeployment(model string) (string, bool) {
	return strings.CutPrefix(model, azureModelPrefix)
}

// langdockModelPrefix qualifies a Langdock model in a chat model id: Langdock
// serves OpenAI's and Anthropic's models under their own names.
const langdockModelPrefix = "langdock:"

// langdockModel returns the Langdock model a chat model id names, and whether
// the id is a Langdock one.
func langdockModel(model string) (string, bool) {
	return strings.CutPrefix(model, langdockModelPrefix)
}

// keyModel is the model a chat model id names as its key knows it: the
// deployment or the Langdock model without its prefix. The key's usage and its
// list of models (the limit form) use these names.
func keyModel(model string) string {
	if id, ok := azureDeployment(model); ok {
		return id
	}
	if id, ok := langdockModel(model); ok {
		return id
	}
	return model
}

// providerForModel maps a model id back to its vendor. Derived from the id
// rather than looked up, so it holds for a model the tenant's catalog hasn't
// fetched. An unrecognised shape falls back to Claude — unreachable for an id
// validateModel accepted, and it keeps a live turn from running vendorless.
func providerForModel(model string) string {
	if _, ok := azureDeployment(model); ok {
		return ai.ProviderAzure
	}
	if _, ok := langdockModel(model); ok {
		return ai.ProviderLangdock
	}
	if p := providerForModelID(model); p != "" {
		return p
	}
	return ai.ProviderClaude
}

// providerLabel is the vendor name as it appears in the UI, for error copy.
func providerLabel(p string) string {
	if p == "" {
		// Unreachable via either adapter (both set Provider) — a guard so a
		// stray ProviderError can't render "Your  API key was rejected".
		return "AI"
	}
	return ai.DisplayName(p)
}

// ChatModel is one row of the picker: a model the org's key can reach, plus
// what the caller's org can do with it right now.
type ChatModel struct {
	Provider string `json:"provider"`
	ID       string `json:"id"`
	Label    string `json:"label"`
	// Connected: the org has a working key for this model's provider.
	Connected bool `json:"connected"`
	// Selectable: connected AND the chat runtime has an adapter — the only
	// state in which POST /api/chat will accept this model.
	Selectable bool `json:"selectable"`
	Default    bool `json:"default"`
}

// HandleListModels is GET /api/chat/models. Deliberately open to every
// authenticated role (unlike the manager-gated AI provider settings): a
// linguist's chat needs the picker too, and this payload carries only model
// names and connected flags — nothing key-shaped.
func (h *Handler) HandleListModels(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	connected, err := h.connectedProviders(r.Context(), claims.TenantID)
	if err != nil {
		logging.Error(r.Context(), err, "chat provider list failed", "chat-list-providers-failed")
		httputil.ServerError(w, "list", "chat models")
		return
	}
	credit, err := h.creditModels(r.Context(), claims.TenantID, len(connected) > 0)
	if err != nil {
		logging.Error(r.Context(), err, "trial AI credit not read", "chat-trial-ai-credit-read-failed")
		httputil.ServerError(w, "list", "chat models")
		return
	}
	if len(connected) == 0 && len(credit) > 0 {
		httputil.Data(w, credit)
		return
	}
	def := h.defaultModel(r.Context(), claims.TenantID)
	out := make([]ChatModel, 0, 8)
	for _, p := range chatProviders {
		models, err := h.pickerModels(r.Context(), claims.TenantID, p)
		if err != nil {
			logging.Error(r.Context(), err, "chat model list failed", "chat-list-models-failed", logging.Provider(p))
			httputil.ServerError(w, "list", "chat models")
			return
		}
		for _, m := range models {
			out = append(out, ChatModel{
				Provider:   p,
				ID:         m.ID,
				Label:      m.Label,
				Connected:  connected[p],
				Selectable: connected[p] && adapterFor(p),
				Default:    m.ID == def,
			})
		}
	}
	httputil.Data(w, append(out, credit...))
}

// defaultModel is the model a chat without a choice runs on: the newest Sonnet
// the tenant's Claude key lists, else FallbackModel (no key yet, or a list
// without a Sonnet).
func (h *Handler) defaultModel(ctx context.Context, tenantID int64) string {
	if m := newestSonnet(h.catalog.Models(ctx, tenantID, ai.ProviderClaude)); m != "" {
		return m
	}
	return FallbackModel
}

func (h *Handler) connectedProviders(ctx context.Context, tenantID int64) (map[string]bool, error) {
	// A provider is "connected" when it has an assistant key: engine keys
	// never serve the chat.
	toks, err := h.q.ListVendorTokens(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	connected := make(map[string]bool, len(toks))
	for _, t := range toks {
		if t.Purpose == ai.PurposeAssistant {
			connected[t.Provider] = true
		}
	}
	return connected, nil
}

// Ready is what GET /api/chat/ready answers.
type Ready struct {
	// AssistantReady: the organization's assistant has a key of its own, or
	// runs on the trial AI credit.
	AssistantReady bool `json:"assistant_ready"`
	// Providers: every Assistant provider, in picker order, and whether the
	// organization holds an assistant key for it. The chat offers "Add a key"
	// for each one without.
	Providers []ReadyProvider `json:"providers"`
}

// ReadyProvider is one Assistant provider in GET /api/chat/ready.
type ReadyProvider struct {
	Provider string `json:"provider"`
	HasKey   bool   `json:"has_key"`
}

// HandleReady is GET /api/chat/ready, open to every member the assistant
// runs for, like the model list: the answer is about the caller's own
// organization: whether the assistant can run, and which providers hold a
// key, nothing key-shaped. A key counts whether or not
// it lists a model: the organization has set the assistant up.
func (h *Handler) HandleReady(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	connected, err := h.connectedProviders(ctx, claims.TenantID)
	if err != nil {
		logging.Error(ctx, err, "chat provider list failed", "chat-list-providers-failed")
		httputil.ServerError(w, "load", "the assistant's key")
		return
	}
	ready := len(connected) > 0
	if !ready {
		credit, err := h.credit.Status(ctx, claims.TenantID)
		if err != nil {
			logging.Error(ctx, err, "trial AI credit not read", "chat-trial-ai-credit-read-failed")
			httputil.ServerError(w, "load", "the trial AI credit")
			return
		}
		ready = credit.Assistant.Active()
	}
	providers := make([]ReadyProvider, 0, len(chatProviders))
	for _, p := range chatProviders {
		providers = append(providers, ReadyProvider{Provider: p, HasKey: connected[p]})
	}
	httputil.Data(w, Ready{AssistantReady: ready, Providers: providers})
}

// validateModel returns the model to use and whether it is allowed, enforcing
// the same rule the picker shows: in the tenant's catalog + adapter-backed.
// Never trust the client's string — an invalid or adapterless model is a caller
// mistake worth a clear 400, not something to silently coerce to the default.
// A failed lookup is the server's problem and comes back as err.
func (h *Handler) validateModel(ctx context.Context, tenantID int64, requested string) (model string, ok bool, err error) {
	if requested == "" {
		return h.defaultModel(ctx, tenantID), true, nil
	}
	if name, ok := azureDeployment(requested); ok {
		deps, err := h.azureChatDeployments(ctx, tenantID)
		if err != nil {
			return "", false, err
		}
		for _, d := range deps {
			if d.Name == name {
				return requested, true, nil
			}
		}
		return "", false, nil
	}
	if id, ok := langdockModel(requested); ok {
		return requested, id != "" && h.catalog.Valid(ctx, tenantID, ai.ProviderLangdock, id), nil
	}
	p := providerForModelID(requested)
	if p == "" || !adapterFor(p) {
		return "", false, nil
	}
	if !h.catalog.Valid(ctx, tenantID, p, requested) {
		return "", false, nil
	}
	return requested, true, nil
}

// pickerModels is what the picker lists for one provider: the fetched catalog,
// or for Azure the deployments of the connection the chat key is on, as
// qualified ids.
func (h *Handler) pickerModels(ctx context.Context, tenantID int64, provider string) ([]ai.Model, error) {
	if provider == ai.ProviderLangdock {
		return withLangdockPrefix(h.catalog.Models(ctx, tenantID, provider)), nil
	}
	if provider != ai.ProviderAzure {
		return h.catalog.Models(ctx, tenantID, provider), nil
	}
	deps, err := h.azureChatDeployments(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	return azurePickerModels(deps), nil
}

// azurePickerModels lists Azure deployments as qualified chat model ids.
func azurePickerModels(deps []ai.Deployment) []ai.Model {
	out := make([]ai.Model, 0, len(deps))
	for _, d := range deps {
		out = append(out, ai.Model{ID: azureModelPrefix + d.Name, Label: d.Name + " (" + d.BaseModel + ")"})
	}
	return out
}

// withLangdockPrefix qualifies Langdock models as chat model ids.
func withLangdockPrefix(models []ai.Model) []ai.Model {
	out := make([]ai.Model, 0, len(models))
	for _, m := range models {
		m.ID = langdockModelPrefix + m.ID
		out = append(out, m)
	}
	return out
}

// azureChatDeployments lists the deployments on the connection of the Azure
// key chat spends — the same key vendorKey loads, so every listed deployment
// is one that key's resource serves. None when the tenant has no Azure key.
func (h *Handler) azureChatDeployments(ctx context.Context, tenantID int64) ([]ai.Deployment, error) {
	tok, err := h.q.GetChatVendorToken(ctx, db.GetChatVendorTokenParams{TenantID: tenantID, Provider: ai.ProviderAzure})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := h.q.ListAIDeployments(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	return deploymentsOn(rows, tok.ConnectionID), nil
}
