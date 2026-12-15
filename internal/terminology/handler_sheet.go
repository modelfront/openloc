package terminology

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/parser"
	"openloc/internal/sheetimport"
)

// Import of a workbook or CSV by a column mapping. Both routes sit in the
// term base route group, which managers, admins and owners may use.

// sheetUpload reads the request of a mapped import: the caller's own term
// base and the multipart `file`, an .xlsx or .csv of at most
// MaxSheetImportSize. It answers the request itself when ok is false.
func (h *Handler) sheetUpload(w http.ResponseWriter, r *http.Request) (base db.TermBasis, format string, content []byte, ok bool) {
	baseID, err := httputil.ParseID(r, "baseID")
	if err != nil {
		httputil.BadRequest(w, "invalid term base ID")
		return base, "", nil, false
	}
	base, err = h.queries.GetTermBase(r.Context(), db.GetTermBaseParams{
		ID:       baseID,
		TenantID: auth.TenantIDFromContext(r.Context()),
	})
	if httputil.DBError(w, err, "term base") {
		return base, "", nil, false
	}

	// The form's other fields are small; the cap is the file's.
	r.Body = http.MaxBytesReader(w, r.Body, MaxSheetImportSize+1<<20)
	if err := r.ParseMultipartForm(MaxSheetImportSize); err != nil {
		httputil.BadRequest(w, "The file is larger than 10 MB, or the form is not valid.")
		return base, "", nil, false
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		httputil.BadRequest(w, "missing file field")
		return base, "", nil, false
	}
	defer file.Close()

	format, known := sheetimport.Format(header.Filename)
	if !known {
		msg, advice := parser.UnsupportedFormatMessage(header.Filename)
		if !advice {
			msg = "Only .xlsx and .csv files can be imported with a column mapping."
		}
		httputil.BadRequest(w, msg)
		return base, "", nil, false
	}
	content, err = io.ReadAll(io.LimitReader(file, MaxSheetImportSize+1))
	if err != nil {
		httputil.BadRequest(w, "The file could not be read.")
		return base, "", nil, false
	}
	if len(content) > MaxSheetImportSize {
		httputil.BadRequest(w, "The file is larger than 10 MB.")
		return base, "", nil, false
	}
	return base, format, content, true
}

// sheetError answers a failed preview or import: a file or mapping the user
// can fix is a 400 with its message, a server too busy to read the workbook
// a 503, anything else a logged 500.
func sheetError(w http.ResponseWriter, r *http.Request, err error, base db.TermBasis, verb, action string) {
	var ierr ImportError
	switch {
	case errors.As(err, &ierr):
		httputil.BadRequest(w, ierr.Msg)
		return
	case errors.Is(err, parser.ErrBusy):
		httputil.WriteCodedError(w, parser.ErrBusy)
		return
	}
	if r.Context().Err() == nil {
		logging.Error(r.Context(), err, "term sheet "+verb+" failed", action, logging.TermbaseID(base.ID))
	}
	httputil.ServerError(w, verb, "terms")
}

// HandlePreviewSheet handles POST /api/terminology/{baseID}/import/preview
// (multipart `file`). It stores nothing: the sheets of the file, their first
// rows and a suggested mapping for each.
func (h *Handler) HandlePreviewSheet(w http.ResponseWriter, r *http.Request) {
	base, format, content, ok := h.sheetUpload(w, r)
	if !ok {
		return
	}
	preview, err := h.PreviewSheet(r.Context(), base, format, content)
	if err != nil {
		sheetError(w, r, err, base, "preview", "termbase-import-sheet-preview-failed")
		return
	}
	httputil.Data(w, preview)
}

// HandleImportSheet handles POST /api/terminology/{baseID}/import/sheet
// (multipart `file` and `mapping`, a SheetMapping as JSON). One row becomes
// one concept with a term per filled term column.
func (h *Handler) HandleImportSheet(w http.ResponseWriter, r *http.Request) {
	base, format, content, ok := h.sheetUpload(w, r)
	if !ok {
		return
	}
	var mapping SheetMapping
	if err := json.Unmarshal([]byte(r.FormValue("mapping")), &mapping); err != nil {
		httputil.BadRequest(w, "The mapping field must be a JSON object that says what each column holds.")
		return
	}
	res, err := h.ImportSheet(r.Context(), base, auth.UserIDFromContext(r.Context()), format, content, mapping)
	if err != nil {
		sheetError(w, r, err, base, "import", "termbase-import-sheet-failed")
		return
	}
	httputil.Data(w, res)
}
