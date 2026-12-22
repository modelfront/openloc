package extsign

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"flag"
	"net/http"
	"os"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite testdata/contract.json")

// The Store (its own repository) keeps a copy of this package: it
// counter-signs what OpenLoc verifies. Both copies pin the same digest and
// signatures for fixed files and keys in testdata/contract.json, an identical
// file in both repositories, so the two can never sign differently.
func TestContract(t *testing.T) {
	seed := func(b byte) ed25519.PrivateKey {
		s := make([]byte, ed25519.SeedSize)
		for i := range s {
			s[i] = b
		}
		return ed25519.NewKeyFromSeed(s)
	}
	files := map[string][]byte{
		"manifest.json": []byte(`{"id":"acme-qe","version":"1.0.0"}`),
		"module.wasm":   []byte("\x00asm\x01\x00\x00\x00"),
		"icon.png":      []byte("png"),
	}
	digest, err := Digest(files)
	if err != nil {
		t.Fatal(err)
	}
	sig := Sign(digest, seed(1))
	st := Statement{ExtID: "acme-qe", Version: "1.0.0", Preinstalled: true, DeveloperName: "Acme Inc.",
		Listing: &Listing{Name: "Acme QE", Summary: "Scores translations.", Description: "Approves or rejects each segment.", Icon: []byte("png")}}
	if err := Countersign(&sig, digest, st, "store1", seed(2)); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(sig)
	if err != nil {
		t.Fatal(err)
	}
	pub := seed(2).Public().(ed25519.PublicKey)
	res, err := Verify(raw, digest, "acme-qe", "1.0.0", map[string]ed25519.PublicKey{"store1": pub})
	if err != nil {
		t.Fatal(err)
	}
	// A statement signed at a level from before Verified was the only one.
	old := map[string]Result{}
	for _, tier := range []string{tierOfficial, tierCommunity} {
		stmt, err := json.Marshal(Statement{ExtID: "acme-qe", Version: "1.0.0", Tier: tier, Digest: digest, DeveloperKey: sig.Developer.PublicKey})
		if err != nil {
			t.Fatal(err)
		}
		oldSig := Sign(digest, seed(1))
		oldSig.Marketplace = &MarketplaceSig{KeyID: "store1", Statement: base64.StdEncoding.EncodeToString(stmt),
			Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(seed(2), append([]byte(marketplacePrefix), stmt...)))}
		raw, err := json.Marshal(oldSig)
		if err != nil {
			t.Fatal(err)
		}
		if old[tier], err = Verify(raw, digest, "acme-qe", "1.0.0", map[string]ed25519.PublicKey{"store1": pub}); err != nil {
			t.Fatal(err)
		}
	}
	// A sync request from the Store to a server.
	knock := http.Header{}
	SignSyncRequest(knock, "openloc.example:8443", time.Unix(1700000000, 0), "store1", seed(2))
	if err := VerifySyncRequest(knock, "openloc.example:8443", time.Unix(1700000000, 0), map[string]ed25519.PublicKey{"store1": pub}); err != nil {
		t.Fatal(err)
	}
	got, err := json.MarshalIndent(map[string]any{
		"tiers":  Tiers,
		"digest": digest, "signature": sig, "verified": res, "old_levels": old,
		"sync_request": knock, "sync_skew_seconds": SyncSkew.Seconds(),
	}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if *update {
		if err := os.WriteFile("testdata/contract.json", got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("testdata/contract.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("the signature format changed; change it in the store repository too, then run go test -update and copy testdata/contract.json there.\ngot:\n%s", got)
	}
}
