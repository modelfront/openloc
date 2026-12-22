package auth

import (
	"context"
	"net/http"

	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/projectdelete"
	"openloc/internal/tenantdelete"
)

// HandleDeleteTenant closes the caller's organization: it marks it
// 'deleting', which shuts every member out at once, and lists the accounts
// that go with it (tenantdelete.Closer): its people who belong to no other
// organization, the owner included, platform admins aside. The worker deletes
// its data in bounded steps, then those accounts. Answers 202 Accepted.
//
// Guards:
//   - Owner-only, and only the owner's own session: an operator's "log in
//     as" session, as itself or as the owner, is refused (403). A platform
//     admin deletes through the platform route, which takes only a disabled
//     or rejected organization.
//   - No "type the name to confirm" backend check (UI handles confirmation)
func (h *Handler) HandleDeleteTenant(w http.ResponseWriter, r *http.Request) {
	if claims, ok := ClaimsFromContext(r.Context()); ok && claims != nil && claims.Impersonated {
		httputil.ErrorCode(w, http.StatusForbidden, "impersonating",
			"An organization can't be deleted while you are logged in as it or as one of its members.")
		return
	}
	tenantID := TenantIDFromContext(r.Context())
	if _, err := h.orgCloser().Close(r.Context(), tenantID); err != nil {
		httputil.ServiceError(w, err, "delete", "tenant")
		return
	}
	if err := h.startTenantDelete(r.Context(), tenantID); err != nil {
		httputil.ServiceError(w, err, "delete", "tenant")
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// orgCloser closes organizations for their delete; platform admins keep
// their accounts.
func (h *Handler) orgCloser() *tenantdelete.Closer {
	return tenantdelete.NewCloser(h.pool, h.platformAdmins.Emails())
}

// StoreSync queues a sync with the Store, which then learns that an
// organization is deleted (appstore.Service).
type StoreSync interface {
	RequestSync(ctx context.Context) error
}

// SetStoreSync tells the Store of each organization delete at once.
func (h *Handler) SetStoreSync(s StoreSync) { h.storeSync = s }

// startTenantDelete asks for a sync with the Store, then deletes an
// organization already marked 'deleting': on the worker, or in the request
// when there is no worker queue. A delete that could not be queued is left to
// the sweep, since the organization is closed already.
func (h *Handler) startTenantDelete(ctx context.Context, tenantID int64) error {
	if h.storeSync != nil {
		if err := h.storeSync.RequestSync(ctx); err != nil {
			logging.Warn(ctx, err, "Store sync after an organization delete not queued; the daily report tells it", "tenant-delete-store-sync-failed")
		}
	}
	if h.deleteQueue == nil {
		return tenantdelete.New(h.pool, nil, h.platformAdmins.Emails()).WithStore(h.fileStore).Delete(ctx, tenantID)
	}
	if err := tenantdelete.Enqueue(h.deleteQueue, tenantID); err != nil {
		logging.Error(ctx, err, "tenant delete not queued; the sweep retries it", "tenant-delete-enqueue-failed")
	}
	return nil
}

// SetTenantDeleteQueue makes organization deletes run on the worker.
func (h *Handler) SetTenantDeleteQueue(q tenantdelete.TaskEnqueuer) { h.deleteQueue = q }

// SetFileStore makes an in-request organization delete remove the stored
// files of its projects.
func (h *Handler) SetFileStore(s projectdelete.ObjectStore) { h.fileStore = s }
