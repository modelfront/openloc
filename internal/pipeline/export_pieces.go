package pipeline

import (
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/ptr"
	"openloc/internal/segtarget"
)

// joinSplitPieces folds the rows a split or join made for this language back
// into one row per original key, so Reconstruct sees the keys a fresh parse of
// the file produces. The pieces of one key are joined in document order with
// the source's gaps, their chip ids shifted back; a piece with no
// translation contributes its source, and a key none of whose pieces is
// translated keeps no translation, as an untranslated segment does. The
// folded row's source is its pieces' sources joined, which is the original
// segment's. Every other row passes through, and order is kept.
func joinSplitPieces(rows []db.ListApprovedForExportRow) []db.ListApprovedForExportRow {
	groups := map[string][]db.ListApprovedForExportRow{}
	for _, r := range rows {
		if r.ExportKey != nil {
			groups[*r.ExportKey] = append(groups[*r.ExportKey], r)
		}
	}
	if len(groups) == 0 {
		return rows
	}
	out := make([]db.ListApprovedForExportRow, 0, len(rows))
	for _, r := range rows {
		if r.ExportKey == nil {
			out = append(out, r)
			continue
		}
		pieces, ok := groups[*r.ExportKey]
		if !ok {
			continue // already folded at its first piece
		}
		delete(groups, *r.ExportKey)
		out = append(out, foldPieces(*r.ExportKey, pieces))
	}
	return out
}

func foldPieces(key string, rows []db.ListApprovedForExportRow) db.ListApprovedForExportRow {
	source := make([]parser.Piece, len(rows))
	target := make([]parser.Piece, len(rows))
	translated := false
	for i, r := range rows {
		gap := ptr.Deref(r.GapBefore)
		base := int(r.ChipBase)
		source[i] = parser.Piece{Text: r.SourceText, Rich: ptr.Deref(r.SourceRichText), ChipBase: base, Gap: gap}
		target[i] = source[i]
		if segtarget.Has(r.ActiveText) {
			translated = true
			target[i] = parser.Piece{Text: *r.ActiveText, Rich: ptr.Deref(r.ActiveRichText), ChipBase: base, Gap: gap}
		}
	}
	folded := rows[0]
	folded.SegmentKey = &key
	folded.ExportKey = nil
	folded.GapBefore = nil
	folded.ChipBase = 0
	text, rich := parser.JoinPieces(source)
	folded.SourceText, folded.SourceRichText = text, ptr.NilIfZero(rich)
	folded.ActiveText, folded.ActiveRichText = nil, nil
	// The rebuilt segment is confirmed or locked only when every piece is, its
	// imported state is known only when every piece's is, and it is edited
	// when any piece is. A confirmed one takes its most cautious piece's
	// approval: automatic, then the assistant's, then a person's. It keeps a
	// fill only when every piece has the same one, and it is the file's when
	// any piece's is.
	for _, r := range rows[1:] {
		switch {
		case !exportConfirmed(r.Status):
			folded.Status = r.Status
		case exportConfirmed(folded.Status) && moreCautious(r, folded):
			folded.Status, folded.ConfirmedVia = r.Status, r.ConfirmedVia
		}
		folded.Locked = folded.Locked && r.Locked
		folded.StatusFromFile = folded.StatusFromFile && r.StatusFromFile
		folded.OriginEdited = folded.OriginEdited || r.OriginEdited
		folded.MatchFromFile = folded.MatchFromFile || r.MatchFromFile
		if r.Origin != folded.Origin || !samePercent(r.TmMatchPercent, folded.TmMatchPercent) {
			folded.Origin, folded.TmMatchPercent = db.NullTranslationOrigin{}, nil
		}
	}
	if translated {
		text, rich = parser.JoinPieces(target)
		folded.ActiveText, folded.ActiveRichText = &text, ptr.NilIfZero(rich)
	}
	return folded
}

func samePercent(a, b *int16) bool {
	return (a == nil) == (b == nil) && ptr.Deref(a) == ptr.Deref(b)
}

// exportConfirmed reports whether a status counts as confirmed in a file
// that records it (SDLXLIFF conf).
func exportConfirmed(s db.TranslationStatus) bool {
	return s == db.TranslationStatusApproved || s == db.TranslationStatusAutoApproved
}

// exportStates is each exported segment's confirmation, lock, edit mark and fill,
// keyed like translations, for a parser that writes them into the file.
func exportStates(rows []db.ListApprovedForExportRow, translations map[string]string) map[string]parser.SegmentState {
	states := make(map[string]parser.SegmentState, len(translations))
	for _, r := range rows {
		if r.SegmentKey == nil {
			continue
		}
		if _, ok := translations[*r.SegmentKey]; ok {
			fill, pct := exportFill(r)
			states[*r.SegmentKey] = parser.SegmentState{
				Confirmed: exportConfirmed(r.Status), Locked: r.Locked, MayClear: r.StatusFromFile, Edited: r.OriginEdited,
				Fill: fill, FillPercent: pct,
				Approval: parser.ApprovalType(string(r.Status), r.ConfirmedVia),
			}
		}
	}
	return states
}

// exportFill is the TM or MT fill OpenLoc made for r, as SegmentState.Fill
// and FillPercent: none when the file recorded r's match.
func exportFill(r db.ListApprovedForExportRow) (string, *int16) {
	if r.MatchFromFile || !r.Origin.Valid {
		return "", nil
	}
	switch r.Origin.TranslationOrigin {
	case db.TranslationOriginTm:
		return parser.MetaOriginTM, r.TmMatchPercent
	case db.TranslationOriginMt, db.TranslationOriginApe:
		return parser.MetaOriginMT, nil
	}
	return "", nil
}

// moreCautious reports whether confirmed row a's approval is more cautious
// than confirmed row b's.
func moreCautious(a, b db.ListApprovedForExportRow) bool {
	aa := parser.ApprovalType(string(a.Status), a.ConfirmedVia)
	bb := parser.ApprovalType(string(b.Status), b.ConfirmedVia)
	return aa != bb && parser.CautiousApproval(aa, bb) == aa
}
