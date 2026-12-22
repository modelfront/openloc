package extension_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"openloc/internal/appstore"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension/exttest"
	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// preinstall records a pre-installed integration with this developer name
// and icon (nil = none), without a module.
func preinstall(t *testing.T, q db.Querier, id, developerName string, icon []byte) {
	t.Helper()
	manifest := `{"id": "` + id + `", "name": "Test ` + id + `", "version": "1.2.0", "description": "Translates.", "capabilities": ["mt_engine"]}`
	if _, err := q.InsertServerExtension(context.Background(), db.InsertServerExtensionParams{
		ExtID: id, Name: "Test " + id, Version: "1.2.0", ApiVersion: 1, Capabilities: []string{"mt_engine"},
		Manifest: []byte(manifest), Sha256: id, ZipSha256: id, StorageKey: id, DeveloperKey: id,
		DeveloperName: developerName, Icon: icon, Description: "Translates.",
	}); err != nil {
		t.Fatal(err)
	}
}

// The list of pre-installed integrations gives the fields the Integrations
// page reads: the id as provider, the pre-installed mark and the
// developer's name.
func TestIntegrationListPreinstalled(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithExtensions(pool, file.NewMemoryStore(), nil)
	tenant := testutil.SeedTenant(t, q, "Acme")
	pm := testutil.SeedUserWithRole(t, q, tenant.ID, "pm@acme.test", "pass", "project_manager")
	preinstall(t, q, "acmemt", "Example Inc.", nil)

	rec := testutil.DoRequestWithRole(t, router, "GET", "/api/ai/extensions/preinstalled", nil, pm.ID, tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var out struct {
		Data []struct {
			ID            string   `json:"id"`
			Name          string   `json:"name"`
			Version       string   `json:"version"`
			Description   string   `json:"description"`
			Provider      string   `json:"provider"`
			Capabilities  []string `json:"capabilities"`
			Tier          string   `json:"tier"`
			Preinstalled  bool     `json:"preinstalled"`
			DeveloperName string   `json:"developer_name"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &out)
	if len(out.Data) != 1 {
		t.Fatalf("got %d integrations, want the one pre-installed: %s", len(out.Data), rec.Body)
	}
	got := out.Data[0]
	if got.ID != "acmemt" || got.Provider != "acmemt" || !got.Preinstalled || got.DeveloperName != "Example Inc." ||
		got.Name != "Test acmemt" || got.Version != "1.2.0" || got.Description != "Translates." ||
		len(got.Capabilities) != 1 || got.Capabilities[0] != "mt_engine" || got.Tier != "verified" {
		t.Fatalf("got %+v", got)
	}
}

// A pre-installed integration's icon is served to a member of any
// organization; one without an icon is a 404.
func TestIntegrationPreinstalledIcon(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithExtensions(pool, file.NewMemoryStore(), nil)
	icon := exttest.IconPNG(t, 32, 32, false)
	preinstall(t, q, "withicon", "Example Inc.", icon)
	preinstall(t, q, "noicon", "Example Inc.", nil)

	for _, name := range []string{"Acme", "Beta"} {
		tenant := testutil.SeedTenant(t, q, name)
		ling := testutil.SeedUserWithRole(t, q, tenant.ID, "ling@"+name+".test", "pass", "linguist")
		rec := testutil.DoRequestWithRole(t, router, "GET", "/api/ai/extensions/withicon/icon", nil, ling.ID, tenant.ID, "linguist")
		testutil.AssertStatus(t, rec, http.StatusOK)
		if !bytes.Equal(rec.Body.Bytes(), icon) {
			t.Fatalf("%s: served %d bytes, want the %d-byte icon", name, rec.Body.Len(), len(icon))
		}
		rec = testutil.DoRequestWithRole(t, router, "GET", "/api/ai/extensions/noicon/icon", nil, ling.ID, tenant.ID, "linguist")
		testutil.AssertStatus(t, rec, http.StatusNotFound)
	}
}

// With a Store, an integration the Store signed shows the Store's icon: the
// icon address sends the browser to the Store's public icon of the installed
// version. One from a zip the Store never saw keeps the icon in its zip.
func TestIntegrationIconFromTheStore(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithAppStoreExtensions(t, pool, file.NewMemoryStore(),
		appstore.Config{StoreURL: "https://store.example.com/", BaseURL: "https://openloc.example.com"}, nil)
	icon := exttest.IconPNG(t, 32, 32, false)
	preinstall(t, q, "withicon", "Example Inc.", icon)
	preinstall(t, q, "noicon", "Example Inc.", nil)
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.test", "pass", "owner")
	ling := testutil.SeedUserWithRole(t, q, tenant.ID, "ling@acme.test", "pass", "linguist")
	get := func(id string) *httptest.ResponseRecorder {
		return testutil.DoRequestWithRole(t, router, "GET", "/api/ai/extensions/"+id+"/icon", nil, ling.ID, tenant.ID, "linguist")
	}
	redirects := func(id, want string) {
		t.Helper()
		rec := get(id)
		testutil.AssertStatus(t, rec, http.StatusFound)
		if got := rec.Header().Get("Location"); got != want {
			t.Fatalf("%s: Location = %q, want %q", id, got, want)
		}
		if rec.Body.Len() > 0 && bytes.Contains(rec.Body.Bytes(), icon) {
			t.Fatalf("%s: served the zip's icon instead of the Store's", id)
		}
	}

	// Pre-installed: the Store has its icon, with or without one in the zip.
	redirects("withicon", "https://store.example.com/icons/withicon/1.2.0")
	redirects("noicon", "https://store.example.com/icons/noicon/1.2.0")

	// When the Store's image does not load, the page asks for the zip's copy.
	rec0 := testutil.DoRequestWithRole(t, router, "GET", "/api/ai/extensions/withicon/icon?from=zip", nil, ling.ID, tenant.ID, "linguist")
	testutil.AssertStatus(t, rec0, http.StatusOK)
	if !bytes.Equal(rec0.Body.Bytes(), icon) {
		t.Fatalf("from=zip served %d bytes, want the zip's %d-byte icon", rec0.Body.Len(), len(icon))
	}
	testutil.AssertStatus(t, testutil.DoRequestWithRole(t, router, "GET", "/api/ai/extensions/noicon/icon?from=zip", nil, ling.ID, tenant.ID, "linguist"), http.StatusNotFound)

	// Uploaded as a zip: the Store never saw it, so its own icon is served.
	rec := testutil.DoFileUploadWithRole(t, router, "/api/ai/extensions", "mockqe.zip", string(exttest.ZipWithIcon(t, icon)), owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	rec = get("mockqe")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if !bytes.Equal(rec.Body.Bytes(), icon) {
		t.Fatalf("served %d bytes, want the zip's %d-byte icon", rec.Body.Len(), len(icon))
	}

	// Added from the Store: the Store's icon of the installed version.
	if _, err := pool.Exec(context.Background(), `UPDATE extensions SET store_signed = true WHERE tenant_id = $1 AND ext_id = 'mockqe'`, tenant.ID); err != nil {
		t.Fatal(err)
	}
	var version string
	if err := pool.QueryRow(context.Background(), `SELECT version FROM extensions WHERE tenant_id = $1 AND ext_id = 'mockqe'`, tenant.ID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	redirects("mockqe", "https://store.example.com/icons/mockqe/"+version)

	// Not installed: the Store's icon of its newest version, which needs no
	// version and no Store connection; no zip to fall back to.
	redirects("contentful", "https://store.example.com/icons/contentful")
	testutil.AssertStatus(t, testutil.DoRequestWithRole(t, router, "GET", "/api/ai/extensions/contentful/icon?from=zip", nil, ling.ID, tenant.ID, "linguist"), http.StatusNotFound)
}
