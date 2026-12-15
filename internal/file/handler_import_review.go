package file

import (
	"context"
	"errors"
	"fmt"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/langcode"
	"openloc/internal/logging"
	"openloc/internal/parser"
	"openloc/internal/ptr"
	"openloc/internal/reviewdoc"
	"openloc/internal/segnum"
)

// reviewInput reads a review file of format and matches its rows with the
// target's segments as they are now (reviewdoc.Match). A file whose
// properties name another file or language is refused. One whose properties
// an editor dropped is refused when most of its key-matched rows read another
// source, as checkReimportMatchesFile does for an XLIFF.
func (h *Handler) reviewInput(ctx context.Context, t ReimportTarget, format reviewdoc.Format, content []byte) (importInput, error) {
	doc, err := format.Read(ctx, content)
	if err != nil {
		logging.Warn(ctx, err, "review file read failed", "reimport-review-read-failed", logging.FileID(t.File.ID),
			logging.Label("format", string(format)))
		if msg, ok := reviewReadProblem(err, format); ok {
			return importInput{}, httputil.NewClientError(msg)
		}
		return importInput{}, fmt.Errorf("read review file: %w", err)
	}
	if len(doc.Rows) > MaxReimportSegments {
		return importInput{}, &TooManySegmentsError{Count: len(doc.Rows)}
	}
	// Without its properties, the heading still names the file's language.
	lang := doc.HeaderTargetLanguage
	if doc.HasMeta {
		lang = doc.Meta.TargetLanguage
	}
	if (doc.HasMeta && doc.Meta.FileID != t.File.ID) || (lang != "" && langcode.Normalize(lang) != t.TargetLanguage) {
		return importInput{}, httputil.NewClientError("this review file belongs to another task — import it into the file and language it was exported from")
	}

	// The diff reads the rows again inside its transaction; this read only
	// pairs the file's rows with segment keys and tags.
	rows, err := h.queries.ListTranslationsByFileForReimport(ctx, db.ListTranslationsByFileForReimportParams{
		FileID: t.File.ID, TargetLanguage: t.TargetLanguage,
	})
	if err != nil {
		return importInput{}, fmt.Errorf("list segments for review import: %w", err)
	}
	segs := make([]reviewdoc.Segment, len(rows))
	for i, r := range rows {
		segs[i] = reviewdoc.Segment{
			Key:        ptr.Deref(r.SegmentKey),
			Number:     segnum.Label(r.Position, r.SubPosition),
			SourceRich: richOr(ptr.Deref(r.SourceRichText), r.SourceText),
			Target:     ptr.Deref(r.ActiveText),
			TargetRich: richOr(ptr.Deref(r.ActiveRichText), ptr.Deref(r.ActiveText)),
		}
	}
	res := reviewdoc.Match(doc, segs)
	if !doc.HasMeta && res.KeyMatched > 0 && 2*res.SourceDiffers > res.KeyMatched {
		return importInput{}, httputil.NewClientError(fmt.Sprintf(
			"This review file is not an export of %s: %d of %d rows have a different source text. Import the review file downloaded from this task.",
			t.File.Name, res.SourceDiffers, res.KeyMatched))
	}

	in := importInput{format: ImportFormat(format)}
	for _, u := range res.Updates {
		in.segments = append(in.segments, parser.Segment{Key: u.Key, Target: u.Target, TargetRichText: u.TargetRich})
	}
	for _, n := range res.Notes {
		in.comments = append(in.comments, IncomingComment{Key: n.Key, Author: n.Author, Text: n.Text})
	}
	for _, r := range res.Rejected {
		in.rejected = append(in.rejected, RejectedRow{Key: r.Key, Number: r.Number, Reason: r.Reason})
	}
	if by := doc.LastModifiedBy; by != "" && by != "OpenLoc" {
		in.suggestedReviewer = by
	}
	return in, nil
}

// reviewReadProblem is the message for a review file that cannot be read for
// a reason the person can fix; ok is false for any other error.
func reviewReadProblem(err error, format reviewdoc.Format) (string, bool) {
	switch {
	case errors.Is(err, parser.ErrOOXMLEncrypted), errors.Is(err, parser.ErrXLSXEncrypted):
		return "the review file is password-protected — save it without a password and import it again", true
	case errors.Is(err, reviewdoc.ErrNotReviewFile):
		return fmt.Sprintf("this %s file has no review table — export a review file from the task and import that file", format.App()), true
	case errors.Is(err, parser.ErrXLSXLegacy):
		return "this is an Excel 97-2003 workbook — save it as .xlsx and import it again", true
	case errors.Is(err, parser.ErrOOXMLMalformed), errors.Is(err, parser.ErrOOXMLTooLarge),
		errors.Is(err, parser.ErrXLSXMalformed), errors.Is(err, parser.ErrXLSXTooLarge), errors.Is(err, parser.ErrXLSXOutOfGrid):
		return fmt.Sprintf("could not read the review file — check that it is a .%s file", format.Ext()), true
	}
	return "", false
}
