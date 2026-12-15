package translationmemory_test

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/errtrack/errtracktest"
	"openloc/internal/testutil"
	"openloc/internal/tmx"
	"openloc/internal/translationmemory"
)

func draftRows(t *testing.T, e xliffImportEnv) []tmRow {
	t.Helper()
	var out []tmRow
	for _, r := range tmRows(t, e.pool, e.tm) {
		if r.srcText == "Draft now" {
			out = append(out, r)
		}
	}
	return out
}

// A tagged unit that went into the TM through the TMX report is the same
// unit when its XLIFF file is imported again: the TMX form of its tags and
// the XLIFF form are one unit, so the TM holds it once.
func TestIntegrationImportTagForms_ReportRoundTripAddsTheTaggedUnitOnce(t *testing.T) {
	e := newXLIFFImportEnv(t)
	_, first := e.upload(t, "done.xlf", xliffWithTaggedDraft, nil)
	waitImportDone(t, e.q, first.ID)
	rec := e.reportAs(t, first.ID, "tmx")
	if rec.Code != http.StatusOK {
		t.Fatalf("report status %d, want 200", rec.Code)
	}
	_, fixed := e.upload(t, "fixed.tmx", rec.Body.String(), nil)
	waitImportDone(t, e.q, fixed.ID)
	if rows := draftRows(t, e); len(rows) != 1 {
		t.Fatalf("after the report's import the TM holds the draft unit %d times, want once: %+v", len(rows), rows)
	}

	_, all := e.upload(t, "done.xlf", xliffWithTaggedDraft, map[string]string{"units": "all"})
	done := waitImportDone(t, e.q, all.ID)
	bd := breakdownOf(t, done)
	// Units 1 and 2 came with the first import, 3, 6 and 4 with the report.
	if done.Status != "completed" || done.Imported != 0 || bd.DuplicateInTM != 5 || bd.Locked != 1 || bd.NoTranslation != 1 {
		t.Errorf("import of every unit = %s imported %d, breakdown %+v; want completed, 0 imported, 5 duplicates of the TM, 1 locked, 1 without a translation",
			done.Status, done.Imported, bd)
	}
	reasons := map[string]string{}
	for _, r := range reportRows(t, e.pool, all.ID) {
		reasons[r.unit] = r.reason
	}
	if reasons["4"] != translationmemory.SkipDuplicateInTM {
		t.Errorf("the tagged draft unit was left out as %q, want a duplicate of a TM entry (all: %v)", reasons["4"], reasons)
	}
	if rows := draftRows(t, e); len(rows) != 1 {
		t.Errorf("the TM holds the draft unit %d times, want once: %+v", len(rows), rows)
	}
}

// A TM exported as TMX and imported again adds nothing: its tagged entries
// are duplicates like its plain ones.
func TestIntegrationImportTagForms_ExportedTMXImportsAsDuplicates(t *testing.T) {
	e := newXLIFFImportEnv(t)
	_, first := e.upload(t, "done.xlf", xliffWithTaggedDraft, map[string]string{"units": "all"})
	if done := waitImportDone(t, e.q, first.ID); done.Imported != 5 {
		t.Fatalf("first import took %d units, want 5", done.Imported)
	}
	before := tmRows(t, e.pool, e.tm)

	rec := testutil.DoRequestWithRole(t, e.router, "GET", fmt.Sprintf("/api/tms/%d/export", e.tm), nil, e.user, e.tenant, "project_manager")
	if rec.Code != http.StatusOK {
		t.Fatalf("export status %d, want 200: %s", rec.Code, rec.Body.String())
	}
	_, again := e.upload(t, "export.tmx", rec.Body.String(), nil)
	done := waitImportDone(t, e.q, again.ID)
	bd := breakdownOf(t, done)
	if done.Status != "completed" || done.TotalUnits != 5 || done.Imported != 0 || bd.DuplicateInTM != 5 {
		t.Errorf("import of the export = %s imported %d of %d, breakdown %+v; want completed, 0 of 5, 5 duplicates of the TM",
			done.Status, done.Imported, done.TotalUnits, bd)
	}
	if after := tmRows(t, e.pool, e.tm); !slices.Equal(after, before) {
		t.Errorf("TM rows changed: %+v, were %+v", after, before)
	}
}

func taggedTU(id, source, target string) string {
	return fmt.Sprintf(`<tu tuid="%s"><tuv xml:lang="en-US"><seg>%s</seg></tuv><tuv xml:lang="de-DE"><seg>%s</seg></tuv></tu>`, id, source, target)
}

// Only the form of a tag is ignored. A unit whose tag has another id, sits
// at another place or stands for other markup is its own unit and goes in;
// the same tag written in another TMX spelling repeats the unit before it.
func TestIntegrationImportTagForms_OtherTagsAreAnotherUnit(t *testing.T) {
	e := newXLIFFImportEnv(t)
	// Unit 2: Click <g id="1">here</g> → Klicken Sie <g id="1">hier</g>.
	_, first := e.upload(t, "done.xlf", xliffForTM, nil)
	waitImportDone(t, e.q, first.ID)

	const source = `Click <bpt i="1"></bpt>here<ept i="1"></ept>`
	units := []string{
		taggedTU("same", source, `Klicken Sie <bpt i="1"></bpt>hier<ept i="1"></ept>`),
		taggedTU("same-short", `Click <bpt i="1"/>here<ept i="1"/>`, `Klicken Sie <bpt i="1"/>hier<ept i="1"/>`),
		taggedTU("other-id", source, `Klicken Sie <bpt i="2"></bpt>hier<ept i="2"></ept>`),
		taggedTU("other-id-short", source, `Klicken Sie <bpt i="2"/>hier<ept i="2"/>`),
		taggedTU("other-place", source, `Klicken <bpt i="1"></bpt>Sie hier<ept i="1"></ept>`),
		taggedTU("other-markup", source, `Klicken Sie <bpt i="1">&lt;b&gt;</bpt>hier<ept i="1">&lt;/b&gt;</ept>`),
		taggedTU("no-tags", "Click here", "Klicken Sie hier"),
	}
	_, imp := e.upload(t, "tags.tmx", tmxOf(units...), map[string]string{"on_conflict": "both"})
	done := waitImportDone(t, e.q, imp.ID)
	bd := breakdownOf(t, done)
	if done.Status != "completed" || done.Imported != 4 || bd.DuplicateInTM != 1 || bd.DuplicateInFile != 2 {
		t.Errorf("import = %s imported %d, breakdown %+v; want completed, 4 imported, 1 duplicate of the TM, 2 in the file", done.Status, done.Imported, bd)
	}
	reasons := map[string]string{}
	for _, r := range reportRows(t, e.pool, imp.ID) {
		reasons[r.unit] = r.reason
	}
	want := map[string]string{
		"same":           translationmemory.SkipDuplicateInTM,
		"same-short":     translationmemory.SkipDuplicateInFile,
		"other-id-short": translationmemory.SkipDuplicateInFile,
	}
	if !maps.Equal(reasons, want) {
		t.Errorf("units left out = %v, want %v", reasons, want)
	}
	click := 0
	for _, r := range tmRows(t, e.pool, e.tm) {
		if r.srcText == "Click here" {
			click++
		}
	}
	if click != 5 {
		t.Errorf("the TM holds %d entries for \"Click here\", want 5: the first, and one each for the other id, place, markup and no tags", click)
	}
}

const (
	clickXLIFF = `Click <g id="1">here</g>`
	klickXLIFF = `Klicken Sie <g id="1">hier</g>`
	clickTMX   = `Click <bpt i="1"></bpt>here<ept i="1"></ept>`
)

func klickTMX(tagID int) string {
	return fmt.Sprintf(`Klicken Sie <bpt i="%[1]d"></bpt>hier<ept i="%[1]d"></ept>`, tagID)
}

func clickEntry(sourceRich, targetRich string) tmx.Entry {
	return tmx.Entry{
		SourceLang: "en-us", TargetLang: "de-de", SourceText: "Click here", TargetText: "Klicken Sie hier",
		SourceRichText: sourceRich, TargetRichText: targetRich,
	}
}

func (e xliffImportEnv) seedClick(t *testing.T, sourceRich, targetRich string) int64 {
	t.Helper()
	entry, err := e.q.InsertTM(context.Background(), db.InsertTMParams{
		TmID: e.tm, SourceLanguage: "en-us", TargetLanguage: "de-de",
		SourceText: "Click here", TargetText: "Klicken Sie hier", CreatedBy: "test",
		SourceRichText: sourceRich, TargetRichText: targetRich,
	})
	if err != nil {
		t.Fatal(err)
	}
	return entry.ID
}

func (e xliffImportEnv) write(t *testing.T, watermark int64, units map[string]tmx.Entry) (int, map[string]string) {
	t.Helper()
	added, left, err := translationmemory.WriteImportUnits(context.Background(),
		translationmemory.NewService(e.q, e.pool), e.tenant, e.tm, watermark, units)
	if err != nil {
		t.Fatal(err)
	}
	return added, left
}

// A TM that holds one unit in both tag forms repeats it with its oldest
// entry, whichever form the unit comes in: an entry from before the import
// began makes it a duplicate of the TM, even when a newer entry holds the
// unit's own form.
func TestIntegrationImportTagForms_OldestEntryDecidesTheReason(t *testing.T) {
	e := newXLIFFImportEnv(t)
	older := e.seedClick(t, clickXLIFF, klickXLIFF)
	e.seedClick(t, clickTMX, klickTMX(1))

	for name, unit := range map[string]tmx.Entry{
		"the newer entry's form": clickEntry(clickTMX, klickTMX(1)),
		"the older entry's form": clickEntry(clickXLIFF, klickXLIFF),
	} {
		// The import began between the two entries.
		if added, left := e.write(t, older, map[string]tmx.Entry{"u": unit}); added != 0 || left["u"] != translationmemory.SkipDuplicateInTM {
			t.Errorf("a unit in %s: added %d, left out as %q; want a duplicate of the TM", name, added, left["u"])
		}
		// The import began before both.
		if added, left := e.write(t, older-1, map[string]tmx.Entry{"u": unit}); added != 0 || left["u"] != translationmemory.SkipDuplicateInFile {
			t.Errorf("a unit in %s, both entries newer than the import: added %d, left out as %q; want a duplicate within the file", name, added, left["u"])
		}
	}
}

// Units that share a text ask for the TM's entries with that text once, so
// the rows read do not grow with the number of such units: four units of one
// text against two entries stay under a cap of three rows.
func TestIntegrationImportTagForms_UnitsSharingATextAskOnce(t *testing.T) {
	e := newXLIFFImportEnv(t)
	e.seedClick(t, clickXLIFF, klickXLIFF)
	newest := e.seedClick(t, clickXLIFF, `Klicken Sie <g id="2">hier</g>`)
	defer translationmemory.SetMaxSameTextRows(3)()

	added, left := e.write(t, newest, map[string]tmx.Entry{
		"tag-1": clickEntry(clickTMX, klickTMX(1)),
		"tag-2": clickEntry(clickTMX, klickTMX(2)),
		"tag-3": clickEntry(clickTMX, klickTMX(3)),
		"tag-4": clickEntry(clickTMX, klickTMX(4)),
	})
	want := map[string]string{"tag-1": translationmemory.SkipDuplicateInTM, "tag-2": translationmemory.SkipDuplicateInTM}
	if added != 2 || !maps.Equal(left, want) {
		t.Errorf("added %d, left out %v; want 2 added and %v", added, left, want)
	}
}

// The rows one check reads are capped. A cut check still finds the entry
// that holds a unit in the unit's own form, however many older tag variants
// of the text the TM holds; a repeat stored only in the other form, past the
// cap, is missed, and the cut is reported once.
func TestIntegrationImportTagForms_ACutCheckFindsTheUnitsOwnForm(t *testing.T) {
	e := newXLIFFImportEnv(t)
	for tagID := 5; tagID <= 8; tagID++ {
		e.seedClick(t, clickTMX, klickTMX(tagID))
	}
	newest := e.seedClick(t, clickXLIFF, klickXLIFF)
	notices := errtracktest.Install(t)
	defer translationmemory.SetMaxSameTextRows(2)()

	// The check reads the XLIFF entry and the oldest TMX one (tag 5); the
	// TMX entry with tag 8 is past the cap.
	added, left := e.write(t, newest, map[string]tmx.Entry{
		"own-form":   clickEntry(clickXLIFF, klickXLIFF),
		"other-form": clickEntry(clickXLIFF, `Klicken Sie <g id="8">hier</g>`),
	})
	want := map[string]string{"own-form": translationmemory.SkipDuplicateInTM}
	if added != 1 || !maps.Equal(left, want) {
		t.Errorf("added %d, left out %v; want the unit past the cap added and %v", added, left, want)
	}
	if n := len(tmRows(t, e.pool, e.tm)); n != 6 {
		t.Errorf("the TM holds %d entries, want its 5 and the unit past the cap", n)
	}
	if got := notices.Len(); got != 1 {
		t.Fatalf("a cut check sent %d error-tracking notices, want 1", got)
	}
	if n := notices.One(t); n.ErrorClass != errtrack.ClassTMDuplicateCheckCut {
		t.Errorf("notice class %q, want %q", n.ErrorClass, errtrack.ClassTMDuplicateCheckCut)
	}
}
