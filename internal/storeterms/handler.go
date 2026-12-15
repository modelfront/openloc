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

// FieldAccept is the request field that carries the yes with a key or an
// install from the Store.
const FieldAccept = "accept_store_terms"

// MsgAcceptFirst refuses a key or an install that needs the yes and lacks it.
const MsgAcceptFirst = "Accept the OpenLoc Integration Store Terms first."

const (
	msgRequired        = "An owner or admin of this organization must accept the OpenLoc Integration Store Terms before anyone can use OpenLoc."
	msgPapersRequired  = "An owner or admin of this organization must accept the terms before anyone can use OpenLoc."
	msgNotShipped      = "This server ships no Store Terms."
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

// acceptBody is the tick of accept: the Store Terms
// (FieldAccept), or on a shared server the hosted papers.
type acceptBody struct {
	AcceptStoreTerms bool                     `json:"accept_store_terms"`
	AcceptPapers     []storeapi.AcceptedPaper `json:"accept_papers"`
}

// HandleAccept is POST /api/store-terms/accept: the organization accepts the
// shipped terms, or on a shared server the papers it must still tick (the
// request carries them). Accepting again changes nothing.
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
	case !h.svc.Shipped():
		httputil.ErrorCode(w, http.StatusConflict, "store_terms_not_shipped", msgNotShipped)
		return
	case !h.accept(w, r, tenantID):
		return
	}
	h.writeStatus(w, r, tenantID)
}

// HandleStartTrial is POST /api/store-terms/start-trial, the click on "Your
// trial": it starts the trial staff gave the organization in the Store. It
// takes no tick and refuses while the organization has not accepted (the
// papers on a shared server, else the shipped Store Terms): the Gate lets
// this route through, so this check is the rule.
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
	if len(st.Papers) > 0 || (st.Shipped && !st.Accepted) {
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
	httputil.Data(w, st)
}

// CheckKey runs before a new key for provider is saved. ok is false when it
// wrote a refusal: the key needs the yes and the request lacks it, or an
// operator signed in as the organization gives it. accept is true when the
// key must be saved with the yes (Save). A nil Service asks nothing.
func (s *Service) CheckKey(w http.ResponseWriter, r *http.Request, provider string, yes bool) (accept, ok bool) {
	if s == nil {
		return false, true
	}
	need, err := s.KeyNeedsTerms(r.Context(), auth.TenantIDFromContext(r.Context()), provider)
	return require(w, r, need, err, yes)
}

// CheckInstall is CheckKey for an install from the Store: every first
// install needs the yes while the organization has not accepted.
func (s *Service) CheckInstall(w http.ResponseWriter, r *http.Request, yes bool) (accept, ok bool) {
	if s == nil {
		return false, true
	}
	need, err := s.Pending(r.Context(), auth.TenantIDFromContext(r.Context()))
	return require(w, r, need, err, yes)
}

// require turns the answer to "does this request need the yes" into
// CheckKey's result, writing the refusal when there is one.
func require(w http.ResponseWriter, r *http.Request, need bool, err error, yes bool) (accept, ok bool) {
	if err != nil {
		logging.Error(r.Context(), err, "Store Terms check failed", "store-terms-check-failed")
		httputil.ServerError(w, "check", "the Store Terms")
		return false, false
	}
	if !need {
		return false, true
	}
	if !yes {
		httputil.FieldError(w, http.StatusBadRequest, FieldAccept, MsgAcceptFirst)
		return false, false
	}
	if RefuseImpersonated(w, r) {
		return false, false
	}
	return true, true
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
	if s.terms == nil && s.papers == nil {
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
