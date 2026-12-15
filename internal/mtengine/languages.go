package mtengine

import (
	"context"
	"errors"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/mt"
)

// errNoKey is an engine whose provider needs a key it does not have yet: a
// normal state, so reading its list logs nothing.
var errNoKey = errors.New("the engine has no key")

// Languages reads MT engines' language lists: it reads an engine's key and
// asks its integration. The zero value reads no key and asks no integration,
// so every list is the provider's static table.
type Languages struct {
	Dec          Decryptor
	Integrations mt.Integrations
}

// Engine builds the engine whose language list is read. It takes none of the
// row's request options: a language list has none.
func (l Languages) Engine(ctx context.Context, tenantID int64, eng db.GetMTEngineCredentialRow) (mt.Engine, error) {
	apiKey, apiURL, err := Credential(eng, l.Dec)
	if err != nil {
		return nil, err
	}
	if NeedsKey(eng.EngineType) && apiKey == "" {
		return nil, errNoKey
	}
	return mt.NewIntegration(ctx, l.Integrations, tenantID, eng.EngineType, apiKey, apiURL, nil)
}

// Catalog is the engine's language list. An engine that cannot be built (no
// key yet, an unreadable key, its integration missing) gets its provider's
// static table: a settings page shows that rather than an error.
func (l Languages) Catalog(ctx context.Context, tenantID int64, eng db.GetMTEngineCredentialRow) mt.Catalog {
	e, err := l.Engine(ctx, tenantID, eng)
	if err != nil {
		if !errors.Is(err, errNoKey) {
			logging.Warn(ctx, err, "MT engine unavailable for a language list read",
				"mt-languages-credential-failed", logging.Engine(eng.EngineType))
		}
		return mt.StaticLanguages(eng.EngineType)
	}
	return mt.SupportedLanguages(ctx, e)
}
