package qa_test

import (
	"context"
	"net/http"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/qa"
	"openloc/internal/testutil"
)

// Two tag-only segments (no source text) with different tags are not one
// source translated two ways, and their tags-only targets have no text for a
// regex rule to read: consistency and regex rules stay silent on them, while
// the same rules still fire on text segments.
func TestIntegration_TagOnlySegmentsSkipTextRules(t *testing.T) {
	f, cleanup := newRegexFixture(t, "qatagonly", "de")
	defer cleanup()
	ctx := context.Background()

	if _, code, body := f.postRule(t, map[string]any{"check_type": "consistency", "severity": "error"}); code != http.StatusOK {
		t.Fatalf("create consistency rule: %d %s", code, body)
	}
	letters, code, body := f.postRule(t, map[string]any{
		"check_type": "regex", "severity": "error",
		"config": map[string]any{
			"name": "Has words", "mode": qa.RegexModeTargetMustMatch,
			"pattern": "[a-z]{3}", "message": "No words", "target_languages": []string{},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("create regex rule: %d %s", code, body)
	}

	tagOnly := func(pos int32, tags string) int64 {
		t.Helper()
		seg := testutil.SeedSegment(t, f.q, f.fileID, "", pos)
		if _, err := f.pool.Exec(ctx, "UPDATE segments SET source_rich_text = $2 WHERE id = $1", seg.ID, tags); err != nil {
			t.Fatal(err)
		}
		tr := testutil.SeedTranslation(t, f.q, seg.ID, "de", db.TranslationStatusNeedsReview)
		if _, err := f.pool.Exec(ctx, "UPDATE translations SET active_text = '', active_rich_text = $2 WHERE id = $1", tr.ID, tags); err != nil {
			t.Fatal(err)
		}
		return tr.ID
	}
	first := tagOnly(1, `<x id="1"></x>`)
	// The second one's translator typed text for its field.
	second := tagOnly(2, `<x id="2"></x>`)
	if _, err := f.pool.Exec(ctx, "UPDATE translations SET active_text = 'Seite 2', active_rich_text = NULL WHERE id = $1", second); err != nil {
		t.Fatal(err)
	}
	if rows := f.runSegment(t, first); findCheck(rows, "consistency") != nil || findCheck(rows, qa.RegexFindingCheckType(letters.ID)) != nil {
		t.Errorf("tag-only segment findings = %+v, want no consistency or regex finding", rows)
	}

	// The same rules on text segments with one source translated two ways.
	text := f.segmentWithTarget(t, "de", "Page", "12", 3)
	f.segmentWithTarget(t, "de", "Page", "Seite", 4)
	rows := f.runSegment(t, text)
	if findCheck(rows, "consistency") == nil || findCheck(rows, qa.RegexFindingCheckType(letters.ID)) == nil {
		t.Errorf("text segment findings = %+v, want consistency and regex findings", rows)
	}
}
