package publicapi_test

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"testing"
	"time"

	"openloc/internal/publicapi"
	"openloc/internal/testutil"
)

// A bilingual XLIFF in en → de: a confirmed unit and its exact repeat, a
// draft, a locked unit (translate="no") that is confirmed, and a unit
// without a target.
const breakdownXLIFF = `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="a.txt" source-language="en" target-language="de" datatype="plaintext"><body>
    <trans-unit id="1" approved="yes"><source>Hello</source><target>Hallo</target></trans-unit>
    <trans-unit id="2" approved="yes"><source>Hello</source><target>Hallo</target></trans-unit>
    <trans-unit id="3"><source>Draft</source><target state="needs-review-translation">Entwurf</target></trans-unit>
    <trans-unit id="4" translate="no" approved="yes"><source>Brand</source><target>Marke</target></trans-unit>
    <trans-unit id="5"><source>Empty</source></trans-unit>
  </body></file>
</xliff>`

// finishedImport polls a TM's imports until the given one has ended.
func finishedImport(t *testing.T, c *v1Client, base, key string, id int64) publicapi.TMImport {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		rec := c.do(http.MethodGet, base+"/imports", nil, key)
		wantStatus(t, rec, http.StatusOK)
		for _, imp := range testutil.DecodeData[[]publicapi.TMImport](t, rec) {
			if imp.ID == id && (imp.Status == "completed" || imp.Status == "failed") {
				return imp
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the import never finished")
	return publicapi.TMImport{}
}

// An import in /api/v1 carries the breakdown of its skipped units, each
// count in its own field, and include_locked takes the locked unit.
func TestIntegrationV1_TMImportBreakdown(t *testing.T) {
	q, router, cleanup := newRouter(t)
	defer cleanup()
	f := newFixture(t, q, router, "ImportBreakdown")
	c := f.client
	key := f.key(t, "project_manager")

	rec := c.do(http.MethodPost, "/api/v1/tms", map[string]any{"name": "Breakdown", "source_language": "en", "target_languages": []string{"fr"}}, key)
	wantStatus(t, rec, http.StatusCreated)
	base := fmt.Sprintf("/api/v1/tms/%d", testutil.DecodeData[publicapi.TM](t, rec).ID)

	rec = c.upload(base+"/imports", "done.xlf", breakdownXLIFF, key)
	wantStatus(t, rec, http.StatusAccepted)
	done := finishedImport(t, c, base, key, testutil.DecodeData[publicapi.TMImport](t, rec).ID)
	if done.Status != "completed" || done.TotalUnits != 5 || done.Imported != 1 || done.Skipped != 4 {
		t.Fatalf("import = %+v, want completed with 1 of 5 imported and 4 skipped", done)
	}
	b := done.Breakdown
	if b.DuplicateInFile != 1 || b.NotConfirmed != 1 || b.Locked != 1 || b.NoTranslation != 1 || b.DuplicateInTM != 0 || b.Failed != 0 {
		t.Errorf("breakdown = %+v, want 1 duplicate in the file, 1 not confirmed, 1 locked, 1 without translation", b)
	}
	if want := map[string]int32{"needs-review-translation": 1}; !maps.Equal(b.NotConfirmedStatuses, want) {
		t.Errorf("not_confirmed_statuses = %v, want %v", b.NotConfirmedStatuses, want)
	}
	// The TM declares en → fr, the file is en → de.
	if want := map[string]int32{"en|de": 1}; !maps.Equal(b.OtherLanguagePairs, want) {
		t.Errorf("other_language_pairs = %v, want %v", b.OtherLanguagePairs, want)
	}
	if len(b.FailedUnitIDs) != 0 {
		t.Errorf("failed_unit_ids = %v, want none", b.FailedUnitIDs)
	}

	// The same file again, with the locked unit: the confirmed unit is in the
	// TM by now, and its repeat still repeats it within the file.
	rec = c.uploadWith(base+"/imports", "done.xlf", []byte(breakdownXLIFF), map[string]string{"include_locked": "true"}, key)
	wantStatus(t, rec, http.StatusAccepted)
	again := finishedImport(t, c, base, key, testutil.DecodeData[publicapi.TMImport](t, rec).ID)
	if b := again.Breakdown; again.Imported != 1 || b.Locked != 0 || b.DuplicateInTM != 1 || b.DuplicateInFile != 1 {
		t.Errorf("import with include_locked = %+v, want the locked unit imported, 1 duplicate of the TM and 1 within the file", again)
	}
	rec = c.do(http.MethodGet, base+"/entries?q=Brand", nil, key)
	wantStatus(t, rec, http.StatusOK)
	entries := testutil.DecodeData[[]publicapi.TMEntry](t, rec)
	if !slices.ContainsFunc(entries, func(e publicapi.TMEntry) bool { return e.SourceText == "Brand" && e.TargetText == "Marke" }) {
		t.Errorf("entries matching Brand = %+v, want the locked unit", entries)
	}
}

// A CSV goes into a TM through /api/v1 with a mapping, and its import counts
// the rows without a source on their own; without a mapping it is refused.
func TestIntegrationV1_TMSheetImport(t *testing.T) {
	q, router, cleanup := newRouter(t)
	defer cleanup()
	f := newFixture(t, q, router, "SheetImport")
	c := f.client
	key := f.key(t, "project_manager")

	rec := c.do(http.MethodPost, "/api/v1/tms", map[string]any{"name": "Sheet", "source_language": "en", "target_languages": []string{"de", "fr"}}, key)
	wantStatus(t, rec, http.StatusCreated)
	base := fmt.Sprintf("/api/v1/tms/%d", testutil.DecodeData[publicapi.TM](t, rec).ID)
	table := []byte("English,German,French\ncar,Auto,voiture\n,Zug,train\nbus,Bus,\n")

	rec = c.uploadWith(base+"/imports", "table.csv", table, nil, key)
	wantStatus(t, rec, http.StatusBadRequest)

	mapping := `{"header_row":true,"columns":[{"column":"A","field":"source","language":"en"},` +
		`{"column":"B","field":"target","language":"de"},{"column":"C","field":"target","language":"fr"}]}`
	rec = c.uploadWith(base+"/imports", "table.csv", table, map[string]string{"mapping": mapping}, key)
	wantStatus(t, rec, http.StatusAccepted)
	done := finishedImport(t, c, base, key, testutil.DecodeData[publicapi.TMImport](t, rec).ID)
	// 3 rows × 2 targets: car's two cells and bus→Bus go in; the row
	// without English gives 2 skipped units, bus's empty French cell 1.
	if b := done.Breakdown; done.Status != "completed" || done.TotalUnits != 6 || done.Imported != 3 || b.NoSource != 2 || b.NoTranslation != 1 || b.Unreadable != 0 {
		t.Fatalf("import = %+v", done)
	}
	rec = c.do(http.MethodGet, base+"/entries", nil, key)
	wantStatus(t, rec, http.StatusOK)
	var got []string
	for _, e := range testutil.DecodeData[[]publicapi.TMEntry](t, rec) {
		got = append(got, e.SourceText+">"+e.TargetLanguage+":"+e.TargetText)
	}
	slices.Sort(got)
	if want := []string{"bus>de:Bus", "car>de:Auto", "car>fr:voiture"}; !slices.Equal(got, want) {
		t.Errorf("entries = %v, want %v", got, want)
	}
}

// /api/v1 imports take on_conflict, newest when it is missing, and say on
// the import which policy ran and what became of the conflicts.
func TestIntegrationV1_TMImportOnConflict(t *testing.T) {
	q, router, cleanup := newRouter(t)
	defer cleanup()
	f := newFixture(t, q, router, "ImportOnConflict")
	c := f.client
	key := f.key(t, "project_manager")

	rec := c.do(http.MethodPost, "/api/v1/tms", map[string]any{"name": "Conflicts", "source_language": "en", "target_languages": []string{"de"}}, key)
	wantStatus(t, rec, http.StatusCreated)
	base := fmt.Sprintf("/api/v1/tms/%d", testutil.DecodeData[publicapi.TM](t, rec).ID)
	mapping := `{"header_row":false,"columns":[{"column":"A","field":"source","language":"en"},{"column":"B","field":"target","language":"de"}]}`
	importRow := func(row, onConflict string) publicapi.TMImport {
		t.Helper()
		fields := map[string]string{"mapping": mapping}
		if onConflict != "" {
			fields["on_conflict"] = onConflict
		}
		rec := c.uploadWith(base+"/imports", "t.csv", []byte(row+"\n"), fields, key)
		wantStatus(t, rec, http.StatusAccepted)
		return finishedImport(t, c, base, key, testutil.DecodeData[publicapi.TMImport](t, rec).ID)
	}
	targets := func() []string {
		t.Helper()
		rec := c.do(http.MethodGet, base+"/entries", nil, key)
		wantStatus(t, rec, http.StatusOK)
		var out []string
		for _, e := range testutil.DecodeData[[]publicapi.TMEntry](t, rec) {
			out = append(out, e.TargetText)
		}
		slices.Sort(out)
		return out
	}

	importRow("car,Auto", "")
	if imp := importRow("car,Wagen", ""); imp.OnConflict != "newest" || imp.Breakdown.Overwritten != 1 || imp.Imported != 1 {
		t.Errorf("default import = %+v, want newest with 1 overwritten", imp)
	}
	if got := targets(); !slices.Equal(got, []string{"Wagen"}) {
		t.Errorf("entries = %v, want [Wagen]", got)
	}
	if imp := importRow("car,PKW", "review"); imp.Breakdown.HeldForReview != 1 || imp.Skipped != 1 {
		t.Errorf("review import = %+v, want 1 held", imp)
	}
	if imp := importRow("car,Auto", "both"); imp.Breakdown.KeptBoth != 1 {
		t.Errorf("both import = %+v, want 1 kept both", imp)
	}
	if got := targets(); !slices.Equal(got, []string{"Auto", "Wagen"}) {
		t.Errorf("entries = %v, want [Auto Wagen]", got)
	}
	rec = c.uploadWith(base+"/imports", "t.csv", []byte("car,Kfz\n"), map[string]string{"mapping": mapping, "on_conflict": "latest"}, key)
	wantStatus(t, rec, http.StatusBadRequest)
}
