package translationmemory_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/tmx"
	"openloc/internal/translationmemory"
)

// xliffWithLocked, its draft unit with an inline tag on both sides.
var xliffWithTaggedDraft = strings.Replace(xliffWithLocked,
	`<source>Draft</source><target state="needs-review-translation">Entwurf</target>`,
	`<source>Draft <g id="1">now</g></source><target state="needs-review-translation">Entwurf <g id="1">jetzt</g></target>`, 1)

func (e xliffImportEnv) reportAs(t *testing.T, importID int64, format string) *httptest.ResponseRecorder {
	t.Helper()
	path := fmt.Sprintf("/api/tms/%d/imports/%d/report?format=%s", e.tm, importID, format)
	return testutil.DoRequestWithRole(t, e.router, "GET", path, nil, e.user, e.tenant, "project_manager")
}

type reportUnit struct {
	id, src, tgt, srcText, tgtText string
	tagged                         bool
}

func reportUnits(t *testing.T, body []byte) []reportUnit {
	t.Helper()
	entries, err := tmx.ParseEntries(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("the report is not readable TMX: %v\n%s", err, body)
	}
	out := make([]reportUnit, len(entries))
	for i, e := range entries {
		out[i] = reportUnit{e.TUId, e.SourceLang, e.TargetLang, e.SourceText, e.TargetText, e.SourceRichText != "" && e.TargetRichText != ""}
	}
	return out
}

// The TMX report of an import holds the units it left out, in file order,
// each in the file's language pair, with its unit id, its inline tags, and
// the reason as a prop. A unit without a translation keeps an empty target.
// A report longer than one read comes out whole.
func TestIntegrationImportReport_TMXHoldsTheUnitsLeftOut(t *testing.T) {
	e := newXLIFFImportEnv(t)
	defer translationmemory.SetImportReportBatch(2)()
	_, imp := e.upload(t, "done.docx.xlf", xliffWithTaggedDraft, nil)
	waitImportDone(t, e.q, imp.ID)

	rec := e.reportAs(t, imp.ID, "tmx")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "xml") {
		t.Errorf("Content-Type = %q, want XML", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, `filename="done.docx - units not imported.tmx"`) {
		t.Errorf("Content-Disposition = %q, want the report named after the file", cd)
	}

	got := reportUnits(t, rec.Body.Bytes())
	want := []reportUnit{
		{"3", "en-us", "de-de", "Auto", "Automatisch", false},
		{"6", "en-us", "de-de", "Assistant", "Assistent", false},
		{"4", "en-us", "de-de", "Draft now", "Entwurf jetzt", true},
		{"7", "en-us", "de-de", "Brand", "Marke", false},
	}
	if len(got) != len(want) {
		t.Fatalf("units with a translation = %+v\nwant %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("unit %d = %+v, want %+v", i, got[i], want[i])
		}
	}

	body := rec.Body.String()
	for _, piece := range []string{
		`srclang="en-us"`,
		`<tu tuid="3">
      <prop type="x-skip-reason">Not confirmed</prop>
      <prop type="x-file-status">Approved automatically</prop>
      <prop type="x-position-in-file">3</prop>`,
		`<tu tuid="7">
      <prop type="x-skip-reason">Locked</prop>
      <prop type="x-position-in-file">6</prop>`,
		// The unit without a translation: its source, and a target to fill in.
		`<tu tuid="5">
      <prop type="x-skip-reason">No translation</prop>
      <prop type="x-position-in-file">7</prop>
      <tuv xml:lang="en-us">
        <seg>Empty</seg>
      </tuv>
      <tuv xml:lang="de-de">
        <seg></seg>
      </tuv>`,
	} {
		if !strings.Contains(body, piece) {
			t.Errorf("the TMX report lacks:\n%s\n\nreport:\n%s", piece, body)
		}
	}
}

// The TMX report goes back into the TM as it is: every unit with a
// translation becomes an entry, tags included, and the unit whose target is
// still empty is counted and reported as one without a translation.
func TestIntegrationImportReport_TMXImportsAgain(t *testing.T) {
	e := newXLIFFImportEnv(t)
	_, imp := e.upload(t, "done.xlf", xliffWithTaggedDraft, nil)
	waitImportDone(t, e.q, imp.ID)
	rec := e.reportAs(t, imp.ID, "tmx")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200", rec.Code)
	}

	_, again := e.upload(t, "fixed.tmx", rec.Body.String(), nil)
	done := waitImportDone(t, e.q, again.ID)
	if done.Status != "completed" || done.TotalUnits != 5 || done.Imported != 4 || done.Skipped != 1 {
		t.Fatalf("second import = %s, %d units, imported %d, skipped %d; want completed, 5 units, 4 imported, 1 skipped",
			done.Status, done.TotalUnits, done.Imported, done.Skipped)
	}
	if bd := translationmemory.ParseImportBreakdown(done.Breakdown); bd.NoTranslation != 1 {
		t.Errorf("breakdown = %+v, want 1 unit without a translation", bd)
	}
	left := reportRows(t, e.pool, again.ID)
	if len(left) != 1 || left[0].unit != "5" || left[0].reason != translationmemory.SkipNoTranslation || left[0].src != "Empty" || left[0].tgt != "" {
		t.Errorf("report rows = %+v, want unit 5 (\"Empty\") without a translation", left)
	}
	var draft *tmRow
	for _, r := range tmRows(t, e.pool, e.tm) {
		if r.srcText == "Draft now" {
			draft = &r
		}
	}
	if draft == nil {
		t.Fatal("the draft unit of the report is not in the TM")
	}
	if draft.src != "en-us" || draft.tgt != "de-de" || draft.tgtText != "Entwurf jetzt" || !strings.Contains(draft.tgtRich, "<bpt") {
		t.Errorf("draft entry = %+v, want en-us → de-de, \"Entwurf jetzt\" with its tag", *draft)
	}
}

// A TMX file can hold several language pairs: each unit of its report keeps
// its own.
func TestIntegrationImportReport_TMXKeepsEachUnitsLanguagePair(t *testing.T) {
	e := newXLIFFImportEnv(t)
	tu := func(lang, target string) string {
		return fmt.Sprintf(`<tu><tuv xml:lang="en"><seg>Hello</seg></tuv><tuv xml:lang="%s"><seg>%s</seg></tuv></tu>`, lang, target)
	}
	doc := `<?xml version="1.0" encoding="UTF-8"?><tmx version="1.4"><header srclang="en"/><body>` +
		tu("es", "Hola") + tu("es", "Hola") + tu("fr", "Bonjour") + tu("fr", "Bonjour") + `</body></tmx>`
	_, imp := e.upload(t, "pairs.tmx", doc, nil)
	done := waitImportDone(t, e.q, imp.ID)
	if done.Imported != 2 || done.Skipped != 2 {
		t.Fatalf("imported %d skipped %d, want 2/2", done.Imported, done.Skipped)
	}

	rec := e.reportAs(t, imp.ID, "tmx")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200", rec.Code)
	}
	got := reportUnits(t, rec.Body.Bytes())
	want := []reportUnit{
		{"", "en", "es", "Hello", "Hola", false},
		{"", "en", "fr", "Hello", "Bonjour", false},
	}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("report units = %+v, want %+v", got, want)
	}
	if !strings.Contains(rec.Body.String(), `<prop type="x-skip-reason">Duplicate within the file</prop>`) {
		t.Errorf("the report does not name the reason:\n%s", rec.Body.String())
	}
}

// A report whose first unit names no source language still has a header a
// TMX reader accepts: srclang "*all*".
func TestIntegrationImportReport_TMXWithoutASourceLanguage(t *testing.T) {
	e := newXLIFFImportEnv(t)
	_, imp := e.upload(t, "done.xlf", xliffWithLocked, nil)
	waitImportDone(t, e.q, imp.ID)
	if _, err := e.pool.Exec(context.Background(),
		`UPDATE tm_import_units SET source_language = '', target_language = '' WHERE import_id = $1`, imp.ID); err != nil {
		t.Fatal(err)
	}

	rec := e.reportAs(t, imp.ID, "tmx")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, `srclang="*all*"`) || strings.Contains(body, `srclang=""`) {
		t.Errorf("header srclang is not \"*all*\":\n%s", body)
	}
}

// The report comes as CSV unless the request asks for TMX; any other format
// is refused, and another organization finds no report in either format.
func TestIntegrationImportReport_Format(t *testing.T) {
	e := newXLIFFImportEnv(t)
	_, imp := e.upload(t, "done.xlf", xliffWithLocked, nil)
	waitImportDone(t, e.q, imp.ID)

	if rec := e.reportAs(t, imp.ID, "csv"); rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "csv") {
		t.Errorf("format=csv: status %d, Content-Type %q; want a CSV", rec.Code, rec.Header().Get("Content-Type"))
	}
	rec := e.reportAs(t, imp.ID, "tbx")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "format must be csv or tmx") {
		t.Errorf("format=tbx: status %d %s; want 400 naming the formats", rec.Code, rec.Body.String())
	}

	other := testutil.SeedTenant(t, e.q, "XLIFFImportTMXOther")
	outsider := testutil.SeedUser(t, e.q, other.ID, "xliff-import-tmx-other@test.com", "pass")
	path := fmt.Sprintf("/api/tms/%d/imports/%d/report?format=tmx", e.tm, imp.ID)
	rec = testutil.DoRequestWithRole(t, e.router, "GET", path, nil, outsider.ID, other.ID, "owner")
	if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "Automatisch") {
		t.Errorf("another organization: status %d, want 404 and none of the report's text", rec.Code)
	}
}
