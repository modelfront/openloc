package appstore

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/pkg/extsign"
	"openloc/pkg/storeapi"
)

const (
	pendingCookie   = "appstore_pending"
	pendingLifetime = time.Hour
	// pagePath is the Store page the callback returns to.
	pagePath = "/integrations-store"
)

// Handler serves /api/platform/app-store. Every route sits behind
// auth.RequireInstanceAdmin.
type Handler struct {
	svc *Service
	q   db.Querier
	// tx opens the transaction of a feature use setting change.
	tx database.TxBeginner
	// isPlatformAdmin tells a platform admin by email.
	isPlatformAdmin func(email string) bool
}

// NewHandler returns a Handler.
func NewHandler(svc *Service, q db.Querier, tx database.TxBeginner, isPlatformAdmin func(email string) bool) *Handler {
	return &Handler{svc: svc, q: q, tx: tx, isPlatformAdmin: isPlatformAdmin}
}

// HandleStatus returns the connection and its state.
func (h *Handler) HandleStatus(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.Status(r.Context())
	if err != nil {
		logging.Error(r.Context(), err, "Store status", "app-store-status-failed")
		httputil.ServerError(w, "load", "the Store connection")
		return
	}
	httputil.Data(w, st)
}

// HandleReport is GET /api/platform/app-store/report, for instance admins: the
// next daily report. A platform admin sees its first few organizations and
// the server's email domains and extensions. An organization owner (an
// instance admin when no platform admins are named) sees only their own
// organization, its email domains and its installed integrations. Both see
// the server's counts and totals. It writes nothing.
func (h *Handler) HandleReport(w http.ResponseWriter, r *http.Request) {
	admin, err := h.admin(r.Context())
	if err != nil {
		logging.Error(r.Context(), err, "load Store admin", "app-store-admin-failed")
		httputil.ServerError(w, "load", "user")
		return
	}
	var tenantID int64
	if claims, ok := auth.ClaimsFromContext(r.Context()); ok && claims.Scope == auth.ScopeTenant {
		tenantID = claims.TenantID
	}
	rep, err := h.svc.ReportPreview(r.Context(), admin, h.isPlatformAdmin(admin.Email), tenantID)
	if err != nil {
		logging.Error(r.Context(), err, "Store report preview", "app-store-report-preview-failed")
		httputil.ServerError(w, "load", "the Store report")
		return
	}
	httputil.Data(w, rep)
}

// HandleConnect starts a connection: it returns the store page to open and
// keeps the state, the PKCE verifier and the caller's user id in an HttpOnly
// cookie.
func (h *Handler) HandleConnect(w http.ResponseWriter, r *http.Request) {
	admin, err := h.admin(r.Context())
	if err != nil {
		logging.Error(r.Context(), err, "load Store admin", "app-store-admin-failed")
		httputil.ServerError(w, "load", "user")
		return
	}
	p, err := h.svc.Start(r.Context(), admin.Email)
	if errors.Is(err, ErrStoreNotUp) {
		// Before launch this is expected; after it, the cause tells a wrong
		// APP_STORE_URL, a blocked network or an outage apart.
		logging.Warn(r.Context(), err, "Store not up; connect shows coming soon", "app-store-not-up")
		httputil.Data(w, map[string]bool{"coming_soon": true})
		return
	}
	var ue *UserError
	if errors.As(err, &ue) {
		httputil.BadRequest(w, ue.Msg)
		return
	}
	if err != nil {
		logging.Error(r.Context(), err, "Store connect", "app-store-connect-failed")
		httputil.ServerError(w, "start", "the Store connection")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: pendingCookie, Value: p.State + "." + p.Verifier + "." + strconv.FormatInt(admin.UserID, 10), Path: CallbackPath,
		MaxAge: int(pendingLifetime.Seconds()), HttpOnly: true, Secure: httputil.SecureCookie(r, h.svc.cfg.BaseURL),
		SameSite: http.SameSiteLaxMode,
	})
	httputil.Data(w, map[string]string{"redirect_url": p.RedirectURL})
}

// HandleCallback is where the store sends the admin back. It always ends on
// the Store page, with the outcome in ?result=.
func (h *Handler) HandleCallback(w http.ResponseWriter, r *http.Request) {
	back := func(result string) {
		http.SetCookie(w, &http.Cookie{
			Name: pendingCookie, Value: "", Path: CallbackPath, MaxAge: -1, HttpOnly: true,
			Secure: httputil.SecureCookie(r, h.svc.cfg.BaseURL), SameSite: http.SameSiteLaxMode,
		})
		http.Redirect(w, r, pagePath+"?result="+result, http.StatusSeeOther)
	}
	q := r.URL.Query()
	// The cookie holds the state, the verifier and the login that pressed
	// Connect: the Store matched that login's email, so only that login may
	// finish the connection.
	var parts []string
	if ck, err := r.Cookie(pendingCookie); err == nil {
		parts = strings.Split(ck.Value, ".")
	}
	if len(parts) != 3 || subtle.ConstantTimeCompare([]byte(parts[0]), []byte(q.Get("state"))) != 1 ||
		parts[2] != strconv.FormatInt(auth.UserIDFromContext(r.Context()), 10) {
		back("expired")
		return
	}
	switch q.Get("status") {
	case storeapi.StatusSales:
		back("sales")
		return
	case storeapi.StatusConnected:
	default:
		back("cancelled")
		return
	}
	admin, err := h.admin(r.Context())
	if err == nil {
		err = h.svc.Finish(r.Context(), admin, q.Get("code"), parts[1])
	}
	var se *StoreError
	if errors.As(err, &se) && se.Code == storeapi.ErrSecondServer {
		logging.Warn(r.Context(), err, "Store refused a second server", "app-store-second-server")
		back("second_server")
		return
	}
	if err != nil {
		logging.Error(r.Context(), err, "Store connect", "app-store-connect-failed")
		back("error")
		return
	}
	logging.Info(r.Context(), "Store connected", "app-store-connected")
	back("connected")
}

// HandleSync is POST /api/platform/app-store/sync, Sync now: the daily
// report at once, with the Store's answer saved. It returns the new status;
// a refusal by the Store shows there as its last error or its state.
func (h *Handler) HandleSync(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Sync(r.Context()); err != nil {
		logging.Warn(r.Context(), err, "Store sync failed", "app-store-sync-failed")
		httputil.Error(w, http.StatusBadGateway, "The sync with the Store failed. Try again later.")
		return
	}
	h.HandleStatus(w, r)
}

// HandleSyncRequest is POST storeapi.PathSyncRequest, the Store's knock
// after a staff change that this server learns when it syncs: it queues a
// sync (RequestSync) the server makes with its own credentials. The knock
// must be signed by a Store key (Config.StoreKeys) for this server's own
// host, within extsign.SyncSkew; any other gets 403 and queues nothing. A
// signed one gets 202 whatever the server's state, or 503 when it cannot be
// queued, so the Store tries again. None has a body, so a caller learns
// nothing about the server.
func (h *Handler) HandleSyncRequest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if err := extsign.VerifySyncRequest(r.Header, h.svc.host(), time.Now(), h.svc.cfg.StoreKeys); err != nil {
		logging.Warn(ctx, err, "Store sync request refused", "app-store-sync-request-refused")
		if _, trusted := h.svc.cfg.StoreKeys[r.Header.Get(extsign.SyncKeyIDHeader)]; trusted {
			// A knock that names the Store's key but fails is most likely
			// the Store's own: a rotated key, another host in BASE_URL or a
			// clock off by minutes. Each change then waits for the daily report.
			errtrack.Capture(ctx, err, errtrack.CaptureOptions{Class: errtrack.ClassDependencyDegraded,
				Message: "Store sync request with the Store's key refused", Subsystem: "appstore", Event: "app-store-sync-request-refused"})
		}
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if err := h.svc.RequestSync(ctx); err != nil {
		logging.Error(ctx, err, "Store sync request not queued", "app-store-sync-request-failed")
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// DisconnectResult is the answer to a disconnect: StoreTold is false when
// the Store could not be told, so its connect page still offers to
// disconnect the old server.
type DisconnectResult struct {
	StoreTold bool `json:"store_told"`
}

// HandleDisconnect tells the Store and forgets the credentials.
func (h *Handler) HandleDisconnect(w http.ResponseWriter, r *http.Request) {
	told, err := h.svc.Disconnect(r.Context())
	var ue *UserError
	if errors.As(err, &ue) {
		httputil.BadRequest(w, ue.Msg)
		return
	}
	if err != nil {
		logging.Error(r.Context(), err, "Store disconnect", "app-store-disconnect-failed")
		httputil.ServerError(w, "disconnect", "the Store")
		return
	}
	logging.Info(r.Context(), "Store disconnected", "app-store-disconnected", logging.Label("store_told", strconv.FormatBool(told)))
	httputil.Data(w, DisconnectResult{StoreTold: told})
}

// FeatureUseRequest turns the feature use setting on or off.
type FeatureUseRequest struct {
	Send *bool `json:"send"`
}

// HandleFeatureUse is GET /api/app-store/feature-use, for an owner or admin
// of the organization (RequireRole): the organization's own feature use
// setting, and whether the Store shares the server.
func (h *Handler) HandleFeatureUse(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok || claims.Scope != auth.ScopeTenant || claims.TenantID == 0 {
		httputil.Error(w, http.StatusForbidden, "insufficient permissions")
		return
	}
	st, err := h.svc.FeatureUse(r.Context(), claims.TenantID)
	if err != nil {
		logging.Error(r.Context(), err, "read the feature use setting", "app-store-feature-use-read-failed")
		httputil.ServerError(w, "load", "the feature use setting")
		return
	}
	httputil.Data(w, st)
}

// HandleSetFeatureUse is PUT /api/app-store/feature-use, for an owner or
// admin of the organization (RequireRole): it turns the organization's own
// feature use setting on or off. Off deletes its counts kept so far. A
// server the Store shares refuses: it always sends feature use.
func (h *Handler) HandleSetFeatureUse(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok || claims.Scope != auth.ScopeTenant || claims.TenantID == 0 {
		httputil.Error(w, http.StatusForbidden, "insufficient permissions")
		return
	}
	var in FeatureUseRequest
	if err := httputil.Decode(r, &in); err != nil || in.Send == nil {
		httputil.BadRequest(w, "send (true or false) is required")
		return
	}
	err := h.svc.SetFeatureUse(r.Context(), h.tx, claims.TenantID, *in.Send)
	var ue *UserError
	if errors.As(err, &ue) {
		httputil.BadRequest(w, ue.Msg)
		return
	}
	if err != nil {
		logging.Error(r.Context(), err, "save the feature use setting", "app-store-feature-use-setting-failed")
		httputil.ServerError(w, "save", "the feature use setting")
		return
	}
	logging.Info(r.Context(), "feature use setting changed", "app-store-feature-use-setting-changed",
		logging.Label("send", strconv.FormatBool(*in.Send)))
	httputil.NoContent(w)
}

// admin is the caller: their email, and their organization's name as the
// company (an identity without an organization: the email's domain).
func (h *Handler) admin(ctx context.Context) (Admin, error) {
	userID := auth.UserIDFromContext(ctx)
	u, err := h.q.GetUser(ctx, userID)
	if err != nil {
		return Admin{}, err
	}
	a := Admin{UserID: userID, Email: u.Email, Company: u.Email[strings.LastIndex(u.Email, "@")+1:]}
	if claims, ok := auth.ClaimsFromContext(ctx); ok && claims.Scope == auth.ScopeTenant {
		if t, err := h.q.GetTenant(ctx, claims.TenantID); err == nil {
			a.Company = t.Name
		}
	}
	return a, nil
}
