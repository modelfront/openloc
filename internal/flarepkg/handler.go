package flarepkg

import (
	"errors"
	"net/http"
	"time"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/httputil"
	"openloc/internal/limiter"
	"openloc/internal/logging"
	"openloc/internal/pipeline"
	"openloc/internal/projectevents"
	"openloc/internal/tempfile"
)

// The routes live in the project routes' RequireManager group: uploading,
// importing and downloading a package is for owners, admins and project
// managers.

var errUploadBusy = errors.New("Too many MadCap Flare projects are being uploaded right now. Try again in a moment.")

// uploadSlots holds one slot per package upload being spooled. Each spools up
// to MaxPackageSize to the pod's temporary disk; two at once leave room for
// the download spools. One tenant holds one.
var uploadSlots = limiter.New(2, 1, 5*time.Second, errUploadBusy)

// multipartOverhead is the room the form's boundaries and headers take next
// to the zip.
const multipartOverhead = 1 << 20

// Handler serves a project's Flare packages.
type Handler struct {
	svc *Service
	q   *db.Queries
}

// NewHandler returns a Handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc, q: svc.q} }

// project is the tenant's project named in the path.
func (h *Handler) project(w http.ResponseWriter, r *http.Request) (db.Project, bool) {
	id, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return db.Project{}, false
	}
	p, err := h.q.GetProject(r.Context(), db.GetProjectParams{ID: id, TenantID: auth.TenantIDFromContext(r.Context())})
	if httputil.DBError(w, err, "project") {
		return db.Project{}, false
	}
	return p, true
}

// HandleList returns the project's package: a list of none or one.
func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	project, ok := h.project(w, r)
	if !ok {
		return
	}
	pkg, found, err := h.svc.Current(r.Context(), project)
	if httputil.ServiceError(w, err, "get", "MadCap Flare project") {
		return
	}
	out := []Package{}
	if found {
		out = append(out, pkg)
	}
	httputil.Data(w, out)
}

// HandleUpload takes the zip in the form's "file" field. The body streams to
// disk as it arrives: the zip is never held in memory.
func (h *Handler) HandleUpload(w http.ResponseWriter, r *http.Request) {
	project, ok := h.project(w, r)
	if !ok {
		return
	}
	release, err := uploadSlots.Acquire(r.Context(), project.TenantID, 1)
	if err != nil {
		httputil.Error(w, http.StatusServiceUnavailable, errUploadBusy.Error())
		return
	}
	defer release()

	r.Body = http.MaxBytesReader(w, r.Body, MaxPackageSize+multipartOverhead)
	mr, err := r.MultipartReader()
	if err != nil {
		httputil.BadRequest(w, "send the zip as multipart/form-data in the field \"file\"")
		return
	}
	for {
		part, err := mr.NextPart()
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				tooLargeError(w)
				return
			}
			httputil.BadRequest(w, "send the zip as multipart/form-data in the field \"file\"")
			return
		}
		if part.FormName() != "file" {
			part.Close()
			continue
		}
		spool, size, err := tempfile.Spool(part, "openloc-flare-upload-*.zip", MaxPackageSize)
		part.Close()
		var tooLarge *http.MaxBytesError
		if errors.Is(err, tempfile.ErrSpoolTooLarge) || errors.As(err, &tooLarge) {
			tooLargeError(w)
			return
		}
		if errors.Is(err, tempfile.ErrSourceRead) {
			httputil.BadRequest(w, "the upload stopped before the zip arrived; upload it again")
			return
		}
		if err != nil {
			logging.Error(r.Context(), err, "flare package spool failed", "flare-package-spool-failed", logging.ProjectID(project.ID))
			httputil.ServerError(w, "store", "the upload")
			return
		}
		defer spool.Close()
		pkg, err := h.svc.Upload(r.Context(), project, auth.UserIDFromContext(r.Context()), part.FileName(), spool, size)
		if httputil.ServiceError(w, err, "upload", "MadCap Flare project") {
			return
		}
		httputil.Created(w, pkg)
		return
	}
}

func tooLargeError(w http.ResponseWriter) {
	httputil.Error(w, http.StatusRequestEntityTooLarge, "The zip is larger than 500 MB. Leave the Output folder and other built files out of it.")
}

type importRequest struct {
	// TrackedChanges "accept" reads every tracked change as accepted.
	TrackedChanges string `json:"tracked_changes"`
}

// HandleImport starts adding the package's files to the project.
func (h *Handler) HandleImport(w http.ResponseWriter, r *http.Request) {
	project, ok := h.project(w, r)
	if !ok {
		return
	}
	id, err := httputil.ParseID(r, "packageID")
	if err != nil {
		httputil.BadRequest(w, "invalid package ID")
		return
	}
	var req importRequest
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	accept, valid := file.ParseTrackedChanges(req.TrackedChanges)
	if !valid {
		httputil.BadRequest(w, file.BadTrackedChanges)
		return
	}
	pkg, err := h.svc.Import(r.Context(), project, id, accept)
	if httputil.ServiceError(w, err, "import", "MadCap Flare project") {
		return
	}
	httputil.Data(w, pkg)
}

// HandleRetry adds again the files the last import or retry could not add.
func (h *Handler) HandleRetry(w http.ResponseWriter, r *http.Request) {
	project, ok := h.project(w, r)
	if !ok {
		return
	}
	id, err := httputil.ParseID(r, "packageID")
	if err != nil {
		httputil.BadRequest(w, "invalid package ID")
		return
	}
	pkg, err := h.svc.Retry(r.Context(), project, id)
	if httputil.ServiceError(w, err, "retry", "MadCap Flare project") {
		return
	}
	httputil.Data(w, pkg)
}

// HandleDownload sends the whole project translated into ?lang.
func (h *Handler) HandleDownload(w http.ResponseWriter, r *http.Request) {
	project, ok := h.project(w, r)
	if !ok {
		return
	}
	id, err := httputil.ParseID(r, "packageID")
	if err != nil {
		httputil.BadRequest(w, "invalid package ID")
		return
	}
	d, err := h.svc.PrepareDownload(r.Context(), project, id, r.URL.Query().Get("lang"))
	if httputil.ServiceError(w, err, "download", "MadCap Flare project") {
		return
	}
	pipeline.SendArchive(w, r, project.ID, d.Name, d.Write, func() {
		projectevents.Emit(r.Context(), h.q, d.Event)
	})
}
