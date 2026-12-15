package translation_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
	"openloc/internal/testutil"
)

// A segment a bilingual file imported locked but unconfirmed is read-only to
// the AI step: Predict does not list it and cannot write it, while an
// unlocked twin is listed and written.
func TestIntegrationLockedUnconfirmed_AIStepLeavesAlone(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	_, tenantID := testutil.RegisterUser(t, q, "lockedimport")
	proj := testutil.SeedProject(t, q, tenantID, "LockedImport", "en", []string{"de"})
	file := testutil.SeedFile(t, q, proj.ID, "f.sdlxliff", db.FileFormatXliff)
	imported := func(src string, pos int32, locked bool) int64 {
		seg := testutil.SeedSegment(t, q, file.ID, src, pos)
		tr := testutil.SeedTranslation(t, q, seg.ID, "de", db.TranslationStatusNeedsReview)
		testutil.Exec(t, pool, `UPDATE translations SET active_text = 'Text', origin = 'tm', tm_match_percent = 100, locked = $2
			WHERE id = $1`, tr.ID, locked)
		return tr.ID
	}
	locked := imported("locked", 0, true)
	open := imported("open", 1, false)

	rows, err := q.ListPreTranslatedByFile(ctx, db.ListPreTranslatedByFileParams{FileID: file.ID, TargetLanguage: "de"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != open {
		t.Errorf("Predict lists %+v, want only the unlocked row %d", rows, open)
	}

	write := func(id int64) error {
		_, err := q.UpdateTranslationPredict(ctx, db.UpdateTranslationPredictParams{
			ID: id, ActiveText: ptr.To("Neu"), Status: db.TranslationStatusAutoApproved,
			PredictOutcome: db.NullPredictOutcome{PredictOutcome: db.PredictOutcomeApeApproved, Valid: true},
		})
		return err
	}
	if err := write(locked); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("Predict write on the locked row: err = %v, want no rows", err)
	}
	if err := write(open); err != nil {
		t.Errorf("Predict write on the unlocked row: %v", err)
	}
}
