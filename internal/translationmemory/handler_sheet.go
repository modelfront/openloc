package translationmemory

import (
	"encoding/json"
	"io"
	"net/http"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// parseSheetMapping reads the `mapping` field of an import: a SheetMapping
// as JSON, or nil when the field is empty.
func parseSheetMapping(field string) (*SheetMapping, error) {
	if field == "" {
		return nil, nil
	}
	var m SheetMapping
	if err := json.Unmarshal([]byte(field), &m); err != nil {
		return nil, invalid("The mapping field must be a JSON object that says which column is the source and which are targets.")
	}
	return &m, nil
}

// HandlePreviewSheetImport handles POST /api/tms/{tmID}/import/sheet/preview
// (multipart `file`, an .xlsx or .csv): the sheets of the file, their first
// rows and a suggested mapping for each. Nothing is imported or kept. For
// managers and above (the route's gate).
func (h *Handler) HandlePreviewSheetImport(w http.ResponseWriter, r *http.Request) {
	tmID, err := httputil.ParseID(r, "tmID")
	if err != nil {
		httputil.BadRequest(w, "invalid TM ID")
		return
	}
	tm, err := h.queries.GetTMCollection(r.Context(), db.GetTMCollectionParams{
		ID:       tmID,
		TenantID: auth.TenantIDFromContext(r.Context()),
	})
	if httputil.DBError(w, err, "TM") {
		return
	}
	// The form's own bytes come on top of the file's.
	r.Body = http.MaxBytesReader(w, r.Body, MaxSheetImportSize+1<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		httputil.BadRequest(w, "file too large or invalid multipart form")
		return
	}
	defer httputil.RemoveForm(r)
	file, header, err := r.FormFile("file")
	if err != nil {
		httputil.BadRequest(w, "missing file field")
		return
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, MaxSheetImportSize+1))
	if err != nil {
		httputil.BadRequest(w, "the file could not be read")
		return
	}
	preview, err := h.PreviewSheet(r.Context(), tm, header.Filename, content)
	if refusedUpload(w, err) {
		return
	}
	if err != nil {
		logging.Error(r.Context(), err, "TM sheet import preview failed", "tm-import-sheet-preview-failed", logging.TMID(tmID))
		httputil.ServerError(w, "read", "file")
		return
	}
	httputil.Data(w, preview)
}
