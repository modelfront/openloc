package auth

import (
	"context"
	"net/http"

	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// IsInstanceAdmin reports whether a caller may manage settings of this whole
// server, such as its Store connection: a platform admin when
// PLATFORM_ADMIN_EMAILS is set, otherwise the owner of an organization (a
// self-hosted server usually has one organization and no operator list).
// The owner's organization must be approved, read live: a pending sign-up's
// owner token must not reach data about every organization on the server.
// Never while viewing an organization as an operator or in the Playground.
func (h *Handler) IsInstanceAdmin(ctx context.Context, email string, claims *Claims) bool {
	if claims == nil || claims.Impersonated || claims.Demo {
		return false
	}
	if len(h.platformAdmins) > 0 {
		return h.IsPlatformAdmin(email)
	}
	if claims.Scope != ScopeTenant || claims.Role != "owner" {
		return false
	}
	t, err := h.queries.GetTenant(ctx, claims.TenantID)
	if err != nil {
		logging.Error(ctx, err, "load organization for instance admin", "instance-admin-tenant-failed", logging.TenantID(claims.TenantID))
		return false
	}
	return t.Status == statusApproved && t.Kind != TenantKindDemo
}

// RequireInstanceAdmin gates the server-wide settings. Chain after
// RequireIdentity.
func (h *Handler) RequireInstanceAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, _ := ClaimsFromContext(r.Context())
		user, err := h.queries.GetUser(r.Context(), UserIDFromContext(r.Context()))
		if err != nil {
			logging.Error(r.Context(), err, "load user for instance admin", "instance-admin-user-failed")
			httputil.ServerError(w, "load", "user")
			return
		}
		if !h.IsInstanceAdmin(r.Context(), user.Email, claims) {
			httputil.Error(w, http.StatusForbidden, "insufficient permissions")
			return
		}
		next.ServeHTTP(w, r)
	})
}
