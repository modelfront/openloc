package translationmemory_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/errtrack/errtracktest"
	"openloc/internal/testutil"
	"openloc/internal/translationmemory"
)

// seedAt adds a confirmed en→es entry to the env's TM, last changed at, and
// returns its id.
func (e xliffImportEnv) seedAt(t *testing.T, source, target string, at time.Time) int64 {
	t.Helper()
	return e.seedEntryIn(t, e.tm, source, target, at)
}

// seedEntryIn adds a confirmed en→es entry to tmID, last changed at, and
// returns its id.
func (e xliffImportEnv) seedEntryIn(t *testing.T, tmID int64, source, target string, at time.Time) int64 {
	t.Helper()
	var id int64
	if err := e.pool.QueryRow(context.Background(), `INSERT INTO translation_memory (tm_id, source_language, target_language,
		source_text, target_text, source_hash, target_hash, created_by, updated_by, created_at, updated_at)
		VALUES ($1, 'en', 'es', $2, $3, md5($2), md5($3), 'seed', 'seed', $4, $4) RETURNING id`,
		tmID, source, target, at).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

type conflictEntryRow struct {
	id        int64
	target    string
	updatedBy string
	updatedAt time.Time
}

// entriesFor lists the TM's entries with source, oldest first.
func (e xliffImportEnv) entriesFor(t *testing.T, source string) []conflictEntryRow {
	t.Helper()
	rows, err := e.pool.Query(context.Background(), `SELECT id, target_text, updated_by, updated_at
		FROM translation_memory WHERE tm_id = $1 AND source_text = $2 ORDER BY id`, e.tm, source)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []conflictEntryRow
	for rows.Next() {
		var r conflictEntryRow
		if err := rows.Scan(&r.id, &r.target, &r.updatedBy, &r.updatedAt); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

// targetsFor is the targets of the TM's entries with source, oldest first.
func (e xliffImportEnv) targetsFor(t *testing.T, source string) string {
	t.Helper()
	var out []string
	for _, r := range e.entriesFor(t, source) {
		out = append(out, r.target)
	}
	return strings.Join(out, ", ")
}

type historyRow struct {
	target, reason string
	by             *int64
}

// historyOf is the entry's history, oldest first.
func (e xliffImportEnv) historyOf(t *testing.T, entryID int64) []historyRow {
	t.Helper()
	rows, err := e.pool.Query(context.Background(), `SELECT target_text, change_reason, changed_by_user_id
		FROM translation_memory_history WHERE entry_id = $1 ORDER BY id`, entryID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []historyRow
	for rows.Next() {
		var r historyRow
		if err := rows.Scan(&r.target, &r.reason, &r.by); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

// importDone uploads a file with on_conflict (none when "") and waits for
// the import to end.
func (e xliffImportEnv) importDone(t *testing.T, name, content, onConflict string, fields map[string]string) db.TmImport {
	t.Helper()
	if fields == nil {
		fields = map[string]string{}
	}
	if onConflict != "" {
		fields["on_conflict"] = onConflict
	}
	resp, imp := e.upload(t, name, content, fields)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("upload status %d, want 202", resp.StatusCode)
	}
	done := waitImportDone(t, e.q, imp.ID)
	if done.Status != "completed" {
		t.Fatalf("import %s: %v", done.Status, done.ErrorMessage)
	}
	if done.Imported+done.Skipped != done.TotalUnits {
		t.Errorf("imported %d + skipped %d != %d units", done.Imported, done.Skipped, done.TotalUnits)
	}
	return done
}

// datedTU is an en→es unit with the given <tu> attributes.
func datedTU(id, source, target, attrs string) string {
	return fmt.Sprintf(`<tu tuid="%s" %s><tuv xml:lang="en"><seg>%s</seg></tuv><tuv xml:lang="es"><seg>%s</seg></tuv></tu>`, id, attrs, source, target)
}

var june = time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)

// With no on_conflict the import keeps the newer translation: a unit with a
// later change date (or creation date) overwrites the newest entry with its
// source, an earlier one leaves it, and a unit without a date, with a date
// in the future or of the same second wins, because the file wins. Every
// overwrite keeps the old target in the entry's history, queues the entry
// for the search index, and adds no entry.
func TestIntegrationImportConflict_NewestByDate(t *testing.T) {
	e := newXLIFFImportEnv(t)
	ids := map[string]int64{}
	for _, s := range []string{"One", "Two", "Three", "Four", "Five", "Seven"} {
		ids[s] = e.seedAt(t, s, s+"-old", june)
	}
	testutil.Exec(t, e.pool, `DELETE FROM tm_index_outbox`)

	done := e.importDone(t, "memory.tmx", tmxOf(
		datedTU("t1", "One", "One-new", `changeid="reviewer02" changedate="20250701T000000Z"`),
		datedTU("t2", "Two", "Two-new", `changedate="20250101T000000Z"`),
		datedTU("t3", "Three", "Three-new", ``),
		datedTU("t4", "Four", "Four-new", `changedate="20991231T000000Z"`),
		datedTU("t5", "Five", "Five-new", `changedate="20250601T120000Z"`),
		datedTU("t6", "Six", "Seis", `changedate="20250101T000000Z"`),
		datedTU("t7", "Seven", "Seven-new", `creationdate="20250101T000000Z"`),
	), "", nil)

	if done.OnConflict != "newest" {
		t.Errorf("on_conflict = %q, want newest", done.OnConflict)
	}
	bd := breakdownOf(t, done)
	if done.TotalUnits != 7 || done.Imported != 5 || bd.Overwritten != 4 || bd.KeptExisting != 2 || bd.KeptBoth != 0 {
		t.Errorf("import %d units, %d imported, breakdown %+v; want 7, 5 imported of which 4 overwritten, 2 kept existing",
			done.TotalUnits, done.Imported, bd)
	}
	for source, want := range map[string]string{
		"One": "One-new", "Two": "Two-old", "Three": "Three-new", "Four": "Four-new", "Five": "Five-new", "Six": "Seis", "Seven": "Seven-old",
	} {
		if got := e.targetsFor(t, source); got != want {
			t.Errorf("%s: entries %q, want only %q", source, got, want)
		}
	}
	one := e.entriesFor(t, "One")[0]
	if !one.updatedAt.Equal(time.Date(2025, 7, 1, 0, 0, 0, 0, time.UTC)) || one.updatedBy != "reviewer02" {
		t.Errorf("One changed %v by %q, want the unit's 2025-07-01 and reviewer02", one.updatedAt, one.updatedBy)
	}
	if three := e.entriesFor(t, "Three")[0]; !strings.Contains(three.updatedBy, "xliff-import@test.com") || time.Since(three.updatedAt) > time.Minute {
		t.Errorf("Three changed %v by %q, want now by the importing user", three.updatedAt, three.updatedBy)
	}
	for _, s := range []string{"One", "Three", "Four", "Five"} {
		h := e.historyOf(t, ids[s])
		if len(h) != 1 || h[0].target != s+"-old" || h[0].reason != "import" || h[0].by == nil || *h[0].by != e.user {
			t.Errorf("%s history = %+v, want the old target, reason import, by the importing user", s, h)
		}
	}
	if h := e.historyOf(t, ids["Two"]); len(h) != 0 {
		t.Errorf("Two kept, yet has history %+v", h)
	}
	var queued int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM tm_index_outbox WHERE entry_id = $1 AND op = 'upsert'`,
		ids["One"]).Scan(&queued); err != nil || queued != 1 {
		t.Errorf("overwritten entry queued %d times for the search index (%v), want 1", queued, err)
	}
	var kept []string
	for _, r := range reportRows(t, e.pool, done.ID) {
		kept = append(kept, r.unit+":"+r.reason)
	}
	if got := strings.Join(kept, " "); got != "t2:kept_existing t7:kept_existing" {
		t.Errorf("report = %s, want t2 and t7 kept existing", got)
	}
}

// existing leaves the entry and reports the unit; both adds the unit beside
// it, as imports did before the choice. An unknown policy is refused before
// anything is imported.
func TestIntegrationImportConflict_ExistingAndBoth(t *testing.T) {
	e := newXLIFFImportEnv(t)
	id := e.seedAt(t, "Hello", "Hola", june)
	file := tmxOf(datedTU("t1", "Hello", "Buenas", `changedate="20260101T000000Z"`))

	done := e.importDone(t, "memory.tmx", file, "existing", nil)
	if bd := breakdownOf(t, done); done.Imported != 0 || bd.KeptExisting != 1 || done.OnConflict != "existing" {
		t.Errorf("existing: imported %d, breakdown %+v, on_conflict %q; want 0, 1 kept existing", done.Imported, bd, done.OnConflict)
	}
	if got := e.targetsFor(t, "Hello"); got != "Hola" {
		t.Errorf("existing: entries %q, want Hola", got)
	}

	done = e.importDone(t, "memory.tmx", file, "both", nil)
	if bd := breakdownOf(t, done); done.Imported != 1 || bd.KeptBoth != 1 || bd.Overwritten != 0 {
		t.Errorf("both: imported %d, breakdown %+v; want 1, kept both", done.Imported, bd)
	}
	if got := e.targetsFor(t, "Hello"); got != "Hola, Buenas" {
		t.Errorf("both: entries %q, want Hola, Buenas", got)
	}
	if h := e.historyOf(t, id); len(h) != 0 {
		t.Errorf("history %+v, want none: nothing was overwritten", h)
	}

	resp, _ := e.upload(t, "memory.tmx", file, map[string]string{"on_conflict": "latest"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("on_conflict=latest: status %d, want 400", resp.StatusCode)
	}
	if imports, err := e.q.ListTMImports(context.Background(), e.tm); err != nil || len(imports) != 2 {
		t.Errorf("%d imports (%v), want the 2 before the refused one", len(imports), err)
	}
}

// Units of one file that share a source meet each other: the later unit is
// the incoming one. Under newest (no dates) the last one wins and the
// earlier targets go to the history; under existing the first one stays.
// Only the newest entry is overwritten when several share the source.
func TestIntegrationImportConflict_InFile(t *testing.T) {
	e := newXLIFFImportEnv(t)
	file := tmxOf(tu("a", "Same", "Uno"), tu("b", "Same", "Dos"), tu("c", "Same", "Tres"))

	done := e.importDone(t, "memory.tmx", file, "newest", nil)
	if bd := breakdownOf(t, done); done.Imported != 3 || bd.Overwritten != 2 {
		t.Errorf("newest: imported %d, breakdown %+v; want 3, 2 overwritten", done.Imported, bd)
	}
	rows := e.entriesFor(t, "Same")
	if len(rows) != 1 || rows[0].target != "Tres" {
		t.Fatalf("newest: entries %+v, want one, Tres", rows)
	}
	h := e.historyOf(t, rows[0].id)
	if len(h) != 2 || h[0].target != "Uno" || h[1].target != "Dos" {
		t.Errorf("newest: history %+v, want Uno then Dos", h)
	}

	e2 := newXLIFFImportEnv(t)
	done = e2.importDone(t, "memory.tmx", file, "existing", nil)
	if bd := breakdownOf(t, done); done.Imported != 1 || bd.KeptExisting != 2 {
		t.Errorf("existing: imported %d, breakdown %+v; want 1, 2 kept existing", done.Imported, bd)
	}
	if got := e2.targetsFor(t, "Same"); got != "Uno" {
		t.Errorf("existing: entries %q, want Uno", got)
	}

	// Two entries share the source: the newer one takes the unit.
	e3 := newXLIFFImportEnv(t)
	older := e3.seedAt(t, "Twice", "Viejo", june)
	newer := e3.seedAt(t, "Twice", "Nuevo", june.Add(time.Hour))
	e3.importDone(t, "memory.tmx", tmxOf(tu("x", "Twice", "Otro")), "", nil)
	if got := e3.targetsFor(t, "Twice"); got != "Viejo, Otro" {
		t.Errorf("two entries: %q, want the newer one overwritten (Viejo, Otro)", got)
	}
	if len(e3.historyOf(t, older)) != 0 || len(e3.historyOf(t, newer)) != 1 {
		t.Error("the older entry has history, or the newer one has none")
	}
}

// An entry a person confirmed in the editor is a conflict like any other:
// an XLIFF unit (no dates) overwrites it, and its target goes to the
// history. A project's pending entry is not in the memory yet: a unit with
// its source is no conflict and goes in beside it.
func TestIntegrationImportConflict_EditorEntriesAndPending(t *testing.T) {
	e := newXLIFFImportEnv(t)
	project := testutil.SeedProject(t, e.q, e.tenant, "Pending", "en-US", []string{"de-DE"})
	var edited int64
	if err := e.pool.QueryRow(context.Background(), `INSERT INTO translation_memory (tm_id, source_language, target_language,
		source_text, target_text, source_hash, target_hash, created_by, updated_by, updated_at, origin)
		VALUES ($1, 'en-us', 'de-de', 'Hello', 'Servus', md5('Hello'), md5('Servus'), '', 'Pat <pat@test.com>', now() - interval '1 hour', 'editor')
		RETURNING id`, e.tm).Scan(&edited); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, e.pool, `INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text,
		source_hash, target_hash, created_by, updated_by, status, project_id, origin)
		VALUES ($1, 'en-us', 'de-de', 'Draft', 'Skizze', md5('Draft'), md5('Skizze'), '', '', 'pending', $2, 'editor')`, e.tm, project.ID)

	done := e.importDone(t, "a.xlf", xliffForTM, "", map[string]string{"units": "all"})
	if bd := breakdownOf(t, done); bd.Overwritten != 1 {
		t.Errorf("breakdown %+v, want 1 overwritten", bd)
	}
	if got := e.targetsFor(t, "Hello"); got != "Hallo" {
		t.Errorf("Hello: %q, want Hallo", got)
	}
	if h := e.historyOf(t, edited); len(h) != 1 || h[0].target != "Servus" || h[0].reason != "import" {
		t.Errorf("history %+v, want Servus, reason import", h)
	}
	if got := e.targetsFor(t, "Draft"); got != "Skizze, Entwurf" {
		t.Errorf("Draft: %q, want the pending entry and the import (Skizze, Entwurf)", got)
	}
}

// Excel and CSV units carry no dates: under newest the file wins, under
// existing the entry stays.
func TestIntegrationImportConflict_CSV(t *testing.T) {
	e := newXLIFFImportEnv(t)
	e.seedAt(t, "Hello", "Hola", time.Now().Add(-time.Hour))
	e.seedAt(t, "Bye", "Adiós", time.Now().Add(-time.Hour))
	mapping := `{"header_row":true,"columns":[{"column":"A","field":"source","language":"en"},{"column":"B","field":"target","language":"es"}]}`

	done := e.importDone(t, "a.csv", "source,target\nHello,Buenas\n", "existing", map[string]string{"mapping": mapping})
	if bd := breakdownOf(t, done); bd.KeptExisting != 1 {
		t.Errorf("existing: breakdown %+v, want 1 kept existing", bd)
	}
	done = e.importDone(t, "a.csv", "source,target\nBye,Chao\n", "", map[string]string{"mapping": mapping})
	if bd := breakdownOf(t, done); bd.Overwritten != 1 {
		t.Errorf("newest: breakdown %+v, want 1 overwritten", bd)
	}
	if got := e.targetsFor(t, "Hello") + " / " + e.targetsFor(t, "Bye"); got != "Hola / Chao" {
		t.Errorf("entries %q, want Hola / Chao", got)
	}
}

// A conflict check that reads only part of a source's entries misses the
// entry in the unit's tag form past the cut: the unit goes in as a new entry
// rather than overwrite a wrong one, and error tracking hears of the cut
// once.
func TestIntegrationImportConflict_CheckCut(t *testing.T) {
	e := newXLIFFImportEnv(t)
	notices := errtracktest.Install(t)
	defer translationmemory.SetMaxSameSourceRows(1)()
	e.seedAt(t, "Tag", "Plain", june)
	testutil.Exec(t, e.pool, `INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text,
		source_hash, target_hash, created_by, updated_by, updated_at, source_rich_text)
		VALUES ($1, 'en', 'es', 'Tag', 'Rico', md5('Tag'), md5('Rico'), 'seed', 'seed', now(), '<bpt i="1"></bpt>Tag<ept i="1"></ept>')`, e.tm)
	done := e.importDone(t, "memory.tmx", tmxOf(tu("p", "Tag", "Otra")), "", nil)
	if bd := breakdownOf(t, done); done.Imported != 1 || bd.Overwritten != 0 {
		t.Errorf("imported %d, breakdown %+v; want 1 new entry", done.Imported, bd)
	}
	if got := e.targetsFor(t, "Tag"); got != "Plain, Rico, Otra" {
		t.Errorf("entries %q, want Plain, Rico, Otra", got)
	}
	if got := notices.Len(); got != 1 {
		t.Fatalf("a cut conflict check sent %d error-tracking notices, want 1", got)
	}
	if n := notices.One(t); n.ErrorClass != errtrack.ClassTMConflictCheckCut {
		t.Errorf("notice class %q, want %q", n.ErrorClass, errtrack.ClassTMConflictCheckCut)
	}
}
