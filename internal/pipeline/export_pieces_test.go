package pipeline

import (
	"slices"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/ptr"
)

func TestJoinSplitPieces_FoldsPiecesIntoTheirOriginalKey(t *testing.T) {
	rows := []db.ListApprovedForExportRow{
		{SegmentKey: ptr.To("line:1"), SourceText: "Before.", ActiveText: ptr.To("Davor.")},
		{SegmentKey: ptr.To("line:2@7"), ExportKey: ptr.To("line:2"), SourceText: "Click here now.",
			SourceRichText: ptr.To(`Click <g id="1">here</g> now.`),
			ActiveText:     ptr.To("Jetzt hier klicken."), ActiveRichText: ptr.To(`Jetzt <g id="1">hier</g> klicken.`)},
		{SegmentKey: ptr.To("line:2@8"), ExportKey: ptr.To("line:2"), SourceText: "And there.",
			SourceRichText: ptr.To(`And <g id="1">there</g>.`), ChipBase: 1, GapBefore: ptr.To(" ")},
		{SegmentKey: ptr.To("line:3@9"), ExportKey: ptr.To("line:3"), SourceText: "Untouched"},
		{SegmentKey: ptr.To("line:3@10"), ExportKey: ptr.To("line:3"), SourceText: "pieces.", GapBefore: ptr.To(" ")},
		{SegmentKey: ptr.To("line:4"), SourceText: "After."},
	}
	got := joinSplitPieces(rows)

	keys := make([]string, len(got))
	for i, r := range got {
		keys[i] = ptr.Deref(r.SegmentKey)
	}
	if want := []string{"line:1", "line:2", "line:3", "line:4"}; !slices.Equal(keys, want) {
		t.Fatalf("keys = %v, want %v", keys, want)
	}

	split := got[1]
	if ptr.Deref(split.ActiveText) != "Jetzt hier klicken. And there." {
		t.Errorf("text = %q: a translated piece keeps its text, an untranslated one its source", ptr.Deref(split.ActiveText))
	}
	if want := `Jetzt <g id="1">hier</g> klicken. And <g id="2">there</g>.`; ptr.Deref(split.ActiveRichText) != want {
		t.Errorf("rich = %q, want %q", ptr.Deref(split.ActiveRichText), want)
	}
	if split.SourceText != "Click here now. And there." || ptr.Deref(split.SourceRichText) != `Click <g id="1">here</g> now. And <g id="2">there</g>.` {
		t.Errorf("source = %q / %q, want the original segment's", split.SourceText, ptr.Deref(split.SourceRichText))
	}
	if split.ExportKey != nil || split.GapBefore != nil || split.ChipBase != 0 {
		t.Errorf("folded row still carries piece fields: %+v", split)
	}

	if untouched := got[2]; untouched.ActiveText != nil || untouched.SourceText != "Untouched pieces." {
		t.Errorf("a key with no translated piece: text %v source %q, want no translation", untouched.ActiveText, untouched.SourceText)
	}

	if plain := []db.ListApprovedForExportRow{{SegmentKey: ptr.To("a")}}; len(joinSplitPieces(plain)) != 1 {
		t.Error("rows without pieces changed")
	}
}

// A split segment counts as confirmed or locked in the exported file only
// when every piece is, and exportStates keys each state like the export text.
func TestExportStates_SplitPiecesNeedEveryPiece(t *testing.T) {
	piece := func(key string, status db.TranslationStatus, locked bool) db.ListApprovedForExportRow {
		return db.ListApprovedForExportRow{SegmentKey: ptr.To(key + "@1"), ExportKey: ptr.To(key), SourceText: "S", ActiveText: ptr.To("T"), Status: status, Locked: locked, StatusFromFile: true}
	}
	second := func(r db.ListApprovedForExportRow) db.ListApprovedForExportRow {
		r.SegmentKey = ptr.To(*r.ExportKey + "@2")
		return r
	}
	notImported := func(r db.ListApprovedForExportRow) db.ListApprovedForExportRow {
		r.StatusFromFile = false
		return r
	}
	mixed := piece("a", db.TranslationStatusApproved, true)
	all := piece("b", db.TranslationStatusApproved, true)
	rows := joinSplitPieces([]db.ListApprovedForExportRow{
		mixed, second(piece("a", db.TranslationStatusNeedsReview, false)),
		all, second(piece("b", db.TranslationStatusAutoApproved, true)),
		piece("d", db.TranslationStatusApproved, false), notImported(second(piece("d", db.TranslationStatusApproved, false))),
		{SegmentKey: ptr.To("c"), Status: db.TranslationStatusApproved, Locked: true},
	})
	got := exportStates(rows, map[string]string{"a": "T T", "b": "T T", "d": "T T"})
	want := map[string]parser.SegmentState{
		"a": {MayClear: true},
		// One piece approved by a person, one automatically: the cautious one.
		"b": {Confirmed: true, Locked: true, MayClear: true, Approval: "auto"},
		"d": {Confirmed: true, Approval: "human"},
	}
	if len(got) != len(want) || got["a"] != want["a"] || got["b"] != want["b"] || got["d"] != want["d"] {
		t.Errorf("states = %+v, want %+v (c has no exported text, so no state; d has a piece imported before the status was read)", got, want)
	}
}

// A segment is exported as edited when its row is, and a split segment when
// any of its pieces is: its text is then no longer the fill's.
func TestExportStates_EditedWhenAnyPieceIs(t *testing.T) {
	row := func(key string, export *string, edited bool) db.ListApprovedForExportRow {
		return db.ListApprovedForExportRow{SegmentKey: ptr.To(key), ExportKey: export, SourceText: "S", ActiveText: ptr.To("T"), Status: db.TranslationStatusNeedsReview, OriginEdited: edited}
	}
	rows := joinSplitPieces([]db.ListApprovedForExportRow{
		row("s@1", ptr.To("s"), false), row("s@2", ptr.To("s"), true),
		row("e", nil, true), row("n", nil, false),
	})
	got := exportStates(rows, map[string]string{"s": "T T", "e": "T", "n": "T"})
	if !got["s"].Edited || !got["e"].Edited || got["n"].Edited {
		t.Errorf("states = %+v, want s and e edited, n not", got)
	}
}

// A tags-only piece (a tag-only segment's target) is a translation.
func TestJoinSplitPieces_TagsOnlyPieceIsTranslated(t *testing.T) {
	got := joinSplitPieces([]db.ListApprovedForExportRow{
		{SegmentKey: ptr.To("u@1"), ExportKey: ptr.To("u"), SourceRichText: ptr.To(`<x id="1"></x>`),
			ActiveText: ptr.To(""), ActiveRichText: ptr.To(`<x id="1"></x>`)},
		{SegmentKey: ptr.To("u@2"), ExportKey: ptr.To("u"), SourceText: "Page", ChipBase: 1, GapBefore: ptr.To(" ")},
	})
	if len(got) != 1 || got[0].ActiveText == nil || ptr.Deref(got[0].ActiveRichText) == "" {
		t.Fatalf("folded = %+v, want the tags-only piece kept as a translation", got)
	}
}

// A confirmed split segment takes its most cautious piece's approval, from
// either side, and a single row its own.
func TestExportStates_Approval(t *testing.T) {
	row := func(key string, export *string, status db.TranslationStatus, via string) db.ListApprovedForExportRow {
		return db.ListApprovedForExportRow{SegmentKey: ptr.To(key), ExportKey: export, SourceText: "S", ActiveText: ptr.To("T"), Status: status, ConfirmedVia: via}
	}
	rows := joinSplitPieces([]db.ListApprovedForExportRow{
		row("x@1", ptr.To("x"), db.TranslationStatusApproved, "assistant"), row("x@2", ptr.To("x"), db.TranslationStatusApproved, "user"),
		row("y@1", ptr.To("y"), db.TranslationStatusApproved, "user"), row("y@2", ptr.To("y"), db.TranslationStatusApproved, "assistant"),
		row("h", nil, db.TranslationStatusApproved, "user"),
		row("n", nil, db.TranslationStatusNeedsReview, ""),
	})
	got := exportStates(rows, map[string]string{"x": "T T", "y": "T T", "h": "T", "n": "T"})
	for key, want := range map[string]string{"x": "assistant", "y": "assistant", "h": "human", "n": ""} {
		if got[key].Approval != want {
			t.Errorf("%s approval = %q, want %q", key, got[key].Approval, want)
		}
	}
}

// A TM or MT fill OpenLoc made is exported as the segment's fill, with AI
// post-editing as MT; a fill the file recorded, an import's text and a
// person's text are not. A split segment has a fill only when every piece has
// the same one and OpenLoc made it.
func TestExportStates_Fill(t *testing.T) {
	row := func(key string, export *string, origin db.TranslationOrigin, pct *int16, fromFile bool) db.ListApprovedForExportRow {
		r := db.ListApprovedForExportRow{SegmentKey: ptr.To(key), ExportKey: export, SourceText: "S", ActiveText: ptr.To("T"),
			Status: db.TranslationStatusNeedsReview, TmMatchPercent: pct, MatchFromFile: fromFile}
		if origin != "" {
			r.Origin = db.NullTranslationOrigin{TranslationOrigin: origin, Valid: true}
		}
		return r
	}
	tm, mt := db.TranslationOriginTm, db.TranslationOriginMt
	rows := joinSplitPieces([]db.ListApprovedForExportRow{
		row("tm", nil, tm, ptr.To[int16](90), false),
		row("cm", nil, tm, ptr.To[int16](101), false),
		row("mt", nil, mt, nil, false),
		row("ape", nil, db.TranslationOriginApe, nil, false),
		row("tmFile", nil, tm, ptr.To[int16](78), true),
		row("mtFile", nil, mt, nil, true),
		row("import", nil, db.TranslationOriginFileImport, nil, false),
		row("human", nil, "", nil, false),
		row("same@1", ptr.To("same"), tm, ptr.To[int16](90), false), row("same@2", ptr.To("same"), tm, ptr.To[int16](90), false),
		row("mixed@1", ptr.To("mixed"), tm, ptr.To[int16](90), false), row("mixed@2", ptr.To("mixed"), mt, nil, false),
		row("pct@1", ptr.To("pct"), tm, ptr.To[int16](90), false), row("pct@2", ptr.To("pct"), tm, ptr.To[int16](80), false),
		row("file@1", ptr.To("file"), tm, ptr.To[int16](90), false), row("file@2", ptr.To("file"), tm, ptr.To[int16](90), true),
	})
	translations := map[string]string{}
	for _, r := range rows {
		translations[*r.SegmentKey] = "T"
	}
	got := exportStates(rows, translations)
	want := map[string]struct {
		fill string
		pct  int
	}{
		"tm": {parser.MetaOriginTM, 90}, "cm": {parser.MetaOriginTM, 101},
		"mt": {parser.MetaOriginMT, -1}, "ape": {parser.MetaOriginMT, -1},
		"tmFile": {"", -1}, "mtFile": {"", -1}, "import": {"", -1}, "human": {"", -1},
		"same": {parser.MetaOriginTM, 90}, "mixed": {"", -1}, "pct": {"", -1}, "file": {"", -1},
	}
	for key, w := range want {
		st := got[key]
		pct := -1
		if st.FillPercent != nil {
			pct = int(*st.FillPercent)
		}
		if st.Fill != w.fill || pct != w.pct {
			t.Errorf("%s: fill %q %d, want %q %d", key, st.Fill, pct, w.fill, w.pct)
		}
	}
}
