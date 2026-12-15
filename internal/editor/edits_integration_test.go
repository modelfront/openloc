package editor_test

import (
	"slices"
	"testing"
	"time"

	"openloc/internal/editor"
	"openloc/internal/testutil"
)

func (f *fixture) history(t *testing.T, seg int, kind string, by *int64, at time.Time) {
	t.Helper()
	f.exec(t, `INSERT INTO translation_history (translation_id, kind, text, created_by, created_at)
		VALUES ($1, $2::text::translation_history_kind, CASE WHEN $2::text IN ('approved', 'cleared') THEN NULL ELSE 'text' END, $3, $4)`,
		f.trs[f.segs[seg].ID].ID, kind, by, at)
}

// A row is edited by the person who wrote the text it holds: the last text a
// person confirmed or propagated, or a draft they are writing. Text that TM,
// MT or a clear wrote after them, or an approval alone, decides nothing else.
func TestIntegrationEditor_EditsNameWhoWroteEachRow(t *testing.T) {
	f := newFixture(t)
	a := f.userID
	b := testutil.SeedUserWithRole(t, f.q, f.tenantID, "editor-b@test.com", "pass", "linguist").ID
	at := func(h int) time.Time { return time.Date(2026, 3, 4, h, 0, 0, 0, time.UTC) }

	// Row 0: MT, then A's confirmed edit, then B approves it unchanged.
	f.history(t, 0, "mt", nil, at(1))
	f.history(t, 0, "human", &a, at(2))
	f.history(t, 0, "approved", &b, at(3))
	// Row 1: A's edit, then MT rewrites it.
	f.history(t, 1, "human", &a, at(1))
	f.history(t, 1, "mt", nil, at(2))
	// Row 2: B's draft, which writes no history.
	f.exec(t, `UPDATE translations SET active_text = 'Entwurf', status = 'needs_review', edited_by = $2, updated_at = $3 WHERE id = $1`,
		f.trs[f.segs[2].ID].ID, b, at(5))
	// Row 3: propagated from B's confirm.
	f.history(t, 3, "propagation", &b, at(4))
	// Row 4: A's edit, then cleared.
	f.history(t, 4, "human", &a, at(1))
	f.history(t, 4, "cleared", &a, at(2))

	got := getData[editor.Edits](t, f, "edits")

	if want := []int64{f.segs[0].ID, f.segs[2].ID, f.segs[3].ID}; !slices.Equal(got.SegmentIDs, want) {
		t.Fatalf("segment ids = %v, want %v (rows 0, 2, 3)", got.SegmentIDs, want)
	}
	if want := []int64{a, b, b}; !slices.Equal(got.UserIDs, want) {
		t.Errorf("user ids = %v, want %v", got.UserIDs, want)
	}
	for i, want := range []time.Time{at(2), at(5), at(4)} {
		if !got.EditedAt[i].Time.Equal(want) {
			t.Errorf("row %d edited at %v, want %v", i, got.EditedAt[i].Time, want)
		}
	}
	if want := []editor.Editor{{ID: a, Name: "editor-idx"}, {ID: b, Name: "editor-b@test.com"}}; !slices.Equal(got.Editors, want) {
		t.Errorf("editors = %+v, want %+v", got.Editors, want)
	}
}

func TestIntegrationEditor_EditsAreEmptyWhenNobodyEdited(t *testing.T) {
	f := newFixture(t)
	got := getData[editor.Edits](t, f, "edits")
	if len(got.SegmentIDs) != 0 || got.Editors == nil || len(got.Editors) != 0 {
		t.Errorf("edits = %+v, want none with an empty editors list", got)
	}
}

// The index ranks sources by the project's source language.
func TestIntegrationEditor_IndexRanksSourcesInTheSourceLanguage(t *testing.T) {
	f := newFixture(t)
	idx := getData[editor.Index](t, f, "index")
	// Hello, Wet or dry, Hello, Untranslated, Dry
	if want := []int32{1, 3, 1, 2, 0}; !slices.Equal(idx.SourceRanks, want) {
		t.Errorf("source ranks = %v, want %v", idx.SourceRanks, want)
	}
	if want := []int32{5, 10, 5, 12, 3}; !slices.Equal(idx.SourceLengths, want) {
		t.Errorf("source lengths = %v, want %v", idx.SourceLengths, want)
	}

	// Swedish sorts Ä after Z; English sorts it with A.
	f.exec(t, `UPDATE segments SET source_text = CASE position WHEN 0 THEN 'Zebra' WHEN 1 THEN 'Äpple' ELSE source_text END WHERE id = ANY($1)`,
		[]int64{f.segs[0].ID, f.segs[1].ID})
	f.exec(t, `UPDATE projects SET source_language = 'sv' WHERE id = $1`, f.project.ID)
	idx = getData[editor.Index](t, f, "index")
	// Zebra, Äpple, Hello, Untranslated, Dry
	if want := []int32{3, 4, 1, 2, 0}; !slices.Equal(idx.SourceRanks, want) {
		t.Errorf("Swedish source ranks = %v, want %v", idx.SourceRanks, want)
	}
}

// The index ranks translations by the job's target language; a row with no
// text has no rank.
func TestIntegrationEditor_IndexRanksTargets(t *testing.T) {
	f := newFixture(t)
	idx := getData[editor.Index](t, f, "index")
	// Hallo, Nass oder trocken, (none), (none), Trocken
	if want := []int32{1, 2, -1, -1, 3}; !slices.Equal(idx.TargetRanks, want) {
		t.Errorf("target ranks = %v, want %v", idx.TargetRanks, want)
	}

	// A Swedish source: Swedish sorts Ä after Z, the German target sorts it
	// with A, so the ranks show which language they follow.
	f.exec(t, `UPDATE translations SET active_text = CASE id WHEN $1 THEN 'Zebra' WHEN $2 THEN 'Äpfel' ELSE 'Birne' END WHERE id = ANY($3)`,
		f.trs[f.segs[0].ID].ID, f.trs[f.segs[1].ID].ID,
		[]int64{f.trs[f.segs[0].ID].ID, f.trs[f.segs[1].ID].ID, f.trs[f.segs[4].ID].ID})
	f.exec(t, `UPDATE projects SET source_language = 'sv' WHERE id = $1`, f.project.ID)
	idx = getData[editor.Index](t, f, "index")
	// Zebra, Äpfel, (none), (none), Birne
	if want := []int32{3, 1, -1, -1, 2}; !slices.Equal(idx.TargetRanks, want) {
		t.Errorf("German target ranks under a Swedish source = %v, want %v", idx.TargetRanks, want)
	}
}

// An unconfirmed row whose text is the last text written to its history is
// no draft: an AI review that reopened a person's edit keeps that person and
// time, and an APE rewrite after them names nobody.
func TestIntegrationEditor_EditsSkipRowsReopenedByAIReview(t *testing.T) {
	f := newFixture(t)
	a := f.userID
	at := func(h int) time.Time { return time.Date(2026, 3, 4, h, 0, 0, 0, time.UTC) }
	reopen := func(seg int, text string) {
		f.exec(t, `UPDATE translations SET active_text = $2, status = 'needs_review', edited_by = $3, updated_at = $4 WHERE id = $1`,
			f.trs[f.segs[seg].ID].ID, text, a, at(9))
	}

	// Row 0: A's confirmed edit, then the AI review reopens it unchanged.
	f.history(t, 0, "human", &a, at(1))
	reopen(0, "text")
	// Row 1: A's confirmed edit, then APE rewrites it and leaves it for review.
	f.history(t, 1, "human", &a, at(1))
	f.history(t, 1, "ape", nil, at(2))
	f.exec(t, `UPDATE translation_history SET text = 'rewritten' WHERE translation_id = $1 AND kind = 'ape'`, f.trs[f.segs[1].ID].ID)
	reopen(1, "rewritten")
	// Row 2: A's confirmed edit, then A types a draft over it.
	f.history(t, 2, "human", &a, at(1))
	reopen(2, "A's draft")

	got := getData[editor.Edits](t, f, "edits")

	if want := []int64{f.segs[0].ID, f.segs[2].ID}; !slices.Equal(got.SegmentIDs, want) {
		t.Fatalf("segment ids = %v, want %v (rows 0 and 2; APE wrote row 1)", got.SegmentIDs, want)
	}
	for i, want := range []time.Time{at(1), at(9)} {
		if !got.EditedAt[i].Time.Equal(want) {
			t.Errorf("row %d edited at %v, want %v", i, got.EditedAt[i].Time, want)
		}
	}
}
