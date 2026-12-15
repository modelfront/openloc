package extension_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"openloc/internal/reporoot"
)

// The shared build (pkg/extsdk/extension.mk) refuses a source manifest it
// cannot write this SDK's level into. TestExamples_BuildAndRun checks the
// level it writes.
func TestExtensionMk_RefusesSourceManifest(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a wasm module")
	}
	mk := reporoot.Join("pkg", "extsdk", "extension.mk")
	build := func(t *testing.T, manifest string) (string, error) {
		t.Helper()
		dir := t.TempDir()
		for name, body := range map[string]string{
			"go.mod":        "module x\n\ngo 1.26\n",
			"main.go":       "package main\n\nfunc main() {}\n",
			"manifest.json": manifest,
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("make", "-f", mk, "NAME=x", "SRCS=main.go")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	const head = "{\n  \"id\": \"x\",\n  \"version\": \"1.0.0\",\n"

	for name, c := range map[string]struct{ manifest, says string }{
		"a source manifest with sdk_level":  {head + "  \"api_version\": 1,\n  \"sdk_level\": 1,\n  \"capabilities\": []\n}\n", "remove sdk_level"},
		"api_version on no line of its own": {head + "  \"capabilities\": [], \"api_version\": 1\n}\n", "want one line"},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := build(t, c.manifest)
			if err == nil || !strings.Contains(out, c.says) {
				t.Errorf("make = %v, output %q; want a failure that says %q", err, out, c.says)
			}
		})
	}
}
