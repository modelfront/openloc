package translationmemory_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/translationmemory"
)

// A bilingual XLIFF 1.2 file in en-US → de-DE: two confirmed units (one with
// an inline tag), one unit OpenLoc approved automatically and one the AI
// assistant approved, one unconfirmed unit, and one unit without a target.
const xliffForTM = `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2" xmlns:openloc="urn:openloc:xliff">
  <file original="a.txt" source-language="en-US" target-language="de-DE" datatype="plaintext"><body>
    <trans-unit id="1" approved="yes"><source>Hello</source><target>Hallo</target></trans-unit>
    <trans-unit id="2"><source>Click <g id="1">here</g></source><target state="final">Klicken Sie <g id="1">hier</g></target></trans-unit>
    <trans-unit id="3" openloc:approval="auto"><source>Auto</source><target state="translated">Automatisch</target></trans-unit>
    <trans-unit id="6" openloc:approval="assistant"><source>Assistant</source><target state="translated">Assistent</target></trans-unit>
    <trans-unit id="4"><source>Draft</source><target state="needs-review-translation">Entwurf</target></trans-unit>
    <trans-unit id="5"><source>Empty</source></trans-unit>
  </body></file>
</xliff>`

type tmRow struct {
	src, tgt, srcText, tgtText, tgtRich string
}

func tmRows(t *testing.T, pool *pgxpool.Pool, tmID int64) []tmRow {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT source_language, target_language, source_text, target_text, COALESCE(target_rich_text, '')
		FROM translation_memory WHERE tm_id = $1 ORDER BY source_text`, tmID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []tmRow
	for rows.Next() {
		var r tmRow
		if err := rows.Scan(&r.src, &r.tgt, &r.srcText, &r.tgtText, &r.tgtRich); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

type xliffImportEnv struct {
	pool   *pgxpool.Pool
	q      db.Querier
	router chi.Router
	user   int64
	tenant int64
	tm     int64
}

func newXLIFFImportEnv(t *testing.T) xliffImportEnv {
	t.Helper()
	t.Setenv("TMPDIR", t.TempDir())
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	tenant := testutil.SeedTenant(t, q, "XLIFFImport")
	user := testutil.SeedUser(t, q, tenant.ID, "xliff-import@test.com", "pass")
	tm := testutil.SeedTM(t, q, tenant.ID, "XLIFF TM")
	return xliffImportEnv{pool: pool, q: q, router: apptest.NewTestRouter(pool), user: user.ID, tenant: tenant.ID, tm: tm.ID}
}

func (e xliffImportEnv) upload(t *testing.T, name, content string, fields map[string]string) (*http.Response, db.TmImport) {
	t.Helper()
	return uploadImport(t, e.router, e.tm, name, content, fields, e.user, e.tenant)
}

// By default only confirmed units go in, never the ones OpenLoc approved
// automatically or through the AI assistant;
// the file's languages (normalized) and inline tags are kept, and every other
// unit counts as skipped.
func TestIntegrationXLIFFImport_DefaultTakesConfirmedUnitsOnly(t *testing.T) {
	e := newXLIFFImportEnv(t)
	resp, imp := e.upload(t, "done.xlf", xliffForTM, nil)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("upload status %d, want 202", resp.StatusCode)
	}
	done := waitImportDone(t, e.q, imp.ID)
	if done.Status != "completed" || done.Imported != 2 || done.Skipped != 4 || done.TotalUnits != 6 {
		t.Errorf("import = %s imported %d skipped %d total %d, want completed 2/4/6", done.Status, done.Imported, done.Skipped, done.TotalUnits)
	}
	got := tmRows(t, e.pool, e.tm)
	want := []tmRow{
		{"en-us", "de-de", "Click here", "Klicken Sie hier", `Klicken Sie <g id="1">hier</g>`},
		{"en-us", "de-de", "Hello", "Hallo", ""},
	}
	if len(got) != len(want) {
		t.Fatalf("TM rows = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// units=all takes every unit with a target, whatever its status; a unit
// without a target is still skipped.
func TestIntegrationXLIFFImport_AllUnitsWithATarget(t *testing.T) {
	e := newXLIFFImportEnv(t)
	resp, imp := e.upload(t, "done.xliff", xliffForTM, map[string]string{"units": "all"})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("upload status %d, want 202", resp.StatusCode)
	}
	done := waitImportDone(t, e.q, imp.ID)
	if done.Status != "completed" || done.Imported != 5 || done.Skipped != 1 {
		t.Errorf("import = %s imported %d skipped %d, want completed 5/1", done.Status, done.Imported, done.Skipped)
	}
	if n := len(tmRows(t, e.pool, e.tm)); n != 5 {
		t.Errorf("TM holds %d entries, want 5", n)
	}
}

// A target that holds only an inline tag is a translation: the unit goes in
// with its tag.
func TestIntegrationXLIFFImport_TagOnlyTargetIsATranslation(t *testing.T) {
	e := newXLIFFImportEnv(t)
	doc := `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="a.txt" source-language="en-US" target-language="de-DE" datatype="plaintext"><body>
    <trans-unit id="1" approved="yes"><source>Hello</source><target>Hallo</target></trans-unit>
    <trans-unit id="2" approved="yes"><source>Logo <x id="1"/></source><target><x id="1"/></target></trans-unit>
  </body></file>
</xliff>`
	_, imp := e.upload(t, "tags.xlf", doc, nil)
	done := waitImportDone(t, e.q, imp.ID)
	if done.Status != "completed" || done.Imported != 2 || done.Skipped != 0 {
		t.Fatalf("import = %s imported %d skipped %d, want completed 2/0", done.Status, done.Imported, done.Skipped)
	}
	var logo *tmRow
	for _, r := range tmRows(t, e.pool, e.tm) {
		if r.srcText == "Logo" {
			logo = &r
		}
	}
	if logo == nil || logo.tgtText != "" || logo.tgtRich == "" {
		t.Errorf("tag-only entry = %+v, want a target with no text and its tag", logo)
	}
}

// An SDLXLIFF counts Trados's own confirmation levels.
func TestIntegrationXLIFFImport_SDLXLIFF(t *testing.T) {
	e := newXLIFFImportEnv(t)
	doc := `<?xml version="1.0" encoding="utf-8"?>
<xliff xmlns:sdl="http://sdl.com/FileTypes/SdlXliff/1.0" version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="a.docx" source-language="en-US" target-language="fr-FR" datatype="x-sdlfilterframework2"><body>
    <trans-unit id="tu1">
      <source>One. Two.</source>
      <seg-source><mrk mtype="seg" mid="1">One.</mrk> <mrk mtype="seg" mid="2">Two.</mrk></seg-source>
      <target><mrk mtype="seg" mid="1">Un.</mrk> <mrk mtype="seg" mid="2">Deux.</mrk></target>
      <sdl:seg-defs><sdl:seg id="1" conf="ApprovedTranslation"/><sdl:seg id="2" conf="Draft"/></sdl:seg-defs>
    </trans-unit>
  </body></file>
</xliff>`
	resp, imp := e.upload(t, "doc.docx.sdlxliff", doc, nil)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("upload status %d, want 202", resp.StatusCode)
	}
	done := waitImportDone(t, e.q, imp.ID)
	if done.Imported != 1 || done.Skipped != 1 {
		t.Errorf("import imported %d skipped %d, want 1/1", done.Imported, done.Skipped)
	}
	got := tmRows(t, e.pool, e.tm)
	if len(got) != 1 || got[0].srcText != "One." || got[0].tgtText != "Un." || got[0].tgt != "fr-fr" {
		t.Errorf("TM rows = %+v, want the approved One. → Un.", got)
	}
}

// A client SDLXLIFF that OpenLoc rebuilt marks its units with who confirmed
// them; the file's own confirmation alone would let the automatic one in.
func TestIntegrationXLIFFImport_RebuiltSDLXLIFFKeepsAutoApprovalsOut(t *testing.T) {
	e := newXLIFFImportEnv(t)
	doc := `<?xml version="1.0" encoding="utf-8"?>
<xliff xmlns:sdl="http://sdl.com/FileTypes/SdlXliff/1.0" version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2" xmlns:openloc="urn:openloc:xliff">
  <file original="a.docx" source-language="en-US" target-language="fr-FR" datatype="x-sdlfilterframework2"><body>
    <trans-unit id="tu1" openloc:approval="auto">
      <source>One.</source><seg-source><mrk mtype="seg" mid="1">One.</mrk></seg-source>
      <target><mrk mtype="seg" mid="1">Un.</mrk></target>
      <sdl:seg-defs><sdl:seg id="1" conf="Translated"/></sdl:seg-defs>
    </trans-unit>
    <trans-unit id="tu2" openloc:approval="human">
      <source>Two.</source><seg-source><mrk mtype="seg" mid="2">Two.</mrk></seg-source>
      <target><mrk mtype="seg" mid="2">Deux.</mrk></target>
      <sdl:seg-defs><sdl:seg id="2" conf="Translated"/></sdl:seg-defs>
    </trans-unit>
  </body></file>
</xliff>`
	resp, imp := e.upload(t, "doc.docx.sdlxliff", doc, nil)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("upload status %d, want 202", resp.StatusCode)
	}
	waitImportDone(t, e.q, imp.ID)
	got := tmRows(t, e.pool, e.tm)
	if len(got) != 1 || got[0].tgtText != "Deux." {
		t.Errorf("TM rows = %+v, want only the person's Deux.", got)
	}
}

// Files that cannot give a TM entry are refused at upload, with nothing
// recorded or written.
func TestIntegrationXLIFFImport_RefusedAtUpload(t *testing.T) {
	e := newXLIFFImportEnv(t)
	noLangs := strings.Replace(xliffForTM, `source-language="en-US" target-language="de-DE" `, "", 1)
	mixed := strings.Replace(xliffForTM, `</file>`, `</file><file original="b" source-language="en-US" target-language="fr"><body/></file>`, 1)
	unconfirmed := strings.NewReplacer(`approved="yes"`, "", `state="final"`, `state="new"`, `state="translated"`, `state="new"`).Replace(xliffForTM)
	for _, tc := range []struct {
		name, file, content string
		fields              map[string]string
		msg                 string // the reason the user reads
	}{
		{"no languages", "a.xlf", noLangs, nil, "does not name its source and target language"},
		{"files in different languages", "a.xlf", mixed, nil, "different language pairs"},
		// The reason names the dialog's option and the API's value.
		{"no confirmed unit", "a.xlf", unconfirmed, nil, `choose "All with a translation" (units=all)`},
		{"unknown units value", "a.xlf", xliffForTM, map[string]string{"units": "some"}, "units must be"},
		{"broken XML", "a.xlf", `<xliff version="1.2"><file source-language="en" target-language="de"><body><trans-unit id="1"><source>a</source><target>b`, nil, "invalid XLIFF file"},
		// Not XML at all: the file's name says which format the reason names.
		{"not XML, XLIFF name", "a.sdlxliff", "this is not xml at all <<", nil, "invalid XLIFF file"},
		{"not XML, TMX name", "a.tmx", "this is not xml at all <<", nil, "invalid TMX file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, _ := e.upload(t, tc.file, tc.content, tc.fields)
			if resp.StatusCode != http.StatusBadRequest {
				t.Errorf("status %d, want 400", resp.StatusCode)
			}
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatal(err)
			}
			var env struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal(body, &env); err != nil || !strings.Contains(env.Error.Message, tc.msg) {
				t.Errorf("message %q (%v), want it to contain %q", env.Error.Message, err, tc.msg)
			}
		})
	}
	imports, err := e.q.ListTMImports(context.Background(), e.tm)
	if err != nil || len(imports) != 0 {
		t.Errorf("%d import rows (%v), want none", len(imports), err)
	}
	if n := len(tmRows(t, e.pool, e.tm)); n != 0 {
		t.Errorf("TM holds %d entries, want 0", n)
	}
}

// An XLIFF over the size cap is refused at upload; one at the cap imports.
func TestIntegrationXLIFFImport_SizeCap(t *testing.T) {
	e := newXLIFFImportEnv(t)
	defer translationmemory.SetMaxXLIFFImportSize(int64(len(xliffForTM)))()
	if resp, _ := e.upload(t, "big.xlf", xliffForTM+"\n", nil); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("XLIFF over the cap: status %d, want 400", resp.StatusCode)
	}
	imports, err := e.q.ListTMImports(context.Background(), e.tm)
	if err != nil || len(imports) != 0 {
		t.Errorf("%d import rows (%v), want none", len(imports), err)
	}
	resp, imp := e.upload(t, "fits.xlf", xliffForTM, nil)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("XLIFF at the cap: status %d, want 202", resp.StatusCode)
	}
	waitImportDone(t, e.q, imp.ID)
}

// A TMX upload imports as before whatever the units field says.
func TestIntegrationXLIFFImport_UnitsIgnoredForTMX(t *testing.T) {
	e := newXLIFFImportEnv(t)
	resp, imp := e.upload(t, "memory.tmx", tmxUnits(3)+`</body></tmx>`, map[string]string{"units": "all"})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("upload status %d, want 202", resp.StatusCode)
	}
	if done := waitImportDone(t, e.q, imp.ID); done.Imported != 3 {
		t.Errorf("TMX import imported %d, want 3", done.Imported)
	}
}
