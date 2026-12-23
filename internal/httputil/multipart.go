package httputil

import (
	"net/http"

	"openloc/internal/logging"
)

// RemoveForm deletes the temporary files r.ParseMultipartForm wrote. A handler
// behind middleware defers it after the parse: net/http cleans up only the
// request it made itself, and r is a copy once a middleware set its context.
func RemoveForm(r *http.Request) {
	if r.MultipartForm == nil {
		return
	}
	if err := r.MultipartForm.RemoveAll(); err != nil {
		logging.Warn(r.Context(), err, "removing temporary upload files failed", "upload-form-cleanup-failed")
	}
}
