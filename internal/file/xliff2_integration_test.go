package file_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// An XLIFF 2.0 file uploads with its targets, statuses, string ids and notes;
// translated in OpenLoc, it downloads with only the targets and states
// changed, and the download re-imports into the same segments.
func TestIntegrationXLIFF2_UploadTranslateDownload(t *testing.T) {
	f := newSnapshotFixture(t, "XLIFF2RoundTrip")
	ctx := context.Background()
	content, err := os.ReadFile("../parser/testdata/xliff2.xlf")
	if err != nil {
		t.Fatal(err)
	}
	project := testutil.SeedProject(t, f.q, f.tenant.ID, "App", "en", []string{"fr"})
	fileID := f.uploadAs(t, project.ID, "strings.xlf", "application/xliff+xml", string(content))

	type row struct {
		status, text string
		fileNotes    []string
		notes        []string
		stringID     string
	}
	got := map[string]row{}
	rows, err := f.pool.Query(ctx, `SELECT s.segment_key, t.status::text, COALESCE(t.active_text, ''),
			s.file_notes, COALESCE(s.notes, '{}'), COALESCE(s.string_id, '')
		FROM segments s JOIN translations t ON t.segment_id = s.id
		WHERE s.file_id = $1 AND t.target_language = 'fr'`, fileID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var key string
		var r row
		if err := rows.Scan(&key, &r.status, &r.text, &r.fileNotes, &r.notes, &r.stringID); err != nil {
			t.Fatal(err)
		}
		if len(r.notes) == 0 {
			r.notes = nil
		}
		if len(r.fileNotes) == 0 {
			r.fileNotes = nil
		}
		got[key] = r
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	fileWide := []string{"File-wide note"}
	for key, w := range map[string]row{
		"greeting":    {"approved", "Bonjour", fileWide, []string{"Shown on the home page"}, "home.greeting"},
		"login.title": {"needs_review", "", fileWide, []string{"Sign-in screen"}, "login.title"},
		"intro:a":     {"needs_review", "", fileWide, nil, "intro"},
		"intro:b":     {"approved", "Deuxième phrase.", fileWide, nil, "intro"},
		"f2/greeting": {"needs_review", "", nil, nil, "greeting"},
	} {
		if g := got[key]; !reflect.DeepEqual(g, w) {
			t.Errorf("%s: got %+v, want %+v", key, g, w)
		}
	}
	if len(got) != 7 {
		t.Errorf("got %d segments, want 7: %v", len(got), got)
	}

	set := func(key, status, text, rich string) {
		t.Helper()
		var richArg any
		if rich != "" {
			richArg = rich
		}
		if _, err := f.pool.Exec(ctx, `UPDATE translations t SET status = $3::translation_status, active_text = $4, active_rich_text = $5
			FROM segments s WHERE s.id = t.segment_id AND s.file_id = $1 AND s.segment_key = $2`,
			fileID, key, status, text, richArg); err != nil {
			t.Fatal(err)
		}
	}
	var codesSource string
	if err := f.pool.QueryRow(ctx, `SELECT source_rich_text FROM segments WHERE file_id = $1 AND segment_key = 'codes'`, fileID).Scan(&codesSource); err != nil {
		t.Fatal(err)
	}
	codesFR := strings.NewReplacer("Click ", "Cliquez ", ">here<", ">ici<").Replace(codesSource)
	set("login.title", "approved", "Connexion", "")
	set("intro:a", "needs_review", "Première phrase.", "")
	set("codes", "approved", "Cliquez ici now and bold ACME.x", codesFR)

	out, _, err := pipeline.NewService(f.q, pipeline.NewPgxTxRunner(f.pool), f.store).ExportFile(ctx, f.tenant.ID, fileID, "fr")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(
		`<segment>
          <source>Sign in</source>`, `<segment state="translated">
          <source>Sign in</source><target>Connexion</target>`,
		"<source>First sentence.</source>", "<source>First sentence.</source><target>Première phrase.</target>",
		`<em startRef="m2"/></source>
      </segment>`, `<em startRef="m2"/></source><target>Cliquez <pc id="1" dataRefStart="d1" dataRefEnd="d2" fs:fs="b">ici</pc> now<ph id="2" dataRef="d3"/> and <sc id="3" dataRef="d1"/>bold<ec startRef="3" dataRef="d2"/> <mrk id="m1" translate="no">ACME</mrk>.<sm id="m2" type="comment" value="check"/>x<em startRef="m2"/></target>
      </segment>`,
	).Replace(string(content))
	want = strings.Replace(want, "<segment>\n        <source>Click", `<segment state="translated">`+"\n        <source>Click", 1)
	if withoutApprovalMarkers(string(out)) != want {
		t.Errorf("download differs from the upload outside the targets and states:\n%s", out)
	}

	segs, err := parser.XLIFF{}.Parse(out)
	if err != nil {
		t.Fatalf("the download does not parse: %v", err)
	}
	for _, s := range segs {
		if s.Key == "codes" && s.TargetRichText != codesFR {
			t.Errorf("codes target re-parsed as %q, want %q", s.TargetRichText, codesFR)
		}
	}
}

const reimportXLIFF2 = `<?xml version="1.0" encoding="UTF-8"?>
<xliff xmlns="urn:oasis:names:tc:xliff:document:2.0" version="2.0" srcLang="en" trgLang="%s">
  <file id="f1">
    <unit id="u1">
      <segment state="translated"><source>Hello world</source><target>Bonjour <ph id="1"/>monde</target></segment>
    </unit>
    <unit id="u2">
      <segment><source>Goodbye</source><target>Au revoir</target></segment>
    </unit>
  </file>
</xliff>`

// "Update from XLIFF" takes a translated XLIFF 2.0 file: its targets land in
// the segments with the same keys, codes included, and its trgLang must name
// the language being updated.
func TestIntegrationReimportXLIFF2(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	fx := seedReimportFixture(t, pool, q, "ReimportXLIFF2", "P", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "u1", SourceText: "Hello world", Status: db.TranslationStatusNeedsReview},
		{Key: "u2", SourceText: "Goodbye", Status: db.TranslationStatusNeedsReview},
	})

	rec := testutil.DoFileUploadWithRole(t, router, reimportPath(fx.FileID, "fr", "", ""),
		"reimport.xlf", fmt.Sprintf(reimportXLIFF2, "de"), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if st := loadTranslation(t, pool, fx.TranslationByKey["u1"]); st.ActiveText != "" {
		t.Fatalf("a German file wrote the French row: %q", st.ActiveText)
	}

	rec = testutil.DoFileUploadWithRole(t, router, reimportPath(fx.FileID, "fr", "", ""),
		"reimport.xlf", fmt.Sprintf(reimportXLIFF2, "fr"), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if res := decodeReimportResult(t, rec.Body.Bytes()); res.Data.Updated != 2 || !res.Data.Applied {
		t.Fatalf("re-import: %+v", res.Data)
	}
	u1 := loadTranslation(t, pool, fx.TranslationByKey["u1"])
	if u1.ActiveText != "Bonjour monde" || u1.ActiveRichText != `Bonjour <x id="1"></x>monde` {
		t.Errorf("u1: %q / %q", u1.ActiveText, u1.ActiveRichText)
	}
	if u2 := loadTranslation(t, pool, fx.TranslationByKey["u2"]); u2.ActiveText != "Au revoir" {
		t.Errorf("u2: %q", u2.ActiveText)
	}
}

// approvalMarker is the openloc:approval marker an export writes on a unit,
// and the namespace it declares for it; sdlApprovalOnly is an SDLXLIFF
// sdl:seg whose only child is its approval value, and sdlApprovalValue that
// value. The parser tests pin all three.
var (
	approvalMarker   = regexp.MustCompile(` (openloc:approval="[a-z]+"|xmlns:openloc="urn:openloc:xliff")`)
	sdlApprovalOnly  = regexp.MustCompile(`(<sdl:seg [^>]*[^/])><sdl:value key="OpenLocApproval">[a-z]+</sdl:value></sdl:seg>`)
	sdlApprovalValue = regexp.MustCompile(`<sdl:value key="OpenLocApproval">[a-z]+</sdl:value>`)
)

// withoutApprovalMarkers is an export without its approval markers, for a
// test about the rest of the file.
func withoutApprovalMarkers(doc string) string {
	doc = sdlApprovalOnly.ReplaceAllString(doc, "$1/>")
	return approvalMarker.ReplaceAllString(sdlApprovalValue.ReplaceAllString(doc, ""), "")
}
