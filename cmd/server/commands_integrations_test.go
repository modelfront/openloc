package main

import (
	"bytes"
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

// lockStore serves the store's keyless list, refusing any request that
// carries a key or asks anything else.
func lockStore(t *testing.T, list storeapi.PreinstalledList) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != "":
			http.Error(w, "unexpected key", http.StatusBadRequest)
		case r.URL.Path == storeapi.PathPreinstalled:
			_ = json.NewEncoder(w).Encode(list)
		default:
			http.Error(w, "unexpected request", http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// `integrations lock` writes the store's keyless list, sorted by id, to
// stdout or a file, without sending a key.
func TestIntegrationsLock(t *testing.T) {
	t.Setenv("APP_STORE_URL", lockStore(t, storeapi.PreinstalledList{Integrations: []storeapi.Preinstalled{
		{ID: "google", Version: "1.2.0", SHA256: shaB},
		{ID: "deepl", Version: "1.0.0", SHA256: strings.ToUpper(shaA)},
	}}))
	wantLock := extension.FormatLock([]extension.LockEntry{{ID: "deepl", Version: "1.0.0", SHA256: shaA}, {ID: "google", Version: "1.2.0", SHA256: shaB}})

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

	file := filepath.Join(t.TempDir(), extension.LockFile)
	out.Reset()
	if _, code := runCommand([]string{"integrations", "lock", "-o", file}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("lock -o: exit %d: %s", code, errOut.String())
	}
	if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, wantLock) {
		t.Fatalf("lock -o wrote %q, %v", got, err)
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
	// The image ships no copy of the Store Terms: the tick links to the
	// Store's page.
	if strings.Contains(df, storeapi.PathTerms) || strings.Contains(df, "store-terms") {
		t.Errorf("the Dockerfile ships the Store Terms")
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
