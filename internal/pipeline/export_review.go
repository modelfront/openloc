package pipeline

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	commentsvc "openloc/internal/comments"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
	"openloc/internal/reviewdoc"
	"openloc/internal/segnum"
)

// ExportReview builds the review file of one file in targetLang, in format
// (a Word table or an Excel workbook): every segment in file order with its
// source, target, match, status and lock, and the segment comments
// (internal/reviewdoc). includeLocked=false leaves locked segments out. The
// caller checks access to the job's language.
func (s *Service) ExportReview(ctx context.Context, tenantID, fileID int64, sourceLang, targetLang string, format reviewdoc.Format, includeLocked bool) ([]byte, string, error) {
	return s.exportReview(ctx, tenantID, fileID, sourceLang, targetLang, format, includeLocked, nil)
}

// exportReview builds the review file, with only the segments of keep when it
// is not nil.
func (s *Service) exportReview(ctx context.Context, tenantID, fileID int64, sourceLang, targetLang string, format reviewdoc.Format, includeLocked bool, keep map[int64]bool) ([]byte, string, error) {
	file, err := s.queries.GetFileTenant(ctx, db.GetFileTenantParams{ID: fileID, TenantID: tenantID})
	if err != nil {
		return nil, "", fmt.Errorf("get file: %w", err)
	}
	var jobID int64
	job, err := s.queries.GetJobByFileAndLang(ctx, db.GetJobByFileAndLangParams{FileID: fileID, TargetLanguage: targetLang})
	switch {
	case err == nil:
		jobID = job.ID
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, "", fmt.Errorf("get job: %w", err)
	}
	rows, err := s.queries.ListAllForBilingualExport(ctx, db.ListAllForBilingualExportParams{
		FileID: fileID, TargetLanguage: targetLang, TenantID: tenantID,
	})
	if err != nil {
		return nil, "", fmt.Errorf("list segments for review export: %w", err)
	}
	rows = keepSegments(rows, keep)
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.TranslationID
	}
	comments, err := s.queries.ListCommentsForReviewExport(ctx, db.ListCommentsForReviewExportParams{
		TranslationIds: ids, ViewerVendorID: auth.ActingVendorID(ctx),
	})
	if err != nil {
		return nil, "", fmt.Errorf("list comments for review export: %w", err)
	}
	contents := make([]string, len(comments))
	for i, c := range comments {
		contents[i] = c.Content
	}
	// The file holds a mention as the person's name, never as its token.
	texts, err := commentsvc.NewService(s.queries).RenderAll(ctx, tenantID, contents)
	if err != nil {
		return nil, "", fmt.Errorf("name the mentions for review export: %w", err)
	}
	byTranslation := make(map[int64][]reviewdoc.Comment, len(comments))
	for i, c := range comments {
		byTranslation[c.TranslationID] = append(byTranslation[c.TranslationID], reviewdoc.Comment{
			Author: reviewCommentAuthor(c), Text: texts[i], Date: c.CreatedAt.Time,
		})
	}

	table := reviewdoc.Table{Meta: reviewdoc.Meta{
		JobID: jobID, FileID: file.ID, FileName: file.Name, SourceLanguage: sourceLang, TargetLanguage: targetLang,
	}}
	for _, r := range rows {
		// Same rule as the bilingual XLIFF: a row without a key could never be
		// matched back, so the reviewer's edit would be lost.
		if ptr.Deref(r.SegmentKey) == "" {
			return nil, "", fmt.Errorf("segment %d has no segment_key — review export aborted to prevent silent round-trip loss", r.SegmentID)
		}
		if r.Locked && !includeLocked {
			continue
		}
		table.Rows = append(table.Rows, reviewdoc.Row{
			Number:     segnum.Label(r.Position, r.SubPosition),
			Key:        *r.SegmentKey,
			SourceRich: richOr(ptr.Deref(r.SourceRichText), r.SourceText),
			TargetRich: richOr(ptr.Deref(r.ActiveRichText), ptr.Deref(r.ActiveText)),
			Match:      reviewMatch(r),
			Status:     reviewStatus(r),
			Locked:     r.Locked,
			Comments:   byTranslation[r.TranslationID],
		})
	}
	out, err := format.Write(table)
	if err != nil {
		return nil, "", fmt.Errorf("write review file: %w", err)
	}
	return out, ReviewFilename(file.Name, targetLang, format), nil
}

// ReviewFilename is the download name of a file's review file:
// "report.docx" → "report_es_review.docx", or "report_es_review.xlsx".
func ReviewFilename(name, targetLang string, format reviewdoc.Format) string {
	return fmt.Sprintf("%s_%s_review.%s", stripExt(name), targetLang, format.Ext())
}

func reviewStatus(r db.ListAllForBilingualExportRow) reviewdoc.Status {
	switch {
	case ptr.Deref(r.ActiveText) == "" && ptr.Deref(r.ActiveRichText) == "":
		return reviewdoc.StatusEmpty
	case r.Status == db.TranslationStatusApproved || r.Status == db.TranslationStatusAutoApproved:
		return reviewdoc.StatusConfirmed
	default:
		return reviewdoc.StatusDraft
	}
}

// reviewMatch is the editor's Match chip as text: a TM match's percentage,
// "MT", "APE" or "File", with ", edited" on a TM or MT segment whose text is
// no longer the match's. A segment a person translated has none, and neither
// has one without a translation.
func reviewMatch(r db.ListAllForBilingualExportRow) string {
	if !r.Origin.Valid || reviewStatus(r) == reviewdoc.StatusEmpty {
		return ""
	}
	var label string
	switch r.Origin.TranslationOrigin {
	case db.TranslationOriginTm:
		pct := int16(100)
		if r.TmMatchPercent != nil {
			pct = *r.TmMatchPercent
		}
		label = fmt.Sprintf("%d%%", pct)
	case db.TranslationOriginMt:
		label = "MT"
	case db.TranslationOriginApe:
		return "APE"
	case db.TranslationOriginFileImport:
		return "File"
	default:
		return ""
	}
	if r.OriginEdited {
		label += ", edited"
	}
	return label
}

// reviewCommentAuthor names a comment's author in the file: the external
// reviewer, the person or their vendor org, or the AI.
func reviewCommentAuthor(c db.ListCommentsForReviewExportRow) string {
	if a := ptr.Deref(c.ExternalAuthor); a != "" {
		return a
	}
	if n := ptr.Deref(auth.ShownName(c.AuthorName, c.AuthorVendorName)); n != "" {
		return n
	}
	if c.UserID == nil {
		return "AI"
	}
	return "Someone"
}

func richOr(rich, plain string) string {
	if rich != "" {
		return rich
	}
	return plain
}
