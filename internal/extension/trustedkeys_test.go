package extension

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"testing"
)

func pubKey(t *testing.T) (ed25519.PublicKey, string) {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, base64.StdEncoding.EncodeToString(pub)
}

// The Store's key is pinned here: a changed or dropped key makes every
// server refuse the Store's integrations, so it changes only with the Store.
func TestBuiltinTrustedKeys_IsTheStoreKey(t *testing.T) {
	keys, err := TrustedKeys("")
	if err != nil {
		t.Fatalf("the compiled-in trusted key does not parse: %v", err)
	}
	want, _ := base64.StdEncoding.DecodeString("UdOpO57UkmXiL/FHvbm7kzHyiC0tg2NQOcf4ciQcPDU=")
	if len(keys) != 1 || !keys["openloc-store-1"].Equal(ed25519.PublicKey(want)) {
		t.Fatalf("built-in keys = %v, want only the Store's openloc-store-1", keys)
	}
}

func TestMergeTrustedKeys_EnvAddsAndOverrides(t *testing.T) {
	storeKey, storeB64 := pubKey(t)
	otherKey, otherB64 := pubKey(t)
	replaced, replacedB64 := pubKey(t)

	got, err := mergeTrustedKeys("store:"+storeB64, "")
	if err != nil || !got["store"].Equal(storeKey) || len(got) != 1 {
		t.Fatalf("built-in only: %v %v", got, err)
	}
	got, err = mergeTrustedKeys("store:"+storeB64, "other:"+otherB64)
	if err != nil || !got["store"].Equal(storeKey) || !got["other"].Equal(otherKey) {
		t.Fatalf("env adds a key: %v %v", got, err)
	}
	got, err = mergeTrustedKeys("store:"+storeB64, "store:"+replacedB64)
	if err != nil || !got["store"].Equal(replaced) || len(got) != 1 {
		t.Fatalf("env replaces the built-in key with the same id: %v %v", got, err)
	}
	if _, err := mergeTrustedKeys("store:"+storeB64, "broken"); err == nil {
		t.Fatal("a malformed env value is accepted")
	}
	if _, err := mergeTrustedKeys("broken", ""); err == nil {
		t.Fatal("a malformed built-in value is accepted")
	}
}
