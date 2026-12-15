package pipeline

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/langcode"
	"openloc/internal/logging"
	"openloc/internal/reviewdoc"
)

type Handler struct {
	queries db.Querier
	service *Service
}

func NewHandler(q db.Querier, svc *Service) *Handler {
	return &Handler{queries: q, service: svc}
}

var errBadID = errors.New("invalid ID")

// resolveFile fetches the file and its project with tenant isolation.
func (h *Handler) resolveFile(r *http.Request) (db.File, db.Project, error) {
	fileID, err := httputil.ParseID(r, "fileID")
	if err != nil {
		return db.File{}, db.Project{}, errBadID
	}

	tenantID := auth.TenantIDFromContext(r.Context())

	file, err := h.queries.GetFileTenant(r.Context(), db.GetFileTenantParams{
		ID: fileID, TenantID: tenantID,
	})
	if err != nil {
		return db.File{}, db.Project{}, err
	}

	project, err := h.queries.GetProject(r.Context(), db.GetProjectParams{
		ID: file.ProjectID, TenantID: tenantID,
	})
	if err != nil {
		return db.File{}, db.Project{}, err
	}

	return file, project, nil
}

// HandleExportFile exports the translated file for a given target language.
//
// Default behavior (no `format` param): mirrors the source format —
// reconstructs DOCX/XLSX/JSON/etc. with translations injected, intended
// for the customer to use as the deliverable.
//
// `?format=xliff`: emits a bilingual XLIFF 1.2 document carrying both
// <source> and <target> for every segment, regardless of source format.
// Used for handing off to translators in external CAT tools. The trans-unit
// `id` equals `segments.segment_key` so the round-trip via
// POST /api/files/{id}/reimport matches. `?format=review_docx` serves the Word
// review table and `?format=review_xlsx` the Excel one, which the same route
// imports back.
func (h *Handler) HandleExportFile(w http.ResponseWriter, r *http.Request) {
	file, project, err := h.resolveFile(r)
	if err != nil {
		if errors.Is(err, errBadID) {
			httputil.BadRequest(w, "invalid file ID")
			return
		}
		httputil.NotFound(w, "file")
		return
	}

	lang := langcode.Normalize(r.URL.Query().Get("lang"))
	if lang == "" {
		httputil.BadRequest(w, "lang query parameter is required")
		return
	}
	if !slices.Contains(project.TargetLanguages, lang) {
		httputil.BadRequest(w, "lang must be one of the project's target languages")
		return
	}
	if !auth.LinguistFileLanguageAccess(w, r, h.queries, file.ID, lang) {
		return
	}

	format := r.URL.Query().Get("format")
	if review, ok := reviewdoc.ParseFormat(format); ok {
		h.exportReview(w, r, file, project.SourceLanguage, lang, review)
		return
	}
	switch format {
	case "", "source":
		// Default: source-format mirror.
		h.exportSourceFormat(w, r, file, lang)
	case "xliff", "sdlxliff":
		h.exportBilingual(w, r, file, project.SourceLanguage, lang, format)
	default:
		httputil.BadRequest(w, fmt.Sprintf("unsupported format %q (expected: %s)", format, ExportFormatsList))
	}
}

// ExportFormatsList names the export formats a job or file export takes, for
// an error message.
const ExportFormatsList = "source, xliff, sdlxliff, review_docx, review_xlsx"

// exportReview serves the review file in format; include_locked=false leaves
// locked segments out.
func (h *Handler) exportReview(w http.ResponseWriter, r *http.Request, file db.File, sourceLang, targetLang string, format reviewdoc.Format) {
	ctx := r.Context()
	data, filename, err := h.service.ExportReview(ctx, auth.TenantIDFromContext(ctx), file.ID, sourceLang, targetLang, format, IncludeLocked(r))
	if err != nil {
		if msg, ok := UserExportMessage(err); ok {
			httputil.BadRequest(w, msg)
			return
		}
		logging.Error(ctx, err, "review file export failed", "file-review-docx-export-failed", logging.FileID(file.ID),
			logging.SourceLang(sourceLang), logging.TargetLang(targetLang), logging.Label("format", string(format)))
		httputil.ServerError(w, "export", "review file")
		return
	}
	h.service.RecordFileExported(ctx, file, targetLang, string(format))
	w.Header().Set("Content-Type", format.ContentType())
	httputil.SetAttachmentFilename(w, filename)
	w.Write(data)
}

// IncludeLocked reads a review export's include_locked parameter: locked
// segments are in the file unless it says false.
func IncludeLocked(r *http.Request) bool {
	return !strings.EqualFold(r.URL.Query().Get("include_locked"), "false")
}

func (h *Handler) exportSourceFormat(w http.ResponseWriter, r *http.Request, file db.File, lang string) {
	ctx := r.Context()
	data, filename, err := h.service.ExportFile(ctx, auth.TenantIDFromContext(ctx), file.ID, lang)
	if err != nil {
		if msg, ok := UserExportMessage(err); ok {
			httputil.BadRequest(w, msg)
			return
		}
		if httputil.WriteCodedError(w, err) {
			return
		}
		logging.Error(ctx, err, "file export failed", "file-export-failed", logging.FileID(file.ID), logging.TargetLang(lang))
		httputil.ServerError(w, "export", "file")
		return
	}
	h.service.RecordFileExported(ctx, file, lang, "source")
	w.Header().Set("Content-Type", "application/octet-stream")
	httputil.SetAttachmentFilename(w, SourceExportFilename(filename, lang))
	w.Write(data)
}

// exportBilingual serves the bilingual XLIFF or, for format sdlxliff, the
// SDLXLIFF for Trados.
func (h *Handler) exportBilingual(w http.ResponseWriter, r *http.Request, file db.File, sourceLang, targetLang, format string) {
	ctx := r.Context()
	export, label, action := h.service.ExportBilingualXLIFF, "bilingual XLIFF", "file-xliff-export-failed"
	if format == "sdlxliff" {
		export, label, action = h.service.ExportBilingualSDLXLIFF, "SDLXLIFF", "file-sdlxliff-export-failed"
	}
	data, filename, err := export(ctx, auth.TenantIDFromContext(ctx), file.ID, sourceLang, targetLang)
	if err != nil {
		logging.Error(ctx, err, label+" export failed", action, logging.FileID(file.ID),
			logging.SourceLang(sourceLang), logging.TargetLang(targetLang))
		httputil.ServerError(w, "export", label)
		return
	}
	h.service.RecordFileExported(ctx, file, targetLang, format)
	// application/x-xliff+xml is the conventional MIME type for XLIFF.
	// Most browsers will save it; desktop CAT tools register a handler for it.
	w.Header().Set("Content-Type", downloadContentType(format))
	httputil.SetAttachmentFilename(w, filename)
	w.Write(data)
}
