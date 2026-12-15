package file

import (
	"openloc/internal/inlinetag"
	"openloc/internal/ptr"
	"openloc/internal/reviewdoc"
	"openloc/internal/segnum"

	db "openloc/internal/database/sqlcgen"
)

// ImportFormat names the kind of file a re-import read.
type ImportFormat string

const (
	FormatXLIFF      ImportFormat = "xliff"
	FormatReviewDOCX              = ImportFormat(reviewdoc.FormatDOCX)
	FormatReviewXLSX              = ImportFormat(reviewdoc.FormatXLSX)
)

// IsReview reports whether the import read a review file, Word or Excel.
func (f ImportFormat) IsReview() bool {
	return f == FormatReviewDOCX || f == FormatReviewXLSX
}

// historySource is the translation_history details.source of the import's
// rows; the editor's History groups on it.
func (f ImportFormat) historySource() string {
	if f.IsReview() {
		return string(f)
	}
	return "xliff_reimport"
}

// IncomingComment is a reviewer's comment on one row of a review file. Author
// is the name the file gives (a Word comment's author); empty means the
// reviewer named at import.
type IncomingComment struct {
	Key    string
	Author string
	Text   string
}

// RejectedRow is a row of a review file the reader refused before the diff,
// Reason one of reviewdoc's Reject* reasons. Number is the row's segment
// number in the file; Key is empty when the row matched no segment.
type RejectedRow struct {
	Key    string `json:"key,omitempty"`
	Number string `json:"number"`
	Reason string `json:"reason"`
}

// ReimportChangeRow is one segment the import changes, for the preview. Texts
// are chip text: inline tags as the editor's labels (`<1>`, `{2}`).
type ReimportChangeRow struct {
	Key       string `json:"key"`
	Number    string `json:"number"`
	Source    string `json:"source"`
	OldText   string `json:"old_text"`
	NewText   string `json:"new_text"`
	OldStatus string `json:"old_status"`
	NewStatus string `json:"new_status"`
}

// MaxChangesListed caps the preview's changed and rejected rows. The counts
// stay complete.
const MaxChangesListed = 1000

// changePreview is the preview row for a planned change to row, taking the
// incoming target.
func changePreview(row db.ListTranslationsByFileForReimportRow, newText, newRich string, change reimportChange) ReimportChangeRow {
	tbl := inlinetag.NewTable()
	source := inlinetag.EncodeWith(tbl, richOr(ptr.Deref(row.SourceRichText), row.SourceText))
	return ReimportChangeRow{
		Key:       ptr.Deref(row.SegmentKey),
		Number:    segnum.Label(row.Position, row.SubPosition),
		Source:    source,
		OldText:   inlinetag.EncodeWith(tbl, richOr(ptr.Deref(row.ActiveRichText), ptr.Deref(row.ActiveText))),
		NewText:   inlinetag.EncodeWith(tbl, richOr(newRich, newText)),
		OldStatus: string(row.Status),
		NewStatus: string(change.status),
	}
}

func richOr(rich, plain string) string {
	if rich != "" {
		return rich
	}
	return plain
}

// addRejected records the rows the reader refused, the list capped.
func (r *ReimportResult) addRejected(rows []RejectedRow) {
	r.Rejected += len(rows)
	for _, row := range rows {
		if len(r.RejectedRows) >= MaxChangesListed {
			r.RejectedTruncated = true
			break
		}
		r.RejectedRows = append(r.RejectedRows, row)
	}
}

// addChange lists a planned change for the preview, the list capped.
func (r *ReimportResult) addChange(c ReimportChangeRow) {
	if len(r.Changes) >= MaxChangesListed {
		r.ChangesTruncated = true
		return
	}
	r.Changes = append(r.Changes, c)
}

// dropChange takes a change back out of the preview list.
func (r *ReimportResult) dropChange(key string) {
	for i, c := range r.Changes {
		if c.Key == key {
			r.Changes = append(r.Changes[:i], r.Changes[i+1:]...)
			return
		}
	}
}
