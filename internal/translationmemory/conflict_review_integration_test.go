package translationmemory_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/auth"
	"openloc/internal/testutil"
	"openloc/internal/translationmemory"
)

type conflictPage struct {
	Data    []translationmemory.ImportConflict `json:"data"`
	HasMore bool                               `json:"has_more"`
	Total   *int64                             `json:"total"`
}

func (e xliffImportEnv) conflicts(t *testing.T, tmID, userID, tenantID int64, want int) conflictPage {
	t.Helper()
	rec := testutil.DoRequest(t, e.router, "GET", fmt.Sprintf("/api/tms/%d/conflicts", tmID), nil, userID, tenantID)
	if rec.Code != want {
		t.Fatalf("list conflicts: status %d, want %d: %s", rec.Code, want, rec.Body.String())
	}
	var page conflictPage
	if want == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
	}
	return page
}

// resolve posts a decision and returns how many conflicts it decided.
func (e xliffImportEnv) resolve(t *testing.T, tmID int64, body map[string]any, want int) int {
	t.Helper()
	n, _ := e.resolveMore(t, tmID, body, want)
	return n
}

// resolveMore posts a decision and returns how many conflicts it decided,
// and whether more wait for another call.
func (e xliffImportEnv) resolveMore(t *testing.T, tmID int64, body map[string]any, want int) (int, bool) {
	t.Helper()
	rec := testutil.DoRequest(t, e.router, "POST", fmt.Sprintf("/api/tms/%d/conflicts/resolve", tmID), body, e.user, e.tenant)
	if rec.Code != want {
		t.Fatalf("resolve %v: status %d, want %d: %s", body, rec.Code, want, rec.Body.String())
	}
	var out struct {
		Data struct {
			Resolved int  `json:"resolved"`
			More     bool `json:"more"`
		} `json:"data"`
	}
	if want == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
	}
	return out.Data.Resolved, out.Data.More
}

// conflictBySource is the open conflict with source, from page.
func conflictBySource(t *testing.T, page conflictPage, source string) translationmemory.ImportConflict {
	t.Helper()
	for _, c := range page.Data {
		if c.SourceText == source {
			return c
		}
	}
	t.Fatalf("no open conflict for %q", source)
	return translationmemory.ImportConflict{}
}

// review holds every conflict, writes nothing, and lists each beside the
// entry it meets. Importing the file again holds nothing twice. A person
// then decides: take the incoming unit (the entry changes, with history),
// keep both, or keep the existing entry for all that are left.
func TestIntegrationConflictReview_Flow(t *testing.T) {
	e := newXLIFFImportEnv(t)
	alpha := e.seedAt(t, "Alpha", "Alfa-old", june)
	e.seedAt(t, "Beta", "Beta-old", june)
	e.seedAt(t, "Gamma", "Gamma-old", june)
	gone := e.seedAt(t, "Delta", "Delta-old", june)
	file := tmxOf(
		datedTU("a", "Alpha", "Alfa-new", `changeid="ana" changedate="20250701T000000Z"`),
		tu("b", "Beta", "Beta-new"), tu("g", "Gamma", "Gamma-new"), tu("d", "Delta", "Delta-new"), tu("n", "New", "Nuevo"),
	)
	done := e.importDone(t, "memory.tmx", file, "review", nil)
	if bd := breakdownOf(t, done); done.Imported != 1 || bd.HeldForReview != 4 {
		t.Errorf("imported %d, breakdown %+v; want 1 imported, 4 held", done.Imported, bd)
	}
	if got := e.targetsFor(t, "Alpha"); got != "Alfa-old" {
		t.Errorf("Alpha %q: a held unit must not be written", got)
	}
	again := e.importDone(t, "memory.tmx", file, "review", nil)
	if bd := breakdownOf(t, again); bd.HeldForReview != 4 {
		t.Errorf("second import breakdown %+v, want 4 held", bd)
	}

	page := e.conflicts(t, e.tm, e.user, e.tenant, http.StatusOK)
	if len(page.Data) != 4 || page.Total == nil || *page.Total != 4 {
		t.Fatalf("conflicts %d (total %v), want 4: held once however often imported", len(page.Data), page.Total)
	}
	a := conflictBySource(t, page, "Alpha")
	if a.Existing == nil || a.Existing.Text != "Alfa-old" || a.Incoming.Text != "Alfa-new" || a.Incoming.By != "ana" ||
		a.Incoming.Date == nil || *a.Incoming.Date != "2025-07-01T00:00:00Z" || a.FileName != "memory.tmx" || a.UnitID != "a" {
		t.Errorf("Alpha conflict = %+v (existing %+v)", a, a.Existing)
	}

	// Another TM of the organization does not reach these conflicts.
	other := testutil.SeedTM(t, e.q, e.tenant, "Other TM")
	if n := e.resolve(t, other.ID, map[string]any{"resolution": "take_incoming", "ids": []int64{a.ID}}, http.StatusOK); n != 0 {
		t.Errorf("another TM decided %d conflicts, want 0", n)
	}

	if n := e.resolve(t, e.tm, map[string]any{"resolution": "take_incoming", "ids": []int64{a.ID}}, http.StatusOK); n != 1 {
		t.Errorf("take_incoming decided %d, want 1", n)
	}
	if got := e.targetsFor(t, "Alpha"); got != "Alfa-new" {
		t.Errorf("Alpha %q, want Alfa-new", got)
	}
	if h := e.historyOf(t, alpha); len(h) != 1 || h[0].target != "Alfa-old" || h[0].reason != "import_review" || h[0].by == nil || *h[0].by != e.user {
		t.Errorf("Alpha history %+v, want Alfa-old, import_review, by the reviewer", h)
	}
	// Deciding it again changes nothing.
	if n := e.resolve(t, e.tm, map[string]any{"resolution": "keep_both", "ids": []int64{a.ID}}, http.StatusOK); n != 0 {
		t.Errorf("a decided conflict was decided again (%d)", n)
	}

	b := conflictBySource(t, page, "Beta")
	e.resolve(t, e.tm, map[string]any{"resolution": "keep_both", "ids": []int64{b.ID}}, http.StatusOK)
	if got := e.targetsFor(t, "Beta"); got != "Beta-old, Beta-new" {
		t.Errorf("Beta %q, want both", got)
	}

	// An entry deleted since: taking the unit adds it.
	testutil.Exec(t, e.pool, `DELETE FROM translation_memory WHERE id = $1`, gone)
	d := conflictBySource(t, e.conflicts(t, e.tm, e.user, e.tenant, http.StatusOK), "Delta")
	if d.Existing != nil {
		t.Errorf("Delta existing %+v, want none: the entry is gone", d.Existing)
	}
	e.resolve(t, e.tm, map[string]any{"resolution": "take_incoming", "ids": []int64{d.ID}}, http.StatusOK)
	if got := e.targetsFor(t, "Delta"); got != "Delta-new" {
		t.Errorf("Delta %q, want Delta-new as a new entry", got)
	}

	if n := e.resolve(t, e.tm, map[string]any{"resolution": "keep_existing", "all": true}, http.StatusOK); n != 1 {
		t.Errorf("keep_existing for all decided %d, want the 1 left", n)
	}
	if got := e.targetsFor(t, "Gamma"); got != "Gamma-old" {
		t.Errorf("Gamma %q, want Gamma-old", got)
	}
	if page := e.conflicts(t, e.tm, e.user, e.tenant, http.StatusOK); len(page.Data) != 0 || *page.Total != 0 {
		t.Errorf("%d conflicts left, want none", len(page.Data))
	}
}

// Deciding all works through the held conflicts a chunk at a time, a bounded
// number of chunks per call that says when more wait, and overwrites one
// entry once per unit, in order, when several units meet it.
func TestIntegrationConflictReview_AllInChunks(t *testing.T) {
	e := newXLIFFImportEnv(t)
	defer translationmemory.SetResolveChunk(2, 2)()
	id := e.seedAt(t, "Same", "Cero", june)
	var units []string
	for i, target := range []string{"Uno", "Dos", "Tres", "Cuatro", "Cinco"} {
		units = append(units, tu(fmt.Sprint(i), "Same", target))
	}
	e.importDone(t, "memory.tmx", tmxOf(units...), "review", nil)
	all := map[string]any{"resolution": "take_incoming", "all": true}
	if n, more := e.resolveMore(t, e.tm, all, http.StatusOK); n != 4 || !more {
		t.Errorf("first call decided %d (more %v), want 2 chunks of 2 and more to come", n, more)
	}
	if page := e.conflicts(t, e.tm, e.user, e.tenant, http.StatusOK); *page.Total != 1 {
		t.Errorf("%d conflicts wait after the first call, want 1", *page.Total)
	}
	if n, more := e.resolveMore(t, e.tm, all, http.StatusOK); n != 1 || more {
		t.Errorf("second call decided %d (more %v), want the last 1 and nothing more", n, more)
	}
	if got := e.targetsFor(t, "Same"); got != "Cinco" {
		t.Errorf("entries %q, want the last unit, Cinco", got)
	}
	var history []string
	for _, h := range e.historyOf(t, id) {
		history = append(history, h.target)
	}
	if got := strings.Join(history, " "); got != "Cero Uno Dos Tres Cuatro" {
		t.Errorf("history %s, want every earlier target in order", got)
	}
}

// The held conflicts download as CSV with both targets, or as TMX with the
// incoming units and the existing target as a prop.
func TestIntegrationConflictReview_Export(t *testing.T) {
	e := newXLIFFImportEnv(t)
	e.seedAt(t, "Hello", "Hola", june)
	e.importDone(t, "memory.tmx", tmxOf(tu("h", "Hello", "Buenas")), "review", nil)
	csvRec := testutil.DoRequest(t, e.router, "GET", fmt.Sprintf("/api/tms/%d/conflicts/export", e.tm), nil, e.user, e.tenant)
	if csvRec.Code != http.StatusOK || !strings.Contains(csvRec.Body.String(), "memory.tmx,1,h,Hello,Hola,") ||
		!strings.Contains(csvRec.Body.String(), ",Buenas,") {
		t.Errorf("CSV %d:\n%s", csvRec.Code, csvRec.Body.String())
	}
	tmxRec := testutil.DoRequest(t, e.router, "GET", fmt.Sprintf("/api/tms/%d/conflicts/export?format=tmx", e.tm), nil, e.user, e.tenant)
	body := tmxRec.Body.String()
	if tmxRec.Code != http.StatusOK || !strings.Contains(body, "<seg>Buenas</seg>") || !strings.Contains(body, `<prop type="x-existing-target">Hola</prop>`) {
		t.Errorf("TMX %d:\n%s", tmxRec.Code, body)
	}
	if rec := testutil.DoRequest(t, e.router, "GET", fmt.Sprintf("/api/tms/%d/conflicts/export?format=xlsx", e.tm), nil, e.user, e.tenant); rec.Code != http.StatusBadRequest {
		t.Errorf("format=xlsx: status %d, want 400", rec.Code)
	}
}

// The conflict routes are for managers and above of the TM's organization:
// a linguist is refused, another organization finds no such TM, and a
// decision must name a resolution and either conflicts or all.
func TestIntegrationConflictReview_Access(t *testing.T) {
	e := newXLIFFImportEnv(t)
	e.seedAt(t, "Hello", "Hola", june)
	e.importDone(t, "memory.tmx", tmxOf(tu("h", "Hello", "Buenas")), "review", nil)
	held := e.conflicts(t, e.tm, e.user, e.tenant, http.StatusOK).Data[0]

	linguist := testutil.SeedUserWithRole(t, e.q, e.tenant, "review-linguist@test.com", "pass", "linguist")
	manager := testutil.SeedUserWithRole(t, e.q, e.tenant, "review-pm@test.com", "pass", "project_manager")
	other := testutil.SeedTenant(t, e.q, "ReviewOther")
	outsider := testutil.SeedUser(t, e.q, other.ID, "review-other@test.com", "pass")
	decide := map[string]any{"resolution": "take_incoming", "ids": []int64{held.ID}}
	for _, c := range []struct {
		name           string
		user, tenant   int64
		want           int
		method, suffix string
		body           any
	}{
		{"linguist list", linguist.ID, e.tenant, http.StatusForbidden, "GET", "", nil},
		{"linguist export", linguist.ID, e.tenant, http.StatusForbidden, "GET", "/export", nil},
		{"linguist resolve", linguist.ID, e.tenant, http.StatusForbidden, "POST", "/resolve", decide},
		{"outsider list", outsider.ID, other.ID, http.StatusNotFound, "GET", "", nil},
		{"outsider export", outsider.ID, other.ID, http.StatusNotFound, "GET", "/export", nil},
		{"outsider resolve", outsider.ID, other.ID, http.StatusNotFound, "POST", "/resolve", decide},
		{"manager list", manager.ID, e.tenant, http.StatusOK, "GET", "", nil},
	} {
		rec := testutil.DoRequest(t, e.router, c.method, fmt.Sprintf("/api/tms/%d/conflicts%s", e.tm, c.suffix), c.body, c.user, c.tenant)
		if rec.Code != c.want || (c.want != http.StatusOK && strings.Contains(rec.Body.String(), "Buenas")) {
			t.Errorf("%s: status %d, want %d: %s", c.name, rec.Code, c.want, rec.Body.String())
		}
	}
	if got := e.targetsFor(t, "Hello"); got != "Hola" {
		t.Errorf("entries %q after refused decisions, want Hola", got)
	}

	for _, body := range []map[string]any{
		{"resolution": "drop", "all": true},
		{"resolution": "keep_both"},
		{"resolution": "keep_both", "all": true, "ids": []int64{held.ID}},
	} {
		e.resolve(t, e.tm, body, http.StatusBadRequest)
	}
}

// conflictRows counts a TM's held conflicts: open, and decided.
func (e xliffImportEnv) conflictRows(t *testing.T, tmID int64) (open, decided int) {
	t.Helper()
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE resolved_at IS NULL),
		count(*) FILTER (WHERE resolved_at IS NOT NULL) FROM tm_import_conflicts WHERE tm_id = $1`, tmID).Scan(&open, &decided); err != nil {
		t.Fatal(err)
	}
	return open, decided
}

// A decided conflict goes once its import leaves the TM's latest 10; one
// that waits stays, however many imports follow, and another TM's decided
// conflicts stay with their own imports.
func TestIntegrationConflictReview_TrimKeepsOpenConflicts(t *testing.T) {
	e := newXLIFFImportEnv(t)
	e.seedAt(t, "Open", "Abierto", june)
	decidedID := e.seedAt(t, "Decided", "Decidido", june)
	e.importDone(t, "first.tmx", tmxOf(tu("o", "Open", "Abierta"), tu("d", "Decided", "Decidida")), "review", nil)
	page := e.conflicts(t, e.tm, e.user, e.tenant, http.StatusOK)
	if n := e.resolve(t, e.tm, map[string]any{"resolution": "keep_existing", "ids": []int64{conflictBySource(t, page, "Decided").ID}}, http.StatusOK); n != 1 {
		t.Fatalf("decided %d, want 1", n)
	}

	sibling := testutil.SeedTM(t, e.q, e.tenant, "Sibling TM").ID
	e.seedEntryIn(t, sibling, "Decided", "Decidido", june)
	resp, imp := uploadImport(t, e.router, sibling, "sibling.tmx", tmxOf(tu("s", "Decided", "Decidida")), map[string]string{"on_conflict": "review"}, e.user, e.tenant)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("sibling upload status %d", resp.StatusCode)
	}
	waitImportDone(t, e.q, imp.ID)
	if n := e.resolve(t, sibling, map[string]any{"resolution": "keep_existing", "all": true}, http.StatusOK); n != 1 {
		t.Fatalf("decided %d on the sibling TM, want 1", n)
	}

	for i := range 10 {
		e.importDone(t, fmt.Sprintf("later-%d.tmx", i), tmxOf(tu("l", fmt.Sprintf("Later %d", i), "Luego")), "", nil)
	}
	if open, decided := e.conflictRows(t, e.tm); open != 1 || decided != 0 {
		t.Errorf("the TM holds %d open and %d decided conflicts, want the open one kept and the decided one gone", open, decided)
	}
	if page := e.conflicts(t, e.tm, e.user, e.tenant, http.StatusOK); len(page.Data) != 1 || page.Data[0].SourceText != "Open" {
		t.Errorf("listed %+v, want the open conflict on Open", page.Data)
	}
	if open, decided := e.conflictRows(t, sibling); open != 0 || decided != 1 {
		t.Errorf("the sibling TM holds %d open and %d decided conflicts, want its decided one kept", open, decided)
	}
	if target, _ := e.targetOf(t, decidedID); target != "Decidido" {
		t.Errorf("the decided entry is %q, want it as it was kept", target)
	}
}

// A unit that names "human", the creationid and changeid older OpenLoc TMX
// exports carry, names nobody: kept beside an entry the editor wrote, it goes in under the
// deciding user, as an import entry beside the editor's.
func TestIntegrationConflictReview_KeepBothBesideAnEditorEntry(t *testing.T) {
	e := newXLIFFImportEnv(t)
	id := e.seedAt(t, "Hello", "Hola", june)
	if _, err := e.pool.Exec(context.Background(), `UPDATE translation_memory SET created_by = '', updated_by = '', origin = 'editor' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	e.importDone(t, "export.tmx", tmxOf(datedTU("h", "Hello", "Buenas", `creationid="human" changeid="human"`)), "review", nil)
	if n := e.resolve(t, e.tm, map[string]any{"resolution": "keep_both", "all": true}, http.StatusOK); n != 1 {
		t.Fatalf("decided %d, want 1", n)
	}
	entries := e.entriesFor(t, "Hello")
	if len(entries) != 2 || entries[0].target != "Hola" || entries[1].target != "Buenas" {
		t.Fatalf("entries %+v, want Hola and Buenas", entries)
	}
	user, err := e.q.GetUser(context.Background(), e.user)
	if err != nil {
		t.Fatal(err)
	}
	var createdBy, updatedBy string
	if err := e.pool.QueryRow(context.Background(), `SELECT created_by, updated_by FROM translation_memory WHERE id = $1`,
		entries[1].id).Scan(&createdBy, &updatedBy); err != nil {
		t.Fatal(err)
	}
	if want := auth.UserLabel(user.Name, user.Email); createdBy != want || updatedBy != want {
		t.Errorf("the kept unit is stored as created by %q, updated by %q; want the deciding user %q", createdBy, updatedBy, want)
	}
}

// Taking the incoming translation is a decision made now: an import that
// comes later with a file dated before the decision does not undo it under
// the default Keep newest, even when the taken unit is older still.
func TestIntegrationConflictReview_TakeIncomingIsDatedWhenDecided(t *testing.T) {
	e := newXLIFFImportEnv(t)
	e.seedAt(t, "Hello", "Hola", june)
	e.importDone(t, "old.tmx", tmxOf(datedTU("h", "Hello", "Buenas", `changedate="20250101T000000Z"`)), "review", nil)
	if n := e.resolve(t, e.tm, map[string]any{"resolution": "take_incoming", "all": true}, http.StatusOK); n != 1 {
		t.Fatalf("decided %d, want 1", n)
	}
	done := e.importDone(t, "between.tmx", tmxOf(datedTU("h", "Hello", "Holi", `changedate="20250301T000000Z"`)), "", nil)
	if got := e.targetsFor(t, "Hello"); got != "Buenas" {
		t.Errorf("Hello is %q, want the taken Buenas kept", got)
	}
	if bd := breakdownOf(t, done); bd.KeptExisting != 1 || bd.Overwritten != 0 {
		t.Errorf("kept existing %d, overwritten %d; want the later file's older unit kept out", bd.KeptExisting, bd.Overwritten)
	}
}
