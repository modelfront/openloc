package segmentedit_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"openloc/internal/editor"
	"openloc/internal/testutil"
)

// A split and a join keep what the file says about the string: the editor
// shows every piece with the imported segment's string id, notes, file notes,
// context and max length.
func TestIntegrationSplitJoin_KeepFileContext(t *testing.T) {
	f := newFixture(t)
	f.exec(t, `UPDATE segments SET string_id = 'help.press', notes = ARRAY['Button help', 'Keep it short'], file_notes = ARRAY['Help pages'], context = 'body', max_length = 60 WHERE id = $1`, f.segs[0].ID)
	de := f.trs["de"][0]

	res := f.split(t, "de", de.ID, len("Press the button"))
	res2 := f.split(t, "de", res.TranslationIDs[1], len("and wait"))
	if rec := f.join(t, "de", res2.TranslationIDs...); rec.Code != http.StatusOK {
		t.Fatalf("join of 1.1 and 1.2: %d %s", rec.Code, rec.Body.String())
	}

	idx := f.index(t, "de")
	if len(idx.SegmentIDs) != 3 {
		t.Fatalf("German rows = %v, want the piece, the joined pieces and the second line", idx.SegmentIDs)
	}
	rows := f.editorRows(t, "de", idx.SegmentIDs)
	want := []string{"Button help", "Keep it short"}
	for _, r := range rows[:2] {
		s := r.Segment
		if s.TargetLanguage == nil {
			t.Errorf("row %d is the shared segment, want a language row", s.ID)
		}
		if !slices.Equal(s.FileNotes, []string{"Help pages"}) {
			t.Errorf("row %d %q: file notes %q, want the imported segment's", s.ID, s.SourceText, s.FileNotes)
		}
		if s.StringID != "help.press" || !slices.Equal(s.Notes, want) || s.Context != "body" || s.MaxLength == nil || *s.MaxLength != 60 {
			t.Errorf("row %d %q: string id %q notes %q context %q max length %v, want the imported segment's", s.ID, s.SourceText, s.StringID, s.Notes, s.Context, s.MaxLength)
		}
	}
	if other := rows[2].Segment; other.StringID != "" || len(other.Notes) != 0 || other.MaxLength != nil {
		t.Errorf("second line: string id %q notes %q max length %v, want none", other.StringID, other.Notes, other.MaxLength)
	}
}

func (f *fixture) editorRows(t *testing.T, lang string, ids []int64) []editor.Row {
	t.Helper()
	strs := make([]string, len(ids))
	for i, id := range ids {
		strs[i] = fmt.Sprint(id)
	}
	path := fmt.Sprintf("/api/jobs/%d/editor/rows?segment_ids=%s", f.jobs[lang].ID, strings.Join(strs, ","))
	rec := testutil.DoRequest(t, f.router, http.MethodGet, path, nil, f.userID, f.tenantID)
	if rec.Code != http.StatusOK {
		t.Fatalf("rows %s: %d %s", lang, rec.Code, rec.Body.String())
	}
	return testutil.DecodeData[[]editor.Row](t, rec)
}
