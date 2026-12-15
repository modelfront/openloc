// Package exttest builds the test extensions in internal/extension/testdata
// (mockqe, a QE+APE vendor; mockcms, a content connector; mockmt, a machine
// translation engine; mockai, a language model; mock, the mock MT engine
// installed outside production) for tests in any package.
package exttest

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"openloc/internal/reporoot"
)

// mock is one test extension under internal/extension/testdata, built
// once per process.
type mock struct {
	dir      string
	once     sync.Once
	wasm     []byte
	manifest []byte
	err      error
}

var (
	mockQE  = &mock{dir: "mockqe"}
	mockCMS = &mock{dir: "mockcms"}
	mockMT  = &mock{dir: "mockmt"}
	mockAI  = &mock{dir: "mockai"}
	// mockEngine is not named mock: that is the type.
	mockEngine = &mock{dir: "mock"}
)

// testdataDir is internal/extension/testdata next to this package.
func testdataDir() string {
	return reporoot.Join("internal", "extension", "testdata")
}

// build compiles the mock. The module is cached in the user cache dir by a
// digest of its sources and the SDK, so reruns skip the build.
func (m *mock) build() {
	dir := filepath.Join(testdataDir(), m.dir)
	m.manifest, m.err = os.ReadFile(filepath.Join(dir, "manifest.json"))
	if m.err != nil {
		return
	}
	sdk, err := filepath.Glob(filepath.Join(dir, "..", "..", "..", "..", "pkg", "extsdk", "*.go"))
	if err != nil {
		m.err = err
		return
	}
	h := sha256.New()
	for _, f := range append([]string{filepath.Join(dir, "main.go")}, sdk...) {
		b, err := os.ReadFile(f)
		if err != nil {
			m.err = err
			return
		}
		h.Write(b)
	}
	h.Write([]byte(runtime.Version()))
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		cacheDir = os.TempDir()
	}
	out := filepath.Join(cacheDir, "openloc-exttest", m.dir+"-"+hex.EncodeToString(h.Sum(nil))[:16]+".wasm")
	if b, err := os.ReadFile(out); err == nil {
		m.wasm = b
		return
	}
	if m.err = os.MkdirAll(filepath.Dir(out), 0o755); m.err != nil {
		return
	}
	// Test binaries of several packages build the same mock at once: each
	// writes its own temporary file and renames it over out, so the last
	// rename wins with the same bytes.
	f, err := os.CreateTemp(filepath.Dir(out), filepath.Base(out)+".*.tmp")
	if err != nil {
		m.err = err
		return
	}
	tmp := f.Name()
	defer os.Remove(tmp) // a no-op once renamed
	if m.err = f.Close(); m.err != nil {
		return
	}
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", tmp, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
	if b, err := cmd.CombinedOutput(); err != nil {
		m.err = fmt.Errorf("%w: %s", err, b)
		return
	}
	if m.err = os.Rename(tmp, out); m.err != nil {
		return
	}
	m.wasm, m.err = os.ReadFile(out)
}

func (m *mock) get(t testing.TB) (wasm, manifest []byte) {
	t.Helper()
	m.once.Do(m.build)
	if m.err != nil {
		t.Fatalf("build %s: %v", m.dir, m.err)
	}
	return m.wasm, m.manifest
}

// Wasm returns the compiled mock QE module.
func Wasm(t testing.TB) []byte {
	t.Helper()
	w, _ := mockQE.get(t)
	return w
}

// Manifest returns mockqe's manifest.json.
func Manifest(t testing.TB) []byte {
	t.Helper()
	_, m := mockQE.get(t)
	return m
}

// ConnectorZip returns the mock content connector's zip
// (internal/extension/testdata/mockcms).
func ConnectorZip(t testing.TB) []byte {
	t.Helper()
	w, m := mockCMS.get(t)
	return ZipFiles(t, map[string][]byte{"manifest.json": m, "extension.wasm": w})
}

// ConnectorParts returns the mock content connector's module and manifest,
// for a zip signed with SignedZipOf.
func ConnectorParts(t testing.TB) (wasm, manifest []byte) {
	t.Helper()
	return mockCMS.get(t)
}

// ConnectorZipWithout is ConnectorZip with one setting dropped from the
// manifest.
func ConnectorZipWithout(t testing.TB, settingKey string) []byte {
	t.Helper()
	w, m := mockCMS.get(t)
	return ZipFiles(t, map[string][]byte{"manifest.json": WithoutSetting(t, m, settingKey), "extension.wasm": w})
}

// ConnectorZipWith is ConnectorZip with its manifest changed by edit, which
// gets the decoded manifest.json.
func ConnectorZipWith(t testing.TB, edit func(m map[string]any)) []byte {
	t.Helper()
	w, raw := mockCMS.get(t)
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	edit(m)
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("encode manifest: %v", err)
	}
	return ZipFiles(t, map[string][]byte{"manifest.json": out, "extension.wasm": w})
}

// WithoutSetting returns manifestJSON with the setting settingKey removed.
func WithoutSetting(t testing.TB, manifestJSON []byte, settingKey string) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(manifestJSON, &m); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	settings, _ := m["settings"].([]any)
	kept := make([]any, 0, len(settings))
	for _, s := range settings {
		if sm, ok := s.(map[string]any); !ok || sm["key"] != settingKey {
			kept = append(kept, s)
		}
	}
	m["settings"] = kept
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("encode manifest: %v", err)
	}
	return out
}

// Zip returns an extension zip with the given manifest (nil = mockqe's own).
func Zip(t testing.TB, manifestJSON []byte) []byte { return mockQE.zip(t, manifestJSON) }

func (m *mock) zip(t testing.TB, manifestJSON []byte) []byte {
	t.Helper()
	w, own := m.get(t)
	if manifestJSON == nil {
		manifestJSON = own
	}
	return ZipFiles(t, map[string][]byte{"manifest.json": manifestJSON, "extension.wasm": w})
}

// MTWasm returns the compiled mock MT module.
func MTWasm(t testing.TB) []byte {
	t.Helper()
	w, _ := mockMT.get(t)
	return w
}

// MTManifest returns mockmt's manifest.json.
func MTManifest(t testing.TB) []byte {
	t.Helper()
	_, m := mockMT.get(t)
	return m
}

// MTZip returns the mock MT extension's zip with the given manifest (nil =
// its own).
func MTZip(t testing.TB, manifestJSON []byte) []byte { return mockMT.zip(t, manifestJSON) }

// MockEngineWasm returns the compiled mock MT engine (testdata/mock), the
// integration behind the "mock" engine type.
func MockEngineWasm(t testing.TB) []byte {
	t.Helper()
	w, _ := mockEngine.get(t)
	return w
}

// MockEngineManifest returns the mock MT engine's manifest.json.
func MockEngineManifest(t testing.TB) []byte {
	t.Helper()
	_, m := mockEngine.get(t)
	return m
}

// MockEngineZip returns the mock MT engine's zip, unsigned.
func MockEngineZip(t testing.TB) []byte { return mockEngine.zip(t, nil) }

// AIWasm returns the compiled mock AI module.
func AIWasm(t testing.TB) []byte {
	t.Helper()
	w, _ := mockAI.get(t)
	return w
}

// AIManifest returns mockai's manifest.json.
func AIManifest(t testing.TB) []byte {
	t.Helper()
	_, m := mockAI.get(t)
	return m
}

// AIZip returns the mock AI extension's zip with the given manifest (nil =
// its own).
func AIZip(t testing.TB, manifestJSON []byte) []byte { return mockAI.zip(t, manifestJSON) }

// ZipFiles returns a zip holding the given files.
func ZipFiles(t testing.TB, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		f, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// IconPNG returns a w×h PNG. noisy fills it with random pixels, which barely
// compress, to make a large file.
func IconPNG(t testing.TB, w, h int, noisy bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	r := rand.New(rand.NewPCG(1, 2))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBA{R: 0x20, G: 0x60, B: 0xc0, A: 0xff}
			if noisy {
				c = color.NRGBA{R: uint8(r.UintN(256)), G: uint8(r.UintN(256)), B: uint8(r.UintN(256)), A: 0xff}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// ZipWithIcon returns mockqe's zip with "icon": "icon.png" in the manifest
// and icon as that file.
func ZipWithIcon(t testing.TB, icon []byte) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(Manifest(t), &m); err != nil {
		t.Fatal(err)
	}
	m["icon"] = "icon.png"
	mj, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return ZipFiles(t, map[string][]byte{"manifest.json": mj, "extension.wasm": Wasm(t), "icon.png": icon})
}
