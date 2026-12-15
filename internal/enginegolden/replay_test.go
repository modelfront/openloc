package enginegolden

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"testing"

	"openloc/internal/extension"
	"openloc/internal/extension/exttest"
	"openloc/pkg/extsdk"
)

// TestMain lets the runtimes of these tests share compiled module code.
func TestMain(m *testing.M) {
	extension.ShareCompiledCodeInTests()
	m.Run()
}

// TestReplay replays the case files of every integration in ENGINEGOLDEN_DIR:
// each folder there with a manifest.json holds one built zip
// (<id>-<version>.zip) and cases/*.json. The Store repository's `make test`
// sets it. With ENGINEGOLDEN_REPORT set, a run that passes writes there how
// many integrations it replayed, so the caller can tell a replay from a run
// that never reached this test.
func TestReplay(t *testing.T) {
	dir := os.Getenv("ENGINEGOLDEN_DIR")
	if dir == "" {
		t.Skip("ENGINEGOLDEN_DIR is not set: no integrations to replay")
	}
	n := replayDir(t, dir)
	if report := os.Getenv("ENGINEGOLDEN_REPORT"); report != "" {
		// Cleanups run after the parallel subtests end.
		t.Cleanup(func() {
			if t.Failed() {
				return
			}
			if err := os.WriteFile(report, []byte(strconv.Itoa(n)+"\n"), 0o644); err != nil {
				t.Errorf("write ENGINEGOLDEN_REPORT: %v", err)
			}
		})
	}
}

// The runner on a test integration (mockmt): a translate, an error with its
// Retry-After and message, languages and check_key.
func TestReplay_TestIntegration(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "mockmt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mockmt", "manifest.json"), exttest.MTManifest(t), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mockmt", "mockmt-1.0.0.zip"), exttest.MTZip(t, nil), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(mustAbs(t, filepath.Join("testdata", "mockmt", "cases")), filepath.Join(dir, "mockmt", "cases")); err != nil {
		t.Fatal(err)
	}
	replayDir(t, dir)
}

func mustAbs(t *testing.T, p string) string {
	t.Helper()
	abs, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

// replayDir replays every integration in dir and returns how many it found.
func replayDir(t *testing.T, dir string) int {
	manifests, err := filepath.Glob(filepath.Join(dir, "*", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(manifests) == 0 {
		t.Fatalf("no integration in %s", dir)
	}
	sort.Strings(manifests)
	for _, m := range manifests {
		folder := filepath.Dir(m)
		t.Run(filepath.Base(folder), func(t *testing.T) {
			t.Parallel()
			replayIntegration(t, folder)
		})
	}
	return len(manifests)
}

// replayIntegration runs every case once on a new runtime, then the
// exchange cases (translate, complete) again, all in one sandbox, as the
// server reuses it. The new-runtime cases run in parallel, after the first
// one, which compiles the module into the shared cache (TestMain) for the
// others.
func replayIntegration(t *testing.T, folder string) {
	mod := loadPackage(t, folder)
	cases, err := Load(filepath.Join(folder, "cases"), mod.Manifest.ID)
	if err != nil {
		t.Fatal(err)
	}
	if extension.HasSetting(mod.Manifest, extsdk.SettingToken) && !*Update {
		for _, c := range cases {
			if err := c.SendsKey(mod.Manifest.Auth != nil); err != nil {
				t.Errorf("%s: %v", c.Name, err)
			}
		}
	}
	t.Run("new sandbox", func(t *testing.T) {
		for i, c := range cases {
			t.Run(c.Name, func(t *testing.T) {
				if i > 0 {
					t.Parallel()
				}
				r := newReplayer()
				r.run(t, mod, c, int64(i+1))
			})
		}
	})
	if *Update {
		for _, c := range cases {
			if err := c.Save(); err != nil {
				t.Error(err)
			}
		}
		return
	}
	shared := newReplayer()
	for _, c := range cases {
		if isExchange(c.Function) {
			t.Run("reused sandbox/"+c.Name, func(t *testing.T) { shared.run(t, mod, c, 1) })
		}
	}
}

// loadPackage reads the folder's one built zip as a server reads an upload.
func loadPackage(t *testing.T, folder string) extension.Package {
	t.Helper()
	zips, err := filepath.Glob(filepath.Join(folder, "*.zip"))
	if err != nil {
		t.Fatal(err)
	}
	if len(zips) != 1 {
		t.Fatalf("%s: want one built zip, found %d: run the build first", folder, len(zips))
	}
	raw, err := os.ReadFile(zips[0])
	if err != nil {
		t.Fatal(err)
	}
	p, err := extension.ReadPackage(raw)
	if err != nil {
		t.Fatalf("%s: %v", zips[0], err)
	}
	return p
}

// isExchange: the server runs these as exchanges on a reused sandbox.
func isExchange(fn string) bool {
	return fn == extsdk.FuncTranslate || fn == extsdk.FuncComplete
}

// outputs are the results the host reads, by function; another function's
// result is compared as any JSON.
var outputs = map[string]func() any{
	extsdk.FuncTranslate:        func() any { return &extsdk.TranslateResponse{} },
	extsdk.FuncLanguages:        func() any { return &extsdk.LanguagesResponse{} },
	extsdk.FuncComplete:         func() any { return &extsdk.CompleteResponse{} },
	extsdk.FuncModels:           func() any { return &extsdk.ModelsResponse{} },
	extsdk.FuncCheckSettings:    func() any { return &extsdk.CheckSettingsResponse{} },
	extsdk.FuncPredict:          func() any { return &extsdk.PredictResponse{} },
	extsdk.FuncCheckKey:         func() any { return &struct{}{} },
	extsdk.FuncListItems:        func() any { return &extsdk.ListItemsResponse{} },
	extsdk.FuncFetchItem:        func() any { return &extsdk.FetchItemResponse{} },
	extsdk.FuncPushTranslations: func() any { return &extsdk.PushTranslationsResponse{} },
}

// replayer is one runtime whose vendor is the fake vendor of the case
// running now.
type replayer struct {
	rt *extension.Runtime
	mu sync.Mutex
	v  *Vendor
}

func newReplayer() *replayer {
	r := &replayer{}
	r.rt = extension.NewRuntime(&http.Client{Transport: r}, nil).WithSandboxes(extension.NewSandboxes(1, 0))
	return r
}

func (r *replayer) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	v := r.v
	r.mu.Unlock()
	return v.RoundTrip(req)
}

func (r *replayer) run(t *testing.T, p extension.Package, c *Case, tenant int64) {
	var in struct {
		Context extsdk.Context `json:"context"`
	}
	if err := json.Unmarshal(c.Input, &in); err != nil {
		t.Fatalf("input: %v", err)
	}
	key := FakeKey(in.Context.KeyHint)
	vendor := NewVendor(c, key)
	r.mu.Lock()
	r.v = vendor
	r.mu.Unlock()
	call := extension.Call{
		TenantID: tenant, Manifest: p.Manifest, SHA256: p.SHA256, Function: c.Function,
		Wasm:       func(context.Context) ([]byte, error) { return p.Wasm, nil },
		BaseURL:    in.Context.Settings[extsdk.SettingBaseURL],
		Deployment: extension.DeploymentAddress(p.Manifest),
		Input:      c.Input,
	}
	if extension.HasSetting(p.Manifest, extsdk.SettingToken) {
		call.Token = key
	}
	if a := p.Manifest.Auth; a != nil {
		call.ClientID = in.Context.Config[a.ClientIDField]
	}
	var out any = new(any)
	if f, ok := outputs[c.Function]; ok {
		out = f()
	}
	var err error
	if isExchange(c.Function) {
		err = r.rt.Exchange(context.Background(), call, out)
	} else {
		err = r.rt.Invoke(context.Background(), call, out)
	}
	if vErr := vendor.Check(); vErr != nil {
		t.Error(vErr)
	}
	var gotErr *Error
	if err != nil {
		var ce *extension.CallError
		if !errors.As(err, &ce) {
			t.Fatalf("the host failed: %v", err)
		}
		gotErr = &Error{Kind: ce.Kind, RetryAfterSeconds: int(ce.RetryAfter.Seconds()), Message: ce.Error()}
		out = nil
	}
	if *Update {
		if gotErr != nil {
			c.SetError(*gotErr)
		} else if sErr := c.SetOutput(out); sErr != nil {
			t.Error(sErr)
		}
		return
	}
	if cErr := c.CheckResult(out, gotErr); cErr != nil {
		t.Error(fmt.Errorf("%w (module error: %v)", cErr, err))
	}
}
