package auth

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// HandleJoinInvite accepts an invite for the person already signed in and
// enters its org: POST /api/auth/invites/{token}/join, any signed-in identity.
// It answers like HandleSelectOrg. The token follows the same rules as a
// sign-in that carries it: pending, unexpired, and for the signed-in address
// (409 email_mismatch otherwise), so a forwarded link never joins someone
// else. Unknown, revoked, accepted and expired tokens are one 404.
func (h *Handler) HandleJoinInvite(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	token := chi.URLParam(r, "token")
	inv, err := h.queries.GetPendingUnexpiredInviteByToken(ctx, token)
	if errors.Is(err, pgx.ErrNoRows) {
		httputil.NotFound(w, "invitation")
		return
	}
	if err != nil {
		logging.Error(ctx, err, "invite not loaded for join", "auth-invite-join-load-failed")
		httputil.ServerError(w, "load", "invitation")
		return
	}
	userID := UserIDFromContext(ctx)
	user, err := h.queries.GetUser(ctx, userID)
	if err != nil {
		logging.Error(ctx, err, "user not loaded for invite join", "auth-invite-join-user-failed", logging.InviteID(inv.ID))
		httputil.ServerError(w, "load", "user")
		return
	}
	if inv.Email != user.Email {
		httputil.ErrorCode(w, http.StatusConflict, "email_mismatch", "this invitation is for a different email address")
		return
	}
	if !MembershipCounts(ctx, inv.Role) {
		httputil.NotFound(w, "invitation")
		return
	}
	// Only this link's invite: the org picker accepts any other pending
	// invite for the address when it lists the orgs.
	tenantID := h.acceptInviteAsMembership(ctx, userID, inv)
	if tenantID == 0 {
		// Accepting logs its own failure. An invite still pending was not
		// accepted (a database error): only one that is gone, such as a
		// vendor-org invite another tab accepted first, reads as a used link.
		if _, err := h.queries.GetPendingUnexpiredInviteByToken(ctx, token); errors.Is(err, pgx.ErrNoRows) {
			httputil.NotFound(w, "invitation")
			return
		}
		httputil.ServerError(w, "accept", "invitation")
		return
	}
	h.selectOrg(w, r, userID, tenantID)
}
