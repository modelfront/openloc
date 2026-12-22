package extension

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openloc/internal/extension/exttest"
	"openloc/internal/llmdebug"
	"openloc/internal/logging"
	"openloc/pkg/extsdk"
)

// memStore is object storage holding one zip.
type memStore struct{ zip []byte }

func (m memStore) Put(context.Context, string, io.Reader) error { return nil }
func (m memStore) Download(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(m.zip)), nil
}

// mtEngineOn binds the mock MT integration to srv, as a pre-installed
// integration when server is set.
func mtEngineOn(t *testing.T, srv *httptest.Server, server bool, batch int, token string) *MTEngine {
	t.Helper()
	zip := exttest.MTZip(t, nil)
	p, err := ReadPackage(zip)
	if err != nil {
		t.Fatal(err)
	}
	p.Manifest.Limits.BatchSize = batch
	svc := NewService(nil, memStore{zip: zip}, nil, testRuntime(srv, 4, 10))
	inst := Installed{Manifest: p.Manifest, Server: server}
	inst.Row.ExtID, inst.Row.Sha256 = p.Manifest.ID, p.SHA256
	return &MTEngine{svc: svc, inst: inst, tenantID: 1, secrets: Secrets{Token: token}, baseURL: srv.URL}
}

// Translate sends one exchange per manifest batch and keeps the order.
func TestMTEngine_TranslatesInBatches(t *testing.T) {
	requests := 0
	srv := fakeMT(t, func(http.ResponseWriter, *http.Request) bool { requests++; return false })
	got, err := mtEngineOn(t, srv, true, 2, "tok").Translate(context.Background(), "en", "de", extsdk.FormatPlain, []string{"a", "b", "c"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "A,B,C" || requests != 2 {
		t.Fatalf("got %v in %d requests, want A,B,C in 2", got, requests)
	}
}

// A vendor answer with another count of texts is an error, never a shifted
// result.
func TestMTEngine_CountMismatch(t *testing.T) {
	srv := fakeMT(t, func(w http.ResponseWriter, _ *http.Request) bool {
		_ = json.NewEncoder(w).Encode(extsdk.TranslateResponse{Texts: []string{"only one"}})
		return true
	})
	_, err := mtEngineOn(t, srv, true, 10, "tok").Translate(context.Background(), "en", "de", extsdk.FormatPlain, []string{"a", "b"})
	var ce *CallError
	if !errors.As(err, &ce) || ce.Kind != extsdk.ErrorProvider || !strings.Contains(ce.Msg, "returned 1 texts for 2") {
		t.Fatalf("err = %v, want a count mismatch", err)
	}
}

// Only a pre-installed integration learns the key's last 4 characters.
func TestMTEngine_KeyHintOnlyForPreinstalled(t *testing.T) {
	srv := fakeMT(t, nil)
	for _, c := range []struct {
		server bool
		token  string
		want   string
	}{
		{true, "abc-123:fx", "3:fx"},
		{false, "abc-123:fx", ""},
		{true, "1234", ""},
	} {
		if got := mtEngineOn(t, srv, c.server, 10, c.token).context("en", "de").KeyHint; got != c.want {
			t.Errorf("server=%v token=%q: key_hint %q, want %q", c.server, c.token, got, c.want)
		}
	}
}

// logRec keeps the LLM log entries.
type logRec []llmdebug.Entry

func (r *logRec) Record(_ context.Context, e llmdebug.Entry) { *r = append(*r, e) }

// A pre-installed MT integration logs its vendor calls under its plain
// provider id; an organization's own under ext:<id>.
func TestMTEngine_LogsUnderProvider(t *testing.T) {
	srv := fakeMT(t, nil)
	for _, c := range []struct {
		server bool
		want   string
	}{{true, "mockmt"}, {false, "ext:mockmt"}} {
		var rec logRec
		e := mtEngineOn(t, srv, c.server, 10, "tok")
		e.svc.rt = NewRuntime(srv.Client(), &rec).WithSandboxes(NewSandboxes(4, 10))
		if _, err := e.Translate(context.Background(), "en", "de", extsdk.FormatPlain, []string{"a"}); err != nil {
			t.Fatal(err)
		}
		if len(rec) != 1 || rec[0].Kind != llmdebug.KindExtension || rec[0].Provider != c.want {
			t.Errorf("server=%v logged %+v, want one %s entry", c.server, rec, c.want)
		}
	}
}

// Tagged text goes only to an engine whose vendor keeps tags.
func TestMTEngine_TaggedTextNeedsXMLTags(t *testing.T) {
	srv := fakeMT(t, nil)
	e := mtEngineOn(t, srv, true, 10, "tok")
	e.inst.Manifest.MT = nil
	if _, err := e.Translate(context.Background(), "en", "de", extsdk.FormatXML, []string{"<b>x</b>"}); err == nil {
		t.Fatal("an engine without xml tags took tagged text")
	}
}

// A deployment address may be plain http on an internal host; the same
// address set by an admin is refused before any request.
func TestExchange_DeploymentAddress(t *testing.T) {
	called := 0
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		_ = json.NewEncoder(w).Encode(extsdk.TranslateResponse{Texts: []string{"ok"}})
	}))
	defer plain.Close()
	p := mtPackage(t)
	// The default clients: the guarded one refuses 127.0.0.1, the deployment
	// one reaches it.
	rt := NewRuntime(nil, nil).WithSandboxes(NewSandboxes(4, 10))

	c := translateCall(p, 1, plain.URL, "x")
	c.Deployment = true
	var out extsdk.TranslateResponse
	if err := rt.Exchange(context.Background(), c, &out); err != nil || called != 1 {
		t.Fatalf("deployment address: err = %v, called %d; want it reached", err, called)
	}

	c.Deployment = false
	if err := rt.Exchange(context.Background(), c, &out); err == nil || called != 1 {
		t.Fatalf("admin address over http: err = %v, called %d; want it refused", err, called)
	}
}

// An admin-set address on 127.0.0.1 is refused even over https: the
// exchange's default client is the guarded one, never the deployment's.
func TestExchange_DefaultClientRefusesInternalAddress(t *testing.T) {
	called := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	defer srv.Close()
	rt := NewRuntime(nil, nil).WithSandboxes(NewSandboxes(4, 10))
	var out extsdk.TranslateResponse
	err := rt.Exchange(context.Background(), translateCall(mtPackage(t), 1, srv.URL, "x"), &out)
	var ce *CallError
	if !errors.As(err, &ce) || !strings.Contains(ce.Msg, "address not allowed") {
		t.Fatalf("err = %v, want the refusal", err)
	}
	if got := logging.SafeErrorMessage(err); !strings.Contains(got, "address not allowed") {
		t.Errorf("log text %q drops the host's refusal", got)
	}
	if called {
		t.Fatal("internal address was called")
	}
}

// Only a pre-installed integration's call is marked as reaching the
// deployment's address.
func TestService_DeploymentOnlyForPreinstalled(t *testing.T) {
	m := extsdk.Manifest{Settings: []extsdk.Setting{{Key: extsdk.SettingBaseURL, Label: "Address", Source: extsdk.SourceDeployment}}}
	svc := NewService(nil, nil, nil, nil)
	if !svc.call(Installed{Manifest: m, Server: true}, extsdk.FuncTranslate, Secrets{}, "http://lt:5000", nil).Deployment {
		t.Error("a pre-installed integration's deployment address is not marked")
	}
	if svc.call(Installed{Manifest: m}, extsdk.FuncTranslate, Secrets{}, "http://lt:5000", nil).Deployment {
		t.Error("an organization's integration reaches a deployment address")
	}
}

// An organization cannot install an integration that asks for a deployment
// address.
func TestInstall_RefusesDeploymentAddress(t *testing.T) {
	var m map[string]any
	if err := json.Unmarshal(exttest.MTManifest(t), &m); err != nil {
		t.Fatal(err)
	}
	m["settings"] = []any{map[string]any{"key": "base_url", "label": "Address", "source": "deployment"}}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	zip := exttest.MTZip(t, raw)
	_, err = NewService(nil, nil, nil, nil).Install(context.Background(), 1, nil, zip, Details{})
	var ipe *InvalidPackageError
	if !errors.As(err, &ipe) || !strings.Contains(ipe.Msg, "deployment") {
		t.Fatalf("err = %v, want the deployment address refused", err)
	}
}
