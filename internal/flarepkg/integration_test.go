package flarepkg_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// entry is one file of a test zip, in order.
type entry struct{ name, content string }

func zipOf(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := zw.Create(e.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(e.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../parser/testdata/flare/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const project = `<?xml version="1.0" encoding="utf-8"?>
<CatapultProject Version="1" xml:lang="en-us" MasterToc="/Project/TOCs/Main.fltoc">
</CatapultProject>
`

// logo is a few bytes that are not text, as an image would be.
const logo = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x01"

// printerZip is a small Flare project: files to translate, an image, a web
// page and a skin that are not, and a built output that stays as it is.
func printerZip(t *testing.T) []byte {
	return zipOf(t,
		entry{"Printer/Printer.flprj", project},
		entry{"Printer/Content/Install.htm", fixture(t, "topic.htm")},
		entry{"Printer/Content/Web.htm", `<html><body><p>Not a topic.</p></body></html>`},
		entry{"Printer/Content/Resources/Images/logo.png", logo},
		entry{"Printer/Content/Resources/Snippets/Warning.flsnp", fixture(t, "warning.flsnp")},
		entry{"Printer/Content/Resources/PageLayouts/Print.flpgl", fixture(t, "print.flpgl")},
		entry{"Printer/Project/Targets/PDF.fltar", fixture(t, "print.fltar")},
		entry{"Printer/Project/Advanced/Language-Skin.fllng", fixture(t, "skin.fllng")},
		entry{"Printer/Project/VariableSets/General.flvar", fixture(t, "general.flvar")},
		entry{"Printer/Project/Skins/Side.flskn", `<CatapultSkin Version="1"><Strings /></CatapultSkin>`},
		entry{"Printer/Output/Owner/HTML5/Default.htm", `<html xmlns:MadCap="http://www.madcapsoftware.com/Schemas/MadCap.xsd" data-mc-target-type="WebHelp2"><body><p>Built</p></body></html>`},
	)
}

var printerFiles = []string{
	"Content/Install.htm",
	"Content/Resources/PageLayouts/Print.flpgl",
	"Content/Resources/Snippets/Warning.flsnp",
	"Project/Advanced/Language-Skin.fllng",
	"Project/Targets/PDF.fltar",
	"Project/VariableSets/General.flvar",
}

type pkgResponse struct {
	ID             int64    `json:"id"`
	Name           string   `json:"name"`
	Language       string   `json:"language"`
	FileCount      int      `json:"file_count"`
	TrackedChanges []string `json:"tracked_changes"`
	TrackedCount   int      `json:"tracked_changes_count"`
	ImportedAt     *string  `json:"imported_at"`
	Import         *struct {
		Status   string `json:"status"`
		Added    int    `json:"added"`
		Failed   int    `json:"failed"`
		Total    int    `json:"total"`
		Failures []struct {
			Name  string `json:"name"`
			Error string `json:"error"`
		} `json:"failures"`
	} `json:"import"`
}

type env struct {
	pool   *pgxpool.Pool
	q      db.Querier
	store  *file.MemoryStore
	router http.Handler
	tenant db.Tenant
	owner  db.User
}

func newEnv(t *testing.T, name string) *env {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	store := file.NewMemoryStore()
	tenant := testutil.SeedTenant(t, q, name)
	return &env{
		pool: pool, q: q, store: store, tenant: tenant,
		router: apptest.NewTestRouterWithStorage(pool, &testutil.RecordingEnqueuer{}, store),
		owner:  testutil.SeedUser(t, q, tenant.ID, "owner@"+strings.ToLower(name)+".test", "pass"),
	}
}

func (e *env) upload(t *testing.T, projectID int64, name string, content []byte) (int, pkgResponse, string) {
	t.Helper()
	rec := testutil.DoMultipartUpload(t, e.router, fmt.Sprintf("/api/projects/%d/flare-packages", projectID), name, content, nil, e.owner.ID, e.tenant.ID, "")
	return rec.Code, decode(t, rec.Body.Bytes()), rec.Body.String()
}

// mustUpload uploads a package and fails the test unless it was stored.
func (e *env) mustUpload(t *testing.T, projectID int64, name string, content []byte) pkgResponse {
	t.Helper()
	code, pkg, body := e.upload(t, projectID, name, content)
	if code != http.StatusCreated || pkg.ID == 0 {
		t.Fatalf("upload %s = %d %s", name, code, body)
	}
	return pkg
}

// list returns the project's packages.
func (e *env) list(t *testing.T, projectID int64) []pkgResponse {
	t.Helper()
	rec := testutil.DoRequest(t, e.router, "GET", fmt.Sprintf("/api/projects/%d/flare-packages", projectID), nil, e.owner.ID, e.tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var out struct {
		Data []pkgResponse `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("list: %v %s", err, rec.Body.String())
	}
	return out.Data
}

func (e *env) do(t *testing.T, method, path string, body any) (int, pkgResponse, string) {
	t.Helper()
	rec := testutil.DoRequest(t, e.router, method, path, body, e.owner.ID, e.tenant.ID)
	return rec.Code, decode(t, rec.Body.Bytes()), rec.Body.String()
}

func decode(t *testing.T, body []byte) pkgResponse {
	t.Helper()
	var out struct {
		Data pkgResponse `json:"data"`
	}
	_ = json.Unmarshal(body, &out) // error bodies have another shape; the status is checked
	return out.Data
}

// translateAll gives every segment of the project's files a German
// translation: "DE:" before the source.
func (e *env) translateAll(t *testing.T, projectID int64) {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(), `UPDATE translations t
		SET active_text = 'DE:' || s.source_text,
		    active_rich_text = CASE WHEN s.source_rich_text IS NULL THEN NULL ELSE 'DE:' || s.source_rich_text END
		FROM segments s JOIN files f ON f.id = s.file_id
		WHERE s.id = t.segment_id AND f.project_id = $1 AND t.target_language = 'de'`, projectID); err != nil {
		t.Fatal(err)
	}
}

func readZip(t *testing.T, data []byte) ([]string, map[string]string) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("not a zip: %v", err)
	}
	var names []string
	contents := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, f.Name)
		contents[f.Name] = string(b)
	}
	return names, contents
}

// A Flare project goes in as one zip and comes back as one zip per language:
// every entry in its place, the files to translate translated, the language
// set on the project file, the topics, the language skin and the target, and
// everything else byte for byte.
func TestIntegrationFlarePackage_UploadImportDownload(t *testing.T) {
	e := newEnv(t, "FlarePkgFlow")
	p := testutil.SeedProject(t, e.q, e.tenant.ID, "Printer help", "en", []string{"de"})
	uploaded := printerZip(t)

	code, pkg, body := e.upload(t, p.ID, "Printer.flprjzip", uploaded)
	if code != http.StatusCreated {
		t.Fatalf("upload = %d %s", code, body)
	}
	if pkg.FileCount != len(printerFiles) || pkg.Language != "en-us" || pkg.ImportedAt != nil || pkg.Import != nil || len(pkg.TrackedChanges) != 0 {
		t.Fatalf("uploaded package = %+v", pkg)
	}
	var files int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM files WHERE project_id = $1`, p.ID).Scan(&files); err != nil || files != 0 {
		t.Fatalf("files before Import = %d (%v), want 0", files, err)
	}

	code, pkg, body = e.do(t, "POST", fmt.Sprintf("/api/projects/%d/flare-packages/%d/import", p.ID, pkg.ID), map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("import = %d %s", code, body)
	}
	if pkg.ImportedAt == nil || pkg.Import == nil || pkg.Import.Status != "done" || pkg.Import.Added != len(printerFiles) || pkg.Import.Failed != 0 {
		t.Fatalf("imported package = %+v (import %+v)", pkg, pkg.Import)
	}
	rows, err := e.pool.Query(context.Background(), `SELECT name, format FROM files WHERE project_id = $1 ORDER BY name`, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var name, format string
		if err := rows.Scan(&name, &format); err != nil {
			t.Fatal(err)
		}
		if format != "flare" {
			t.Errorf("%s format = %s, want flare", name, format)
		}
		names = append(names, name)
	}
	rows.Close()
	if !reflect.DeepEqual(names, printerFiles) {
		t.Fatalf("project files = %q\nwant %q", names, printerFiles)
	}

	// Importing again does nothing.
	if code, _, body := e.do(t, "POST", fmt.Sprintf("/api/projects/%d/flare-packages/%d/import", p.ID, pkg.ID), map[string]any{}); code != http.StatusConflict {
		t.Fatalf("second import = %d %s, want 409", code, body)
	}

	e.translateAll(t, p.ID)
	rec := testutil.DoRequest(t, e.router, "GET", fmt.Sprintf("/api/projects/%d/flare-packages/%d/download?lang=de", p.ID, pkg.ID), nil, e.owner.ID, e.tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "de_Printer.flprjzip") {
		t.Errorf("Content-Disposition = %q", cd)
	}
	gotNames, got := readZip(t, rec.Body.Bytes())
	wantNames, src := readZip(t, uploaded)
	if !reflect.DeepEqual(gotNames, wantNames) {
		t.Fatalf("entries = %q\nwant %q", gotNames, wantNames)
	}
	for _, name := range []string{
		"Printer/Content/Web.htm", "Printer/Content/Resources/Images/logo.png",
		"Printer/Project/Skins/Side.flskn", "Printer/Output/Owner/HTML5/Default.htm",
	} {
		if got[name] != src[name] {
			t.Errorf("%s changed:\n%q", name, got[name])
		}
	}
	for name, wants := range map[string][]string{
		"Printer/Printer.flprj":                             {`xml:lang="de"`},
		"Printer/Content/Install.htm":                       {`xml:lang="de"`, `<title>DE:Install the printer</title>`},
		"Printer/Content/Resources/Snippets/Warning.flsnp":  {`DE:Unplug the printer before you open it.`},
		"Printer/Content/Resources/PageLayouts/Print.flpgl": {`DE:Page <MadCap:variable xhtml:name="System.PageNumber" /> of`},
		"Printer/Project/Targets/PDF.fltar":                 {`Language="de"`, `Title="DE:Printer Guide"`, `Comment="Printer guide for the shop"`},
		"Printer/Project/Advanced/Language-Skin.fllng":      {`xml:lang="de"`, `DE:No results found.`, `{pageref}`},
		"Printer/Project/VariableSets/General.flvar":        {`DE:Acme Printer`},
	} {
		for _, want := range wants {
			if !strings.Contains(got[name], want) {
				t.Errorf("%s lacks %s:\n%s", name, want, got[name])
			}
		}
		if strings.Contains(got[name], "en-us") {
			t.Errorf("%s kept the source language:\n%s", name, got[name])
		}
	}

	var events int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM project_events WHERE project_id = $1 AND event_type = 'file.flare_downloaded' AND details->>'target_language' = 'de'`, p.ID).Scan(&events); err != nil || events != 1 {
		t.Errorf("flare_downloaded events = %d (%v), want 1", events, err)
	}

	// A language the project does not translate into is refused.
	rec = testutil.DoRequest(t, e.router, "GET", fmt.Sprintf("/api/projects/%d/flare-packages/%d/download?lang=fr", p.ID, pkg.ID), nil, e.owner.ID, e.tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusBadRequest)

	// The project has its package; another upload needs a new project.
	if code, _, body := e.upload(t, p.ID, "Printer.zip", uploaded); code != http.StatusConflict {
		t.Fatalf("upload to a project with a package = %d %s, want 409", code, body)
	}
}

// A file with tracked changes needs the consent to read them as accepted; the
// upload lists such files and the import refuses without the consent.
func TestIntegrationFlarePackage_TrackedChangesNeedConsent(t *testing.T) {
	e := newEnv(t, "FlarePkgChanges")
	p := testutil.SeedProject(t, e.q, e.tenant.ID, "Printer help", "en", []string{"de"})
	content := zipOf(t,
		entry{"Printer.flprj", project},
		entry{"Content/Pump.htm", fixture(t, "tracked-changes.htm")},
		entry{"Content/Install.htm", fixture(t, "topic.htm")},
	)
	code, pkg, body := e.upload(t, p.ID, "Printer.zip", content)
	if code != http.StatusCreated || !reflect.DeepEqual(pkg.TrackedChanges, []string{"Content/Pump.htm"}) || pkg.TrackedCount != 1 {
		t.Fatalf("upload = %d %s", code, body)
	}
	path := fmt.Sprintf("/api/projects/%d/flare-packages/%d/import", p.ID, pkg.ID)
	if code, _, body := e.do(t, "POST", path, map[string]any{}); code != http.StatusBadRequest || !strings.Contains(body, "tracked_changes=accept") {
		t.Fatalf("import without consent = %d %s", code, body)
	}
	if code, _, body := e.do(t, "POST", path, map[string]any{"tracked_changes": "reject"}); code != http.StatusBadRequest {
		t.Fatalf("import with tracked_changes=reject = %d %s", code, body)
	}
	code, pkg, body = e.do(t, "POST", path, map[string]any{"tracked_changes": "accept"})
	if code != http.StatusOK || pkg.Import == nil || pkg.Import.Added != 2 {
		t.Fatalf("import with consent = %d %s", code, body)
	}
}

// Every zip a user can fix is refused with a message, and nothing is stored.
func TestIntegrationFlarePackage_RefusesWhatItCannotRead(t *testing.T) {
	e := newEnv(t, "FlarePkgRefuse")
	p := testutil.SeedProject(t, e.q, e.tenant.ID, "Printer help", "en", []string{"de"})
	topic := fixture(t, "topic.htm")
	for label, c := range map[string]struct {
		name    string
		content []byte
		want    string
	}{
		"not a zip":          {"Printer.zip", []byte("not a zip"), "not a zip"},
		"another extension":  {"Printer.rar", zipOf(t, entry{"P.flprj", project}), ".zip or .flprjzip"},
		"no project file":    {"Printer.zip", zipOf(t, entry{"Content/Install.htm", topic}), "no MadCap Flare project file"},
		"two project files":  {"Printer.zip", zipOf(t, entry{"A/A.flprj", project}, entry{"B/B.flprj", project}), "more than one"},
		"a path out of it":   {"Printer.zip", zipOf(t, entry{"P.flprj", project}, entry{"../evil.htm", topic}), "outside its folders"},
		"nothing to read":    {"Printer.zip", zipOf(t, entry{"P.flprj", project}, entry{"Content/logo.png", logo}), "no files to translate"},
		"another language":   {"Printer.zip", zipOf(t, entry{"P.flprj", strings.Replace(project, "en-us", "fr-fr", 1)}, entry{"Content/Install.htm", topic}), "written in French"},
		"not a project file": {"Printer.zip", zipOf(t, entry{"P.flprj", "<CatapultTarget />"}, entry{"Content/Install.htm", topic}), "is not a MadCap Flare project file"},
	} {
		code, _, body := e.upload(t, p.ID, c.name, c.content)
		if code != http.StatusBadRequest || !strings.Contains(body, c.want) {
			t.Errorf("%s: %d %s, want 400 with %q", label, code, body, c.want)
		}
	}
	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM flare_packages WHERE project_id = $1`, p.ID).Scan(&n); err != nil || n != 0 {
		t.Errorf("packages stored = %d (%v), want 0", n, err)
	}
}

// A new upload before Import replaces the waiting package; the sweep removes
// its zip later.
func TestIntegrationFlarePackage_NewUploadReplacesAWaitingOne(t *testing.T) {
	e := newEnv(t, "FlarePkgReplace")
	p := testutil.SeedProject(t, e.q, e.tenant.ID, "Printer help", "en", []string{"de"})
	first := e.mustUpload(t, p.ID, "Printer.zip", printerZip(t))
	if got := e.list(t, p.ID); len(got) != 1 || got[0].ID != first.ID {
		t.Fatalf("list after the first upload = %+v", got)
	}
	second := e.mustUpload(t, p.ID, "Printer2.zip", printerZip(t))
	if second.ID == first.ID {
		t.Fatalf("second upload kept id %d", first.ID)
	}
	if code, _, body := e.do(t, "POST", fmt.Sprintf("/api/projects/%d/flare-packages/%d/import", p.ID, first.ID), map[string]any{}); code != http.StatusNotFound {
		t.Errorf("import of the replaced package = %d %s, want 404", code, body)
	}
	if got := e.list(t, p.ID); len(got) != 1 || got[0].ID != second.ID || got[0].Name != "Printer2.zip" {
		t.Errorf("list = %+v, want only the second package", got)
	}
}

// Another tenant sees none of it, a package is reached only through its own
// project, and a linguist may not upload.
func TestIntegrationFlarePackage_TenantsProjectsAndRoles(t *testing.T) {
	e := newEnv(t, "FlarePkgIsolation")
	p := testutil.SeedProject(t, e.q, e.tenant.ID, "Printer help", "en", []string{"de"})
	other := testutil.SeedProject(t, e.q, e.tenant.ID, "Other", "en", []string{"de"})
	pkg := e.mustUpload(t, p.ID, "Printer.zip", printerZip(t))
	if got := e.list(t, p.ID); len(got) != 1 || got[0].ID != pkg.ID {
		t.Fatalf("owner's list = %+v, want the package", got)
	}
	if got := e.list(t, other.ID); len(got) != 0 {
		t.Errorf("the other project's list = %+v, want none", got)
	}

	stranger := testutil.SeedTenant(t, e.q, "FlarePkgStranger")
	strangerOwner := testutil.SeedUser(t, e.q, stranger.ID, "owner@flarepkgstranger.test", "pass")
	for _, path := range []string{
		fmt.Sprintf("/api/projects/%d/flare-packages", p.ID),
		fmt.Sprintf("/api/projects/%d/flare-packages/%d/download?lang=de", p.ID, pkg.ID),
	} {
		rec := testutil.DoRequest(t, e.router, "GET", path, nil, strangerOwner.ID, stranger.ID)
		testutil.AssertStatus(t, rec, http.StatusNotFound)
	}
	rec := testutil.DoRequest(t, e.router, "POST", fmt.Sprintf("/api/projects/%d/flare-packages/%d/import", p.ID, pkg.ID), map[string]any{}, strangerOwner.ID, stranger.ID)
	testutil.AssertStatus(t, rec, http.StatusNotFound)
	rec = testutil.DoMultipartUpload(t, e.router, fmt.Sprintf("/api/projects/%d/flare-packages", p.ID), "Printer.zip", printerZip(t), nil, strangerOwner.ID, stranger.ID, "")
	testutil.AssertStatus(t, rec, http.StatusNotFound)

	if code, _, body := e.do(t, "GET", fmt.Sprintf("/api/projects/%d/flare-packages/%d/download?lang=de", p.ID, pkg.ID), nil); code != http.StatusOK {
		t.Fatalf("download through its own project = %d %s, want 200", code, body)
	}
	if code, _, _ := e.do(t, "GET", fmt.Sprintf("/api/projects/%d/flare-packages/%d/download?lang=de", other.ID, pkg.ID), nil); code != http.StatusNotFound {
		t.Errorf("download through another project = %d, want 404", code)
	}
	if code, _, _ := e.do(t, "POST", fmt.Sprintf("/api/projects/%d/flare-packages/%d/import", other.ID, pkg.ID), map[string]any{}); code != http.StatusNotFound {
		t.Errorf("import through another project = %d, want 404", code)
	}

	linguist := testutil.SeedUserWithRole(t, e.q, e.tenant.ID, "linguist@flarepkgisolation.test", "pass", "linguist")
	rec = testutil.DoMultipartUpload(t, e.router, fmt.Sprintf("/api/projects/%d/flare-packages", p.ID), "Printer.zip", printerZip(t), nil, linguist.ID, e.tenant.ID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusForbidden)
	rec = testutil.DoRequestWithRole(t, e.router, "GET", fmt.Sprintf("/api/projects/%d/flare-packages/%d/download?lang=de", p.ID, pkg.ID), nil, linguist.ID, e.tenant.ID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusForbidden)
}
