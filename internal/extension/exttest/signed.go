package exttest

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"testing"

	"openloc/pkg/extsign"
)

// SignedZip is the mockqe zip at version, signed by dev and counter-signed
// by mp under keyID with st (its id and version are filled in), as the
// Store serves an approved version. st.Tier may name an old
// level (see Countersign).
func SignedZip(t testing.TB, version string, dev, mp ed25519.PrivateKey, st extsign.Statement, keyID string) []byte {
	t.Helper()
	return SignedZipOf(t, Manifest(t), Wasm(t), version, dev, mp, st, keyID)
}

// SignedZipOf is SignedZip for another module and manifest.
func SignedZipOf(t testing.TB, manifestJSON, wasm []byte, version string, dev, mp ed25519.PrivateKey, st extsign.Statement, keyID string) []byte {
	t.Helper()
	var manifest map[string]any
	if err := json.Unmarshal(manifestJSON, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["version"] = version
	mj, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"manifest.json": mj, "extension.wasm": wasm}
	digest, err := extsign.Digest(files)
	if err != nil {
		t.Fatal(err)
	}
	sig := extsign.Sign(digest, dev)
	st.ExtID, _ = manifest["id"].(string)
	st.Version = version
	Countersign(t, &sig, digest, st, keyID, mp)
	zip, err := extsign.WriteZip(files, sig)
	if err != nil {
		t.Fatal(err)
	}
	return zip
}

// Countersign adds st to sig like extsign.Countersign. A tier other than
// empty or verified is an old level ("official", "community"), signed by
// hand as the store did before Verified was the only one.
func Countersign(t testing.TB, sig *extsign.Signature, digest string, st extsign.Statement, keyID string, mp ed25519.PrivateKey) {
	t.Helper()
	if st.Tier == "" || st.Tier == extsign.TierVerified {
		if err := extsign.Countersign(sig, digest, st, keyID, mp); err != nil {
			t.Fatal(err)
		}
		return
	}
	st.Digest, st.DeveloperKey = digest, sig.Developer.PublicKey
	stmt, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	sig.Marketplace = &extsign.MarketplaceSig{
		KeyID:     keyID,
		Statement: base64.StdEncoding.EncodeToString(stmt),
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(mp, append([]byte("openloc-marketplace-v1\n"), stmt...))),
	}
}
