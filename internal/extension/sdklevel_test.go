package extension

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"openloc/pkg/extsdk"
)

// levelFiles are what an integration builds against or the host reads from
// it: the SDK and the host's side of the contract.
func levelFiles(t *testing.T) []string {
	t.Helper()
	sdk, err := filepath.Glob("../../pkg/extsdk/*.go")
	if err != nil {
		t.Fatal(err)
	}
	files := []string{"manifest.go", "manifest_cms.go", "hostfn.go"}
	for _, f := range sdk {
		if !strings.HasSuffix(f, "_test.go") {
			files = append(files, f)
		}
	}
	sort.Strings(files)
	return files
}

// A change to the SDK or the host's side of the contract fails until the
// digest file names it, so nobody forgets to ask whether extsdk.Level must
// go up.
func TestSDKLevel_Digest(t *testing.T) {
	h := sha256.New()
	for _, f := range levelFiles(t) {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(h, "%s\x00%d\x00", filepath.Base(f), len(b))
		h.Write(b)
	}
	want := fmt.Sprintf("%d %x\n", extsdk.Level, h.Sum(nil))
	got, err := os.ReadFile("testdata/sdk-level.txt")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("pkg/extsdk or the host's side of the contract (manifest*.go, hostfn.go) changed.\n"+
			"Can an integration use this? Then raise extsdk.Level first.\n"+
			"Then write this line into internal/extension/testdata/sdk-level.txt:\n%s", want)
	}
}

// An integration built for a newer SDK is refused before its module loads,
// with a reason a user can read, in a call and in an exchange.
func TestRuntime_RefusesNewerLevel(t *testing.T) {
	rt := NewRuntime(nil, nil)
	c := Call{
		TenantID: 1, Manifest: extsdk.Manifest{ID: "acme", SDKLevel: extsdk.Level + 1}, SHA256: "x", Function: extsdk.FuncTranslate,
		Wasm: func(context.Context) ([]byte, error) { t.Fatal("the module was loaded"); return nil, nil },
	}
	for name, err := range map[string]error{
		"invoke":   rt.Invoke(context.Background(), c, nil),
		"exchange": rt.Exchange(context.Background(), c, nil),
	} {
		var le *LevelError
		if !errors.As(err, &le) || le.Needs != extsdk.Level+1 {
			t.Errorf("%s: %v, want a *LevelError", name, err)
		}
		if msg, ok := Refusal(err); !ok || !strings.Contains(msg, "needs a newer OpenLoc") {
			t.Errorf("%s: Refusal = %q, %v", name, msg, ok)
		}
	}
}
