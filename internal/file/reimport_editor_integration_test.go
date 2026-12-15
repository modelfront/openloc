package file_test

import (
	"context"
	"maps"
	"slices"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/parser"
	"openloc/internal/ptr"
	"openloc/internal/testutil"
)

// An import that leaves a text unchanged writes no text, so it records the
// importer as the editor only when it approves the row. A linguist's draft
// the file only locks, or locks without stating a status, stays the linguist's
// in the editor's Edited by; an approval the file only locks or takes away
// stays its author's; a pre-translated row the file unlocks stays the
// machine's. An approval without an editor that the file sends back to review
// (a propagated copy of a person's text) gets the importer, so MT, TM and the AI
// step never take a person's text for untouched machine text.
func TestIntegrationReimportXLIFF_StatusWriteKeepsTheEditor(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	fx := seedReimportFixture(t, pool, q, "ReimportKeepsEditor", "P", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "draft-lock", SourceText: "Draft", ActiveText: "Brouillon", Status: db.TranslationStatusNeedsReview},
		{Key: "draft-nostate-lock", SourceText: "Draft two", ActiveText: "Brouillon deux", Status: db.TranslationStatusNeedsReview},
		{Key: "lowered", SourceText: "Approved", ActiveText: "Approuvé", Status: db.TranslationStatusApproved},
		{Key: "approved-lock", SourceText: "Approved lock", ActiveText: "Approuvé verrou", Status: db.TranslationStatusApproved},
		{Key: "propagated-lowered", SourceText: "Propagated", ActiveText: "Propagé", Status: db.TranslationStatusApproved},
		{Key: "pretranslated-unlock", SourceText: "Machine", ActiveText: "Machine fr", Status: db.TranslationStatusNeedsReview, Locked: true},
	})
	history := func(key string, kind db.TranslationHistoryKind, text string, by *int64) {
		t.Helper()
		if _, err := q.InsertTranslationHistory(ctx, db.InsertTranslationHistoryParams{
			TranslationID: fx.TranslationByKey[key], Kind: kind, Text: &text, CreatedBy: by,
		}); err != nil {
			t.Fatal(err)
		}
	}
	// The linguist's drafts replace MT text and are not in history yet; the
	// approvals are the linguist's own text; the propagated copy took the
	// linguist's text over MT and, as propagation does, has no editor.
	history("draft-lock", db.TranslationHistoryKindMt, "MT", nil)
	history("draft-nostate-lock", db.TranslationHistoryKindMt, "MT deux", nil)
	history("lowered", db.TranslationHistoryKindHuman, "Approuvé", &fx.MemberID)
	history("approved-lock", db.TranslationHistoryKindHuman, "Approuvé verrou", &fx.MemberID)
	history("propagated-lowered", db.TranslationHistoryKindMt, "MT propagé", nil)
	history("propagated-lowered", db.TranslationHistoryKindPropagation, "Propagé", &fx.MemberID)
	history("pretranslated-unlock", db.TranslationHistoryKindMt, "Machine fr", nil)
	for _, key := range []string{"draft-lock", "draft-nostate-lock", "lowered", "approved-lock"} {
		if _, err := pool.Exec(ctx, `UPDATE translations SET edited_by = $1 WHERE id = $2`, fx.MemberID, fx.TranslationByKey[key]); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"propagated-lowered", "pretranslated-unlock"} {
		if _, err := pool.Exec(ctx, `UPDATE translations SET origin = 'mt' WHERE id = $1`, fx.TranslationByKey[key]); err != nil {
			t.Fatal(err)
		}
	}

	unconfirmed := func(locked bool) *parser.SegmentMeta {
		return &parser.SegmentMeta{StatusKnown: true, Locked: locked}
	}
	req := fx.request(
		parser.Segment{Key: "draft-lock", Text: "Draft", Target: "Brouillon", Meta: unconfirmed(true)},
		parser.Segment{Key: "draft-nostate-lock", Text: "Draft two", Target: "Brouillon deux", Meta: &parser.SegmentMeta{Locked: true}},
		parser.Segment{Key: "lowered", Text: "Approved", Target: "Approuvé", Meta: unconfirmed(false)},
		parser.Segment{Key: "approved-lock", Text: "Approved lock", Target: "Approuvé verrou",
			Meta: &parser.SegmentMeta{StatusKnown: true, Confirmed: true, Locked: true}},
		parser.Segment{Key: "propagated-lowered", Text: "Propagated", Target: "Propagé", Meta: unconfirmed(false)},
		parser.Segment{Key: "pretranslated-unlock", Text: "Machine", Target: "Machine fr", Meta: unconfirmed(false)},
	)
	req.CanLock, req.Force = true, true
	res, err := file.Reimport(ctx, pool, req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusChanged != 6 || res.Locked != 3 || res.Unlocked != 1 || res.ApprovedOverwritten != 2 || !res.Applied {
		t.Fatalf("result %+v, want 6 rows written, 3 locks, 1 unlock and 2 approvals taken away", res)
	}

	got := testutil.TranslationsByKey(t, pool, fx.FileID, "fr")
	for key, want := range map[string]struct {
		status string
		editor int64 // 0 = none
	}{
		"draft-lock":           {"needs_review", fx.MemberID},
		"draft-nostate-lock":   {"needs_review", fx.MemberID},
		"lowered":              {"needs_review", fx.MemberID},
		"approved-lock":        {"approved", fx.MemberID},
		"propagated-lowered":   {"needs_review", fx.AdminID},
		"pretranslated-unlock": {"needs_review", 0},
	} {
		if r := got[key]; r.Status != want.status || ptr.Deref(r.EditedBy) != want.editor {
			t.Errorf("%s: status=%s edited_by=%d, want %s and editor %d (0 = none)", key, r.Status, ptr.Deref(r.EditedBy), want.status, want.editor)
		}
	}

	// The editor's Edited by names the person who wrote each text.
	keyOf := map[int64]string{}
	for key, id := range fx.TranslationByKey {
		keyOf[id] = key
	}
	segOf := map[int64]string{}
	rows, err := pool.Query(ctx, `SELECT segment_id, id FROM translations WHERE id = ANY($1)`, slices.Collect(maps.Values(fx.TranslationByKey)))
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var segID, id int64
		if err := rows.Scan(&segID, &id); err != nil {
			t.Fatal(err)
		}
		segOf[segID] = keyOf[id]
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	edits, err := q.ListEditorEdits(ctx, db.ListEditorEditsParams{TargetLanguage: "fr", FileIds: []int64{fx.FileID}, TenantID: fx.TenantID})
	if err != nil {
		t.Fatal(err)
	}
	editors := map[string]int64{}
	for _, e := range edits {
		editors[segOf[e.SegmentID]] = e.UserID
	}
	for _, key := range []string{"draft-lock", "draft-nostate-lock", "lowered", "approved-lock", "propagated-lowered"} {
		if editors[key] != fx.MemberID {
			t.Errorf("%s: Edited by names user %d, want the linguist %d", key, editors[key], fx.MemberID)
		}
	}
	if id, ok := editors["pretranslated-unlock"]; ok {
		t.Errorf("pretranslated-unlock: Edited by names user %d, want no one", id)
	}

	// MT, TM and the AI step take the machine's row, never the person's text.
	pre, err := q.ListPreTranslatedByFile(ctx, db.ListPreTranslatedByFileParams{FileID: fx.FileID, TargetLanguage: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	tm, err := q.ListTMTargetableByFile(ctx, db.ListTMTargetableByFileParams{FileID: fx.FileID, TargetLanguage: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	var preKeys, tmKeys []string
	for _, r := range pre {
		preKeys = append(preKeys, keyOf[r.ID])
	}
	for _, r := range tm {
		tmKeys = append(tmKeys, keyOf[r.ID])
	}
	if len(preKeys) != 1 || preKeys[0] != "pretranslated-unlock" || len(tmKeys) != 1 || tmKeys[0] != "pretranslated-unlock" {
		t.Errorf("AI step takes %v and TM takes %v, want only pretranslated-unlock in each", preKeys, tmKeys)
	}
}
