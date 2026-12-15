package job

import (
	"errors"
	"net/http"

	"openloc/internal/auth"
	"openloc/internal/file"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/pipeline"
	"openloc/internal/preview"
)

// originalMissing is the reason a file whose upload is not in storage shows
// no preview.
const originalMissing = "The original file is not in storage, so it cannot be shown."

// HandlePreview renders the job's file for the editor's preview pane: the
// document in its own layout with every segment's text marked by its segment
// id. ?side=target (default) shows the current translations, drafts included,
// and the source where there is none; ?side=source shows the source. ?sheet=
// picks a workbook's sheet. Open to any member with access to the job, like
// the export; a format without a visual layout answers kind "unavailable".
func (h *Handler) HandlePreview(w http.ResponseWriter, r *http.Request) {
	job, _, err := h.resolveJob(r)
	if err != nil {
		httputil.NotFound(w, "job")
		return
	}
	side, err := preview.ParseSide(r.URL.Query().Get("side"))
	if err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	tenantID := auth.TenantIDFromContext(r.Context())
	doc, err := h.pipeline.PreviewFile(r.Context(), tenantID, job.FileID, job.TargetLanguage, side, r.URL.Query().Get("sheet"))
	if errors.Is(err, file.ErrBlobNotFound) {
		logging.Warn(r.Context(), err, "job preview without its original", "job-preview-original-missing", logging.JobID(job.ID))
		doc, err = preview.Document{Kind: preview.KindUnavailable, Reason: originalMissing}, nil
	}
	if err != nil {
		if msg, ok := pipeline.UserExportMessage(err); ok {
			httputil.BadRequest(w, msg)
			return
		}
		if httputil.WriteCodedError(w, err) {
			return
		}
		logging.Error(r.Context(), err, "job preview failed", "job-preview-failed", logging.JobID(job.ID))
		httputil.ServerError(w, "render", "preview")
		return
	}
	// The body holds a customer's document: never cached, never sniffed into
	// a page that runs in the app's origin.
	hd := w.Header()
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	hd.Set("Cache-Control", "private, no-store")
	httputil.Data(w, doc)
}
