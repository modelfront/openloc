package translationmemory_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// targetOf is an entry's target and how many history rows it has.
func (e xliffImportEnv) targetOf(t *testing.T, entryID int64) (string, int) {
	t.Helper()
	var target string
	if err := e.pool.QueryRow(context.Background(), `SELECT target_text FROM translation_memory WHERE id = $1`, entryID).Scan(&target); err != nil {
		t.Fatal(err)
	}
	return target, len(e.historyOf(t, entryID))
}

// Only the importing TM's entries make a conflict: the same source in
// another TM of the organization, or in another organization's TM, is
// neither kept, overwritten nor held, and the import adds the unit. The
// held conflicts of a TM are not listed on another TM.
func TestIntegrationImportConflict_OnlyTheImportingTM(t *testing.T) {
	e := newXLIFFImportEnv(t)
	sibling := testutil.SeedTM(t, e.q, e.tenant, "Sibling TM").ID
	otherTenant := testutil.SeedTenant(t, e.q, "ConflictScopeOther")
	foreign := testutil.SeedTM(t, e.q, otherTenant.ID, "Foreign TM").ID
	var outside []int64
	for _, tm := range []int64{sibling, foreign} {
		outside = append(outside, e.seedEntryIn(t, tm, "Hello", "Hola", june), e.seedEntryIn(t, tm, "Bye", "Adiós", june))
	}

	done := e.importDone(t, "keep.tmx", tmxOf(tu("h", "Hello", "Buenas")), "existing", nil)
	if bd := breakdownOf(t, done); done.Imported != 1 || bd.KeptExisting != 0 {
		t.Errorf("existing: imported %d, kept existing %d; want the unit added, no conflict", done.Imported, bd.KeptExisting)
	}
	done = e.importDone(t, "newest.tmx", tmxOf(tu("b", "Bye", "Chao")), "", nil)
	if bd := breakdownOf(t, done); done.Imported != 1 || bd.Overwritten != 0 {
		t.Errorf("newest: imported %d, overwritten %d; want the unit added, no conflict", done.Imported, bd.Overwritten)
	}
	if got := e.targetsFor(t, "Hello") + " | " + e.targetsFor(t, "Bye"); got != "Buenas | Chao" {
		t.Errorf("the TM holds %q, want the imported units as new entries", got)
	}
	for _, id := range outside {
		if target, history := e.targetOf(t, id); (target != "Hola" && target != "Adiós") || history != 0 {
			t.Errorf("entry %d of another TM is now %q with %d history rows, want it untouched", id, target, history)
		}
	}

	e.seedAt(t, "Seen", "Visto", june)
	e.importDone(t, "review.tmx", tmxOf(tu("s", "Seen", "Mirado")), "review", nil)
	if page := e.conflicts(t, e.tm, e.user, e.tenant, http.StatusOK); len(page.Data) != 1 {
		t.Fatalf("the TM lists %d conflicts, want its 1 held unit", len(page.Data))
	}
	if page := e.conflicts(t, sibling, e.user, e.tenant, http.StatusOK); len(page.Data) != 0 || *page.Total != 0 {
		t.Errorf("another TM lists %d conflicts (total %d), want none", len(page.Data), *page.Total)
	}
}

// The conflict lookup and the overwrite answer only for the TM's own
// organization, and the overwrite touches only the named TM's entries.
func TestIntegrationImportConflictQueries_Scoped(t *testing.T) {
	e := newXLIFFImportEnv(t)
	ctx := context.Background()
	entry := e.seedAt(t, "Hello", "Hola", june)
	sibling := testutil.SeedTM(t, e.q, e.tenant, "Sibling TM").ID
	siblingEntry := e.seedEntryIn(t, sibling, "Hello", "Hola", june)
	other := testutil.SeedTenant(t, e.q, "ConflictQueriesOther")

	find := func(tenantID int64) []db.FindSameSourceTMEntriesRow {
		t.Helper()
		rows, err := e.q.FindSameSourceTMEntries(ctx, db.FindSameSourceTMEntriesParams{
			TenantID: tenantID, TmID: e.tm, PerSource: 50,
			SourceLanguages: []string{"en"}, TargetLanguages: []string{"es"}, SourceTexts: []string{"Hello"},
		})
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	if rows := find(e.tenant); len(rows) != 1 || rows[0].EntryID != entry {
		t.Errorf("the TM's organization finds %+v, want only the entry %d of this TM", rows, entry)
	}
	if rows := find(other.ID); len(rows) != 0 {
		t.Errorf("another organization finds %+v in this TM, want nothing", rows)
	}

	overwrite := func(tenantID int64, ids ...int64) []int64 {
		t.Helper()
		p := db.OverwriteTMEntryTargetsParams{TenantID: tenantID, TmID: e.tm}
		for _, id := range ids {
			p.Ids = append(p.Ids, id)
			p.TargetTexts = append(p.TargetTexts, "Buenas")
			p.TargetRichTexts = append(p.TargetRichTexts, "")
			p.UpdatedAts = append(p.UpdatedAts, pgtype.Timestamptz{Time: time.Now(), Valid: true})
			p.UpdatedBys = append(p.UpdatedBys, "test")
		}
		changed, err := e.q.OverwriteTMEntryTargets(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		return changed
	}
	if changed := overwrite(other.ID, entry); len(changed) != 0 {
		t.Errorf("another organization overwrote %v", changed)
	}
	if changed := overwrite(e.tenant, siblingEntry); len(changed) != 0 {
		t.Errorf("an entry of another TM was overwritten through this TM: %v", changed)
	}
	for _, id := range []int64{entry, siblingEntry} {
		if target, _ := e.targetOf(t, id); target != "Hola" {
			t.Errorf("entry %d is %q, want it untouched", id, target)
		}
	}
	if changed := overwrite(e.tenant, entry); len(changed) != 1 {
		t.Errorf("the TM's own overwrite changed %v, want entry %d", changed, entry)
	}
}
