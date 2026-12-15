package file_test

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/ptr"
	"openloc/internal/testutil"
)

// Three empty Trados segments, and two the CAT tool filled from its TM and
// its MT.
const fillSDLXLIFF = `<?xml version="1.0" encoding="utf-8"?>
<xliff xmlns:sdl="http://sdl.com/FileTypes/SdlXliff/1.0" version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="a.docx" source-language="en-US" target-language="de-DE" datatype="x-sdlfilterframework2"><body>
    <trans-unit id="tm">
      <source>Close the lid.</source>
      <seg-source><mrk mtype="seg" mid="1">Close the lid.</mrk></seg-source>
      <target><mrk mtype="seg" mid="1"></mrk></target>
      <sdl:seg-defs><sdl:seg id="1"/></sdl:seg-defs>
    </trans-unit>
    <trans-unit id="cm">
      <source>Open the lid.</source>
      <seg-source><mrk mtype="seg" mid="2">Open the lid.</mrk></seg-source>
      <target><mrk mtype="seg" mid="2"></mrk></target>
      <sdl:seg-defs><sdl:seg id="2"/></sdl:seg-defs>
    </trans-unit>
    <trans-unit id="mt">
      <source>Press start.</source>
      <seg-source><mrk mtype="seg" mid="3">Press start.</mrk></seg-source>
      <target><mrk mtype="seg" mid="3"></mrk></target>
      <sdl:seg-defs><sdl:seg id="3"/></sdl:seg-defs>
    </trans-unit>
    <trans-unit id="fileTM">
      <source>Wait.</source>
      <seg-source><mrk mtype="seg" mid="4">Wait.</mrk></seg-source>
      <target><mrk mtype="seg" mid="4">Warten.</mrk></target>
      <sdl:seg-defs><sdl:seg id="4" conf="Draft" origin="tm" origin-system="Example TM" percent="78"/></sdl:seg-defs>
    </trans-unit>
    <trans-unit id="fileMT">
      <source>Stop.</source>
      <seg-source><mrk mtype="seg" mid="5">Stop.</mrk></seg-source>
      <target><mrk mtype="seg" mid="5">Anhalten.</mrk></target>
      <sdl:seg-defs><sdl:seg id="5" conf="Draft" origin="mt" origin-system="Example MT"/></sdl:seg-defs>
    </trans-unit>
  </body></file>
</xliff>`

// fill writes text into the row as a TM or MT fill, the way pre-translation
// records one.
func (f editedMatchFixture) fill(t *testing.T, id int64, text string, kind db.TranslationHistoryKind, origin db.TranslationOrigin, pct *int16) {
	t.Helper()
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `UPDATE translations SET active_text = $2, active_rich_text = NULL WHERE id = $1`, id, text); err != nil {
		t.Fatal(err)
	}
	if err := pipeline.EmitAutomationHistoryInTx(ctx, f.q, pipeline.AutomationEmitOpts{
		TranslationID: id, Kind: kind, Origin: origin, Text: &text, TmMatchPercent: pct, CreatedBy: &f.userID,
	}); err != nil {
		t.Fatal(err)
	}
}

// The "Translated file" of an uploaded SDLXLIFF writes the TM and MT fills
// OpenLoc made on their sdl:seg, as Trados records them, so Trados shows the
// match. The fills the file recorded stay as they were.
func TestIntegrationExportSDLXLIFF_WritesOpenLocFill(t *testing.T) {
	f := uploadSDLXLIFF(t, "sdlxliff-fill-export", fillSDLXLIFF)
	rows := f.rows(t)
	f.fill(t, rows["tm"].id, "Schließen Sie den Deckel.", db.TranslationHistoryKindTm, db.TranslationOriginTm, ptr.To[int16](90))
	f.fill(t, rows["cm"].id, "Öffnen Sie den Deckel.", db.TranslationHistoryKindTm, db.TranslationOriginTm, ptr.To[int16](101))
	f.fill(t, rows["mt"].id, "Drücken Sie Start.", db.TranslationHistoryKindMt, db.TranslationOriginMt, nil)

	job, err := f.q.GetJobByFileAndLang(context.Background(), db.GetJobByFileAndLangParams{FileID: f.fileID, TargetLanguage: "de"})
	if err != nil {
		t.Fatal(err)
	}
	rec := testutil.DoRequest(t, f.router, "GET", fmt.Sprintf("/api/jobs/%d/export", job.ID), nil, f.userID, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	out := rec.Body.String()
	for _, want := range []string{
		`<sdl:seg id="1" conf="Draft" origin="tm" percent="90"/>`,
		`<sdl:seg id="2" conf="Draft" origin="tm" percent="100" text-match="SourceAndTarget"/>`,
		`<sdl:seg id="3" conf="Draft" origin="mt"/>`,
		`<sdl:seg id="4" conf="Draft" origin="tm" origin-system="Example TM" percent="78"/>`,
		`<sdl:seg id="5" conf="Draft" origin="mt" origin-system="Example MT"/>`,
		`Schließen Sie den Deckel.`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("export lacks %s\n%s", want, out)
		}
	}
}

// Segments the CAT tool filled, and one a translator edited from a match.
const legacyFillSDLXLIFF = `<?xml version="1.0" encoding="utf-8"?>
<xliff xmlns:sdl="http://sdl.com/FileTypes/SdlXliff/1.0" version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="a.docx" source-language="en-US" target-language="de-DE" datatype="x-sdlfilterframework2"><body>
    <trans-unit id="fileTM">
      <source>Wait.</source>
      <seg-source><mrk mtype="seg" mid="1">Wait.</mrk></seg-source>
      <target><mrk mtype="seg" mid="1">Warten.</mrk></target>
      <sdl:seg-defs><sdl:seg id="1" conf="Draft" origin="tm" origin-system="Example TM" percent="78"/></sdl:seg-defs>
    </trans-unit>
    <trans-unit id="edited">
      <source>Stop.</source>
      <seg-source><mrk mtype="seg" mid="2">Stop.</mrk></seg-source>
      <target><mrk mtype="seg" mid="2">Halt.</mrk></target>
      <sdl:seg-defs><sdl:seg id="2" conf="Translated" origin="interactive"><sdl:prev-origin origin="tm" origin-system="Example TM" percent="88"/></sdl:seg></sdl:seg-defs>
    </trans-unit>
    <trans-unit id="refilled">
      <source>Go.</source>
      <seg-source><mrk mtype="seg" mid="3">Go.</mrk></seg-source>
      <target><mrk mtype="seg" mid="3">Los.</mrk></target>
      <sdl:seg-defs><sdl:seg id="3" conf="Draft" origin="tm" origin-system="Example TM" percent="70"/></sdl:seg-defs>
    </trans-unit>
  </body></file>
</xliff>`

// A row whose match_from_file is false but whose latest fill event is the
// file import keeps its file's sdl:seg in the Translated file and the
// SDLXLIFF download; one OpenLoc filled after the import gets OpenLoc's fill.
func TestIntegrationExportSDLXLIFF_LegacyFileMatchKept(t *testing.T) {
	f := uploadSDLXLIFF(t, "sdlxliff-legacy-fill", legacyFillSDLXLIFF)
	if _, err := f.pool.Exec(context.Background(), `
		UPDATE translations t SET match_from_file = false
		FROM segments s WHERE s.id = t.segment_id AND s.file_id = $1`, f.fileID); err != nil {
		t.Fatal(err)
	}
	f.fill(t, f.rows(t)["refilled"].id, "Gehen Sie.", db.TranslationHistoryKindTm, db.TranslationOriginTm, ptr.To[int16](92))
	job, err := f.q.GetJobByFileAndLang(context.Background(), db.GetJobByFileAndLangParams{FileID: f.fileID, TargetLanguage: "de"})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/jobs/%d/export", "/api/jobs/%d/export?format=sdlxliff"} {
		rec := testutil.DoRequest(t, f.router, "GET", fmt.Sprintf(path, job.ID), nil, f.userID, f.tenantID)
		testutil.AssertStatus(t, rec, http.StatusOK)
		if strings.Contains(path, "sdlxliff") && !strings.Contains(rec.Header().Get("Content-Disposition"), "a.docx_de.sdlxliff") {
			t.Errorf("SDLXLIFF download name: %q", rec.Header().Get("Content-Disposition"))
		}
		out := rec.Body.String()
		for _, want := range []string{
			`<sdl:seg id="1" conf="Draft" origin="tm" origin-system="Example TM" percent="78"/>`,
			`<sdl:seg id="2" conf="Translated" origin="interactive"><sdl:prev-origin origin="tm" origin-system="Example TM" percent="88"/><sdl:value key="OpenLocApproval">human</sdl:value></sdl:seg>`,
		} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: export changed the file's match, lacks %s\n%s", path, want, out)
			}
		}
		if seg := regexp.MustCompile(`<sdl:seg id="3"[^>]*>`).FindString(out); !strings.Contains(seg, `percent="92"`) || strings.Contains(seg, "Example TM") {
			t.Errorf("%s: the segment OpenLoc filled after the import must carry OpenLoc's 92%%, got %s", path, seg)
		}
	}
}
