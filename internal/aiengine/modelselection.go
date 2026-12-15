package aiengine

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"openloc/internal/ai"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/pkg/extsdk"
)

// ValidateModelSelection checks a {token, model, settings} triple — everything
// needed to reach a vendor with a configured model. It resolves the token to
// its vendor (tenant-scoped, so a foreign token id reads as "not found" rather
// than leaking), then applies the vendor's model catalog and that model's
// parameter whitelist (the same setting can be valid on one
// model of a vendor and a hard 400 on another).
//
// Returns the resolved vendor slug, whether the row is a reviewer (an
// integration that runs its own predict, with no prompt) and a client-safe
// message ("" = valid); err is the vendor's integration failing to check the
// settings. Callers get the vendor and the reviewer flag back instead of
// re-reading the token.
//
// An organization's own integration is a reviewer when its model is the
// integration's id and it lists qe or ape; with ai_engine it is otherwise a
// language model like a pre-installed one.
func ValidateModelSelection(
	ctx context.Context, q db.Querier, catalog *ai.Catalog,
	tenantID, tokenID int64, model string, settings map[string]any,
) (vendor string, reviewer bool, msg string, err error) {
	if tokenID <= 0 {
		return "", false, "a token is required", nil
	}
	tok, err := q.GetEngineVendorToken(ctx, db.GetEngineVendorTokenParams{ID: tokenID, TenantID: tenantID})
	if err != nil {
		return "", false, "token not found", nil
	}
	model = strings.TrimSpace(model)
	if extID, isExt := extension.IDFromProvider(tok.Provider); isExt {
		ext, err := q.GetExtension(ctx, db.GetExtensionParams{TenantID: tenantID, ExtID: extID})
		if err != nil {
			return tok.Provider, false, "custom provider " + extID + " is not added", nil
		}
		reviews := slices.Contains(ext.Capabilities, extsdk.CapabilityQE) || slices.Contains(ext.Capabilities, extsdk.CapabilityAPE)
		languageModel := slices.Contains(ext.Capabilities, extsdk.CapabilityAI)
		switch {
		case reviews && (model == extID || !languageModel):
			// A reviewer has no models and takes no LLM parameters; the
			// model names the integration.
			if model != extID {
				return tok.Provider, true, "a custom provider's model must be its id " + extID, nil
			}
			if len(settings) > 0 {
				return tok.Provider, true, "a custom provider takes no model settings", nil
			}
			return tok.Provider, true, "", nil
		case !languageModel:
			return tok.Provider, false, "custom provider " + extID + " cannot review translations", nil
		}
	}
	// An Azure model is a deployment the key's connection lists, and the
	// model it runs decides which settings are valid.
	base, err := ai.BaseModelFor(ctx, q, tenantID, tok.Provider, tok.ConnectionID, model)
	if err != nil {
		return tok.Provider, false, "deployment " + model + " is not listed on this key's Azure connection", nil
	}
	if tok.Provider != ai.ProviderAzure && !catalog.Valid(ctx, tenantID, tok.Provider, model) {
		return tok.Provider, false, "invalid model for provider " + tok.Provider, nil
	}
	msg, err = catalog.ValidateModelConfig(ctx, tenantID, tok.Provider, model, base, settings)
	return tok.Provider, false, msg, err
}

// SettingsBytes marshals a settings map for the jsonb column, normalizing nil
// and empty to "{}" so the column is never NULL or an empty byte slice.
func SettingsBytes(settings map[string]any) ([]byte, error) {
	if len(settings) == 0 {
		return []byte("{}"), nil
	}
	return json.Marshal(settings)
}
