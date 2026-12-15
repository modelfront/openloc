package translation_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// The TM and MT fills and the exact-match confirm refuse a row another user
// holds in the statement itself. Apply TM/MT also leave held rows out of the
// rows they read; these pin a hold taken after that read.
func TestIntegrationHold_AutomationWritesRefuseAHeldRow(t *testing.T) {
	f := newHoldFixture(t)
	ctx := context.Background()
	seg := testutil.SeedSegment(t, f.q, f.fileID, "Close", 4)
	empty := testutil.SeedTranslation(t, f.q, seg.ID, "de", db.TranslationStatusNeedsReview)
	f.hold(t, empty, f.holder)

	text := "Schließen"
	for _, c := range []struct {
		name  string
		actor *int64
	}{{"another user's run", &f.other.ID}, {"a run with no user", nil}} {
		name, actor := c.name, c.actor
		if _, err := f.q.UpdateTranslationTMFuzzy(ctx, db.UpdateTranslationTMFuzzyParams{ID: empty.ID, ActiveText: &text, ActorID: actor}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("TM fill, %s: err = %v, want pgx.ErrNoRows", name, err)
		}
		if _, err := f.q.UpdateTranslationMT(ctx, db.UpdateTranslationMTParams{ID: empty.ID, ActiveText: &text, ActorID: actor}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("MT fill, %s: err = %v, want pgx.ErrNoRows", name, err)
		}
		if _, err := f.q.UpdateTranslationHuman(ctx, db.UpdateTranslationHumanParams{ID: empty.ID, HumanText: &text, ActorID: actor}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("TM confirm, %s: err = %v, want pgx.ErrNoRows", name, err)
		}
	}
	f.assertUnchanged(t, empty)

	// The holder's own run fills and confirms, and the confirm stays a
	// pipeline action: no human editor recorded.
	if _, err := f.q.UpdateTranslationTMFuzzy(ctx, db.UpdateTranslationTMFuzzyParams{ID: empty.ID, ActiveText: &text, ActorID: &f.holder.ID}); err != nil {
		t.Fatalf("TM fill, the holder's run: %v", err)
	}
	got, err := f.q.UpdateTranslationHuman(ctx, db.UpdateTranslationHumanParams{ID: empty.ID, HumanText: &text, ActorID: &f.holder.ID})
	if err != nil {
		t.Fatalf("TM confirm, the holder's run: %v", err)
	}
	if got.Status != db.TranslationStatusApproved || got.EditedBy != nil {
		t.Errorf("confirmed row: status %s, edited_by %v; want approved, nil", got.Status, got.EditedBy)
	}
}

// The re-import's text write leaves out a row another user holds: it is not
// among the ids written.
func TestIntegrationHold_ReimportWriteRefusesAHeldRow(t *testing.T) {
	f := newHoldFixture(t)
	f.hold(t, f.held, f.holder)
	write := func(by int64) []int64 {
		t.Helper()
		rows, err := json.Marshal([]map[string]any{{
			"id": f.held.ID, "text": "Importiert", "status": db.TranslationStatusNeedsReview, "confirmed_via": "user",
			"locked": false, "unlock": false, "status_from_file": false,
		}})
		if err != nil {
			t.Fatal(err)
		}
		ids, err := f.q.UpdateTranslationsFromReimport(context.Background(), db.UpdateTranslationsFromReimportParams{Rows: rows, EditedBy: &by})
		if err != nil {
			t.Fatalf("re-import write: %v", err)
		}
		return ids
	}
	if ids := write(f.other.ID); len(ids) != 0 {
		t.Errorf("re-import write on a held row wrote %v; want none", ids)
	}
	f.assertUnchanged(t, f.held)

	if ids := write(f.holder.ID); !slices.Equal(ids, []int64{f.held.ID}) {
		t.Errorf("re-import write by the holder wrote %v; want [%d]", ids, f.held.ID)
	}
}

// The re-import's status-only write leaves out a row another user holds too,
// and still writes the rest of the batch.
func TestIntegrationHold_ReimportStatusWriteRefusesAHeldRow(t *testing.T) {
	f := newHoldFixture(t)
	f.hold(t, f.held, f.holder)
	write := func(by int64, ids ...int64) []int64 {
		t.Helper()
		p := db.UpdateTranslationStatusesFromReimportParams{Ids: ids, EditedBy: &by}
		for range ids {
			p.Statuses = append(p.Statuses, string(db.TranslationStatusApproved))
			p.ConfirmedVias = append(p.ConfirmedVias, "user")
			p.Locked = append(p.Locked, false)
			p.Unlocks = append(p.Unlocks, false)
			p.StatusFromFile = append(p.StatusFromFile, false)
		}
		written, err := f.q.UpdateTranslationStatusesFromReimport(context.Background(), p)
		if err != nil {
			t.Fatalf("re-import status write: %v", err)
		}
		return written
	}
	if ids := write(f.other.ID, f.held.ID, f.free.ID); !slices.Equal(ids, []int64{f.free.ID}) {
		t.Errorf("re-import status write over a held and a free row wrote %v; want only the free one [%d]", ids, f.free.ID)
	}
	f.assertUnchanged(t, f.held)
	if free := f.get(t, f.free); free.Status != db.TranslationStatusApproved || free.EditedBy == nil || *free.EditedBy != f.other.ID {
		t.Errorf("free row: status %s, edited_by %v; want approved by the importer (%d)", free.Status, free.EditedBy, f.other.ID)
	}

	if ids := write(f.holder.ID, f.held.ID); !slices.Equal(ids, []int64{f.held.ID}) {
		t.Errorf("re-import status write by the holder wrote %v; want [%d]", ids, f.held.ID)
	}
}
