package ai

import (
	"context"
	"errors"
	"strings"

	"openloc/internal/extension"
	"openloc/pkg/extsdk"
)

// The catalog's models come from the vendors' integrations: models lists what
// a key reaches, or for Azure what the declared deployments run, with each
// model's parameters and whether it takes a reply schema. The checks a model's
// settings need beyond their types and ranges are the integration's too
// (check_settings), and so is the live check of a new key (check_key).

// errNoEngines means the server runs without integrations (no usable AI
// secrets key), so no AI vendor can be reached.
var errNoEngines = errors.New("AI integrations are not configured")

// maxBaseModels caps the kept Azure base-model entries. The names are what
// admins type, so the set is open; past the cap it starts over.
const maxBaseModels = 512

// listFor reads the models one key reaches at provider.
func (c *Catalog) listFor(ctx context.Context, tenantID int64, provider string, cred Credential) ([]Model, error) {
	ms, err := c.engines.Models(ctx, tenantID, provider, engineKey(cred.APIKey, cred.BaseURL), nil)
	if err != nil {
		return nil, err
	}
	out := make([]Model, 0, len(ms))
	for _, m := range ms {
		out = append(out, modelFrom(m))
	}
	return out, nil
}

// modelFrom is an integration's model in the core's types, with the batch
// limits after the model's own parameters: they never reach the vendor, so no
// model can reject them.
func modelFrom(m extsdk.Model) Model {
	label := m.Label
	if label == "" {
		label = m.ID
	}
	return Model{
		ID: m.ID, Label: label,
		Params:     append(ParamsFrom(m.Params), batchParams...),
		structured: m.StructuredOutput,
		deprecated: m.Deprecated,
	}
}

func engineKey(apiKey, baseURL string) extension.EngineKey {
	return extension.EngineKey{Token: apiKey, BaseURL: baseURL, KeyHint: keyHint(apiKey)}
}

// Deployments is an Azure connection's deployments as selectable models, in
// the order given. A deployment whose base model the integration does not take
// is left out. Each base model's entry is kept, so a page that lists the same
// connections again asks the integration nothing.
func (c *Catalog) Deployments(ctx context.Context, tenantID int64, ds []Deployment) ([]Model, error) {
	byBase, err := c.baseModels(ctx, tenantID, ds)
	if err != nil {
		return nil, err
	}
	out := make([]Model, 0, len(ds))
	for _, d := range ds {
		if m, ok := byBase[d.BaseModel]; ok {
			m.ID, m.Label = d.Name, d.Name+" ("+d.BaseModel+")"
			out = append(out, m)
		}
	}
	return out, nil
}

// baseModels returns the model entry of every base model in ds the Azure
// integration takes, asking it only for the ones not kept yet.
func (c *Catalog) baseModels(ctx context.Context, tenantID int64, ds []Deployment) (map[string]Model, error) {
	out := make(map[string]Model, len(ds))
	var missing []extsdk.Deployment
	c.mu.RLock()
	for _, d := range ds {
		if m, ok := c.bases[d.BaseModel]; ok {
			out[d.BaseModel] = m
		} else if _, asked := out[d.BaseModel]; !asked {
			missing = append(missing, extsdk.Deployment{Name: d.BaseModel, BaseModel: d.BaseModel})
		}
	}
	c.mu.RUnlock()
	if len(missing) == 0 {
		return out, nil
	}
	if c.engines == nil {
		return nil, errNoEngines
	}
	ms, err := c.engines.Models(ctx, tenantID, ProviderAzure, extension.EngineKey{}, dedupe(missing))
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.bases)+len(ms) > maxBaseModels {
		clear(c.bases)
	}
	for _, m := range ms {
		model := modelFrom(m)
		c.bases[m.ID] = model
		out[m.ID] = model
	}
	return out, nil
}

func dedupe(ds []extsdk.Deployment) []extsdk.Deployment {
	seen := make(map[string]bool, len(ds))
	out := ds[:0]
	for _, d := range ds {
		if !seen[d.Name] {
			seen[d.Name] = true
			out = append(out, d)
		}
	}
	return out
}

// Model returns the entry of model at provider for tenantID; for Azure, of the
// deployment running baseModel. ok is false when no list is known or the list
// does not have the model.
func (c *Catalog) Model(ctx context.Context, tenantID int64, provider, model, baseModel string) (Model, bool) {
	if provider == ProviderAzure {
		ms, err := c.Deployments(ctx, tenantID, []Deployment{{Name: model, BaseModel: baseModel}})
		if err != nil || len(ms) == 0 {
			return Model{}, false
		}
		return ms[0], true
	}
	for _, m := range c.full(ctx, tenantID, provider) {
		if m.ID == model {
			return m, true
		}
	}
	return Model{}, false
}

// SchemaEnforced reports whether the model takes the answer's JSON schema. A
// model the list does not know gets the prose contract too: the schema still
// travels, and the integration drops it for a model that takes none, so the
// prose is what keeps the reply's shape then.
func (c *Catalog) SchemaEnforced(ctx context.Context, tenantID int64, provider, model, baseModel string) bool {
	m, ok := c.Model(ctx, tenantID, provider, model, baseModel)
	return ok && m.structured
}

// ProviderOf is the first provider whose model list for tenantID has model,
// "" when none does. Azure is not searched: its models are a connection's
// deployments.
func (c *Catalog) ProviderOf(ctx context.Context, tenantID int64, model string) string {
	for _, p := range KnownProviders {
		if !HasModelList(p) {
			continue
		}
		for _, m := range c.full(ctx, tenantID, p) {
			if m.ID == model {
				return p
			}
		}
	}
	return ""
}

// ValidateModelConfig checks an engine row's settings against the model: the
// parameters' types and ranges, unknown keys refused, then the combinations
// the integration refuses. Returns a client-safe message ("" = valid); a
// nil/empty config is always valid. With no list known, only the batch limits
// are checked here: an id that cannot be proven wrong is not refused either
// (Valid).
func (c *Catalog) ValidateModelConfig(ctx context.Context, tenantID int64, provider, model, baseModel string, cfg map[string]any) (string, error) {
	if len(cfg) == 0 {
		return "", nil
	}
	if m, ok := c.Model(ctx, tenantID, provider, model, baseModel); ok {
		// Name the model, not just the vendor: "temperature isn't supported" is
		// baffling until you know it's this model that dropped it.
		if msg := ValidateParams(m.Params, cfg, m.Label+" model"); msg != "" {
			return msg, nil
		}
	} else if msg := ValidateParams(batchParams, Settings(cfg).batchOnly(), "engine"); msg != "" {
		return msg, nil
	}
	if c.engines == nil {
		// A server without integrations runs no AI engine; the check stops at
		// types and ranges.
		return "", nil
	}
	return c.engines.CheckSettings(ctx, tenantID, provider, strings.TrimSpace(model), baseModel, Settings(cfg).wire())
}

// CheckKey checks a key that is not saved yet with the vendor, through its
// integration.
func (c *Catalog) CheckKey(ctx context.Context, tenantID int64, provider, apiKey, baseURL string) error {
	if c.engines == nil {
		return errNoEngines
	}
	return c.engines.CheckEngineKey(ctx, tenantID, provider, engineKey(apiKey, baseURL))
}

// KeyModels is what Models would answer for a key that is not saved yet, read
// from the vendor and not kept.
func (c *Catalog) KeyModels(ctx context.Context, tenantID int64, provider, apiKey, baseURL string) ([]Model, error) {
	if c.engines == nil {
		return nil, errNoEngines
	}
	full, err := c.listFor(ctx, tenantID, provider, Credential{APIKey: apiKey, BaseURL: baseURL})
	if err != nil {
		return nil, err
	}
	return c.offered(provider, full), nil
}

// listsWithoutCall reports whether provider's model list for a key on
// baseURL comes from a fixed table with no vendor call: OpenAI on an Azure
// endpoint. Such a list says nothing about the key.
func listsWithoutCall(provider, baseURL string) bool {
	return provider == ProviderOpenAI && IsAzureEndpoint(baseURL)
}
