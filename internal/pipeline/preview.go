package pipeline

import (
	"context"
	"fmt"
	"strings"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/preview"
	"openloc/internal/ptr"
)

// previewMaxBytes is the largest upload of a format a text, Word or
// PowerPoint preview renders. A workbook renders one capped sheet instead. A
// variable so tests can lower it.
var previewMaxBytes = preview.MaxBytes

// PreviewFile renders one job's file (fileID in targetLang) for the editor's
// preview pane. It is the export with every segment's text marked by its
// segment id (see preview.Wrap), turned into something a browser shows; a
// workbook's cells carry their segment ids instead. side picks the text in
// each segment's place; sheet picks a workbook's sheet. A format without a
// visual layout of its own comes back as preview.KindUnavailable.
//
// Tenant scoping: the file lookup goes through GetFileTenant.
func (s *Service) PreviewFile(ctx context.Context, tenantID, fileID int64, targetLang string, side preview.Side, sheet string) (preview.Document, error) {
	file, err := s.queries.GetFileTenant(ctx, db.GetFileTenantParams{ID: fileID, TenantID: tenantID})
	if err != nil {
		return preview.Document{}, fmt.Errorf("get file: %w", err)
	}
	format := string(file.Format)
	if !preview.Supports(format) {
		return preview.Document{Kind: preview.KindUnavailable}, nil
	}
	// A whole-document preview reads the upload only up to the limit: a larger
	// one is answered before anything else is loaded. A large one waits for a
	// place first (downloadForPreview).
	var original []byte
	ok := true
	if preview.UsesMarks(format) {
		var release func()
		original, ok, release, err = s.downloadForPreview(ctx, tenantID, file.StoragePath, previewMaxBytes(format))
		defer release()
	} else {
		original, ok, err = s.downloadOriginalUpTo(ctx, file.StoragePath, -1)
	}
	if err != nil {
		return preview.Document{}, err
	}
	if !ok {
		return preview.Document{Kind: preview.KindUnavailable, Reason: preview.TooLargeReason}, nil
	}
	rows, err := s.listExportRows(ctx, file, targetLang)
	if err != nil {
		return preview.Document{}, err
	}
	if !preview.UsesMarks(format) {
		return s.previewWorkbook(ctx, tenantID, file, original, rows, targetLang, side, sheet)
	}
	marked, err := s.reconstructFile(ctx, tenantID, file, original, markRows(rows, side, format), targetLang)
	if err != nil {
		return preview.Document{}, err
	}
	return preview.Render(ctx, format, marked)
}

// markRows sets every row's active text to the text the preview shows in its
// place, marked with the row's segment id: the translation, or the source
// where there is none or side is the source. Marking happens before split
// pieces are folded, so each piece keeps its own id. The source fields stay
// as stored: the HTML export reads its chip numbering from them.
func markRows(rows []db.ListApprovedForExportRow, side preview.Side, format string) []db.ListApprovedForExportRow {
	out := make([]db.ListApprovedForExportRow, len(rows))
	for i, r := range rows {
		text, rich := r.SourceText, ptr.Deref(r.SourceRichText)
		if side == preview.SideTarget && r.ActiveText != nil && *r.ActiveText != "" {
			text, rich = *r.ActiveText, ptr.Deref(r.ActiveRichText)
		}
		markedText := wrapForFormat(r.SegmentID, text, format)
		r.ActiveText = &markedText
		r.ActiveRichText = nil
		if rich != "" {
			markedRich := wrapForFormat(r.SegmentID, rich, format)
			r.ActiveRichText = &markedRich
		}
		out[i] = r
	}
	return out
}

// wrapForFormat marks text, after a Markdown block's leading syntax. A
// Markdown segment that is nothing but that syntax stays unmarked: a mark
// right after "1." would stop the line being a list item.
func wrapForFormat(segmentID int64, text, format string) string {
	at := 0
	if format == "markdown" {
		at = preview.MarkdownPrefixLen(text)
		if strings.TrimSpace(text[at:]) == "" {
			return preview.StripMarks(text)
		}
	}
	return preview.WrapAt(segmentID, text, at)
}

// previewWorkbook renders a workbook sheet: the exported workbook, or the
// original for the source side, with each cell that shows a segment carrying
// its id.
func (s *Service) previewWorkbook(ctx context.Context, tenantID int64, file db.File, original []byte, rows []db.ListApprovedForExportRow, targetLang string, side preview.Side, sheet string) (preview.Document, error) {
	content := original
	target := side == preview.SideTarget
	if target {
		var err error
		if content, err = s.reconstructFile(ctx, tenantID, file, original, rows, targetLang); err != nil {
			return preview.Document{}, err
		}
	}
	keys := make([]string, 0, len(rows))
	for _, r := range rows {
		if k := rowFileKey(r); k != "" {
			keys = append(keys, k)
		}
	}
	opts, err := parser.FileOptions(StoredFile(file))
	if err != nil {
		return preview.Document{}, err
	}
	byKey, err := parser.XLSXSegmentCells(ctx, original, keys, target, targetLang, opts.XLSXLayout)
	if err != nil {
		return preview.Document{}, fmt.Errorf("preview cells: %w", err)
	}
	cells := make(map[parser.XLSXCell][]int64, len(byKey))
	for _, r := range rows {
		if c, ok := byKey[rowFileKey(r)]; ok {
			cells[c] = append(cells[c], r.SegmentID)
		}
	}
	return preview.RenderXLSX(ctx, content, sheet, cells)
}

// rowFileKey is the key a row has in the file: a split piece's original key,
// else its own.
func rowFileKey(r db.ListApprovedForExportRow) string {
	if r.ExportKey != nil {
		return *r.ExportKey
	}
	return ptr.Deref(r.SegmentKey)
}
