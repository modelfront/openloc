package storeterms

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/pkg/storeapi"
)

// CodeRequired is the error code of a request the sign-in gate refuses; the
// app shows the Store Terms page on it.
const CodeRequired = "store_terms_required"

const (
	msgRequired        = "An owner or admin of this organization must accept the OpenLoc Integration Store Terms before anyone can use OpenLoc."
	msgPapersRequired  = "An owner or admin of this organization must accept the terms before anyone can use OpenLoc."
	msgImpersonating   = "Only a member of the organization can accept the Store Terms, not an operator signed in as it."
	msgTrialNotStarted = "The Store could not be reached to start your trial. Try again in a minute."
)

// CodeTrialNotStarted is the error code when a trial that waits did not
// start because the Store could not be reached; trying again may start it.
const CodeTrialNotStarted = "store_trial_not_started"

// ErrTrialNotStarted is what a TrialStarter returns when the Store could not
// be reached: the trial still waits.
var ErrTrialNotStarted = errors.New("the waiting trial did not start")

// TrialStarter starts the trial staff gave tenantID in the Store, when one
// waits and the organization accepted the Store Terms; else it does nothing.
type TrialStarter func(ctx context.Context, tenantID int64) error

// Handler serves /api/store-terms: the status for every member, the yes and
// the start of a trial that waits for an owner or admin (gated in api.go).
type Handler struct {
	svc   *Service
	start TrialStarter // nil: no Store connection, no trial waits
}

// NewHandler returns a Handler. start may be nil.
func NewHandler(svc *Service, start TrialStarter) *Handler { return &Handler{svc: svc, start: start} }

// HandleStatus is GET /api/store-terms.
func (h *Handler) HandleStatus(w http.ResponseWriter, r *http.Request) {
	h.writeStatus(w, r, auth.TenantIDFromContext(r.Context()))
}

// acceptBody is the tick of accept on a shared server, the hosted papers,
// and the accept of the banner: the changed papers as it showed them.
type acceptBody struct {
	AcceptPapers []storeapi.AcceptedPaper `json:"accept_papers"`
}

// HandleAccept is POST /api/store-terms/accept: the organization accepts the
// Store Terms, or on a shared server the papers it must still tick, or the
// newer versions the banner shows (the request carries those). Accepting
// again changes nothing.
func (h *Handler) HandleAccept(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if RefuseImpersonated(w, r) {
		return
	}
	var body acceptBody
	if err := httputil.Decode(r, &body); err != nil && !errors.Is(err, io.EOF) {
		httputil.BadRequest(w, "Invalid request body")
		return
	}
	tenantID := auth.TenantIDFromContext(ctx)
	st, err := h.svc.Status(ctx, tenantID)
	if err != nil {
		logging.Error(ctx, err, "Store Terms status failed", "store-terms-status-failed")
		httputil.ServerError(w, "load", "the Store Terms")
		return
	}
	switch {
	case len(st.Papers) > 0:
		if !h.acceptPapers(w, r, tenantID, st.Papers, body.AcceptPapers) {
			return
		}
	case len(st.Changed) > 0:
		if !h.renew(w, r, tenantID, body.AcceptPapers) {
			return
		}
	case !h.accept(w, r, tenantID):
		return
	}
	h.writeStatus(w, r, tenantID)
}

// HandleStartTrial is POST /api/store-terms/start-trial: it starts the trial
// staff gave the organization in the Store. It takes no tick and refuses
// while the organization has not accepted (the papers on a shared server,
// else the Store Terms): the Gate lets this route through, so this check is
// the rule.
func (h *Handler) HandleStartTrial(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if RefuseImpersonated(w, r) {
		return
	}
	tenantID := auth.TenantIDFromContext(ctx)
	st, err := h.svc.Status(ctx, tenantID)
	if err != nil {
		logging.Error(ctx, err, "Store Terms status failed", "store-terms-status-failed")
		httputil.ServerError(w, "load", "the Store Terms")
		return
	}
	if st.SignInRequired {
		httputil.WriteCodedError(w, ErrPapersRequired)
		return
	}
	if h.start != nil {
		err := h.start(ctx, tenantID)
		if errors.Is(err, ErrTrialNotStarted) {
			httputil.ErrorCode(w, http.StatusServiceUnavailable, CodeTrialNotStarted, msgTrialNotStarted)
			return
		}
		if err != nil {
			logging.Error(ctx, err, "waiting trial start failed", "store-terms-trial-start-failed")
			httputil.ServerError(w, "start", "the trial")
			return
		}
	}
	h.writeStatus(w, r, tenantID)
}

// accept records the yes of the signed-in owner or admin; false when it
// wrote an error.
func (h *Handler) accept(w http.ResponseWriter, r *http.Request, tenantID int64) bool {
	ctx := r.Context()
	if err := h.svc.Accept(ctx, tenantID, auth.UserIDFromContext(ctx)); err != nil {
		logging.Error(ctx, err, "Store Terms accept failed", "store-terms-accept-failed")
		httputil.ServerError(w, "accept", "the Store Terms")
		return false
	}
	logging.Info(ctx, "Store Terms accepted", "store-terms-accepted")
	return true
}

// renew records the yes to the changed papers of the banner; false when it
// wrote an error.
func (h *Handler) renew(w http.ResponseWriter, r *http.Request, tenantID int64, shown []storeapi.AcceptedPaper) bool {
	ctx := r.Context()
	err := h.svc.Renew(ctx, tenantID, auth.UserIDFromContext(ctx), shown)
	if httputil.WriteCodedError(w, err) {
		return false
	}
	if err != nil {
		logging.Error(ctx, err, "Store Terms renew failed", "store-terms-renew-failed")
		httputil.ServerError(w, "accept", "the terms")
		return false
	}
	logging.Info(ctx, "newer Store papers accepted", "store-terms-renewed")
	return true
}

// acceptPapers records the tick on the hosted papers of list; false when it
// wrote an error.
func (h *Handler) acceptPapers(w http.ResponseWriter, r *http.Request, tenantID int64, list []storeapi.Paper, shown []storeapi.AcceptedPaper) bool {
	ctx := r.Context()
	err := database.InTx(ctx, h.svc.pool, func(_ pgx.Tx, q db.Querier) error {
		_, err := AcceptPapers(ctx, q, tenantID, auth.UserIDFromContext(ctx), list, shown)
		return err
	})
	if httputil.WriteCodedError(w, err) {
		return false
	}
	if err != nil {
		logging.Error(ctx, err, "hosted papers accept failed", "hosted-papers-accept-failed")
		httputil.ServerError(w, "accept", "the terms")
		return false
	}
	logging.Info(ctx, "hosted papers accepted", "hosted-papers-accepted")
	return true
}

func (h *Handler) writeStatus(w http.ResponseWriter, r *http.Request, tenantID int64) {
	st, err := h.svc.Status(r.Context(), tenantID)
	if err != nil {
		logging.Error(r.Context(), err, "Store Terms status failed", "store-terms-status-failed")
		httputil.ServerError(w, "load", "the Store Terms")
		return
	}
	// Only an owner or admin accepts a newer version: nobody else sees it.
	if !auth.IsAdmin(r) {
		st.Changed = []storeapi.Paper{}
	}
	httputil.Data(w, st)
}

// RefuseImpersonated writes a 403 and returns true when a platform operator
// signed in as the organization: only its own members accept for it.
func RefuseImpersonated(w http.ResponseWriter, r *http.Request) bool {
	if c, ok := auth.ClaimsFromContext(r.Context()); ok && c.Impersonated {
		httputil.ErrorCode(w, http.StatusForbidden, "store_terms_impersonated", msgImpersonating)
		return true
	}
	return false
}

// gateOpenPrefixes stay reachable while an organization is held: the
// Store Terms themselves and the session's own routes (sign-out, switching
// organization).
var gateOpenPrefixes = []string{"/api/store-terms", "/api/auth/"}

// Gate refuses every request of an organization held at sign-in with 403
// and CodeRequired, except gateOpenPrefixes. It runs after the auth
// middleware, so the tenant is known; it covers the app's API, /api/v1 and
// /mcp alike.
func (s *Service) Gate(next http.Handler) http.Handler {
	if !s.hold && s.papers == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, p := range gateOpenPrefixes {
			if strings.HasPrefix(r.URL.Path, p) {
				next.ServeHTTP(w, r)
				return
			}
		}
		c, ok := auth.ClaimsFromContext(r.Context())
		if !ok || c.TenantID == 0 {
			next.ServeHTTP(w, r)
			return
		}
		blocked, papers, err := s.Blocked(r.Context(), c.TenantID)
		if err != nil {
			logging.Error(r.Context(), err, "Store Terms check failed", "store-terms-check-failed")
			httputil.ServerError(w, "check", "the Store Terms")
			return
		}
		if blocked {
			msg := msgRequired
			if papers {
				msg = msgPapersRequired
			}
			httputil.ErrorCode(w, http.StatusForbidden, CodeRequired, msg)
			return
		}
		next.ServeHTTP(w, r)
	})
}
