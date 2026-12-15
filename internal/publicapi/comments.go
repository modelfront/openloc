package publicapi

import (
	"errors"
	"net/http"

	"openloc/internal/auth"
	"openloc/internal/comments"
	"openloc/internal/httputil"
)

func (h Handlers) listComments(w http.ResponseWriter, r *http.Request) {
	ref := segmentFromContext(r)
	rows, err := h.Comments.List(r.Context(), auth.TenantIDFromContext(r.Context()), ref.translation.ID)
	if errors.Is(err, comments.ErrNotFound) {
		httputil.NotFound(w, "segment")
		return
	}
	if err != nil {
		httputil.ServerError(w, "list", "comments")
		return
	}
	writeAll(w, rows, commentDTO)
}

func (h Handlers) addComment(w http.ResponseWriter, r *http.Request) {
	ref := segmentFromContext(r)
	var req struct {
		Content  string           `json:"content"`
		ParentID *int64           `json:"parent_id"`
		Anchor   *comments.Anchor `json:"anchor"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	ctx := r.Context()
	c, err := h.Comments.Create(ctx, auth.TenantIDFromContext(ctx), auth.UserIDFromContext(ctx), ref.translation.ID,
		comments.NewComment{Content: req.Content, ReplyTo: req.ParentID, Anchor: req.Anchor})
	switch {
	case errors.Is(err, comments.ErrInvalidAnchor):
		httputil.FieldError(w, http.StatusBadRequest, "anchor", err.Error())
	case errors.Is(err, comments.ErrInvalidContent), errors.Is(err, comments.ErrInvalidMention):
		httputil.FieldError(w, http.StatusBadRequest, "content", err.Error())
	case errors.Is(err, comments.ErrNotFound) && req.ParentID != nil:
		httputil.FieldError(w, http.StatusNotFound, "parent_id", "no comment thread with this id on this segment")
	case errors.Is(err, comments.ErrNotFound):
		httputil.NotFound(w, "segment")
	case err != nil:
		httputil.ServerError(w, "create", "comment")
	default:
		httputil.Created(w, Comment{
			ID: c.ID, ParentID: c.ParentID, Content: c.Content, AuthorID: c.UserID, CreatedAt: timestamp(c.CreatedAt),
			Mentions: c.Mentions, Anchor: anchorOf(c.AnchorSide, c.AnchorStart, c.AnchorEnd, c.AnchorQuote),
		})
	}
}

// deleteComment removes the caller's own comment, or one an AI step wrote.
func (h Handlers) deleteComment(w http.ResponseWriter, r *http.Request) {
	ref := segmentFromContext(r)
	commentID, err := httputil.ParseID(r, "commentID")
	if err != nil {
		httputil.BadRequest(w, "invalid comment ID")
		return
	}
	ctx := r.Context()
	err = h.Comments.Delete(ctx, auth.TenantIDFromContext(ctx), auth.UserIDFromContext(ctx), ref.translation.ID, commentID)
	if errors.Is(err, comments.ErrNotFound) {
		httputil.NotFound(w, "comment")
		return
	}
	if err != nil {
		httputil.ServerError(w, "delete", "comment")
		return
	}
	httputil.NoContent(w)
}

// resolveComment and reopenComment set the resolved state of the thread the
// comment starts. Anyone who may open the segment may do either.
func (h Handlers) resolveComment(w http.ResponseWriter, r *http.Request) {
	h.setCommentResolved(w, r, true)
}
func (h Handlers) reopenComment(w http.ResponseWriter, r *http.Request) {
	h.setCommentResolved(w, r, false)
}

func (h Handlers) setCommentResolved(w http.ResponseWriter, r *http.Request, resolved bool) {
	ref := segmentFromContext(r)
	commentID, err := httputil.ParseID(r, "commentID")
	if err != nil {
		httputil.BadRequest(w, "invalid comment ID")
		return
	}
	ctx := r.Context()
	err = h.Comments.SetResolved(ctx, auth.TenantIDFromContext(ctx), auth.UserIDFromContext(ctx), ref.translation.ID, commentID, resolved)
	if errors.Is(err, comments.ErrNotFound) {
		httputil.NotFound(w, "comment thread")
		return
	}
	if err != nil {
		httputil.ServerError(w, "resolve", "comment thread")
		return
	}
	httputil.NoContent(w)
}
