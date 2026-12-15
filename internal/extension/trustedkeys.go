package extension

import (
	"crypto/ed25519"
	"fmt"
	"maps"

	"openloc/pkg/extsign"
)

// BuiltinTrustedKeys is the Store key every server trusts, in the
// EXTENSION_TRUSTED_KEYS format ("<key_id>:<base64 public key>"): the public
// half of the key the OpenLoc Integration Store signs with, as its
// /v1/signing-key publishes it. EXTENSION_TRUSTED_KEYS adds keys or replaces
// it for a test store.
var BuiltinTrustedKeys = "openloc-store-1:UdOpO57UkmXiL/FHvbm7kzHyiC0tg2NQOcf4ciQcPDU="

// TrustedKeys is the built-in keys plus EXTENSION_TRUSTED_KEYS. The setting
// adds keys, and an entry with a built-in key id replaces that key.
func TrustedKeys(env string) (map[string]ed25519.PublicKey, error) {
	return mergeTrustedKeys(BuiltinTrustedKeys, env)
}

func mergeTrustedKeys(builtin, env string) (map[string]ed25519.PublicKey, error) {
	out, err := extsign.ParseTrustedKeys(builtin)
	if err != nil {
		return nil, fmt.Errorf("built-in trusted key: %w", err)
	}
	extra, err := extsign.ParseTrustedKeys(env)
	if err != nil {
		return nil, err
	}
	maps.Copy(out, extra)
	return out, nil
}
