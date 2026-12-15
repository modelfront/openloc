package file

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/filterprofile"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/parser"
	"openloc/internal/pipeline"
)

// The character limit of a generic XML file (parser.XMLLimit: the attribute
// or tag that holds it): the upload's inspect step and later changes. These
// routes sit with the upload, in the project route group managers may use.

// xmlLimitLockedMessage refuses a change once the file's segments sit under
// jobs.
const xmlLimitLockedMessage = "The character limit can change only while the project is a draft. Upload the file again to read it differently."

const xmlUnreadableMessage = "could not read the xml file — check that the file is well-formed"

// xmlLimitInspection is what the upload learns about a generic XML file
// before it is stored.
type xmlLimitInspection struct {
	parser.XMLLimitScan
	// Configured is the limit the file's filter profile names, when the file
	// has it: the upload does not ask.
	Configured *parser.XMLLimit `json:"configured,omitempty"`
}

// xmlInspection is the inspect response for an .xml file.
type xmlInspection struct {
	XMLLimit xmlLimitInspection `json:"xml_limit"`
}

// inspectXML answers the inspect route for a generic XML file: the
// attributes and tags that could hold its character limit.
func (h *Handler) inspectXML(w http.ResponseWriter, r *http.Request, up upload) {
	filter, ok := h.inspectFilter(w, r, up, "xml")
	if !ok {
		return
	}
	var configured parser.XMLLimit
	if filter != nil && filter.Options.XML != nil {
		configured = filter.Options.XML.Limit.Normalized()
	}
	scan, err := parser.ScanXMLLimit(up.content, configured)
	if err != nil {
		logging.Warn(r.Context(), err, "xml inspect failed", "upload-xml-inspect-failed")
		httputil.BadRequest(w, xmlUnreadableMessage)
		return
	}
	out := xmlLimitInspection{XMLLimitScan: scan}
	if scan.Has(configured) {
		out.Configured = &configured
	}
	httputil.Data(w, xmlInspection{XMLLimit: out})
}

// xmlLimitView is a stored file's limit and what the file offers instead.
type xmlLimitView struct {
	// Limit is what the file is read with: the uploader's answer, else its
	// filter profile's. An empty kind is no limit.
	Limit      parser.XMLLimit            `json:"limit"`
	Candidates []parser.XMLLimitCandidate `json:"candidates"`
}

// HandleGetXMLLimit — GET /api/projects/{projectID}/files/{fileID}/xml-limit.
// Where the stored file's character limit is read from, and the attributes
// and tags of the file to choose from.
func (h *Handler) HandleGetXMLLimit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_, f, ok := h.xmlFile(w, r)
	if !ok {
		return
	}
	opts, err := parser.FileOptions(pipeline.StoredFile(f))
	if err != nil {
		logging.Error(ctx, err, "read stored xml options failed", "file-xml-limit-read-failed", logging.FileID(f.ID))
		httputil.ServerError(w, "read", "file")
		return
	}
	var limit parser.XMLLimit
	if opts.XML != nil {
		limit = opts.XML.Limit.Normalized()
	}
	content, err := h.storedContent(ctx, f)
	if err != nil {
		logging.Error(ctx, err, "read stored xml failed", "file-xml-limit-read-failed", logging.FileID(f.ID))
		httputil.ServerError(w, "read", "file")
		return
	}
	scan, err := parser.ScanXMLLimit(content)
	if err != nil {
		logging.Error(ctx, err, "stored xml inspect failed", "file-xml-inspect-failed", logging.FileID(f.ID))
		httputil.ServerError(w, "read", "file")
		return
	}
	httputil.Data(w, xmlLimitView{Limit: limit, Candidates: scan.Candidates})
}

// HandleSetXMLLimit — PUT /api/projects/{projectID}/files/{fileID}/xml-limit
// {kind, name}; an empty kind and name is no limit. Only while the project is
// a draft: the answer replaces the stored one and the file is segmented
// again. Once published the segments sit under jobs, so a different answer
// means uploading the file again.
func (h *Handler) HandleSetXMLLimit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenantID := auth.TenantIDFromContext(ctx)
	project, f, ok := h.xmlFile(w, r)
	if !ok {
		return
	}
	if project.Status != db.ProjectStatusDraft {
		httputil.Error(w, http.StatusConflict, xmlLimitLockedMessage)
		return
	}
	var answer parser.XMLLimit
	if err := httputil.Decode(r, &answer); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	_, stored, err := checkXMLLimit(string(f.Format), &answer)
	if err != nil {
		httputil.ServiceError(w, err, "save", "character limit")
		return
	}
	content, err := h.storedContent(ctx, f)
	if err != nil {
		logging.Error(ctx, err, "read stored xml failed", "file-xml-limit-read-failed", logging.FileID(f.ID))
		httputil.ServerError(w, "read", "file")
		return
	}
	source := pipeline.StoredFile(f)
	source.XMLLimit = stored
	opts, err := parser.FileOptions(source)
	if err != nil {
		logging.Error(ctx, err, "read stored xml options failed", "file-xml-limit-read-failed", logging.FileID(f.ID))
		httputil.ServerError(w, "read", "file")
		return
	}
	updated, err := h.resegmentDraftFile(ctx, f, content, opts, tenantID, draftChange{
		locked:     xmlLimitLockedMessage,
		unreadable: xmlUnreadableMessage,
		action:     "file-xml-limit-parse-failed",
		store: func(ctx context.Context, txq *db.Queries) (db.File, error) {
			return txq.UpdateFileXMLLimit(ctx, db.UpdateFileXMLLimitParams{ID: f.ID, XmlLimit: stored, TenantID: tenantID})
		},
	})
	if err != nil {
		httputil.ServiceError(w, err, "save", "character limit")
		return
	}
	httputil.Data(w, updated)
}

// xmlFile resolves the route's project and its generic XML file,
// tenant-scoped, and writes the error response when there is none.
func (h *Handler) xmlFile(w http.ResponseWriter, r *http.Request) (db.Project, db.File, bool) {
	return h.routeFile(w, r, db.FileFormatXml, "a character limit applies to generic .xml files only")
}

// ParseXMLLimit decodes an upload's `xml_limit` field: where a generic XML
// file stores its character limit, as JSON text. Empty text is no answer.
func ParseXMLLimit(raw string) (*parser.XMLLimit, error) {
	if raw == "" {
		return nil, nil
	}
	var l parser.XMLLimit
	if err := json.Unmarshal([]byte(raw), &l); err != nil {
		return nil, err
	}
	return &l, nil
}

// checkXMLLimit validates the uploader's answer for a file of format and
// returns it normalized and as the file row stores it; nil without an
// answer. An answer the uploader can fix is a httputil.ClientError.
func checkXMLLimit(format string, answer *parser.XMLLimit) (*parser.XMLLimit, []byte, error) {
	if answer == nil {
		return nil, nil, nil
	}
	if format != "xml" {
		return nil, nil, httputil.NewClientError("a character limit applies to generic .xml files only")
	}
	limit := answer.Normalized()
	if err := filterprofile.ValidateXMLLimit(limit); err != nil {
		return nil, nil, err
	}
	raw, err := json.Marshal(limit)
	if err != nil {
		return nil, nil, fmt.Errorf("encode xml limit: %w", err)
	}
	return &limit, raw, nil
}
