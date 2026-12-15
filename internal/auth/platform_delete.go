package auth

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/tenantdelete"
)

// HandlePlatformDeleteOrg is DELETE /api/platform/orgs/{tenantID}: a platform
// operator deletes a customer organization they disabled (or a sign-up they
// rejected) first; its owner got that email. Its vendor organizations and its
// test organization go with it, and so do the accounts of their people who
// belong to no other organization (tenantdelete.Closer); platform admins'
// accounts always stay. Answers 202 Accepted with the org's 'deleting' status
// and how many people are to go; the data is deleted as for an owner's
// delete (tenantdelete).
func (h *Handler) HandlePlatformDeleteOrg(w http.ResponseWriter, r *http.Request) {
	tenantID, err := httputil.ParseID(r, "tenantID")
	if err != nil {
		httputil.BadRequest(w, "invalid organization ID")
		return
	}
	tenant, err := h.queries.GetTenant(r.Context(), tenantID)
	if httputil.DBError(w, err, "organization") {
		return
	}
	switch {
	case tenant.Status == tenantdelete.StatusDeleting:
		httputil.NotFound(w, "organization")
		return
	case tenant.Kind == TenantKindDemo:
		httputil.ErrorCode(w, http.StatusConflict, "demo_org", "the Playground is managed by the server")
		return
	case tenant.Kind != TenantKindCustomer || tenant.TestOf != nil:
		httputil.ErrorCode(w, http.StatusConflict, "org_not_deletable", "this organization is deleted with the organization it belongs to")
		return
	}
	operatorID := UserIDFromContext(r.Context())
	_, err = h.queries.GetMembership(r.Context(), db.GetMembershipParams{UserID: operatorID, TenantID: tenantID})
	if err == nil {
		httputil.ErrorCode(w, http.StatusConflict, "own_org", "you can't delete an organization you belong to")
		return
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		httputil.ServiceError(w, err, "load", "membership")
		return
	}

	people, err := h.orgCloser().CloseDisabled(r.Context(), tenantID)
	if errors.Is(err, tenantdelete.ErrNotClosed) {
		// Not disabled, or a delete of the same org at the same moment marked
		// it first.
		now, serr := h.queries.GetTenantStatus(r.Context(), tenantID)
		switch {
		case errors.Is(serr, pgx.ErrNoRows) || serr == nil && now.Status == tenantdelete.StatusDeleting:
			httputil.NotFound(w, "organization")
		case serr != nil:
			httputil.ServiceError(w, serr, "delete", "organization")
		default:
			httputil.ErrorCode(w, http.StatusConflict, "org_not_disabled", "Disable the organization first.")
		}
		return
	}
	if httputil.ServiceError(w, err, "delete", "organization") {
		return
	}
	logging.Info(r.Context(), "platform operator deleted an org", "platform-org-deleted",
		logging.UserID(operatorID), logging.TenantID(tenantID), logging.Count(int(people)))
	if err := h.startTenantDelete(r.Context(), tenantID); err != nil {
		httputil.ServiceError(w, err, "delete", "organization")
		return
	}
	httputil.JSON(w, http.StatusAccepted, map[string]any{"data": map[string]any{
		"tenant_id": tenantID, "status": tenantdelete.StatusDeleting, "people": people,
	}})
}
