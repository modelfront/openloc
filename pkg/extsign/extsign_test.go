package extsign_test

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"openloc/pkg/extsign"
)

func key(t *testing.T, seed byte) ed25519.PrivateKey {
	t.Helper()
	return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize))
}

func pub(k ed25519.PrivateKey) string {
	return base64.StdEncoding.EncodeToString(k.Public().(ed25519.PublicKey))
}

func pkgFiles() map[string][]byte {
	return map[string][]byte{
		"manifest.json":  []byte(`{"id":"acme","version":"1.0.0"}`),
		"extension.wasm": []byte("\x00asm\x01\x00\x00\x00"),
	}
}

func digest(t *testing.T, files map[string][]byte) string {
	t.Helper()
	d, err := extsign.Digest(files)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// signed returns files and signature.json bytes, counter-signed when mp is set.
func signed(t *testing.T, dev ed25519.PrivateKey, mp ed25519.PrivateKey) (map[string][]byte, []byte) {
	t.Helper()
	return signedWith(t, dev, mp, extsign.Statement{ExtID: "acme", Version: "1.0.0"})
}

func signedWith(t *testing.T, dev ed25519.PrivateKey, mp ed25519.PrivateKey, st extsign.Statement) (map[string][]byte, []byte) {
	t.Helper()
	files := pkgFiles()
	d := digest(t, files)
	sig := extsign.Sign(d, dev)
	if mp != nil {
		if err := extsign.Countersign(&sig, d, st, "mp1", mp); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := json.Marshal(sig)
	if err != nil {
		t.Fatal(err)
	}
	return files, raw
}

func TestVerify_Unsigned(t *testing.T) {
	res, err := extsign.Verify(nil, digest(t, pkgFiles()), "acme", "1.0.0", nil)
	if err != nil || res.Tier != extsign.TierSideloaded || res.DeveloperKey != "" {
		t.Fatalf("got %+v, %v; want sideloaded, no key", res, err)
	}
}

func TestVerify_DeveloperOnlyIsSideloadedWithKey(t *testing.T) {
	dev := key(t, 1)
	files, raw := signed(t, dev, nil)
	res, err := extsign.Verify(raw, digest(t, files), "acme", "1.0.0", nil)
	if err != nil || res.Tier != extsign.TierSideloaded || res.DeveloperKey != pub(dev) {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestVerify_TrustedCountersignGivesTier(t *testing.T) {
	dev, mp := key(t, 1), key(t, 2)
	files, raw := signed(t, dev, mp)
	trusted := map[string]ed25519.PublicKey{"mp1": mp.Public().(ed25519.PublicKey)}
	res, err := extsign.Verify(raw, digest(t, files), "acme", "1.0.0", trusted)
	if err != nil || res.Tier != extsign.TierVerified || res.DeveloperKey != pub(dev) || !res.Marketplace {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestVerify_StatementCarriesMarkNameAndListing(t *testing.T) {
	dev, mp := key(t, 1), key(t, 2)
	listing := &extsign.Listing{Name: "Acme QE", Summary: "Scores translations.", Description: "Longer words.", Icon: []byte("png")}
	files, raw := signedWith(t, dev, mp, extsign.Statement{ExtID: "acme", Version: "1.0.0", Preinstalled: true, DeveloperName: "Acme Inc.", Listing: listing})
	trusted := map[string]ed25519.PublicKey{"mp1": mp.Public().(ed25519.PublicKey)}
	res, err := extsign.Verify(raw, digest(t, files), "acme", "1.0.0", trusted)
	if err != nil || !res.Preinstalled || res.DeveloperName != "Acme Inc." || !reflect.DeepEqual(res.Listing, listing) {
		t.Fatalf("got %+v, %v", res, err)
	}
	// A statement signed before listings has none.
	files, raw = signedWith(t, dev, mp, extsign.Statement{ExtID: "acme", Version: "1.0.0"})
	if res, err := extsign.Verify(raw, digest(t, files), "acme", "1.0.0", trusted); err != nil || res.Listing != nil {
		t.Fatalf("without a listing: %+v, %v", res, err)
	}
}

// oldStatement signs a statement of a level from before Verified was the only
// one, as the store did then.
func oldStatement(t *testing.T, dev, mp ed25519.PrivateKey, tier string) (string, []byte) {
	t.Helper()
	d := digest(t, pkgFiles())
	stmt, err := json.Marshal(extsign.Statement{ExtID: "acme", Version: "1.0.0", Tier: tier, Digest: d, DeveloperKey: pub(dev)})
	if err != nil {
		t.Fatal(err)
	}
	sig := extsign.Sign(d, dev)
	sig.Marketplace = &extsign.MarketplaceSig{KeyID: "mp1", Statement: base64.StdEncoding.EncodeToString(stmt),
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(mp, append([]byte("openloc-marketplace-v1\n"), stmt...)))}
	raw, err := json.Marshal(sig)
	if err != nil {
		t.Fatal(err)
	}
	return d, raw
}

func TestVerify_OldLevels(t *testing.T) {
	dev, mp := key(t, 1), key(t, 2)
	trusted := map[string]ed25519.PublicKey{"mp1": mp.Public().(ed25519.PublicKey)}
	for tier, want := range map[string]string{"official": extsign.TierVerified, "community": extsign.TierSideloaded} {
		d, raw := oldStatement(t, dev, mp, tier)
		res, err := extsign.Verify(raw, d, "acme", "1.0.0", trusted)
		if err != nil || res.Tier != want || !res.Marketplace {
			t.Errorf("%s: got %+v, %v; want %s from the store", tier, res, err, want)
		}
	}
	d, raw := oldStatement(t, dev, mp, "gold")
	if _, err := extsign.Verify(raw, d, "acme", "1.0.0", trusted); !errors.Is(err, extsign.ErrInvalid) {
		t.Fatalf("unknown level: err = %v, want ErrInvalid", err)
	}
}

func TestVerify_UnknownMarketplaceKeyIsIgnored(t *testing.T) {
	dev, mp := key(t, 1), key(t, 2)
	files, raw := signed(t, dev, mp)
	res, err := extsign.Verify(raw, digest(t, files), "acme", "1.0.0", nil)
	if err != nil || res.Tier != extsign.TierSideloaded {
		t.Fatalf("got %+v, %v; want sideloaded", res, err)
	}
}

func TestVerify_WrongMarketplaceKeyUnderTrustedID(t *testing.T) {
	dev, mp, other := key(t, 1), key(t, 2), key(t, 3)
	files, raw := signed(t, dev, other)
	trusted := map[string]ed25519.PublicKey{"mp1": mp.Public().(ed25519.PublicKey)}
	_, err := extsign.Verify(raw, digest(t, files), "acme", "1.0.0", trusted)
	if !errors.Is(err, extsign.ErrInvalid) {
		t.Fatalf("err = %v, want ErrInvalid", err)
	}
}

func TestVerify_ChangedOrAddedEntryFails(t *testing.T) {
	dev := key(t, 1)
	for name, mutate := range map[string]func(map[string][]byte){
		"changed wasm": func(f map[string][]byte) { f["extension.wasm"] = []byte("\x00asm\x01\x00\x00\x01") },
		"changed manifest": func(f map[string][]byte) {
			f["manifest.json"] = []byte(`{"id":"acme","version":"1.0.0","allowed_hosts":["evil.example.com"]}`)
		},
		"added file": func(f map[string][]byte) { f["extra.txt"] = []byte("x") },
	} {
		t.Run(name, func(t *testing.T) {
			files, raw := signed(t, dev, nil)
			mutate(files)
			_, err := extsign.Verify(raw, digest(t, files), "acme", "1.0.0", nil)
			if !errors.Is(err, extsign.ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestVerify_StatementMustMatchPackage(t *testing.T) {
	dev, mp := key(t, 1), key(t, 2)
	trusted := map[string]ed25519.PublicKey{"mp1": mp.Public().(ed25519.PublicKey)}
	files, raw := signed(t, dev, mp)
	if _, err := extsign.Verify(raw, digest(t, files), "acme", "2.0.0", trusted); !errors.Is(err, extsign.ErrInvalid) {
		t.Fatalf("other version: err = %v, want ErrInvalid", err)
	}
	if _, err := extsign.Verify(raw, digest(t, files), "other", "1.0.0", trusted); !errors.Is(err, extsign.ErrInvalid) {
		t.Fatalf("other id: err = %v, want ErrInvalid", err)
	}
}

// A statement for one developer cannot be moved onto another developer's
// signature of the same contents.
func TestVerify_StatementBoundToDeveloperKey(t *testing.T) {
	dev, mallory, mp := key(t, 1), key(t, 4), key(t, 2)
	trusted := map[string]ed25519.PublicKey{"mp1": mp.Public().(ed25519.PublicKey)}
	files, raw := signed(t, dev, mp)
	var sig extsign.Signature
	if err := json.Unmarshal(raw, &sig); err != nil {
		t.Fatal(err)
	}
	sig.Developer = extsign.Sign(digest(t, files), mallory).Developer
	swapped, _ := json.Marshal(sig)
	if _, err := extsign.Verify(swapped, digest(t, files), "acme", "1.0.0", trusted); !errors.Is(err, extsign.ErrInvalid) {
		t.Fatalf("err = %v, want ErrInvalid", err)
	}
}

// A marketplace key that also signs as a developer cannot make its developer
// signature pass as a marketplace signature: the two use different prefixes.
func TestVerify_DeveloperSignatureIsNotAStatement(t *testing.T) {
	mp := key(t, 2)
	files := pkgFiles()
	d := digest(t, files)
	stmt, err := json.Marshal(extsign.Statement{
		ExtID: "acme", Version: "1.0.0", Tier: extsign.TierVerified, Digest: d, DeveloperKey: pub(mp),
	})
	if err != nil {
		t.Fatal(err)
	}
	sig := extsign.Signature{Developer: extsign.Sign(d, mp).Developer, Marketplace: &extsign.MarketplaceSig{
		KeyID:     "mp1",
		Statement: base64.StdEncoding.EncodeToString(stmt),
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(mp, append([]byte("openloc-extension-v1\n"), stmt...))),
	}}
	raw, _ := json.Marshal(sig)
	trusted := map[string]ed25519.PublicKey{"mp1": mp.Public().(ed25519.PublicKey)}
	_, err = extsign.Verify(raw, d, "acme", "1.0.0", trusted)
	if !errors.Is(err, extsign.ErrInvalid) || !strings.Contains(err.Error(), "marketplace signature does not match") {
		t.Fatalf("err = %v, want the marketplace signature refused", err)
	}
}

func TestDigest_RefusesNewlineInName(t *testing.T) {
	if _, err := extsign.Digest(map[string][]byte{"a\nb": nil}); err == nil {
		t.Fatal("a name with a newline was accepted")
	}
}

func TestReadFiles_RefusesDuplicateNames(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, body := range []string{"one", "two"} {
		w, err := zw.Create("manifest.json")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	_, err := extsign.ReadFiles(buf.Bytes(), extsign.Limits{PerFile: 1 << 20, Total: 1 << 20})
	if err == nil || !strings.Contains(err.Error(), "twice") {
		t.Fatalf("err = %v, want duplicate refused", err)
	}
}

func TestReadFiles_RefusesTotalOverLimit(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range []string{"a", "b", "c"} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(bytes.Repeat([]byte("x"), 400<<10)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	lim := extsign.Limits{PerFile: 512 << 10, Total: 1 << 20}
	if _, err := extsign.ReadFiles(buf.Bytes(), lim); err == nil || !strings.Contains(err.Error(), "unpacks to more than 1 MB") {
		t.Fatalf("err = %v, want the total refused", err)
	}
	lim.Total = 2 << 20
	if files, err := extsign.ReadFiles(buf.Bytes(), lim); err != nil || len(files) != 3 {
		t.Fatalf("under the total: %d files, err = %v", len(files), err)
	}
}

func TestWriteZip_RoundTripsAndIsStable(t *testing.T) {
	files := pkgFiles()
	sig := extsign.Sign(digest(t, files), key(t, 1))
	a, err := extsign.WriteZip(files, sig)
	if err != nil {
		t.Fatal(err)
	}
	b, err := extsign.WriteZip(files, sig)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("the same input wrote different bytes")
	}
	got, err := extsign.ReadFiles(a, extsign.Limits{PerFile: 1 << 20, Total: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	if digest(t, got) != digest(t, files) {
		t.Fatal("signature.json changed the digest")
	}
	if _, err := extsign.Verify(got[extsign.SignatureFile], digest(t, got), "acme", "1.0.0", nil); err != nil {
		t.Fatalf("written zip does not verify: %v", err)
	}
}

func TestParseTrustedKeys(t *testing.T) {
	k := pub(key(t, 2))
	got, err := extsign.ParseTrustedKeys(" mp1:" + k + " , ")
	if err != nil || len(got) != 1 || got["mp1"] == nil {
		t.Fatalf("got %v, %v", got, err)
	}
	for _, bad := range []string{"nokey", "mp1:notbase64!", "mp1:" + k + ",mp1:" + k, ":" + k} {
		if _, err := extsign.ParseTrustedKeys(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}
