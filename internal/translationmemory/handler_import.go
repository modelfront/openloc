package translationmemory

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/parser"
	"openloc/internal/ptr"
	"openloc/internal/tmx"
)

// TMX Import + Export: the upload, streaming export and TMX date helpers.

const maxTMXUploadSize = 4 << 30 // 4 GB — enterprise TMs can be very large

// HandleImportTMX handles POST /api/tms/{tmID}/import: 202 with the import
// record; entries are inserted in the background (poll the imports list).
func (h *Handler) HandleImportTMX(w http.ResponseWriter, r *http.Request) {
	imp, ok := h.Import(w, r)
	if !ok {
		return
	}
	httputil.JSON(w, http.StatusAccepted, map[string]any{"data": imp})
}

// Import reads a multipart TMX, XLIFF, Excel or CSV upload (field `file`,
// `on_conflict`, plus `units` and `include_locked` for XLIFF:
// ParseImportOptions, and `mapping` for Excel and CSV: parseSheetMapping) for the {tmID} route
// param and starts its import. The TM is looked up first, so a foreign id is
// a 404 whatever the body. It has written the error response when ok is false.
func (h *Handler) Import(w http.ResponseWriter, r *http.Request) (db.TmImport, bool) {
	tmID, err := httputil.ParseID(r, "tmID")
	if err != nil {
		httputil.BadRequest(w, "invalid TM ID")
		return db.TmImport{}, false
	}

	tenantID := auth.TenantIDFromContext(r.Context())
	if _, err := h.queries.GetTMCollection(r.Context(), db.GetTMCollectionParams{
		ID:       tmID,
		TenantID: tenantID,
	}); httputil.DBError(w, err, "TM") {
		return db.TmImport{}, false
	}

	badForm := func() (db.TmImport, bool) {
		httputil.BadRequest(w, "file too large or invalid multipart form")
		return db.TmImport{}, false
	}
	if r.ContentLength > maxTMXUploadSize {
		return badForm()
	}
	r.Body = http.MaxBytesReader(w, newTimedBody(w, r), maxTMXUploadSize)
	form, err := readImportForm(r, tenantID)
	if err != nil {
		// A client that sends everything before it reads the answer would get a
		// closed connection instead of it.
		if _, err := io.Copy(io.Discard, r.Body); errors.Is(err, os.ErrDeadlineExceeded) {
			logging.Info(r.Context(), "TM import upload stopped or was too slow", "tm-import-upload-too-slow", logging.TMID(tmID))
		}
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		httputil.BadRequest(w, "The upload stopped or was too slow. Send the file again.")
		return db.TmImport{}, false
	}
	if errors.Is(err, errBadImportForm) {
		return badForm()
	}
	if refusedUpload(w, err) {
		return db.TmImport{}, false
	}
	if err != nil {
		logging.Error(r.Context(), err, "TM import upload could not be stored", "tm-import-spool-failed", logging.TMID(tmID))
		httputil.ServerError(w, "store", "the upload")
		return db.TmImport{}, false
	}
	opts, err := form.options()
	if err != nil {
		form.discard(r.Context())
		httputil.BadRequest(w, err.Error())
		return db.TmImport{}, false
	}
	if form.upload == nil {
		httputil.BadRequest(w, "missing file field")
		return db.TmImport{}, false
	}
	opts.UserID = auth.UserIDFromContext(r.Context())

	imp, err := h.startSpooledImport(r.Context(), tenantID, tmID, form.fileName, form.upload, opts)
	if refusedUpload(w, err) {
		return db.TmImport{}, false
	}
	if err != nil {
		logging.Error(r.Context(), err, "TM import could not start", "tm-import-start-failed", logging.TMID(tmID))
		httputil.ServerError(w, "create", "import record")
		return db.TmImport{}, false
	}
	return imp, true
}

// refusedUpload answers an upload the caller can fix or retry: a
// ValidationError is a 400 with its reason, a busy parser or a full import
// spool a 503. It reports whether it wrote the response.
func refusedUpload(w http.ResponseWriter, err error) bool {
	var verr ValidationError
	switch {
	case errors.As(err, &verr):
		httputil.BadRequest(w, verr.Msg)
	case errors.Is(err, parser.ErrBusy), errors.Is(err, ErrImportSpoolFull):
		httputil.WriteCodedError(w, err)
	default:
		return false
	}
	return true
}

// HandlePreviewXLIFFImport handles POST /api/tms/{tmID}/import/preview: the
// number of units in an XLIFF upload (field `file`) and how many of them are
// locked, for the import dialog. Nothing is imported or kept. For managers
// and above (the route's gate).
func (h *Handler) HandlePreviewXLIFFImport(w http.ResponseWriter, r *http.Request) {
	tmID, err := httputil.ParseID(r, "tmID")
	if err != nil {
		httputil.BadRequest(w, "invalid TM ID")
		return
	}
	// The form's own bytes come on top of the file's.
	r.Body = http.MaxBytesReader(w, r.Body, maxXLIFFImportSize+1<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		httputil.BadRequest(w, "file too large or invalid multipart form")
		return
	}
	defer httputil.RemoveForm(r)
	file, _, err := r.FormFile("file")
	if err != nil {
		httputil.BadRequest(w, "missing file field")
		return
	}
	defer file.Close()
	preview, err := h.PreviewXLIFF(r.Context(), auth.TenantIDFromContext(r.Context()), file)
	if refusedUpload(w, err) {
		return
	}
	if err != nil {
		logging.Error(r.Context(), err, "TM import preview failed", "tm-import-preview-failed", logging.TMID(tmID))
		httputil.ServerError(w, "read", "file")
		return
	}
	httputil.Data(w, preview)
}

// parseTMXDate parses TMX ISO 8601 dates like "20260115T120000Z". Falls back to the provided default.
func parseTMXDate(s string, fallback time.Time) time.Time {
	if s == "" {
		return fallback
	}
	// TMX uses compact ISO 8601: YYYYMMDDTHHmmSSZ
	for _, layout := range []string{
		"20060102T150405Z",
		"20060102T150405",
		"2006-01-02T15:04:05Z",
		"2006-01-02T15:04:05",
		time.RFC3339,
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return fallback
}

// HandleListImports handles GET /api/tms/{tmID}/imports.
func (h *Handler) HandleListImports(w http.ResponseWriter, r *http.Request) {
	tmID, err := httputil.ParseID(r, "tmID")
	if err != nil {
		httputil.BadRequest(w, "invalid TM ID")
		return
	}

	tenantID := auth.TenantIDFromContext(r.Context())
	if _, err := h.queries.GetTMCollection(r.Context(), db.GetTMCollectionParams{
		ID:       tmID,
		TenantID: tenantID,
	}); httputil.DBError(w, err, "TM") {
		return
	}

	imports, err := h.queries.ListTMImports(r.Context(), tmID)
	if err != nil {
		httputil.ServerError(w, "list", "imports")
		return
	}
	httputil.Data(w, imports)
}

// HandleExportTMX handles GET /api/tms/{tmID}/export.
// Streams a TMX file as an HTTP download using cursor-based DB iteration
// to avoid loading all entries into memory at once.
func (h *Handler) HandleExportTMX(w http.ResponseWriter, r *http.Request) {
	tmID, err := httputil.ParseID(r, "tmID")
	if err != nil {
		httputil.BadRequest(w, "invalid TM ID")
		return
	}

	tenantID := auth.TenantIDFromContext(r.Context())
	tm, err := h.queries.GetTMCollection(r.Context(), db.GetTMCollectionParams{
		ID:       tmID,
		TenantID: tenantID,
	})
	if httputil.DBError(w, err, "TM") {
		return
	}
	status, err := ParseExportStatus(r.URL.Query().Get("status"))
	if err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}

	// Check if TM has any entries before starting the stream
	count, err := h.queries.CountTMEntries(r.Context(), db.CountTMEntriesParams{
		Status:         status,
		TmID:           tmID,
		SourceLanguage: "",
		TargetLanguage: "",
	})
	if err != nil {
		httputil.ServerError(w, "count", "TM entries")
		return
	}
	if count == 0 {
		msg := "TM has no entries to export"
		if status.Valid {
			msg = fmt.Sprintf("TM has no %s entries to export", status.TmEntryStatus)
		}
		httputil.Error(w, http.StatusNotFound, msg)
		return
	}

	filename := tm.Name + ".tmx"
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	httputil.SetAttachmentFilename(w, filename)

	// Determine source language from first entry
	firstBatch, err := exportBatch(r.Context(), h.queries, db.ListTMEntriesBatchParams{
		TmID:       tmID,
		Status:     status,
		Cursor:     0,
		BatchLimit: 1,
	})
	if err != nil || len(firstBatch) == 0 {
		logging.Error(r.Context(), err, "TMX export: first entry read failed", "tm-export-first-entry-failed", logging.TMID(tmID))
		return
	}
	srcLang := firstBatch[0].SourceLanguage

	// Stream TMX: header, then batches of entries, then footer
	if err := tmx.WriteHeader(w, srcLang); err != nil {
		logging.Error(r.Context(), err, "TMX export: header write failed", "tm-export-header-failed", logging.TMID(tmID))
		return
	}

	const exportBatchSize = 1000
	var cursor int64
	for {
		dbEntries, err := exportBatch(r.Context(), h.queries, db.ListTMEntriesBatchParams{
			TmID:       tmID,
			Status:     status,
			Cursor:     cursor,
			BatchLimit: exportBatchSize,
		})
		if err != nil {
			logging.Error(r.Context(), err, "TMX export: batch read failed", "tm-export-batch-failed", logging.TMID(tmID))
			return
		}
		if len(dbEntries) == 0 {
			break
		}

		entries := make([]tmx.Entry, len(dbEntries))
		for i, e := range dbEntries {
			entries[i] = tmx.Entry{
				SourceLang:     e.SourceLanguage,
				TargetLang:     e.TargetLanguage,
				SourceText:     e.SourceText,
				TargetText:     e.TargetText,
				SourceRichText: ptr.Deref(e.SourceRichText),
				TargetRichText: ptr.Deref(e.TargetRichText),
				TUId:           e.TuID,
				CreationDate:   formatTMXDate(e.CreatedAt),
				Creator:        e.CreatedBy,
				ChangeDate:     formatTMXDate(e.UpdatedAt),
				ChangeUser:     e.UpdatedBy,
			}
		}
		if err := tmx.WriteEntries(w, entries); err != nil {
			logging.Error(r.Context(), err, "TMX export: entry write failed", "tm-export-entry-failed", logging.TMID(tmID))
			return
		}

		cursor = dbEntries[len(dbEntries)-1].ID
		if len(dbEntries) < exportBatchSize {
			break
		}
	}

	if err := tmx.WriteFooter(w); err != nil {
		logging.Error(r.Context(), err, "TMX export: footer write failed", "tm-export-footer-failed", logging.TMID(tmID))
	}
}

// formatTMXDate converts a pgtype.Timestamptz to TMX compact ISO 8601 format: YYYYMMDDTHHmmSSZ
func formatTMXDate(t pgtype.Timestamptz) string {
	if !t.Valid || t.Time.IsZero() {
		return ""
	}
	return t.Time.UTC().Format("20060102T150405Z")
}
