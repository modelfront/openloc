package portal

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/pipeline"
	"openloc/internal/projectarchive"
)

// Handler serves the portal's routes for the app and /api/v1.
type Handler struct {
	svc *Service
	ing Ingester
	exp Exporter
	txt TextTranslator
	pub Publisher
	src SourceReader
	// limiter limits file requests per user.
	limiter *httputil.KeyedLimiter[int64]
	// archives limits Download all apart from requests: each one exports
	// every finished language of up to MaxArchiveRequests requests in memory.
	archives *httputil.KeyedLimiter[int64]
}

// Per-user rates. Files, counted one by one whether sent alone, together or
// added to a request: a burst of 200, then one every 3 seconds. Texts: a
// burst of 20, then one every 3 seconds.
const (
	createBurst = 200
	createRPS   = 1.0 / 3
	textBurst   = 20
	textRPS     = 1.0 / 3
	// Download all per user: a burst of 5, then one every 10 seconds.
	archiveBurst = 5
	archiveRPS   = 1.0 / 10
	// multipartOverhead is room for a send's form fields and part headers
	// beside its files' maxSendBytes.
	multipartOverhead = 1 << 20
	// multipartMemory is what parsing a send holds in memory; larger parts
	// wait in temporary files until they are read one by one.
	multipartMemory = 8 << 20
	// maxTrackedUsers bounds the limiters' maps.
	maxTrackedUsers = 50_000
)

// NewHandler builds the handler.
func NewHandler(svc *Service, ing Ingester, exp Exporter, txt TextTranslator, pub Publisher, src SourceReader) *Handler {
	return &Handler{svc: svc, ing: ing, exp: exp, txt: txt, pub: pub, src: src,
		limiter:  httputil.NewKeyedLimiter[int64](createRPS, createBurst, maxTrackedUsers, "portal"),
		archives: httputil.NewKeyedLimiter[int64](archiveRPS, archiveBurst, maxTrackedUsers, "portal-archive")}
}

// RegisterApp mounts the app routes on r (already behind auth, at the root).
// Owner, admin, project managers and customers use the portal; owner and
// admin configure it.
func (h *Handler) RegisterApp(r chi.Router) {
	r.Route("/api/portal", func(r chi.Router) {
		r.Group(h.memberRoutes)
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireRole("owner", "admin"))
			r.Get("/settings", h.HandleGetSettings)
			r.Put("/settings", h.HandleSaveSettings)
		})
	})
}

// RegisterV1 mounts the API routes on r (already at /api/v1), with the same
// gate as the app. The settings never leave the app.
func (h *Handler) RegisterV1(r chi.Router) {
	r.Route("/portal", h.memberRoutes)
}

// memberRoutes are the routes every portal user (auth.RequirePortalUser)
// uses for their own requests.
func (h *Handler) memberRoutes(r chi.Router) {
	r.Use(auth.RequirePortalUser())
	r.Get("/config", h.HandleConfig)
	r.Get("/setups", h.HandleListSetups)
	r.Post("/translate", h.HandleTranslate)
	r.Post("/requests", h.HandleCreate)
	r.Get("/requests", h.HandleList)
	r.Get("/requests/archive", h.HandleArchive)
	r.Get("/draft", h.HandleDraft)
	r.Get("/requests/{requestID}", h.HandleGet)
	r.Get("/requests/{requestID}/download", h.HandleDownload)
	// A request is a project: archived, it takes no change. An inline group,
	// so the gate reads {requestID} under both mounts.
	r.Group(func(r chi.Router) {
		r.Use(projectarchive.RefuseWrites(h.svc.q, h.ownRequest))
		r.Post("/requests/{requestID}/files", h.HandleAddFiles)
		r.Post("/requests/{requestID}/send", h.HandleSend)
		r.Patch("/requests/{requestID}", h.HandleRename)
		r.Delete("/requests/{requestID}", h.HandleDelete)
	})
}

// ownRequest names {requestID} as the archive gate's target only when it is
// the caller's own request, so another user's request answers the handler's
// 404, archived or not. A failed lookup still names it: the gate then fails
// closed.
func (h *Handler) ownRequest(r *http.Request) (projectarchive.Target, bool) {
	id, err := httputil.ParseID(r, "requestID")
	if err != nil {
		return projectarchive.Target{}, false
	}
	tenantID, userID := ids(r)
	_, err = h.svc.q.GetMyPortalProject(r.Context(), db.GetMyPortalProjectParams{ID: id, TenantID: tenantID, UserID: &userID})
	if errors.Is(err, pgx.ErrNoRows) {
		return projectarchive.Target{}, false
	}
	return projectarchive.Target{ProjectIDs: []int64{id}}, true
}

func ids(r *http.Request) (tenantID, userID int64) {
	return auth.TenantIDFromContext(r.Context()), auth.UserIDFromContext(r.Context())
}

// HandleConfig — GET /api/portal/config.
func (h *Handler) HandleConfig(w http.ResponseWriter, r *http.Request) {
	tenantID, userID := ids(r)
	cfg, err := h.svc.GetConfig(r.Context(), tenantID, userID)
	if httputil.ServiceError(w, err, "load", "portal") {
		return
	}
	httputil.Data(w, cfg)
}

// HandleListSetups — GET /api/portal/setups.
func (h *Handler) HandleListSetups(w http.ResponseWriter, r *http.Request) {
	tenantID, userID := ids(r)
	setups, err := h.svc.ListSetups(r.Context(), tenantID, userID)
	if httputil.ServiceError(w, err, "list", "portal setups") {
		return
	}
	httputil.Data(w, setups)
}

// HandleTranslate — POST /api/portal/translate {text, source, targets,
// setup_id}. The translations come back in the response; no project is made.
func (h *Handler) HandleTranslate(w http.ResponseWriter, r *http.Request) {
	tenantID, userID := ids(r)
	if ok, wait := h.svc.TakeText(userID); !ok {
		httputil.TooManyRequests(w, wait, "Too many translation requests. Try again shortly.")
		return
	}
	var in TextInput
	if err := httputil.Decode(r, &in); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	res, err := h.svc.TranslateText(r.Context(), h.txt, tenantID, userID, in)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) && !isRefusal(err) {
			logging.Error(r.Context(), err, "portal text translation failed", "portal-translate-failed")
		}
		httputil.ServiceError(w, err, "translate", "text")
		return
	}
	httputil.Data(w, res)
}

// HandleCreate — POST /api/portal/requests, multipart: file (repeated, one
// part per file sent together), source, targets, setup_id.
func (h *Handler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	tenantID, userID := ids(r)
	if ok, wait := h.limiter.Take(userID); !ok {
		httputil.TooManyRequests(w, wait, "Too many translation requests. Try again shortly.")
		return
	}
	in, cleanup, ok := decodeCreate(w, r)
	if !ok {
		return
	}
	// The files are read from the upload's temporary files while the request
	// is made, so they go only once Create returns.
	defer cleanup()
	if !h.takeFiles(w, userID, len(in.Files)) {
		return
	}
	req, err := h.svc.Create(r.Context(), h.ing, tenantID, userID, in)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) && !isRefusal(err) {
			logging.Error(r.Context(), err, "portal request failed", "portal-request-failed")
		}
		httputil.ServiceError(w, err, "create", "request")
		return
	}
	httputil.Created(w, req)
}

// takeFiles takes a token for each file past the first: the first was taken
// before the form was read.
func (h *Handler) takeFiles(w http.ResponseWriter, userID int64, files int) bool {
	if n := files - 1; n > 0 {
		if ok, wait := h.limiter.TakeN(userID, n); !ok {
			httputil.TooManyRequests(w, wait, "Too many files at once. Try again shortly.")
			return false
		}
	}
	return true
}

// decodeCreate reads a send's form. Parts past multipartMemory wait in
// temporary files, which cleanup removes: the server cleans up only the
// request it handed out, and the middleware passes on a copy.
func decodeCreate(w http.ResponseWriter, r *http.Request) (CreateInput, func(), bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxSendBytes+multipartOverhead)
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if ct != "multipart/form-data" {
		httputil.BadRequest(w, "send the file as multipart/form-data; translate text with POST /portal/translate")
		return CreateInput{}, nil, false
	}
	if err := r.ParseMultipartForm(multipartMemory); err != nil {
		httputil.BadRequest(w, "files too large or invalid multipart form")
		return CreateInput{}, nil, false
	}
	cleanup := func() {
		if err := r.MultipartForm.RemoveAll(); err != nil {
			logging.Error(r.Context(), err, "removing temporary upload files failed", "portal-upload-cleanup-failed")
		}
	}
	in := CreateInput{Source: r.FormValue("source"), Draft: r.FormValue("draft") == "true"}
	for _, t := range r.MultipartForm.Value["targets"] {
		for _, part := range strings.Split(t, ",") {
			if p := strings.TrimSpace(part); p != "" {
				in.Targets = append(in.Targets, p)
			}
		}
	}
	if v := r.FormValue("setup_id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			cleanup()
			httputil.BadRequest(w, "invalid setup_id")
			return CreateInput{}, nil, false
		}
		in.SetupID = id
	}
	headers := r.MultipartForm.File["file"]
	if len(headers) > MaxFiles {
		cleanup()
		httputil.BadRequest(w, fmt.Sprintf("a request holds at most %d files", MaxFiles))
		return CreateInput{}, nil, false
	}
	for _, header := range headers {
		in.Files = append(in.Files, InFile{Name: header.Filename, Size: header.Size, Read: func() ([]byte, error) { return readPart(header) }})
	}
	return in, cleanup, true
}

func readPart(header *multipart.FileHeader) ([]byte, error) {
	f, err := header.Open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// HandleList — GET /api/portal/requests?cursor=&limit=.
func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	page := httputil.ParseCursor(r, 100)
	tenantID, userID := ids(r)
	items, next, err := h.svc.List(r.Context(), tenantID, userID, page.Cursor, page.Limit)
	if httputil.ServiceError(w, err, "list", "requests") {
		return
	}
	httputil.Paginated(w, items, next, next != 0, -1)
}

func requestID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := httputil.ParseID(r, "requestID")
	if err != nil {
		httputil.BadRequest(w, "invalid request ID")
		return 0, false
	}
	return id, true
}

// HandleRename — PATCH /api/portal/requests/{requestID} {name}: renames one
// of the user's own requests.
func (h *Handler) HandleRename(w http.ResponseWriter, r *http.Request) {
	id, ok := requestID(w, r)
	if !ok {
		return
	}
	var body struct {
		Name *string `json:"name"`
	}
	if err := httputil.Decode(r, &body); err != nil || body.Name == nil {
		httputil.BadRequest(w, "send the new name")
		return
	}
	tenantID, userID := ids(r)
	req, err := h.svc.Rename(r.Context(), tenantID, userID, id, *body.Name)
	if httputil.ServiceError(w, err, "rename", "request") {
		return
	}
	httputil.Data(w, req)
}

// HandleGet — GET /api/portal/requests/{requestID}.
func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	id, ok := requestID(w, r)
	if !ok {
		return
	}
	tenantID, userID := ids(r)
	req, err := h.svc.Get(r.Context(), tenantID, userID, id)
	if httputil.ServiceError(w, err, "load", "request") {
		return
	}
	httputil.Data(w, req)
}

// HandleDelete — DELETE /api/portal/requests/{requestID}. Owner only.
func (h *Handler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := requestID(w, r)
	if !ok {
		return
	}
	tenantID, userID := ids(r)
	if httputil.ServiceError(w, h.svc.Delete(r.Context(), tenantID, userID, id), "delete", "request") {
		return
	}
	httputil.NoContent(w)
}

func (h *Handler) result(w http.ResponseWriter, r *http.Request) ([]byte, string, string, bool) {
	id, ok := requestID(w, r)
	if !ok {
		return nil, "", "", false
	}
	tenantID, userID := ids(r)
	var fileID int64
	if v := r.URL.Query().Get("file"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			httputil.BadRequest(w, "invalid file ID")
			return nil, "", "", false
		}
		fileID = n
	}
	data, name, lang, err := h.svc.Result(r.Context(), h.exp, tenantID, userID, id, fileID, r.URL.Query().Get("lang"))
	if err != nil {
		if msg, ok := pipeline.UserExportMessage(err); ok {
			httputil.BadRequest(w, msg)
			return nil, "", "", false
		}
		if !errors.Is(err, pgx.ErrNoRows) && !isRefusal(err) {
			logging.Error(r.Context(), err, "portal result export failed", "portal-export-failed", logging.ProjectID(id))
		}
		httputil.ServiceError(w, err, "export", "request")
		return nil, "", "", false
	}
	return data, name, lang, true
}

// HandleDownload — GET /api/portal/requests/{requestID}/download?file=&lang=.
// file may be left out on a request with one file, lang on one with one target
// language.
func (h *Handler) HandleDownload(w http.ResponseWriter, r *http.Request) {
	data, name, lang, ok := h.result(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	httputil.SetAttachmentFilename(w, downloadName(name, lang))
	w.Write(data) //nolint:errcheck // the client went away
}

// HandleArchive — GET /api/portal/requests/archive?ids=1,2. Download all:
// every finished language of the listed requests, as one zip.
func (h *Handler) HandleArchive(w http.ResponseWriter, r *http.Request) {
	reqIDs, ok := archiveIDs(r.URL.Query().Get("ids"))
	if !ok {
		httputil.BadRequest(w, fmt.Sprintf("ids must list 1 to %d request IDs, separated by commas", MaxArchiveRequests))
		return
	}
	tenantID, userID := ids(r)
	if ok, wait := h.archives.Take(userID); !ok {
		httputil.TooManyRequests(w, wait, "Too many downloads at once. Try again shortly.")
		return
	}
	data, name, err := h.svc.Archive(r.Context(), h.exp, tenantID, userID, reqIDs)
	if err != nil {
		if msg, ok := pipeline.UserExportMessage(err); ok {
			httputil.BadRequest(w, msg)
			return
		}
		if !errors.Is(err, pgx.ErrNoRows) && !isRefusal(err) {
			logging.Error(r.Context(), err, "portal archive failed", "portal-archive-failed")
		}
		httputil.ServiceError(w, err, "export", "request")
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	httputil.SetAttachmentFilename(w, name)
	w.Write(data) //nolint:errcheck // the client went away
}

// archiveIDs parses "1,2,3": positive IDs, each once, at most
// MaxArchiveRequests of them.
func archiveIDs(raw string) ([]int64, bool) {
	var out []int64
	for _, part := range strings.Split(raw, ",") {
		id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil || id <= 0 {
			return nil, false
		}
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out, len(out) <= MaxArchiveRequests
}

// HandleGetSettings — GET /api/portal/settings (owner/admin).
func (h *Handler) HandleGetSettings(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.GetSettings(r.Context(), auth.TenantIDFromContext(r.Context()))
	if httputil.ServiceError(w, err, "load", "portal settings") {
		return
	}
	httputil.Data(w, st)
}

// HandleSaveSettings — PUT /api/portal/settings (owner/admin).
func (h *Handler) HandleSaveSettings(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if err := httputil.Decode(r, &in); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	tenantID, _ := ids(r)
	st, err := h.svc.SaveSettings(r.Context(), tenantID, in)
	if httputil.ServiceError(w, err, "save", "portal settings") {
		return
	}
	httputil.Data(w, st)
}
