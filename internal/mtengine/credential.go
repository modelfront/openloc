package mtengine

import (
	"fmt"

	"openloc/internal/ai"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/mtdefaults"
	"openloc/internal/ptr"
)

// Decryptor decrypts a stored provider key (implemented by *secrets.Encryptor).
type Decryptor interface {
	Decrypt(encoded string) (string, error)
}

// Credential resolves the key and base URL an engine authenticates with.
//
// Two storage shapes, and reading either one alone is wrong for the other. A
// provider engine names a vendor token and leaves `mt_engines.api_key` NULL, so
// the column is empty for every DeepL and Google row. A deployment row carries
// the column and no token. Anything that reads a catalog needs this, not the
// column: an engine handed an empty key falls back to the static table, and a
// static table refuses nothing.
//
// A mock row with no address (created before the mock had one) reaches this
// server's own mock vendor, where the mock is available.
func Credential(eng db.GetMTEngineCredentialRow, d Decryptor) (apiKey, apiURL string, err error) {
	if eng.TokenID == nil {
		apiURL = ptr.Deref(eng.ApiUrl)
		if apiURL == "" && eng.EngineType == mtdefaults.TypeMock && mtdefaults.MockAvailable() {
			apiURL = mtdefaults.MockURL()
		}
		return ptr.Deref(eng.ApiKey), apiURL, nil
	}
	if eng.TokenKeyEncrypted == nil {
		return "", "", fmt.Errorf("key %d no longer exists", *eng.TokenID)
	}
	if d == nil {
		return "", "", fmt.Errorf("no decryptor wired")
	}
	plain, decErr := d.Decrypt(*eng.TokenKeyEncrypted)
	if decErr != nil {
		return "", "", fmt.Errorf("decrypt key %d: %w", *eng.TokenID, decErr)
	}
	return plain, ptr.Deref(eng.TokenBaseUrl), nil
}

// KeyUse names the stored key an engine spends, for recording what its
// provider says about it. Zero for a deployment engine, which spends none.
func KeyUse(tenantID int64, eng db.GetMTEngineCredentialRow) ai.KeyUse {
	if eng.TokenID == nil || eng.TokenKeyEncrypted == nil {
		return ai.KeyUse{}
	}
	return ai.KeyUse{TenantID: tenantID, TokenID: *eng.TokenID, Ciphertext: *eng.TokenKeyEncrypted}
}
