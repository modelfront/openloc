package extension_test

import (
	"crypto/ed25519"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openloc/internal/extension"
	"openloc/internal/extension/exttest"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsign"
)

// VerifyPinned passes a zip the Store signed with the pre-installed mark and
// refuses, naming the integration, each zip an install would refuse.
func TestVerifyPinned(t *testing.T) {
	svc := extension.NewService(nil, nil, nil, nil).
		WithTrustedKeys(map[string]ed25519.PublicKey{"store1": storeKey.Public().(ed25519.PublicKey)})
	id := apptest.MockExtensionID

	if err := svc.VerifyPinned(pinDir(t, id, "1.0.0", preinstalledZip(t, "1.0.0"))); err != nil {
		t.Fatalf("a pinned, Store-signed, pre-installed zip: %v", err)
	}

	cases := map[string]struct {
		dir  func() string
		want string
	}{
		"SHA-256 differs from the lock": {func() string {
			dir := pinDir(t, id, "1.0.0", preinstalledZip(t, "1.0.0"))
			if err := os.WriteFile(filepath.Join(dir, id+"-1.0.0.zip"), preinstalledZip(t, "1.0.1"), 0o644); err != nil {
				t.Fatal(err)
			}
			return dir
		}, "SHA-256 does not match"},
		"unsigned": {func() string { return pinDir(t, id, "1.0.0", exttest.Zip(t, nil)) },
			"not signed by a trusted Store key"},
		"signed by an unknown store key": {func() string {
			return pinDir(t, id, "1.0.0", exttest.SignedZip(t, "1.0.0", storeDev, edKey(43), extsign.Statement{Preinstalled: true}, "store1"))
		}, "signature"},
		"no pre-installed mark": {func() string {
			return pinDir(t, id, "1.0.0", exttest.SignedZip(t, "1.0.0", storeDev, storeKey, extsign.Statement{}, "store1"))
		}, "not mark the zip as pre-installed"},
		"version differs from the lock": {func() string {
			return pinDir(t, id, "1.0.1", preinstalledZip(t, "1.0.0"))
		}, "not what integrations.lock names"},
	}
	for name, c := range cases {
		err := svc.VerifyPinned(c.dir())
		if err == nil || !strings.Contains(err.Error(), id) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want one naming %s and %q", name, err, id, c.want)
		}
	}
}
