package extension

import (
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"

	"openloc/internal/auth"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// maxFormMemory is how much of an upload form is held in memory; the rest
// goes to temporary files.
const maxFormMemory = 8 << 20

// readZipForm parses an upload form and reads the zip in its "file" field.
// It writes the error and returns false when it cannot.
func readZipForm(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxZipBytes+1<<20)
	if err := r.ParseMultipartForm(maxFormMemory); err != nil {
		httputil.BadRequest(w, "file too large or invalid form")
		return nil, false
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		httputil.BadRequest(w, "missing file field")
		return nil, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxZipBytes+1))
	if err != nil {
		httputil.BadRequest(w, "could not read the file")
		return nil, false
	}
	return data, true
}

// readDetailsForm reads the optional "name", "description" and "icon" (a
// PNG file) of a parsed form. A "description" sent empty clears it. A logo bigger than any allowed one is refused
// here; CheckIcon checks the rest.
func readDetailsForm(w http.ResponseWriter, r *http.Request) (Details, bool) {
	d := Details{Name: r.FormValue("name"), Description: r.FormValue("description")}
	_, d.descriptionSet = r.MultipartForm.Value["description"]
	f, _, err := r.FormFile("icon")
	if errors.Is(err, http.ErrMissingFile) {
		return d, true
	}
	if err != nil {
		httputil.FieldError(w, http.StatusBadRequest, "icon", "could not read the logo")
		return d, false
	}
	defer f.Close()
	if d.Icon, err = io.ReadAll(io.LimitReader(f, MaxIconBytes+1)); err != nil {
		httputil.FieldError(w, http.StatusBadRequest, "icon", "could not read the logo")
		return d, false
	}
	return d, true
}

// writeInvalid answers an *InvalidPackageError on its form field and
// returns true; any other error is left to the caller.
func writeInvalid(w http.ResponseWriter, err error) bool {
	var invalid *InvalidPackageError
	if !errors.As(err, &invalid) {
		return false
	}
	httputil.FieldError(w, http.StatusBadRequest, invalid.FormField(), invalid.Msg)
	return true
}

// previewResponse is what a zip would install as.
type previewResponse struct {
	ID          string `json:"id"`
	Version     string `json:"version"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Icon is the logo it would show, a PNG (base64 in the JSON); empty when
	// it has none.
	Icon []byte `json:"icon,omitempty"`
	// Installed: the organization has this id, so the zip updates it.
	Installed bool `json:"installed"`
	// Listed: a Store listing signed into the zip names it.
	Listed bool `json:"listed"`
}

// HandleInspect is POST /api/ai/extensions/inspect (owner/admin), a
// multipart form with the zip in "file": it checks the zip as an upload
// would and says what it would install as, for the upload dialog to fill
// its fields. It stores nothing.
func (h *Handler) HandleInspect(w http.ResponseWriter, r *http.Request) {
	data, ok := readZipForm(w, r)
	if !ok {
		return
	}
	p, err := h.svc.Inspect(r.Context(), auth.TenantIDFromContext(r.Context()), data)
	if writeInvalid(w, err) {
		return
	}
	if err != nil {
		logging.Error(r.Context(), err, "integration inspect failed", "extension-inspect-failed")
		httputil.ServerError(w, "read", "integration")
		return
	}
	httputil.Data(w, previewResponse{
		ID: p.ID, Version: p.Version, Name: p.Details.Name, Description: p.Details.Description,
		Icon: p.Details.Icon, Installed: p.Installed, Listed: p.Listed,
	})
}

// HandleUpdateDetails is PATCH /api/ai/extensions/{extID} (owner/admin), a
// multipart form with "name", "description" and an optional PNG logo in
// "icon": the details of an integration uploaded by hand, with no new zip.
// Without a logo the saved one stays. One from the Store, whose listing
// names it, is refused.
func (h *Handler) HandleUpdateDetails(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxIconBytes+1<<20)
	if err := r.ParseMultipartForm(maxFormMemory); err != nil {
		httputil.BadRequest(w, "logo too large or invalid form")
		return
	}
	d, ok := readDetailsForm(w, r)
	if !ok {
		return
	}
	inst, err := h.svc.SetDetails(r.Context(), auth.TenantIDFromContext(r.Context()), chi.URLParam(r, "extID"), d)
	if writeInvalid(w, err) {
		return
	}
	switch {
	case errors.Is(err, ErrNotInstalled):
		httputil.NotFound(w, "integration")
	case errors.Is(err, ErrStoreListed):
		httputil.ErrorCode(w, http.StatusConflict, "store_listed", "This integration is from the Store. Its name, description and logo come from the Store's listing.")
	case err != nil:
		logging.Error(r.Context(), err, "integration details save failed", "extension-details-save-failed")
		httputil.ServerError(w, "save", "integration")
	default:
		logging.Info(r.Context(), "integration details changed", "extension-details-changed",
			logging.Label("extension_id", inst.Row.ExtID))
		httputil.Data(w, ResponseOf(inst))
	}
}
