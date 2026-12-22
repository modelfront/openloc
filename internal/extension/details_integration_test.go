package extension_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/errtrack/errtracktest"
	"openloc/internal/extension"
	"openloc/internal/extension/exttest"
	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsign"
	"openloc/pkg/storeapi"
)

// detailsResp is the part of an integration's response these tests read.
type detailsResp struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Editable    bool   `json:"editable"`
	Icon        []byte `json:"icon"`
	Installed   bool   `json:"installed"`
	Listed      bool   `json:"listed"`
}

// detailsForm sends a multipart form: the zip in "file" when given, the
// fields, and a logo in "icon" when given.
func detailsForm(t *testing.T, router http.Handler, method, path string, zip []byte, fields map[string]string, icon []byte, userID, tenantID int64, role string) (int, detailsResp, string, string) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range map[string][]byte{"file": zip, "icon": icon} {
		if content == nil {
			continue
		}
		fw, err := mw.CreateFormFile(name, name+".bin")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", testutil.AuthHeaderWithRole(userID, tenantID, role))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var out struct {
		Data  detailsResp `json:"data"`
		Error struct {
			Message string `json:"message"`
			Field   string `json:"field"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body.String())
	}
	return rec.Code, out.Data, out.Error.Field, out.Error.Message
}

// namelessManifest is the mock manifest at SDK level 3 with no name and no
// description: the Store's listing names such a zip.
func namelessManifest(t *testing.T) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(exttest.Manifest(t), &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "name")
	delete(m, "description")
	m["sdk_level"] = extension.NameOptionalLevel
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func getIcon(t *testing.T, router http.Handler, path string, userID, tenantID int64) []byte {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, router, "GET", path, nil, userID, tenantID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	return rec.Body.Bytes()
}

// A zip uploaded by hand with no name needs one from the form; the form's
// name, description and logo show everywhere; a new version keeps them; an
// owner or admin changes them with no new zip, and nobody else can.
func TestIntegrationExtensionDetails_HandUpload(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithExtensions(pool, file.NewMemoryStore(), nil)
	tenant := testutil.SeedTenant(t, q, "DetailsCo")
	other := testutil.SeedTenant(t, q, "DetailsOther")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@details.test", "pass", "owner")
	pm := testutil.SeedUserWithRole(t, q, tenant.ID, "pm@details.test", "pass", "project_manager")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "owner@detailsother.test", "pass", "owner")
	nameless := exttest.Zip(t, namelessManifest(t))
	logo := exttest.IconPNG(t, 32, 32, false)

	// Inspect says what the dialog must ask for.
	code, p, _, msg := detailsForm(t, router, "POST", "/api/ai/extensions/inspect", nameless, nil, nil, owner.ID, tenant.ID, "owner")
	if code != http.StatusOK || p.ID != apptest.MockExtensionID || p.Name != "" || p.Installed || p.Listed {
		t.Fatalf("inspect nameless: %d %+v %s", code, p, msg)
	}
	if code, _, _, _ := detailsForm(t, router, "POST", "/api/ai/extensions/inspect", nameless, nil, nil, pm.ID, tenant.ID, "project_manager"); code != http.StatusForbidden {
		t.Fatalf("inspect by a manager = %d, want 403", code)
	}

	code, _, field, msg := detailsForm(t, router, "POST", "/api/ai/extensions", nameless, nil, nil, owner.ID, tenant.ID, "owner")
	if code != http.StatusBadRequest || field != "name" {
		t.Fatalf("nameless upload without a name: %d %s %s", code, field, msg)
	}
	code, _, field, _ = detailsForm(t, router, "POST", "/api/ai/extensions", nameless,
		map[string]string{"name": "Acme QE"}, []byte("not a png"), owner.ID, tenant.ID, "owner")
	if code != http.StatusBadRequest || field != "icon" {
		t.Fatalf("bad logo: %d %s", code, field)
	}
	if n := listExtensions(t, router, owner.ID, tenant.ID, "owner"); len(n) != 0 {
		t.Fatalf("refused uploads installed %+v", n)
	}

	code, got, _, msg := detailsForm(t, router, "POST", "/api/ai/extensions", nameless,
		map[string]string{"name": "  Acme QE ", "description": "Scores our translations."}, logo, owner.ID, tenant.ID, "owner")
	if code != http.StatusCreated || got.Name != "Acme QE" || got.Description != "Scores our translations." || !got.Editable {
		t.Fatalf("upload with details: %d %+v %s", code, got, msg)
	}
	iconURL := "/api/ai/extensions/" + apptest.MockExtensionID + "/icon"
	if !bytes.Equal(getIcon(t, router, iconURL, owner.ID, tenant.ID), logo) {
		t.Fatal("the icon is not the uploaded logo")
	}
	if v := listVendors(t, router, owner.ID, tenant.ID)["ext:"+apptest.MockExtensionID]; v.DisplayName != "Acme QE" {
		t.Fatalf("vendor display name = %q, want the given name", v.DisplayName)
	}
	// Another organization inspecting the same id sees the zip's details,
	// never this one's.
	code, p, _, _ = detailsForm(t, router, "POST", "/api/ai/extensions/inspect", exttest.Zip(t, nil), nil, nil, otherOwner.ID, other.ID, "owner")
	if code != http.StatusOK || p.Installed || p.Name != "Mock QE" || bytes.Equal(p.Icon, logo) {
		t.Fatalf("inspect from another organization: %d %+v", code, p)
	}

	// A new version, with a name and no icon in its manifest, keeps them;
	// inspect fills the dialog with them.
	code, p, _, _ = detailsForm(t, router, "POST", "/api/ai/extensions/inspect", exttest.Zip(t, nil), nil, nil, owner.ID, tenant.ID, "owner")
	if code != http.StatusOK || !p.Installed || p.Name != "Acme QE" || !bytes.Equal(p.Icon, logo) {
		t.Fatalf("inspect of a new version: %d %+v", code, p)
	}
	code, got, _, _ = detailsForm(t, router, "POST", "/api/ai/extensions", exttest.Zip(t, nil), nil, nil, owner.ID, tenant.ID, "owner")
	if code != http.StatusCreated || got.Name != "Acme QE" || got.Description != "Scores our translations." {
		t.Fatalf("new version: %d %+v", code, got)
	}
	if !bytes.Equal(getIcon(t, router, iconURL, owner.ID, tenant.ID), logo) {
		t.Fatal("the new version dropped the saved logo")
	}
	// A description sent empty with a zip clears it.
	code, got, _, _ = detailsForm(t, router, "POST", "/api/ai/extensions", exttest.Zip(t, nil),
		map[string]string{"name": "Acme QE", "description": ""}, nil, owner.ID, tenant.ID, "owner")
	if code != http.StatusCreated || got.Description != "" {
		t.Fatalf("upload with the description cleared: %d %+v", code, got)
	}

	// Edit with no new zip: a cleared description stays cleared, no logo
	// keeps the saved one.
	path := "/api/ai/extensions/" + apptest.MockExtensionID
	code, got, _, msg = detailsForm(t, router, "PATCH", path, nil, map[string]string{"name": "Acme Review", "description": "Reviews."}, nil, owner.ID, tenant.ID, "owner")
	if code != http.StatusOK || got.Name != "Acme Review" || got.Description != "Reviews." {
		t.Fatalf("edit: %d %+v %s", code, got, msg)
	}
	if l := listExtensions(t, router, owner.ID, tenant.ID, "owner"); len(l) != 1 || l[0].Name != "Acme Review" {
		t.Fatalf("list after edit = %+v", l)
	}
	if code, got, _, msg = detailsForm(t, router, "PATCH", path, nil, map[string]string{"name": "Acme Review", "description": ""}, nil, owner.ID, tenant.ID, "owner"); code != http.StatusOK || got.Description != "" {
		t.Fatalf("edit clearing the description: %d %+v %s", code, got, msg)
	}
	if row, err := q.GetExtension(context.Background(), db.GetExtensionParams{TenantID: tenant.ID, ExtID: apptest.MockExtensionID}); err != nil || row.Description != "" {
		t.Fatalf("a cleared description came back: %q, %v", row.Description, err)
	}
	if !bytes.Equal(getIcon(t, router, iconURL, owner.ID, tenant.ID), logo) {
		t.Fatal("an edit without a logo dropped the saved one")
	}
	if code, _, field, _ = detailsForm(t, router, "PATCH", path, nil, map[string]string{"name": " "}, nil, owner.ID, tenant.ID, "owner"); code != http.StatusBadRequest || field != "name" {
		t.Fatalf("empty name: %d %s", code, field)
	}
	// The limits count characters: 80 of them in any script fit, 81 do not.
	long := strings.Repeat("翻", 80)
	if code, got, _, msg = detailsForm(t, router, "PATCH", path, nil, map[string]string{"name": long}, nil, owner.ID, tenant.ID, "owner"); code != http.StatusOK || got.Name != long {
		t.Fatalf("80-character name: %d %s", code, msg)
	}
	if code, _, field, _ = detailsForm(t, router, "PATCH", path, nil, map[string]string{"name": long + "翻"}, nil, owner.ID, tenant.ID, "owner"); code != http.StatusBadRequest || field != "name" {
		t.Fatalf("81-character name: %d %s", code, field)
	}
	if code, _, _, msg = detailsForm(t, router, "PATCH", path, nil, map[string]string{"name": "Acme Review"}, nil, owner.ID, tenant.ID, "owner"); code != http.StatusOK {
		t.Fatalf("rename back: %d %s", code, msg)
	}
	if code, _, _, _ = detailsForm(t, router, "PATCH", path, nil, map[string]string{"name": "X"}, nil, pm.ID, tenant.ID, "project_manager"); code != http.StatusForbidden {
		t.Fatalf("edit by a manager = %d, want 403", code)
	}
	if code, _, _, _ = detailsForm(t, router, "PATCH", path, nil, map[string]string{"name": "X"}, nil, otherOwner.ID, other.ID, "owner"); code != http.StatusNotFound {
		t.Fatalf("edit from another organization = %d, want 404", code)
	}
	if l := listExtensions(t, router, owner.ID, tenant.ID, "owner"); l[0].Name != "Acme Review" {
		t.Fatalf("refused edits changed the name: %+v", l)
	}
}

// A zip with the Store's signed listing takes its name, summary and logo,
// with no name of its own; the Store's listing then names it, so it cannot
// be edited here. A listing signed by an untrusted key is never read.
func TestIntegrationExtensionDetails_SignedListing(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	dev, mp := edKey(1), edKey(2)
	router := apptest.NewTestRouterWithTrustedKeys(pool, file.NewMemoryStore(),
		map[string]ed25519.PublicKey{"mp1": mp.Public().(ed25519.PublicKey)})
	tenant := testutil.SeedTenant(t, q, "ListedCo")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@listed.test", "pass", "owner")
	logo := exttest.IconPNG(t, 48, 48, false)
	listing := &extsign.Listing{Name: "Listed QE", Summary: "Scores translations.", Description: "Longer words.", Icon: logo}
	zip := exttest.SignedZipOf(t, namelessManifest(t), exttest.Wasm(t), "1.0.0", dev, mp, extsign.Statement{Listing: listing}, "mp1")

	code, p, _, msg := detailsForm(t, router, "POST", "/api/ai/extensions/inspect", zip, nil, nil, owner.ID, tenant.ID, "owner")
	if code != http.StatusOK || !p.Listed || p.Name != "Listed QE" || p.Description != "Scores translations." || !bytes.Equal(p.Icon, logo) {
		t.Fatalf("inspect: %d %+v %s", code, p, msg)
	}
	// Details given with the upload do not change what the Store's
	// listing says.
	code, got, _, msg := detailsForm(t, router, "POST", "/api/ai/extensions", zip,
		map[string]string{"name": "Mine", "description": ""}, exttest.IconPNG(t, 16, 16, false), owner.ID, tenant.ID, "owner")
	if code != http.StatusCreated || got.Name != "Listed QE" || got.Description != "Scores translations." || got.Editable {
		t.Fatalf("upload: %d %+v %s", code, got, msg)
	}
	if !bytes.Equal(getIcon(t, router, "/api/ai/extensions/"+apptest.MockExtensionID+"/icon?from=zip", owner.ID, tenant.ID), logo) {
		t.Fatal("the zip fallback does not serve the listing's logo")
	}
	code, _, _, _ = detailsForm(t, router, "PATCH", "/api/ai/extensions/"+apptest.MockExtensionID, nil, map[string]string{"name": "Mine"}, nil, owner.ID, tenant.ID, "owner")
	if code != http.StatusConflict {
		t.Fatalf("edit of a Store integration = %d, want 409", code)
	}

	// Signed by a key this server does not trust: no listing, so the
	// nameless zip needs a name like any other.
	other := testutil.SeedTenant(t, q, "UnlistedCo")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "owner@unlisted.test", "pass", "owner")
	stranger := exttest.SignedZipOf(t, namelessManifest(t), exttest.Wasm(t), "1.0.0", dev, edKey(3), extsign.Statement{Listing: listing}, "mp9")
	code, _, field, msg := detailsForm(t, router, "POST", "/api/ai/extensions", stranger, nil, nil, otherOwner.ID, other.ID, "owner")
	if code != http.StatusBadRequest || field != "name" {
		t.Fatalf("untrusted listing: %d %s %s", code, field, msg)
	}

	// A listing name over the limit is cut, never refused.
	long := &extsign.Listing{Name: strings.Repeat("翻", 90)}
	longZip := exttest.SignedZipOf(t, namelessManifest(t), exttest.Wasm(t), "1.0.0", dev, mp, extsign.Statement{Listing: long}, "mp1")
	if code, p, _, msg = detailsForm(t, router, "POST", "/api/ai/extensions/inspect", longZip, nil, nil, otherOwner.ID, other.ID, "owner"); code != http.StatusOK || p.Name != strings.Repeat("翻", 80) {
		t.Fatalf("inspect with a long listing name: %d %q %s", code, p.Name, msg)
	}

	// A zip the Store signed before listings were signed in carries none:
	// the Store still names it, so details given with it are ignored.
	unlisted := exttest.SignedZip(t, "1.0.0", dev, mp, extsign.Statement{}, "mp1")
	if code, p, _, msg = detailsForm(t, router, "POST", "/api/ai/extensions/inspect", unlisted, nil, nil, otherOwner.ID, other.ID, "owner"); code != http.StatusOK || !p.Listed || p.Name != "Mock QE" {
		t.Fatalf("inspect of a Store zip with no listing: %d %+v %s", code, p, msg)
	}
	if code, got, _, msg = detailsForm(t, router, "POST", "/api/ai/extensions", unlisted, map[string]string{"name": "Mine"}, nil, otherOwner.ID, other.ID, "owner"); code != http.StatusCreated || got.Name != "Mock QE" {
		t.Fatalf("upload of a Store zip with no listing: %d %+v %s", code, got, msg)
	}

	// A listing logo this server refuses is left out: the zip installs with
	// the listing's name and its own logo.
	third := testutil.SeedTenant(t, q, "BadLogoCo")
	thirdOwner := testutil.SeedUserWithRole(t, q, third.ID, "owner@badlogo.test", "pass", "owner")
	bad := &extsign.Listing{Name: "Listed QE", Icon: exttest.IconPNG(t, 48, 24, false)}
	badZip := exttest.SignedZipOf(t, namelessManifest(t), exttest.Wasm(t), "1.0.0", dev, mp, extsign.Statement{Listing: bad}, "mp1")
	if code, p, _, msg = detailsForm(t, router, "POST", "/api/ai/extensions/inspect", badZip, nil, nil, thirdOwner.ID, third.ID, "owner"); code != http.StatusOK || p.Name != "Listed QE" || len(p.Icon) != 0 {
		t.Fatalf("inspect with a bad listing logo: %d %+v %s", code, p, msg)
	}
	if code, got, _, msg = detailsForm(t, router, "POST", "/api/ai/extensions", badZip, nil, nil, thirdOwner.ID, third.ID, "owner"); code != http.StatusCreated || got.Name != "Listed QE" {
		t.Fatalf("upload with a bad listing logo: %d %+v %s", code, got, msg)
	}
}

// The Store catalog renames every organization's integration from the
// Store and the pre-installed one, never one uploaded by hand.
func TestIntegrationSaveCatalog(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	dev, mp := edKey(1), edKey(2)
	router := apptest.NewTestRouterWithTrustedKeys(pool, file.NewMemoryStore(),
		map[string]ed25519.PublicKey{"mp1": mp.Public().(ed25519.PublicKey)})
	signed := exttest.SignedZip(t, "1.0.0", dev, mp, extsign.Statement{}, "mp1")
	var store, hand []int64
	for i, zip := range [][]byte{signed, signed, exttest.Zip(t, nil)} {
		tenant := testutil.SeedTenant(t, q, "CatalogCo"+string(rune('A'+i)))
		owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner"+string(rune('a'+i))+"@catalog.test", "pass", "owner")
		if code, _, _, msg := detailsForm(t, router, "POST", "/api/ai/extensions", zip, nil, nil, owner.ID, tenant.ID, "owner"); code != http.StatusCreated {
			t.Fatalf("install %d: %d %s", i, code, msg)
		}
		if i < 2 {
			store = append(store, tenant.ID)
		} else {
			hand = append(hand, tenant.ID)
		}
	}
	preinstall(t, q, "acme-mt", "Acme Inc.", nil)

	apps := []storeapi.CatalogApp{
		{ID: apptest.MockExtensionID, Name: "Store QE", Summary: "From the catalog."},
		{ID: "acme-mt", Name: "Acme MT", Summary: ""},
	}
	if err := extension.SaveCatalog(ctx, q, apps); err != nil {
		t.Fatal(err)
	}
	for _, id := range store {
		row, err := q.GetExtension(ctx, db.GetExtensionParams{TenantID: id, ExtID: apptest.MockExtensionID})
		if err != nil || row.Name != "Store QE" || row.Description != "From the catalog." {
			t.Fatalf("store row of tenant %d = %q %q, %v", id, row.Name, row.Description, err)
		}
	}
	row, err := q.GetExtension(ctx, db.GetExtensionParams{TenantID: hand[0], ExtID: apptest.MockExtensionID})
	if err != nil || row.Name != "Mock QE" {
		t.Fatalf("hand-uploaded row = %q, %v; want its own name", row.Name, err)
	}
	server, err := q.GetServerExtension(ctx, "acme-mt")
	if err != nil || server.Name != "Acme MT" {
		t.Fatalf("pre-installed row = %q, %v", server.Name, err)
	}
	// An empty name or summary keeps the saved one.
	apps[1].Summary = "Translates."
	if err := extension.SaveCatalog(ctx, q, apps); err != nil {
		t.Fatal(err)
	}
	apps[1].Name, apps[1].Summary = "", ""
	if err := extension.SaveCatalog(ctx, q, apps); err != nil {
		t.Fatal(err)
	}
	if server, err = q.GetServerExtension(ctx, "acme-mt"); err != nil || server.Name != "Acme MT" || server.Description != "Translates." {
		t.Fatalf("pre-installed row after an empty listing = %q %q, %v", server.Name, server.Description, err)
	}
}

// A pre-installed zip with the Store's listing shows its name, summary and
// logo, also with no name in its manifest.
func TestIntegrationInstallPreinstalled_Listing(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	svc := serverService(q, file.NewMemoryStore())
	logo := exttest.IconPNG(t, 32, 32, false)
	zip := exttest.SignedZipOf(t, namelessManifest(t), exttest.Wasm(t), "1.0.0", storeDev, storeKey,
		extsign.Statement{Preinstalled: true, Listing: &extsign.Listing{Name: "Listed QE", Summary: "Scores.", Icon: logo}}, "store1")
	if _, err := svc.InstallPreinstalled(context.Background(), pinDir(t, apptest.MockExtensionID, "1.0.0", zip)); err != nil {
		t.Fatal(err)
	}
	si := serverRow(t, svc)
	if si.Row.Name != "Listed QE" || si.Row.Description != "Scores." || !bytes.Equal(si.Row.Icon, logo) {
		t.Fatalf("pre-installed row = %q %q icon %d bytes", si.Row.Name, si.Row.Description, len(si.Row.Icon))
	}
	if r := extension.ServerResponseOf(si); r.Name != "Listed QE" || r.Description != "Scores." || r.Editable {
		t.Fatalf("response = %+v", r)
	}
}

// A listing logo this server refuses never stops a pre-installed
// integration from installing (and so the migration that installs it).
// Where the error tracker runs, it tells the Store's team.
func TestIntegrationInstallPreinstalled_BadListingLogo(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	rec := errtracktest.Install(t)
	svc := serverService(q, file.NewMemoryStore())
	zip := exttest.SignedZipOf(t, namelessManifest(t), exttest.Wasm(t), "1.0.0", storeDev, storeKey,
		extsign.Statement{Preinstalled: true, Listing: &extsign.Listing{Name: "Listed QE", Icon: exttest.IconPNG(t, 48, 24, false)}}, "store1")
	if _, err := svc.InstallPreinstalled(context.Background(), pinDir(t, apptest.MockExtensionID, "1.0.0", zip)); err != nil {
		t.Fatal(err)
	}
	if si := serverRow(t, svc); si.Row.Name != "Listed QE" || len(si.Row.Icon) != 0 {
		t.Fatalf("pre-installed row = %q icon %d bytes", si.Row.Name, len(si.Row.Icon))
	}
	if n := rec.One(t); n.ErrorClass != errtrack.ClassDependencyDegraded {
		t.Fatalf("notice class = %q", n.ErrorClass)
	}
}

// The Store catalog's name and summary are cut to the limits, never
// refused; the limits count characters.
func TestCatalogDetails(t *testing.T) {
	d := extension.CatalogDetails(storeapi.CatalogApp{Name: " " + strings.Repeat("翻", 90) + " ", Summary: strings.Repeat("é", 600)})
	if d.Name != strings.Repeat("翻", 80) || d.Description != strings.Repeat("é", 500) {
		t.Fatalf("CatalogDetails = %d, %d characters", utf8.RuneCountInString(d.Name), utf8.RuneCountInString(d.Description))
	}
}
