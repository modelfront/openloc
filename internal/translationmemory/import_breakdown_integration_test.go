package translationmemory_test

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/translationmemory"
)

// xliffForTM plus one locked unit (translate="no") that is confirmed.
var xliffWithLocked = strings.Replace(xliffForTM, `<trans-unit id="5">`,
	`<trans-unit id="7" translate="no" approved="yes"><source>Brand</source><target>Marke</target></trans-unit>
    <trans-unit id="5">`, 1)

type reportRow struct {
	pos                            int32
	unit, reason, status, src, tgt string
}

func reportRows(t *testing.T, pool *pgxpool.Pool, importID int64) []reportRow {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT position, unit_id, reason, file_status, source_text, target_text
		FROM tm_import_units WHERE import_id = $1 ORDER BY position, id`, importID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []reportRow
	for rows.Next() {
		var r reportRow
		if err := rows.Scan(&r.pos, &r.unit, &r.reason, &r.status, &r.src, &r.tgt); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func breakdownOf(t *testing.T, imp db.TmImport) translationmemory.ImportBreakdown {
	t.Helper()
	bd := translationmemory.ParseImportBreakdown(imp.Breakdown)
	if bd.Skipped() != imp.Skipped {
		t.Errorf("breakdown reasons add up to %d, the import skipped %d", bd.Skipped(), imp.Skipped)
	}
	if imp.Imported+imp.Skipped != imp.TotalUnits {
		t.Errorf("imported %d + skipped %d is not the file's %d units", imp.Imported, imp.Skipped, imp.TotalUnits)
	}
	return bd
}

// An XLIFF import says why each unit it left out was left out, with the
// file's own status for the ones that are not confirmed, counts the locked
// unit, and keeps every such unit for the report.
func TestIntegrationImportBreakdown_XLIFFReasons(t *testing.T) {
	e := newXLIFFImportEnv(t)
	resp, imp := e.upload(t, "done.xlf", xliffWithLocked, nil)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("upload status %d, want 202", resp.StatusCode)
	}
	done := waitImportDone(t, e.q, imp.ID)
	if done.Status != "completed" || done.TotalUnits != 7 || done.Imported != 2 || done.Skipped != 5 {
		t.Fatalf("import = %s imported %d skipped %d total %d, want completed 2/5/7", done.Status, done.Imported, done.Skipped, done.TotalUnits)
	}
	bd := breakdownOf(t, done)
	if bd.NotConfirmed != 3 || bd.Locked != 1 || bd.NoTranslation != 1 || bd.DuplicateInTM != 0 || bd.DuplicateInFile != 0 || bd.Failed != 0 {
		t.Errorf("breakdown = %+v, want 3 not confirmed, 1 locked, 1 without translation", bd)
	}
	wantStatuses := map[string]int32{"Approved automatically": 1, "Confirmed by AI assistant": 1, "needs-review-translation": 1}
	if !maps.Equal(bd.NotConfirmedStatuses, wantStatuses) {
		t.Errorf("not confirmed statuses = %v, want %v", bd.NotConfirmedStatuses, wantStatuses)
	}
	if len(bd.OtherLanguagePairs) != 0 {
		t.Errorf("a TM without languages warned about pairs: %v", bd.OtherLanguagePairs)
	}

	want := []reportRow{
		{3, "3", translationmemory.SkipNotConfirmed, "Approved automatically", "Auto", "Automatisch"},
		{4, "6", translationmemory.SkipNotConfirmed, "Confirmed by AI assistant", "Assistant", "Assistent"},
		{5, "4", translationmemory.SkipNotConfirmed, "needs-review-translation", "Draft", "Entwurf"},
		{6, "7", translationmemory.SkipLocked, "", "Brand", "Marke"},
		{7, "5", translationmemory.SkipNoTranslation, "", "Empty", ""},
	}
	if got := reportRows(t, e.pool, imp.ID); !slices.Equal(got, want) {
		t.Errorf("report rows = %+v\nwant %+v", got, want)
	}
	for _, r := range tmRows(t, e.pool, e.tm) {
		if r.srcText == "Brand" {
			t.Error("the locked unit was imported without include_locked")
		}
	}
}

// include_locked takes a locked unit like any other: the confirmed one goes
// in, and nothing counts as locked.
func TestIntegrationImportBreakdown_IncludeLocked(t *testing.T) {
	e := newXLIFFImportEnv(t)
	resp, imp := e.upload(t, "done.xlf", xliffWithLocked, map[string]string{"include_locked": "true"})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("upload status %d, want 202", resp.StatusCode)
	}
	done := waitImportDone(t, e.q, imp.ID)
	bd := breakdownOf(t, done)
	if done.Imported != 3 || bd.Locked != 0 {
		t.Errorf("imported %d, breakdown %+v; want 3 imported and none locked", done.Imported, bd)
	}
	found := false
	for _, r := range tmRows(t, e.pool, e.tm) {
		found = found || r.srcText == "Brand" && r.tgtText == "Marke"
	}
	if !found {
		t.Error("the locked unit is not in the TM")
	}

	if resp, _ := e.upload(t, "done.xlf", xliffWithLocked, map[string]string{"include_locked": "maybe"}); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("include_locked=maybe: status %d, want 400", resp.StatusCode)
	}
}

// The preview counts a file's units and its locked ones for the import
// dialog, and writes nothing.
func TestIntegrationImportPreview_CountsLockedUnits(t *testing.T) {
	e := newXLIFFImportEnv(t)
	post := func(name, content string) *httptest.ResponseRecorder {
		return e.preview(t, e.tm, name, content, e.user, e.tenant)
	}
	rec := post("done.xlf", xliffWithLocked)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Data translationmemory.XLIFFPreview `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &env)
	if env.Data.Units != 7 || env.Data.Locked != 1 {
		t.Errorf("preview = %+v, want 7 units, 1 locked", env.Data)
	}
	if rec := post("memory.tmx", tmxUnits(1)+`</body></tmx>`); rec.Code != http.StatusBadRequest {
		t.Errorf("a TMX file: status %d, want 400", rec.Code)
	}
	imports, err := e.q.ListTMImports(context.Background(), e.tm)
	if err != nil || len(imports) != 0 {
		t.Errorf("%d import rows (%v), want none", len(imports), err)
	}
	if n := len(tmRows(t, e.pool, e.tm)); n != 0 {
		t.Errorf("TM holds %d entries, want 0", n)
	}
}

// The preview is for managers of the TM's own organization: a linguist is
// refused, and another organization finds no such TM; neither gets counts.
func TestIntegrationImportPreview_Access(t *testing.T) {
	e := newXLIFFImportEnv(t)
	linguist := testutil.SeedUserWithRole(t, e.q, e.tenant, "xliff-preview-linguist@test.com", "pass", "linguist")
	rec := e.preview(t, e.tm, "done.xlf", xliffWithLocked, linguist.ID, e.tenant)
	if rec.Code != http.StatusForbidden {
		t.Errorf("linguist: status %d, want 403", rec.Code)
	}
	if strings.Contains(rec.Body.String(), `"locked"`) {
		t.Error("a linguist got the file's counts")
	}
	manager := testutil.SeedUserWithRole(t, e.q, e.tenant, "xliff-preview-pm@test.com", "pass", "project_manager")
	if rec := e.preview(t, e.tm, "done.xlf", xliffWithLocked, manager.ID, e.tenant); rec.Code != http.StatusOK {
		t.Errorf("project manager: status %d, want 200", rec.Code)
	}

	other := testutil.SeedTenant(t, e.q, "XLIFFPreviewOther")
	outsider := testutil.SeedUser(t, e.q, other.ID, "xliff-preview-other@test.com", "pass")
	rec = e.preview(t, e.tm, "done.xlf", xliffWithLocked, outsider.ID, other.ID)
	if rec.Code != http.StatusNotFound {
		t.Errorf("another organization: status %d, want 404", rec.Code)
	}
	if strings.Contains(rec.Body.String(), `"locked"`) {
		t.Error("another organization got the file's counts")
	}
}

// preview posts content as the file name to the TM's import preview.
func (e xliffImportEnv) preview(t *testing.T, tmID int64, name, content string, userID, tenantID int64) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return testutil.DoRequestRaw(t, e.router, "POST", fmt.Sprintf("/api/tms/%d/import/preview", tmID), &buf, w.FormDataContentType(), userID, tenantID)
}

// Only a confirmed entry makes a unit a duplicate: a project's pending entry
// with the same text is not part of the memory yet, so the unit is imported.
func TestIntegrationImportBreakdown_PendingEntryIsNotADuplicate(t *testing.T) {
	e := newXLIFFImportEnv(t)
	project := testutil.SeedProject(t, e.q, e.tenant, "Pending project", "en-us", []string{"de-de"})
	testutil.Exec(t, e.pool, `
		INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text,
		                                source_hash, target_hash, created_by, updated_by, tu_id, status, project_id, origin)
		VALUES ($1, 'en-us', 'de-de', 'Hello', 'Hallo', md5('Hello'), md5('Hallo'), '', '', '', 'pending', $2, 'editor')`,
		e.tm, project.ID)

	_, imp := e.upload(t, "done.xlf", xliffForTM, nil)
	done := waitImportDone(t, e.q, imp.ID)
	bd := breakdownOf(t, done)
	if done.Imported != 2 || bd.DuplicateInTM != 0 {
		t.Errorf("imported %d, %d duplicates of the TM; want both confirmed units imported and no duplicate", done.Imported, bd.DuplicateInTM)
	}
	confirmed, err := e.q.CountTMEntries(context.Background(), db.CountTMEntriesParams{
		TmID: e.tm, Status: db.NullTmEntryStatus{TmEntryStatus: db.TmEntryStatusConfirmed, Valid: true},
	})
	if err != nil || confirmed != 2 {
		t.Errorf("TM holds %d confirmed entries (%v), want 2", confirmed, err)
	}
}

// The duplicate lookup answers only for the TM's own organization: another
// organization's id finds nothing in this TM, whatever the TM holds.
func TestIntegrationFindSameTextTMEntries_TenantScoped(t *testing.T) {
	e := newXLIFFImportEnv(t)
	entry := testutil.SeedTMEntry(t, e.q, e.tm, "en", "de", "Hello", "Hallo")
	other := testutil.SeedTenant(t, e.q, "XLIFFLookupOther")

	find := func(tenantID int64) []db.FindSameTextTMEntriesRow {
		t.Helper()
		rows, err := e.q.FindSameTextTMEntries(context.Background(), db.FindSameTextTMEntriesParams{
			TenantID: tenantID, TmID: e.tm,
			SourceLanguages: []string{"en"}, TargetLanguages: []string{"de"},
			SourceTexts: []string{"Hello"}, TargetTexts: []string{"Hallo"},
			MaxRows: 10,
		})
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	if rows := find(e.tenant); len(rows) != 1 || rows[0].Ord != 1 || rows[0].EntryID != entry.ID {
		t.Errorf("the TM's own organization finds %+v, want the entry %d for unit 1", rows, entry.ID)
	}
	if rows := find(other.ID); len(rows) != 0 {
		t.Errorf("another organization finds %+v in this TM, want nothing", rows)
	}
}

// A file whose units are all locked is refused with the way out named.
func TestIntegrationImportBreakdown_AllLockedIsRefused(t *testing.T) {
	e := newXLIFFImportEnv(t)
	doc := `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="2.0" xmlns="urn:oasis:names:tc:xliff:document:2.0" srcLang="en" trgLang="de">
  <file id="f1"><group id="g" translate="no">
    <unit id="u1"><segment state="final"><source>One</source><target>Eins</target></segment></unit>
  </group></file>
</xliff>`
	resp, _ := e.upload(t, "locked.xlf", doc, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", resp.StatusCode)
	}
	resp, imp := e.upload(t, "locked.xlf", doc, map[string]string{"include_locked": "true"})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("with include_locked: status %d, want 202", resp.StatusCode)
	}
	if done := waitImportDone(t, e.q, imp.ID); done.Imported != 1 {
		t.Errorf("imported %d, want the unit of the locked group", done.Imported)
	}
}

// Importing the same file again adds nothing: every unit it would take is
// identical to an entry of the TM, and is counted and reported as such.
func TestIntegrationImportBreakdown_SecondImportSkipsDuplicatesOfTheTM(t *testing.T) {
	e := newXLIFFImportEnv(t)
	_, first := e.upload(t, "done.xlf", xliffForTM, nil)
	waitImportDone(t, e.q, first.ID)
	before := tmRows(t, e.pool, e.tm)

	_, second := e.upload(t, "done.xlf", xliffForTM, nil)
	done := waitImportDone(t, e.q, second.ID)
	bd := breakdownOf(t, done)
	if done.Status != "completed" || done.Imported != 0 || bd.DuplicateInTM != 2 || bd.DuplicateInFile != 0 {
		t.Errorf("second import = %s imported %d, breakdown %+v; want completed, 0 imported, 2 duplicates of the TM", done.Status, done.Imported, bd)
	}
	if after := tmRows(t, e.pool, e.tm); !slices.Equal(after, before) {
		t.Errorf("TM rows changed: %+v, were %+v", after, before)
	}
	var dups []string
	for _, r := range reportRows(t, e.pool, second.ID) {
		if r.reason == translationmemory.SkipDuplicateInTM {
			dups = append(dups, r.unit)
		}
	}
	if !slices.Equal(dups, []string{"1", "2"}) {
		t.Errorf("units reported as duplicates of the TM = %v, want 1 and 2", dups)
	}
}

func tmxOf(units ...string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><tmx version="1.4"><header srclang="en" datatype="plaintext" segtype="sentence" adminlang="en" creationtool="t" creationtoolversion="1" o-tmf="t"/><body>` +
		strings.Join(units, "") + `</body></tmx>`
}

func tu(id, source, target string) string {
	return fmt.Sprintf(`<tu tuid="%s"><tuv xml:lang="en"><seg>%s</seg></tuv><tuv xml:lang="es"><seg>%s</seg></tuv></tu>`, id, source, target)
}

// A TMX unit repeated in the file goes in once, whether its twin sits in the
// same batch or in an earlier one; a unit with the same source and another
// target, or the same text and other inline tags, is a different unit and is
// kept. A unit the TM already holds is told apart from one the file repeats.
func TestIntegrationImportBreakdown_TMXDuplicates(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "TMXDup")
	user := testutil.SeedUser(t, q, tenant.ID, "tmx-dup@test.com", "pass")
	tm := testutil.SeedTM(t, q, tenant.ID, "Dup TM")
	testutil.SeedTMEntry(t, q, tm.ID, "en", "es", "Already here", "Ya está aquí")

	units := []string{
		tu("a", "Hello", "Hola"),
		tu("a-same-batch", "Hello", "Hola"),
		tu("a-other-target", "Hello", "Buenas"),
		`<tu tuid="a-tagged"><tuv xml:lang="en"><seg>Hello</seg></tuv><tuv xml:lang="es"><seg><bpt i="1">&lt;b&gt;</bpt>Hola<ept i="1">&lt;/b&gt;</ept></seg></tuv></tu>`,
		tu("in-tm", "Already here", "Ya está aquí"),
	}
	// Enough units to push the last one into a later batch than its twin.
	for i := range 600 {
		units = append(units, tu(fmt.Sprintf("f%d", i), fmt.Sprintf("Filler %d", i), fmt.Sprintf("Relleno %d", i)))
	}
	units = append(units, tu("a-later-batch", "Hello", "Hola"))

	// Keep both: the units with another target are conflicts, kept here as
	// entries of their own.
	resp, imp := uploadImport(t, router, tm.ID, "memory.tmx", tmxOf(units...), map[string]string{"on_conflict": "both"}, user.ID, tenant.ID)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("upload status %d, want 202", resp.StatusCode)
	}
	done := waitImportDone(t, q, imp.ID)
	bd := breakdownOf(t, done)
	if done.Status != "completed" || done.TotalUnits != 606 || done.Imported != 603 || bd.DuplicateInFile != 2 || bd.DuplicateInTM != 1 {
		t.Fatalf("import = %s imported %d of %d, breakdown %+v; want completed 603 of 606, 2 duplicates in the file, 1 of the TM", done.Status, done.Imported, done.TotalUnits, bd)
	}

	reasons := map[string]string{}
	for _, r := range reportRows(t, pool, imp.ID) {
		reasons[r.unit] = r.reason
	}
	want := map[string]string{
		"a-same-batch":  translationmemory.SkipDuplicateInFile,
		"a-later-batch": translationmemory.SkipDuplicateInFile,
		"in-tm":         translationmemory.SkipDuplicateInTM,
	}
	if !maps.Equal(reasons, want) {
		t.Errorf("report = %v, want %v", reasons, want)
	}

	hello := 0
	for _, e := range tmEntries(t, q, tm.ID) {
		if e.SourceText == "Hello" {
			hello++
		}
	}
	if hello != 3 {
		t.Errorf("the TM holds %d entries for Hello, want 3: Hola, Buenas and the tagged Hola", hello)
	}
	if n, err := q.CountTMEntries(context.Background(), db.CountTMEntriesParams{TmID: tm.ID}); err != nil || n != 604 {
		t.Errorf("TM holds %d entries (%v), want 604", n, err)
	}
}

// Units in a language pair the TM does not declare are imported as before;
// the breakdown warns about them by pair. A regional variant of a declared
// language is no reason to warn.
func TestIntegrationImportBreakdown_WarnsAboutOtherLanguagePairs(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "TMXPairs")
	user := testutil.SeedUser(t, q, tenant.ID, "tmx-pairs@test.com", "pass")
	tm := testutil.SeedTMWithLangs(t, q, tenant.ID, "Pairs TM", "en", []string{"de"})

	body := tmxOf(
		`<tu><tuv xml:lang="en-US"><seg>One</seg></tuv><tuv xml:lang="de-AT"><seg>Eins</seg></tuv><tuv xml:lang="fr-CA"><seg>Un</seg></tuv></tu>`,
		`<tu><tuv xml:lang="en"><seg>Two</seg></tuv><tuv xml:lang="fr-CA"><seg>Deux</seg></tuv></tu>`,
	)
	resp, imp := uploadTMX(t, router, tm.ID, body, user.ID, tenant.ID)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("upload status %d, want 202", resp.StatusCode)
	}
	done := waitImportDone(t, q, imp.ID)
	bd := breakdownOf(t, done)
	if done.Imported != 3 || done.Skipped != 0 {
		t.Errorf("imported %d skipped %d, want all 3 imported", done.Imported, done.Skipped)
	}
	want := map[string]int32{"en-us|fr-ca": 1, "en|fr-ca": 1}
	if !maps.Equal(bd.OtherLanguagePairs, want) {
		t.Errorf("other language pairs = %v, want %v", bd.OtherLanguagePairs, want)
	}
	if n, err := q.CountTMEntries(context.Background(), db.CountTMEntriesParams{TmID: tm.ID}); err != nil || n != 3 {
		t.Errorf("TM holds %d entries (%v), want 3", n, err)
	}
}
