package extension

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"openloc/internal/reporoot"
	"openloc/pkg/extsdk"
)

// The examples under examples/ are what an outside developer copies. Each one
// is its own Go module that reaches the SDK through a replace line, so this
// vets it from its own folder, builds its zip with its Makefile (the shared
// pkg/extsdk/extension.mk, which writes this SDK's level into the zip's
// manifest) from a copy of the folder, and checks the server accepts and runs
// the result.
func TestExamples_BuildAndRun(t *testing.T) {
	dirs, err := filepath.Glob(reporoot.Join("examples", "*", "manifest.json"))
	if err != nil || len(dirs) == 0 {
		t.Fatalf("no examples found (%v)", err)
	}
	for _, m := range dirs {
		dir := filepath.Dir(m)
		t.Run(filepath.Base(dir), func(t *testing.T) {
			run := func(in, name string, args ...string) {
				t.Helper()
				cmd := exec.Command(name, args...)
				cmd.Dir = in
				cmd.Env = append(os.Environ(), "GOFLAGS=-mod=readonly", "GOOS=wasip1", "GOARCH=wasm")
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%s %v: %v\n%s", name, args, err, out)
				}
			}
			run(dir, "go", "vet", ".")
			build := copyExample(t, dir)
			run(build, "go", "mod", "edit", "-replace=openloc="+reporoot.Dir())
			run(build, "make", "OPENLOC_DIR="+reporoot.Dir())

			zips, err := filepath.Glob(filepath.Join(build, "*.zip"))
			if err != nil || len(zips) != 1 {
				t.Fatalf("make built %v (%v), want one zip", zips, err)
			}
			zipped, err := os.ReadFile(zips[0])
			if err != nil {
				t.Fatal(err)
			}
			source, err := os.ReadFile(m)
			if err != nil {
				t.Fatal(err)
			}
			checkSDKLevelWritten(t, source, zipped)
			pkg, err := ReadPackage(zipped)
			if err != nil {
				t.Fatalf("the server refuses the example: %v", err)
			}
			check, ok := exampleChecks[filepath.Base(dir)]
			if !ok {
				t.Fatalf("examples/%s has no run check in exampleChecks", filepath.Base(dir))
			}
			check(t, pkg)
		})
	}
}

// copyExample copies the example's files into a temporary folder, so the
// build leaves the source tree as it is.
func copyExample(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	for _, e := range entries {
		if !e.Type().IsRegular() || strings.HasSuffix(e.Name(), ".zip") || strings.HasSuffix(e.Name(), ".wasm") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, e.Name()), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// checkSDKLevelWritten checks the zip's manifest is the source manifest plus
// sdk_level, this SDK's level.
func checkSDKLevelWritten(t *testing.T, source, zipped []byte) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(zipped), int64(len(zipped)))
	if err != nil {
		t.Fatal(err)
	}
	f, err := zr.Open("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	raw, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	var got, want map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("the zip's manifest: %v\n%s", err, raw)
	}
	if err := json.Unmarshal(source, &want); err != nil {
		t.Fatal(err)
	}
	if _, ok := want["sdk_level"]; ok {
		t.Fatal("the source manifest has sdk_level; the build writes it")
	}
	want["sdk_level"] = float64(extsdk.Level)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the zip's manifest = %s, want the source with sdk_level %d", raw, extsdk.Level)
	}
}

// exampleChecks runs each example's functions, by its folder under examples/.
var exampleChecks = map[string]func(*testing.T, Package){
	"acme-qe": checkAcmeQE,
}

// acmeVendor answers for api.acme.example.com without dialling it: /v1/score
// gives every row 90 and a post-edit for row 2; the key "busy" is 429, any
// other key but "tok" is 401.
type acmeVendor struct{}

func (acmeVendor) RoundTrip(r *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	switch {
	case r.URL.Host != "api.acme.example.com":
		http.Error(rec, "unexpected host", http.StatusBadRequest)
	case r.Header.Get("Authorization") == "Bearer busy":
		http.Error(rec, "slow down", http.StatusTooManyRequests)
	case r.Header.Get("Authorization") != "Bearer tok":
		http.Error(rec, "bad key", http.StatusUnauthorized)
	case r.Method == http.MethodGet && r.URL.Path == "/v1/account":
		rec.WriteHeader(http.StatusOK)
	case r.Method == http.MethodPost && r.URL.Path == "/v1/score":
		var in struct {
			Rows []struct{ ID string } `json:"rows"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(rec, err.Error(), http.StatusBadRequest)
			break
		}
		type verdict struct {
			ID       string  `json:"id"`
			Score    int     `json:"score"`
			Postedit *string `json:"postedit,omitempty"`
		}
		var out []verdict
		for _, row := range in.Rows {
			v := verdict{ID: row.ID, Score: 90}
			if row.ID == "2" {
				pe := "Speichern"
				v.Postedit = &pe
			}
			out = append(out, v)
		}
		if err := json.NewEncoder(rec).Encode(out); err != nil {
			return nil, err
		}
	default:
		http.Error(rec, "unexpected request", http.StatusNotFound)
	}
	return rec.Result(), nil
}

// checkAcmeQE runs the example of "Your first integration": a score of 90
// approves, a post-edit waits for a person, and a refused key is auth.
func checkAcmeQE(t *testing.T, p Package) {
	t.Helper()
	rt := NewRuntime(&http.Client{Transport: acmeVendor{}}, nil)
	rows := []extsdk.PredictRow{{ID: "1", Source: "Hello", Target: "Hallo"}, {ID: "2", Source: "Save", Target: "Sichern"}}

	var out extsdk.PredictResponse
	if err := rt.Invoke(context.Background(), predictCall(p, "tok", "", rows...), &out); err != nil {
		t.Fatal(err)
	}
	got := map[string]extsdk.PredictResult{}
	for _, r := range out.Rows {
		got[r.ID] = r
	}
	if len(out.Rows) != 2 || !got["1"].Approved || got["1"].Score == nil || *got["1"].Score != 90 {
		t.Fatalf("verdicts = %+v", out.Rows)
	}
	if pe := got["2"]; pe.Postedit == nil || *pe.Postedit != "Speichern" || pe.PosteditApproved == nil || *pe.PosteditApproved {
		t.Fatalf("post-edit row = %+v", pe)
	}

	// The host gives a 401 the kind auth by itself, so the example's own
	// message is what shows its vendorError ran.
	for _, c := range []struct{ key, kind, msg string }{
		{"wrong", extsdk.ErrorAuth, "Acme refused the API key"},
		{"busy", extsdk.ErrorRateLimit, "Acme rate limit"},
	} {
		var ce *CallError
		err := rt.Invoke(context.Background(), predictCall(p, c.key, "", rows...), &out)
		if !errors.As(err, &ce) || ce.Kind != c.kind || !strings.Contains(ce.Msg, c.msg) {
			t.Fatalf("predict with key %q: err = %v, want kind %s and %q", c.key, err, c.kind, c.msg)
		}
	}

	checkKey := func(key string) error {
		return rt.Invoke(context.Background(), Call{
			Manifest: p.Manifest, Wasm: p.load, SHA256: p.SHA256, Function: extsdk.FuncCheckKey,
			Token: key, Input: extsdk.CheckKeyRequest{},
		}, nil)
	}
	if err := checkKey("tok"); err != nil {
		t.Fatalf("check_key with a good key: %v", err)
	}
	var ce *CallError
	if err := checkKey("wrong"); !errors.As(err, &ce) || ce.Kind != extsdk.ErrorAuth || !strings.Contains(ce.Msg, "Acme refused the API key") {
		t.Fatalf("check_key with a refused key: err = %v", err)
	}
}

// The page "Your first integration" prints the example's files: each code
// block that is a file of examples/acme-qe must be that file, so the page
// cannot drift from the code the test above runs. The page points go.mod and
// the Makefile at ../openloc, a checkout next to the integration; the example
// sits inside that checkout, at ../.. .
func TestExamples_FirstIntegrationPageShowsAcmeQE(t *testing.T) {
	page, err := os.ReadFile(reporoot.Join("internal", "productdocs", "apicontent", "integrations", "first-integration.md"))
	if err != nil {
		t.Fatal(err)
	}
	blocks := regexp.MustCompile("(?s)```(\\w*)\n(.*?)```").FindAllStringSubmatch(string(page), -1)
	file := func(lang, body string) string {
		switch {
		case strings.HasPrefix(body, "module example.com/acme-qe"):
			return "go.mod"
		case lang == "json" && strings.Contains(body, `"id": "acme-qe"`):
			return "manifest.json"
		case lang == "go" && strings.Contains(body, "go:wasmexport predict"):
			return "main.go"
		case lang == "makefile":
			return "Makefile"
		}
		return ""
	}
	seen := map[string]bool{}
	for _, b := range blocks {
		name := file(b[1], b[2])
		if name == "" {
			continue
		}
		seen[name] = true
		want := strings.ReplaceAll(b[2], "../openloc", "../..")
		got, err := os.ReadFile(reporoot.Join("examples", "acme-qe", name))
		if err != nil {
			t.Fatal(err)
		}
		if name == "go.mod" {
			// go mod tidy adds the SDK's own dependencies below the page's lines.
			for _, line := range strings.Split(strings.TrimSpace(want), "\n") {
				if !strings.Contains(string(got), line) {
					t.Errorf("examples/acme-qe/go.mod lacks the page's line %q", line)
				}
			}
			continue
		}
		if string(got) != want {
			t.Errorf("examples/acme-qe/%s differs from its block on the page", name)
		}
	}
	for _, name := range []string{"go.mod", "manifest.json", "main.go", "Makefile"} {
		if !seen[name] {
			t.Errorf("the page shows no block for %s", name)
		}
	}
}
