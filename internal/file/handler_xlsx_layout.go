package file

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/filterprofile"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/parser"
	"openloc/internal/pipeline"
)

// The column layout of an Excel workbook without language codes in row 1
// (parser.XLSXLayout): the upload's inspect step, which a generic XML file
// shares, and later changes. These routes sit with the upload, in the project
// route group managers may use.

// layoutLockedMessage refuses a layout change once the file's segments sit
// under jobs.
const layoutLockedMessage = "The Excel columns can change only while the project is a draft. Upload the file again to read it differently."

// layoutMessage is what the uploader sees for a layout error.
func layoutMessage(err error) string {
	var le *parser.XLSXLayoutError
	if errors.As(err, &le) {
		return le.Msg
	}
	return "invalid Excel column layout"
}

// HandleInspect — POST /api/projects/{projectID}/files/inspect (multipart
// `file`, optional `filter_profile_id`). Reads a file without storing it, for
// the question the upload asks about it: the columns of an .xlsx (whether it
// is bilingual, the columns of each visible sheet that hold text, a suggested
// layout), where a generic .xml stores its character limit (`xml_limit`), or
// for an .htm, .html or Flare file its format and whether it has tracked
// changes (markupInspection).
func (h *Handler) HandleInspect(w http.ResponseWriter, r *http.Request) {
	up, ok := h.readUpload(w, r)
	if !ok {
		return
	}
	format, endingProfile, err := filterprofile.DetectFormat(r.Context(), h.queries, up.project.TenantID, up.filename, up.content)
	if httputil.ServiceError(w, err, "inspect", "file") {
		return
	}
	up.endingProfile = endingProfile
	switch format {
	case "xlsx":
		h.inspectXLSX(w, r, up)
	case "xml":
		h.inspectXML(w, r, up)
	case "android_xml":
		// An .xml is known to be Android string resources only once it is
		// read: it has nothing to ask.
		httputil.Data(w, xmlInspection{XMLLimit: xmlLimitInspection{XMLLimitScan: parser.XMLLimitScan{Candidates: []parser.XMLLimitCandidate{}}}})
	case "html", "flare":
		httputil.Data(w, inspectMarkup(format, up.content))
	default:
		httputil.BadRequest(w, "only .xlsx, .xml, .htm, .html and MadCap Flare files can be inspected")
	}
}

// inspectFilter resolves the filter profile the upload would use for a file
// of format (the form's pick, else the one that names the file's ending,
// else the project's), and writes the error
// response when it cannot.
func (h *Handler) inspectFilter(w http.ResponseWriter, r *http.Request, up upload, format string) (*filterprofile.Snapshot, bool) {
	filterID, err := formID(r, "filter_profile_id")
	if err != nil {
		httputil.BadRequest(w, "invalid filter_profile_id")
		return nil, false
	}
	if filterID == nil {
		filterID = up.endingProfile
	}
	filter, err := filterprofile.Resolve(r.Context(), h.queries, up.project.TenantID, up.project.SettingsProfileID, format, filterID)
	if httputil.ServiceError(w, err, "inspect", "file") {
		return nil, false
	}
	return filter, true
}

func (h *Handler) inspectXLSX(w http.ResponseWriter, r *http.Request, up upload) {
	in, err := parser.InspectXLSX(up.content)
	if err != nil {
		logging.Warn(r.Context(), err, "xlsx inspect failed", "upload-xlsx-inspect-failed")
		httputil.BadRequest(w, "could not read the xlsx file — check that the file is well-formed")
		return
	}
	// The Excel filter profile suggests its rules' layout when they fit the
	// workbook.
	filter, ok := h.inspectFilter(w, r, up, "xlsx")
	if !ok {
		return
	}
	if rules := filter.Options.XLSX; rules != nil && !rules.Empty() {
		if l := rules.Layout(in); l != nil {
			in.Suggested = l
		}
	}
	httputil.Data(w, in)
}

// HandleSetXLSXLayout — PUT /api/projects/{projectID}/files/{fileID}/xlsx-layout.
// Only while the project is a draft: the new layout replaces the stored one
// and the file is segmented again. Once published the segments sit under
// jobs, so a different layout means uploading the file again.
func (h *Handler) HandleSetXLSXLayout(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenantID := auth.TenantIDFromContext(ctx)
	project, f, ok := h.xlsxFile(w, r)
	if !ok {
		return
	}
	if project.Status != db.ProjectStatusDraft {
		httputil.Error(w, http.StatusConflict, layoutLockedMessage)
		return
	}

	var raw json.RawMessage
	if err := httputil.Decode(r, &raw); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	layout, err := parser.ParseXLSXLayout(raw)
	if err != nil {
		httputil.BadRequest(w, layoutMessage(err))
		return
	}
	content, err := h.storedContent(ctx, f)
	if err != nil {
		logging.Error(ctx, err, "read stored xlsx failed", "file-xlsx-layout-read-failed", logging.FileID(f.ID))
		httputil.ServerError(w, "read", "file")
		return
	}
	stored, err := checkXLSXLayout(content, layout)
	if err != nil {
		httputil.ServiceError(w, err, "save", "Excel column layout")
		return
	}

	updated, err := h.relayoutDraftFile(r, f, content, layout, stored, tenantID)
	if err != nil {
		httputil.ServiceError(w, err, "save", "Excel column layout")
		return
	}
	httputil.Data(w, updated)
}

// HandleGetXLSXLayout — GET /api/projects/{projectID}/files/{fileID}/xlsx-layout.
// The stored layout (null for a workbook read cell by cell or by its language
// codes) and the stored workbook's columns to choose from.
func (h *Handler) HandleGetXLSXLayout(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_, f, ok := h.xlsxFile(w, r)
	if !ok {
		return
	}
	content, err := h.storedContent(ctx, f)
	if err != nil {
		logging.Error(ctx, err, "read stored xlsx failed", "file-xlsx-layout-read-failed", logging.FileID(f.ID))
		httputil.ServerError(w, "read", "file")
		return
	}
	in, err := parser.InspectXLSX(content)
	if err != nil {
		logging.Warn(ctx, err, "stored xlsx inspect failed", "file-xlsx-inspect-failed", logging.FileID(f.ID))
		httputil.ServerError(w, "read", "file")
		return
	}
	httputil.Data(w, xlsxLayoutView{Layout: f.XlsxLayout, Inspection: in})
}

type xlsxLayoutView struct {
	Layout     json.RawMessage       `json:"layout"`
	Inspection parser.XLSXInspection `json:"inspection"`
}

// xlsxFile resolves the route's project and its .xlsx file, tenant-scoped,
// and writes the error response when there is none.
func (h *Handler) xlsxFile(w http.ResponseWriter, r *http.Request) (db.Project, db.File, bool) {
	return h.routeFile(w, r, db.FileFormatXlsx, "an Excel column layout applies to .xlsx files only")
}

// routeFile resolves the route's project and its file of the given format,
// tenant-scoped, and writes the error response when there is none; a file of
// another format is refused with wrongFormat.
func (h *Handler) routeFile(w http.ResponseWriter, r *http.Request, format db.FileFormat, wrongFormat string) (db.Project, db.File, bool) {
	ctx := r.Context()
	tenantID := auth.TenantIDFromContext(ctx)
	projectID, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return db.Project{}, db.File{}, false
	}
	fileID, err := httputil.ParseID(r, "fileID")
	if err != nil {
		httputil.BadRequest(w, "invalid file ID")
		return db.Project{}, db.File{}, false
	}
	project, err := h.queries.GetProject(ctx, db.GetProjectParams{ID: projectID, TenantID: tenantID})
	if httputil.DBError(w, err, "project") {
		return db.Project{}, db.File{}, false
	}
	f, err := h.queries.GetFileTenant(ctx, db.GetFileTenantParams{ID: fileID, TenantID: tenantID})
	if httputil.DBError(w, err, "file") {
		return db.Project{}, db.File{}, false
	}
	if f.ProjectID != project.ID {
		httputil.NotFound(w, "file")
		return db.Project{}, db.File{}, false
	}
	if f.Format != format {
		httputil.BadRequest(w, wrongFormat)
		return db.Project{}, db.File{}, false
	}
	return project, f, true
}

// storedContent reads a file's source back from storage.
func (h *Handler) storedContent(ctx context.Context, f db.File) ([]byte, error) {
	if h.storage == nil || f.StoragePath == "" {
		return nil, fmt.Errorf("source file is not in storage")
	}
	rc, err := h.storage.Download(ctx, f.StoragePath)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// relayoutDraftFile stores a draft file's new layout and replaces its
// segments with the parse it gives, in one transaction.
func (h *Handler) relayoutDraftFile(r *http.Request, f db.File, content []byte, layout *parser.XLSXLayout, stored []byte, tenantID int64) (db.File, error) {
	source := pipeline.StoredFile(f)
	source.XLSXLayout = nil
	opts, err := parser.FileOptions(source)
	if err != nil {
		return db.File{}, err
	}
	opts.XLSXLayout = layout
	return h.resegmentDraftFile(r.Context(), f, content, opts, tenantID, draftChange{
		locked:     layoutLockedMessage,
		unreadable: "could not read the xlsx file — check that the file is well-formed",
		action:     "file-xlsx-layout-parse-failed",
		store: func(ctx context.Context, txq *db.Queries) (db.File, error) {
			return txq.UpdateFileXLSXLayout(ctx, db.UpdateFileXLSXLayoutParams{ID: f.ID, XlsxLayout: stored, TenantID: tenantID})
		},
	})
}
