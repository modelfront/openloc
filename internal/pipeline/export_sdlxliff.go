package pipeline

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/langcode"
	"openloc/internal/parser"
)

// sdlxliffFileIDSpace is the UUID namespace of generated SDLXLIFF file ids.
var sdlxliffFileIDSpace = uuid.MustParse("6f1d7c0e-3b2a-4e59-9c41-0a8d5e7b2f63")

// ExportBilingualSDLXLIFF builds the job's SDLXLIFF for Trados. A file that
// was uploaded as an SDLXLIFF is that file, rebuilt with the job's
// translations and states (ExportFile), so Trados keeps everything it wrote.
// Any other file is generated from the job's rows
// (parser.SerializeBilingualSDLXLIFF): every segment, untranslated ones too,
// keyed by segment_key so Update from file matches it back. Its SDL:FileId is
// the same for every download of one file and language, so Trados sees one
// file.
func (s *Service) ExportBilingualSDLXLIFF(ctx context.Context, tenantID, fileID int64, sourceLang, targetLang string) ([]byte, string, error) {
	return s.exportBilingualSDLXLIFF(ctx, tenantID, fileID, sourceLang, targetLang, nil)
}

// exportBilingualSDLXLIFF builds the SDLXLIFF, with only the segments of keep
// when it is not nil: always generated then, since an uploaded SDLXLIFF
// rebuilt is the whole file.
func (s *Service) exportBilingualSDLXLIFF(ctx context.Context, tenantID, fileID int64, sourceLang, targetLang string, keep map[int64]bool) ([]byte, string, error) {
	file, err := s.queries.GetFileTenant(ctx, db.GetFileTenantParams{ID: fileID, TenantID: tenantID})
	if err != nil {
		return nil, "", fmt.Errorf("get file: %w", err)
	}
	if keep == nil && IsSDLXLIFFName(file.Name) {
		data, _, err := s.ExportFile(ctx, tenantID, fileID, targetLang)
		if err != nil {
			return nil, "", err
		}
		return data, SDLXLIFFFilename(file.Name, targetLang), nil
	}

	project, err := s.queries.GetProject(ctx, db.GetProjectParams{ID: file.ProjectID, TenantID: tenantID})
	if err != nil {
		return nil, "", fmt.Errorf("get project: %w", err)
	}
	rows, err := s.queries.ListAllForBilingualExport(ctx, db.ListAllForBilingualExportParams{
		FileID: fileID, TargetLanguage: targetLang, TenantID: tenantID,
	})
	if err != nil {
		return nil, "", fmt.Errorf("list segments for SDLXLIFF export: %w", err)
	}
	segments, err := bilingualSegments(keepSegments(rows, keep))
	if err != nil {
		return nil, "", err
	}
	out, err := parser.SerializeBilingualSDLXLIFF(parser.SDLXLIFFFile{
		Original:   file.Name,
		SourceLang: langcode.WithRegion(sourceLang),
		TargetLang: langcode.CATLanguage(targetLang, project.TargetLanguages),
		FileID:     uuid.NewSHA1(sdlxliffFileIDSpace, fmt.Appendf(nil, "%d/%s", file.ID, targetLang)).String(),
		Created:    time.Now(),
	}, segments)
	if err != nil {
		return nil, "", fmt.Errorf("serialize SDLXLIFF: %w", err)
	}
	return out, SDLXLIFFFilename(file.Name, targetLang), nil
}

// IsSDLXLIFFName reports whether a file name is a Trados SDLXLIFF.
func IsSDLXLIFFName(name string) bool {
	return strings.HasSuffix(strings.ToLower(name), ".sdlxliff")
}

// SDLXLIFFFilename is the download name of a file's SDLXLIFF:
// "report.docx" → "report_de-DE.sdlxliff".
func SDLXLIFFFilename(name, targetLang string) string {
	return fmt.Sprintf("%s_%s.sdlxliff", stripExt(name), targetLang)
}
