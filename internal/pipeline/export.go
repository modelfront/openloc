package pipeline

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/ptr"
	"openloc/internal/reviewdoc"
)

// ExportOriginal returns the file exactly as it was uploaded — the customer's
// source document, untouched. Backs the "Source file" download option
// and is the shared original-fetch step for ExportFile.
//
// Tenant scoping: the file lookup goes through GetFileTenant, so a fileID from
// another tenant returns ErrNoRows rather than that tenant's bytes.
func (s *Service) ExportOriginal(ctx context.Context, tenantID, fileID int64) ([]byte, string, error) {
	file, err := s.queries.GetFileTenant(ctx, db.GetFileTenantParams{ID: fileID, TenantID: tenantID})
	if err != nil {
		return nil, "", fmt.Errorf("get file: %w", err)
	}
	data, err := s.downloadOriginal(ctx, file.StoragePath)
	if err != nil {
		return nil, "", err
	}
	return data, file.Name, nil
}

// downloadOriginal streams the stored upload into memory. Split out so
// ExportFile and ExportOriginal share one storage code path.
func (s *Service) downloadOriginal(ctx context.Context, storagePath string) ([]byte, error) {
	data, _, err := s.downloadOriginalUpTo(ctx, storagePath, -1)
	return data, err
}

// downloadOriginalUpTo is downloadOriginal reading at most max bytes (max < 0:
// no limit); ok is false, with no data, when the upload is larger.
func (s *Service) downloadOriginalUpTo(ctx context.Context, storagePath string, max int) (_ []byte, ok bool, _ error) {
	reader, err := s.openOriginal(ctx, storagePath)
	if err != nil {
		return nil, false, err
	}
	defer reader.Close()
	data, fits, err := readUpTo(reader, max)
	if err != nil {
		return nil, false, fmt.Errorf("read original file: %w", err)
	}
	if !fits {
		return nil, false, nil
	}
	return data, true, nil
}

// openOriginal opens the stored upload.
func (s *Service) openOriginal(ctx context.Context, storagePath string) (io.ReadCloser, error) {
	// Tests and storage-less deployments run with a nil FileStorage; uploads
	// made under one leave storage_path empty. Fail with a readable error
	// rather than a nil dereference.
	if s.storage == nil {
		return nil, fmt.Errorf("file storage is not configured")
	}
	reader, err := s.storage.Download(ctx, storagePath)
	if err != nil {
		return nil, fmt.Errorf("download original: %w", err)
	}
	return reader, nil
}

// ExportFile reconstructs the translated file for one target language. A
// parser whose export depends on the job's languages (an XLSX workbook with a
// column per language, a PowerPoint deck that marks translated text with the
// target language) implements parser.LangAwareReconstructor and is told the
// project's source language and the target; every other parser uses
// Reconstruct.
//
// Tenant scoping: caller passes tenantID;
// the file lookup is tenant-scoped via GetFileTenant.
func (s *Service) ExportFile(ctx context.Context, tenantID, fileID int64, targetLang string) ([]byte, string, error) {
	return s.ExportFileLanguages(ctx, tenantID, fileID, []string{targetLang})
}

// ExportFileLanguages is ExportFile for several target languages at once,
// written in turn into one copy of the file. Only a multilingual workbook
// (MultilingualWorkbook) takes more than one: each language goes into its own
// column. Any other file would have every language overwrite the last, so it
// is refused.
func (s *Service) ExportFileLanguages(ctx context.Context, tenantID, fileID int64, targetLangs []string) ([]byte, string, error) {
	file, err := s.queries.GetFileTenant(ctx, db.GetFileTenantParams{ID: fileID, TenantID: tenantID})
	if err != nil {
		return nil, "", fmt.Errorf("get file: %w", err)
	}
	if len(targetLangs) == 0 {
		return nil, "", errors.New("export: no target language")
	}
	if len(targetLangs) > 1 && !MultilingualWorkbook(file) {
		return nil, "", fmt.Errorf("export: file %d holds one language, not %d", file.ID, len(targetLangs))
	}

	result, err := s.downloadOriginal(ctx, file.StoragePath)
	if err != nil {
		return nil, "", err
	}
	if len(targetLangs) > 1 {
		opts, err := parser.FileOptions(StoredFile(file))
		if err != nil {
			return nil, "", err
		}
		if err := opts.XLSXLayout.CheckSeparateColumns(targetLangs); err != nil {
			return nil, "", fmt.Errorf("export: %w", err)
		}
	}
	for _, targetLang := range targetLangs {
		rows, err := s.listExportRows(ctx, file, targetLang)
		if err != nil {
			return nil, "", err
		}
		if result, err = s.reconstructFile(ctx, tenantID, file, result, rows, targetLang); err != nil {
			return nil, "", err
		}
	}
	return result, file.Name, nil
}

// listExportRows reads every translation row of file in targetLang, the text
// an export writes. file comes from a tenant-scoped lookup.
func (s *Service) listExportRows(ctx context.Context, file db.File, targetLang string) ([]db.ListApprovedForExportRow, error) {
	rows, err := s.queries.ListApprovedForExport(ctx, db.ListApprovedForExportParams{
		FileID:         file.ID,
		TargetLanguage: targetLang,
	})
	if err != nil {
		return nil, fmt.Errorf("list translations: %w", err)
	}
	return rows, nil
}

// reconstructFile writes rows' text into the original file, as the export
// does. Split pieces are folded here, so a caller that changes rows (the
// preview's marks) sees every piece.
func (s *Service) reconstructFile(ctx context.Context, tenantID int64, file db.File, original []byte, rows []db.ListApprovedForExportRow, targetLang string) ([]byte, error) {
	rows = joinSplitPieces(rows)
	opts, err := parser.FileOptions(StoredFile(file))
	if err != nil {
		return nil, err
	}
	p, err := exportParser(string(file.Format), opts, original, rows)
	if err != nil {
		return nil, fmt.Errorf("get parser: %w", err)
	}

	var project *db.Project
	// loadProject reads the project once, for the parsers and the XLIFF
	// target language that need it.
	loadProject := func() error {
		if project != nil {
			return nil
		}
		pr, err := s.queries.GetProject(ctx, db.GetProjectParams{ID: file.ProjectID, TenantID: tenantID})
		if err != nil {
			return fmt.Errorf("get project: %w", err)
		}
		project = &pr
		return nil
	}
	translations := exportTranslations(rows, string(file.Format), file.InlineHtml)
	if parser.PatternRichExport(string(file.Format), opts) {
		translations = patternTranslations(rows)
	}
	var langs parser.ExportLangs
	if _, ok := p.(parser.LangAwareReconstructor); ok {
		if err := loadProject(); err != nil {
			return nil, err
		}
		langs = parser.ExportLangs{Source: project.SourceLanguage, Target: targetLang}
	}
	var states map[string]parser.SegmentState
	if _, ok := p.(parser.StateAwareReconstructor); ok {
		states = exportStates(rows, translations)
	}
	result, err := reconstruct(ctx, tenantID, p, original, translations, states, langs)
	if err != nil {
		return nil, err
	}
	if file.Format == db.FileFormatXliff {
		if err := loadProject(); err != nil {
			return nil, err
		}
		result = parser.SetXLIFFTargetLanguage(result, targetLang, project.TargetLanguages)
	}
	return result, nil
}

// reconstruct writes translations into original with the richest method p
// has. A parser that rebuilds a tree of the whole file waits for room in the
// parse budget first, so a busy server answers parser.ErrBusy.
func reconstruct(ctx context.Context, tenantID int64, p parser.Parser, original []byte, translations map[string]string, states map[string]parser.SegmentState, langs parser.ExportLangs) ([]byte, error) {
	release, err := parser.Admit(ctx, p, len(original), tenantID)
	if err != nil {
		return nil, err
	}
	defer release()
	var out []byte
	if lp, ok := p.(parser.LangAwareReconstructor); ok {
		out, err = lp.ReconstructForLang(ctx, original, translations, langs)
	} else if sp, ok := p.(parser.StateAwareReconstructor); ok {
		out, err = sp.ReconstructWithState(original, translations, states)
	} else {
		out, err = p.Reconstruct(original, translations)
	}
	if err != nil {
		return nil, fmt.Errorf("reconstruct: %w", err)
	}
	return out, nil
}

// StoredFile returns the columns of a file row that say how it is parsed, for
// parser.FileOptions.
func StoredFile(f db.File) parser.StoredFile {
	return parser.StoredFile{
		InlineHTML: f.InlineHtml, XLSXLayout: f.XlsxLayout, XMLLimit: f.XmlLimit,
		Segmentation: f.Segmentation, FilterProfile: f.FilterProfile,
	}
}

// MultilingualWorkbook reports an Excel file laid out with target columns.
func MultilingualWorkbook(f db.File) bool {
	return f.Format == db.FileFormatXlsx && parser.MultilingualXLSX(f.XlsxLayout)
}

// UserExportMessage returns the message to show when an export failed for a
// reason the user can fix (parser.ExportError, or a segment too long for an
// Excel review file). ok is false for every
// other error, which handlers log and answer with a generic 500.
func UserExportMessage(err error) (msg string, ok bool) {
	var ee *parser.ExportError
	if errors.As(err, &ee) {
		return ee.Msg, true
	}
	var tooLong *reviewdoc.CellTooLongError
	if errors.As(err, &tooLong) {
		return fmt.Sprintf("segment %s is too long for an Excel cell (32,767 characters) — download the Word review file instead", tooLong.Number), true
	}
	return "", false
}

// exportParser returns the parser that writes a file's export, reading its
// strings as HTML or plain text as they were parsed (opts.InlineHTML). An Android
// file whose stored segments hold the raw string content gets RawText, so its
// stored escapes are decoded before they are written. An HTML file gets its
// segments' stored source, which says how each stored translation
// numbers its tags.
func exportParser(format string, opts parser.ParseOptions, original []byte, rows []db.ListApprovedForExportRow) (parser.Parser, error) {
	if format == "html" {
		stored := make(map[string]parser.StoredSource, len(rows))
		for _, r := range rows {
			if r.SegmentKey != nil {
				stored[*r.SegmentKey] = parser.StoredSource{Text: r.SourceText, RichText: ptr.Deref(r.SourceRichText)}
			}
		}
		return parser.HTMLWithStoredSource(stored, opts), nil
	}
	if format != "android_xml" {
		return parser.GetParserWith(format, opts)
	}
	stored := make(map[string]string, len(rows))
	for _, r := range rows {
		if r.SegmentKey != nil {
			stored[*r.SegmentKey] = r.SourceText
		}
	}
	raw, err := parser.AndroidStoredRaw(original, stored)
	if err != nil {
		return nil, err
	}
	return parser.AndroidXML{RawText: raw}, nil
}

// exportTranslations picks, per segment key, the text Reconstruct writes for
// a file of this format: the rich text (inline tags) for tag-aware formats,
// parser.TextFormatTranslation for JSON, PO, TXT, XLSX and regex text, else the plain
// text, with HTML formatting stripped where the format has none. inlineHTML
// is the file's "Strings contain HTML" mode.
//
// Generic XML, SVG, Flare, PowerPoint and InDesign keep their chips but not editor
// formatting: in XML without a schema no element means "bold", and a
// PowerPoint or InDesign run carries its formatting on its chip, so
// <strong>/<em> are dropped rather than written out as escaped characters.
func exportTranslations(rows []db.ListApprovedForExportRow, format string, inlineHTML bool) map[string]string {
	// A regex text file's strings are plain text, written as typed.
	textFormat := parser.InlineHTMLFormat(format) || format == "regex"
	preserveHTML := format == "html" || format == "android_xml"
	stripRichFormatting := format == "xml" || format == "svg" || format == "flare" || format == "pptx" || format == "idml"
	isXLIFF := format == "xliff" || format == "mqxliff" || format == "sdlxliff"
	isHTML := format == "html"
	isDOCX := format == "docx"
	isRun := format == "pptx" || format == "idml"
	// Generic XML, SVG, Flare and Android strings round-trip inline elements as
	// chips; without the rich text the <sup>, <b>, <meta-ref> and <tspan>
	// tags are lost on export.
	isXML := format == "xml" || format == "svg" || format == "flare" || format == "android_xml"
	translations := make(map[string]string, len(rows))
	for _, row := range rows {
		if row.SegmentKey == nil {
			continue
		}
		if textFormat {
			if row.ActiveText != nil {
				translations[*row.SegmentKey] = parser.TextFormatTranslation(*row.ActiveText, ptr.Deref(row.ActiveRichText), inlineHTML)
			}
			continue
		}
		// For tag-aware formats: prefer rich text for round-trip tag preservation.
		// active_rich_text holds the current visible target (== the human's
		// text for confirmed rows).
		if isXLIFF || isHTML || isDOCX || isXML || isRun {
			if row.ActiveRichText != nil && *row.ActiveRichText != "" {
				rich := *row.ActiveRichText
				if stripRichFormatting {
					rich = parser.StripFormattingTags(rich)
				}
				translations[*row.SegmentKey] = rich
				continue
			}
		}
		if row.ActiveText != nil {
			text := *row.ActiveText
			if !preserveHTML && parser.HasHTMLFormatting(text) {
				text = parser.StripHTMLFormatting(text)
			}
			translations[*row.SegmentKey] = text
		}
	}
	return translations
}

// patternTranslations is exportTranslations for a plain-text or Markdown file
// with tag patterns (parser.PatternRichExport): a translation's rich text when
// it has one, so its pattern chips turn back into the source's code.
func patternTranslations(rows []db.ListApprovedForExportRow) map[string]string {
	translations := make(map[string]string, len(rows))
	for _, row := range rows {
		if row.SegmentKey != nil && row.ActiveText != nil {
			translations[*row.SegmentKey] = parser.PatternTranslation(*row.ActiveText, ptr.Deref(row.ActiveRichText))
		}
	}
	return translations
}

// ExportBilingualXLIFF emits a bilingual XLIFF 1.2 document carrying every
// segment in the file (regardless of source format) with both <source>
// and <target>. Used by external translators working in their own CAT tools
// against our project's segments — the most common interop request.
//
// The round-trip contract: the trans-unit `id` attribute equals
// `segments.segment_key`, so a translator who edits this XLIFF and sends
// it back can be re-imported via POST /api/files/{fileID}/reimport-xliff. The integration test
// TestIntegration_BilingualExport_RoundTripsViaReimport pins this
// end-to-end.
//
// We deliberately use a separate query (ListAllForBilingualExport) and a
// separate code path (parser.SerializeBilingualXLIFF) instead of reusing
// the source-format-mirror export, because:
//  1. Bilingual export needs ALL segments (incl. untranslated), not just
//     approved/auto_approved.
//  2. Bilingual export needs source_rich_text, locked and the
//     pre-translation lineage (origin, TM score, matched TM unit), none of
//     which the mirror path uses.
//  3. The XLIFF state / state-qualifier mapping is bilingual-export-specific
//     (mirror exports don't emit state for non-XLIFF source formats).
//
// `sourceLang` and `targetLang` are required and must be non-empty
// language codes — the serializer rejects empty values to prevent
// malformed XLIFF.
func (s *Service) ExportBilingualXLIFF(ctx context.Context, tenantID, fileID int64, sourceLang, targetLang string) ([]byte, string, error) {
	return s.exportBilingualXLIFF(ctx, tenantID, fileID, sourceLang, targetLang, nil)
}

// exportBilingualXLIFF serializes the file's rows, only those of keep when
// it is not nil.
func (s *Service) exportBilingualXLIFF(ctx context.Context, tenantID, fileID int64, sourceLang, targetLang string, keep map[int64]bool) ([]byte, string, error) {
	file, err := s.queries.GetFileTenant(ctx, db.GetFileTenantParams{ID: fileID, TenantID: tenantID})
	if err != nil {
		return nil, "", fmt.Errorf("get file: %w", err)
	}

	rows, err := s.queries.ListAllForBilingualExport(ctx, db.ListAllForBilingualExportParams{
		FileID:         fileID,
		TargetLanguage: targetLang,
		TenantID:       tenantID,
	})
	if err != nil {
		return nil, "", fmt.Errorf("list segments for bilingual export: %w", err)
	}
	rows = keepSegments(rows, keep)

	segments, err := bilingualSegments(rows)
	if err != nil {
		return nil, "", err
	}

	// `original` (required XLIFF 1.2 <file> attribute) carries the source
	// document's name so the recipient tool — memoQ rejects files lacking it —
	// can identify the file in the bilingual package.
	out, err := parser.SerializeBilingualXLIFF(file.Name, sourceLang, targetLang, segments)
	if err != nil {
		return nil, "", fmt.Errorf("serialize bilingual XLIFF: %w", err)
	}

	return out, BilingualXLIFFFilename(file.Name, targetLang), nil
}

// bilingualSegments maps a job's rows to the bilingual exports' segments:
// every row, untranslated ones too, keyed by segment_key.
func bilingualSegments(rows []db.ListAllForBilingualExportRow) ([]parser.BilingualSegment, error) {
	segments := make([]parser.BilingualSegment, 0, len(rows))
	for _, row := range rows {
		// Every segment carries a key (set by the parser at upload time).
		// Fail loudly on a missing one: a silently dropped row could not be
		// matched back on re-import, so the translator's edits would be lost.
		if row.SegmentKey == nil || *row.SegmentKey == "" {
			return nil, fmt.Errorf("segment %d has nil/empty segment_key — bilingual export aborted to prevent silent round-trip loss", row.SegmentID)
		}
		seg := parser.BilingualSegment{
			Key:        *row.SegmentKey,
			SourceText: row.SourceText,
		}
		if row.SourceRichText != nil {
			seg.SourceRichText = *row.SourceRichText
		}

		// active_* holds the current visible target (== human's text for
		// confirmed rows). Empty target stays empty — the serializer emits
		// `<target state="needs-translation"></target>` so the
		// recipient tool surfaces the segment for translation.
		if row.ActiveRichText != nil && *row.ActiveRichText != "" {
			seg.TargetRichText = *row.ActiveRichText
		}
		if row.ActiveText != nil && *row.ActiveText != "" {
			seg.TargetText = *row.ActiveText
		}

		// Untranslated rows carry status='needs_review' with active_text NULL
		// (untranslated is derived from empty text). For XLIFF export
		// an empty target MUST still map to
		// needs-translation, so only propagate the status when there's actual
		// text — otherwise leave it empty so the serializer emits
		// needs-translation.
		if seg.TargetText != "" || seg.TargetRichText != "" {
			seg.Status = string(row.Status)
			seg.ConfirmedVia = row.ConfirmedVia
		}
		seg.Locked = row.Locked

		// Pre-translation lineage: becomes state-qualifier, the TM score
		// and the matched TM unit (<alt-trans>).
		if row.Origin.Valid {
			seg.Origin = string(row.Origin.TranslationOrigin)
		}
		if row.TmMatchPercent != nil {
			p := int(*row.TmMatchPercent)
			seg.MatchPercent = &p
		}
		seg.OriginEdited = row.OriginEdited
		if row.MatchSourceText != nil && row.MatchTargetText != nil {
			seg.Match = &parser.TMMatch{SourceText: *row.MatchSourceText, TargetText: *row.MatchTargetText}
		}

		segments = append(segments, seg)
	}
	return segments, nil
}

// BilingualXLIFFFilename is the download name of a file's bilingual XLIFF:
// the source extension becomes .xlf so the recipient tool routes it to its
// XLIFF importer ("report.docx" → "report_es.xlf").
func BilingualXLIFFFilename(name, targetLang string) string {
	return fmt.Sprintf("%s_%s.xlf", stripExt(name), targetLang)
}

// SourceExportFilename is the download name of a file exported in its own
// format: the target language, then the original name.
func SourceExportFilename(name, targetLang string) string {
	return targetLang + "_" + name
}

// stripExt removes the final dot-extension from a filename, returning
// the basename. For "report.docx" → "report"; for "no_extension" →
// "no_extension"; for ".bashrc" → ".bashrc" (leading dot preserved).
func stripExt(name string) string {
	if dot := strings.LastIndex(name, "."); dot > 0 {
		return name[:dot]
	}
	return name
}
