package comments

import (
	"errors"
	"net/http"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/langcode"
)

type Handler struct {
	queries db.Querier
	svc     *Service
}

func NewHandler(q db.Querier, svc *Service) *Handler {
	return &Handler{queries: q, svc: svc}
}

// HandleMentionable lists who a comment on the translation may mention;
// ?internal=true lists who a comment in an internal thread of the caller's
// vendor may.
func (h *Handler) HandleMentionable(w http.ResponseWriter, r *http.Request) {
	tid, err := httputil.ParseID(r, "translationID")
	if err != nil {
		httputil.BadRequest(w, "invalid translation ID")
		return
	}
	out, err := h.svc.Mentionable(r.Context(), auth.TenantIDFromContext(r.Context()), tid, r.URL.Query().Get("internal") == "true")
	if errors.Is(err, ErrNotFound) {
		httputil.NotFound(w, "translation")
		return
	}
	if err != nil {
		httputil.ServerError(w, "list", "mentionable people")
		return
	}
	httputil.Data(w, out)
}

func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	tid, err := httputil.ParseID(r, "translationID")
	if err != nil {
		httputil.BadRequest(w, "invalid translation ID")
		return
	}
	comments, err := h.svc.List(r.Context(), auth.TenantIDFromContext(r.Context()), tid)
	if errors.Is(err, ErrNotFound) {
		httputil.NotFound(w, "translation")
		return
	}
	if err != nil {
		httputil.ServerError(w, "list", "comments")
		return
	}
	httputil.Data(w, comments)
}

func (h *Handler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	tid, err := httputil.ParseID(r, "translationID")
	if err != nil {
		httputil.BadRequest(w, "invalid translation ID")
		return
	}
	var req struct {
		Content  string  `json:"content"`
		ParentID *int64  `json:"parent_id"`
		Anchor   *Anchor `json:"anchor"`
		// Share: a vendor's member starts the thread shared with the client
		// instead of internal to the vendor.
		Share bool `json:"share"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	ctx := r.Context()
	comment, err := h.svc.Create(ctx, auth.TenantIDFromContext(ctx), auth.UserIDFromContext(ctx), tid,
		NewComment{Content: req.Content, ReplyTo: req.ParentID, Anchor: req.Anchor, Share: req.Share})
	switch {
	case errors.Is(err, ErrInvalidAnchor):
		httputil.FieldError(w, http.StatusBadRequest, "anchor", err.Error())
	case InvalidInput(err):
		httputil.FieldError(w, http.StatusBadRequest, "content", err.Error())
	case errors.Is(err, ErrClientCommentsOff):
		httputil.ErrorCode(w, http.StatusForbidden, ClientCommentsOffCode, err.Error())
	case errors.Is(err, ErrNotFound) && req.ParentID != nil:
		httputil.NotFound(w, "comment")
	case errors.Is(err, ErrNotFound):
		httputil.NotFound(w, "translation")
	case err != nil:
		httputil.ServerError(w, "create", "comment")
	default:
		httputil.Created(w, comment)
	}
}

// commentRef reads the translation and comment ids of a comment route.
func commentRef(w http.ResponseWriter, r *http.Request) (translationID, commentID int64, ok bool) {
	tid, err := httputil.ParseID(r, "translationID")
	if err != nil {
		httputil.BadRequest(w, "invalid translation ID")
		return 0, 0, false
	}
	cid, err := httputil.ParseID(r, "commentID")
	if err != nil {
		httputil.BadRequest(w, "invalid comment ID")
		return 0, 0, false
	}
	return tid, cid, true
}

func (h *Handler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	tid, cid, ok := commentRef(w, r)
	if !ok {
		return
	}
	err := h.svc.Delete(r.Context(), auth.TenantIDFromContext(r.Context()), auth.UserIDFromContext(r.Context()), tid, cid)
	if errors.Is(err, ErrNotFound) {
		httputil.NotFound(w, "comment")
		return
	}
	if err != nil {
		httputil.ServerError(w, "delete", "comment")
		return
	}
	httputil.JSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// HandleResolve and HandleReopen set the resolved state of the thread the
// comment starts.
func (h *Handler) HandleResolve(w http.ResponseWriter, r *http.Request) { h.setResolved(w, r, true) }
func (h *Handler) HandleReopen(w http.ResponseWriter, r *http.Request)  { h.setResolved(w, r, false) }

func (h *Handler) setResolved(w http.ResponseWriter, r *http.Request, resolved bool) {
	tid, cid, ok := commentRef(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	err := h.svc.SetResolved(ctx, auth.TenantIDFromContext(ctx), auth.UserIDFromContext(ctx), tid, cid, resolved)
	if errors.Is(err, ErrNotFound) {
		httputil.NotFound(w, "comment thread")
		return
	}
	if err != nil {
		httputil.ServerError(w, "resolve", "comment thread")
		return
	}
	httputil.NoContent(w)
}

// HandleShare shares a vendor's internal thread with the client. For the
// people of the vendor that started the thread who may write comments the
// client reads (its admins and project managers, and its linguists when the
// client allows them): another member of the vendor gets 403, anyone else 404.
func (h *Handler) HandleShare(w http.ResponseWriter, r *http.Request) {
	tid, cid, ok := commentRef(w, r)
	if !ok {
		return
	}
	err := h.svc.Share(r.Context(), auth.TenantIDFromContext(r.Context()), tid, cid)
	if errors.Is(err, ErrNotFound) {
		httputil.NotFound(w, "comment thread")
		return
	}
	if errors.Is(err, ErrClientCommentsOff) {
		httputil.ErrorCode(w, http.StatusForbidden, ClientCommentsOffCode, err.Error())
		return
	}
	if err != nil {
		httputil.ServerError(w, "share", "comment thread")
		return
	}
	httputil.NoContent(w)
}

func (h *Handler) HandleCountByFile(w http.ResponseWriter, r *http.Request) {
	fileID, err := httputil.ParseID(r, "fileID")
	if err != nil {
		httputil.BadRequest(w, "invalid file ID")
		return
	}
	// Verify file belongs to current tenant
	tenantID := auth.TenantIDFromContext(r.Context())
	if _, err := h.queries.GetFileTenant(r.Context(), db.GetFileTenantParams{
		ID: fileID, TenantID: tenantID,
	}); err != nil {
		httputil.NotFound(w, "file")
		return
	}
	lang := langcode.Normalize(r.URL.Query().Get("lang"))
	if lang == "" {
		httputil.BadRequest(w, "lang query parameter required")
		return
	}
	if !auth.LinguistFileLanguageAccess(w, r, h.queries, fileID, lang) {
		return
	}
	counts, err := h.queries.CountCommentsByFile(r.Context(), db.CountCommentsByFileParams{
		FileID:         fileID,
		TargetLanguage: lang,
		ViewerVendorID: auth.ActingVendorID(r.Context()),
	})
	if err != nil {
		httputil.ServerError(w, "count", "comments")
		return
	}
	httputil.Data(w, counts)
}
