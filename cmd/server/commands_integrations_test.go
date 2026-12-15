package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openloc/internal/config"
	"openloc/internal/extension"
	"openloc/pkg/storeapi"
)

const (
	shaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// lockStore serves the store's keyless list and Store Terms, refusing any
// request that carries a key.
func lockStore(t *testing.T, list storeapi.PreinstalledList, terms []byte) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != "":
			http.Error(w, "unexpected key", http.StatusBadRequest)
		case r.URL.Path == storeapi.PathPreinstalled:
			_ = json.NewEncoder(w).Encode(list)
		case r.URL.Path == storeapi.PathTerms && terms != nil:
			_, _ = w.Write(terms)
		default:
			http.Error(w, "unexpected request", http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// `integrations lock` writes the store's keyless list, sorted by id, and the
// Store Terms the image downloads, to stdout or a file, without sending a key.
func TestIntegrationsLock(t *testing.T) {
	terms := []byte(`{"version":"2026-12-01","markdown":"# Store Terms"}`)
	sum := sha256.Sum256(terms)
	t.Setenv("APP_STORE_URL", lockStore(t, storeapi.PreinstalledList{Integrations: []storeapi.Preinstalled{
		{ID: "google", Version: "1.2.0", SHA256: shaB},
		{ID: "deepl", Version: "1.0.0", SHA256: strings.ToUpper(shaA)},
	}}, terms))

	want, err := extension.ParseLockFile(strings.NewReader("deepl 1.0.0 " + shaA + "\ngoogle 1.2.0 " + shaB +
		"\nstore-terms 2026-12-01 " + hex.EncodeToString(sum[:]) + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	wantLock := extension.FormatLockFile(want)

	var out, errOut bytes.Buffer
	if _, code := runCommand([]string{"integrations", "lock"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("lock: exit %d: %s", code, errOut.String())
	}
	if !bytes.Equal(out.Bytes(), wantLock) {
		t.Fatalf("lock wrote:\n%s\nwant:\n%s", out.String(), wantLock)
	}
	if !strings.Contains(out.String(), "deepl 1.0.0 "+shaA+"\ngoogle 1.2.0 ") {
		t.Fatalf("entries not sorted by id with a lowercase SHA-256:\n%s", out.String())
	}

	// With -o the Store Terms land beside the lock, byte for byte, and the
	// file of an older version goes.
	dir := t.TempDir()
	file := filepath.Join(dir, extension.LockFile)
	stale := filepath.Join(dir, "store-terms-2026-01-01.json")
	if err := os.WriteFile(stale, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if _, code := runCommand([]string{"integrations", "lock", "-o", file}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("lock -o: exit %d: %s", code, errOut.String())
	}
	if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, wantLock) {
		t.Fatalf("lock -o wrote %q, %v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "store-terms-2026-12-01.json")); err != nil || !bytes.Equal(got, terms) {
		t.Fatalf("lock -o wrote the Store Terms %q, %v; want %q", got, err, terms)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("the older Store Terms file is still there (%v)", err)
	}
}

// With no pre-installed integration the lock pins no Store Terms, and the
// store is not asked for them.
func TestIntegrationsLock_NoIntegrationsNoTerms(t *testing.T) {
	t.Setenv("APP_STORE_URL", lockStore(t, storeapi.PreinstalledList{}, nil))
	var out, errOut bytes.Buffer
	if _, code := runCommand([]string{"integrations", "lock"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("lock: exit %d: %s", code, errOut.String())
	}
	if l, err := extension.ParseLockFile(&out); err != nil || l.Terms != nil || len(l.Entries) != 0 {
		t.Fatalf("lock = %+v, %v; want nothing pinned", l, err)
	}
}

// Terms without a version or a text are not pinned.
func TestIntegrationsLock_RefusesEmptyTerms(t *testing.T) {
	t.Setenv("APP_STORE_URL", lockStore(t, storeapi.PreinstalledList{Integrations: []storeapi.Preinstalled{
		{ID: "deepl", Version: "1.0.0", SHA256: shaA},
	}}, []byte(`{"version":"1.0","markdown":""}`)))
	var out, errOut bytes.Buffer
	if _, code := runCommand([]string{"integrations", "lock"}, strings.NewReader(""), &out, &errOut); code != 1 {
		t.Fatalf("lock with empty terms: exit %d, want 1", code)
	}
}

func TestIntegrationsLock_RefusesPlainHTTP(t *testing.T) {
	if _, err := extension.FetchLock(t.Context(), nil, "http://store.example.com"); err == nil {
		t.Fatal("FetchLock accepted a plain http store that is not on this machine")
	}
	t.Setenv("APP_STORE_URL", "http://store.example.com")
	var out, errOut bytes.Buffer
	if _, code := runCommand([]string{"integrations", "lock"}, strings.NewReader(""), &out, &errOut); code != 1 {
		t.Fatalf("lock against plain http: exit %d, want 1", code)
	}
}

// The Dockerfile downloads each zip from the path the store serves and copies
// the Store Terms from beside the lock, into the folder the server reads by
// default.
func TestDockerfileFetchesPreinstalled(t *testing.T) {
	raw, err := os.ReadFile("../../dockerfiles/openloc.dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	df := string(raw)
	if want := `"$APP_STORE_URL` + storeapi.PreinstalledDownloadPath("$id", "$version") + `"`; !strings.Contains(df, want) {
		t.Errorf("the Dockerfile does not download from %s", want)
	}
	// The Store Terms come from the repository, beside the lock: the Store
	// may change the text behind a version, so a download could break the
	// build of any commit.
	if strings.Contains(df, storeapi.PathTerms+`"`) || !strings.Contains(df, "COPY integrations.lock store-terms-*.json ./") ||
		!strings.Contains(df, `"$sha  store-terms-$version.json" | sha256sum -c`) {
		t.Errorf("the Dockerfile does not copy the Store Terms beside the lock and check them against it")
	}
	if config.DefaultExtensionPreinstalledDir != "/app/integrations" || !strings.Contains(df, "COPY --from=integrations /integrations ./integrations") {
		t.Errorf("the image does not put the integrations into %s", config.DefaultExtensionPreinstalledDir)
	}
}

// The check prints counts per provider, only the checks that failed, and a
// line per failed call.
func TestPrintEngineCheck(t *testing.T) {
	var out bytes.Buffer
	printEngineCheck(&out, extension.EngineCheck{Organizations: 2, MT: []extension.ProviderCheck{
		{Provider: "deepl", Engines: 12, Failed: map[string]int{extension.CheckIntegrationMissing: 12, extension.CheckKeyUnreadable: 0}},
	}, Failures: []extension.CallFailure{{TenantID: 7, Engine: "MT engine 3", Function: "check_key", Kind: "auth"}}}, false)
	want := "organizations with engines: 2\nMT engines:\n  deepl: 12 engines, integration missing 12\nAI engine rows:\n  none\n" +
		"failed calls:\n  organization 7, MT engine 3, check_key: auth\nresult: some checks failed\n"
	if out.String() != want {
		t.Fatalf("printed:\n%s\nwant:\n%s", out.String(), want)
	}
}
