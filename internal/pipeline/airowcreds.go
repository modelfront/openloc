package pipeline

import (
	"context"
	"fmt"
	"strings"

	"openloc/internal/ai"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/trialcredit"
)

// rowCredentials is what an AI engine's row calls its model with.
type rowCredentials struct {
	provider string
	model    string
	// baseModel is the model behind an Azure deployment, "" otherwise.
	baseModel string
	apiKey    string
	// baseURL is the key's connection; "" = the vendor's public API.
	baseURL string
	// use names the key for its status; zero on the trial AI credit.
	use ai.KeyUse
}

// rowCredentials reads the key, the endpoint and the model of a row. A row on
// the trial AI credit has no key to read.
func (s *Service) rowCredentials(ctx context.Context, tenantID int64, row db.AiEngineRow) (rowCredentials, error) {
	if row.TokenID == nil {
		if row.Provider != nil && *row.Provider == trialcredit.Provider {
			return rowCredentials{provider: trialcredit.Provider, model: trialcredit.Provider}, nil
		}
		return rowCredentials{}, fmt.Errorf("AI engine row %d has no model configured", row.ID)
	}
	tok, err := s.queries.GetEngineVendorToken(ctx, db.GetEngineVendorTokenParams{ID: *row.TokenID, TenantID: tenantID})
	if err != nil {
		return rowCredentials{}, fmt.Errorf("load token %d: %w", *row.TokenID, err)
	}
	c := rowCredentials{
		provider: strings.TrimSpace(tok.Provider),
		model:    strings.TrimSpace(row.Model),
		baseURL:  strings.TrimSpace(tok.BaseUrl),
		use:      ai.KeyUse{TenantID: tenantID, TokenID: tok.ID, Ciphertext: tok.ApiKeyEncrypted},
	}
	if c.baseModel, err = ai.BaseModelFor(ctx, s.queries, tenantID, c.provider, tok.ConnectionID, c.model); err != nil {
		return rowCredentials{}, fmt.Errorf("resolve model: %w", err)
	}
	if c.apiKey, err = s.aiDecryptor.Decrypt(tok.ApiKeyEncrypted); err != nil {
		return rowCredentials{}, fmt.Errorf("decrypt provider %q key: %w", c.provider, err)
	}
	return c, nil
}
