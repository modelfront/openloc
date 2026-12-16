package auth

import (
	"context"
	"errors"
	"math"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/pkg/storeapi"
)

// SharedAccess is, on a server we host and share, the Store's
// newest answer for an organization, as /api/auth/me shows it.
type SharedAccess struct {
	// State is the Store's: trial, active, expired, revoked; or
	// SharedStateTrialRefused.
	State string `json:"state"`
	// Reason is the Store's text for the people of the organization.
	Reason       string     `json:"reason,omitempty"`
	AccessEndsAt *time.Time `json:"access_ends_at,omitempty"`
	// DaysLeft is set while the trial runs.
	DaysLeft *int `json:"days_left,omitempty"`
	// TrialDays is the length of the running trial, start to end: the Store
	// can make a trial longer. Unset when the Store sent no start.
	TrialDays *int `json:"trial_days,omitempty"`
	// DeleteAt: the trial ended with nothing bought, and the organization's
	// data goes then.
	DeleteAt *time.Time `json:"delete_at,omitempty"`
}

// SharedStateTrialRefused is an organization whose company already had its
// trial: it waits for approval, and Reason says why.
const SharedStateTrialRefused = "trial_refused"

// TrialSignup is the sign-up of a new organization on a server we host and
// share: the papers its creator ticks, then the trial, which starts only
// when an owner or admin asks for it.
type TrialSignup interface {
	// SignupPapers are the papers that the person creating an organization
	// ticks, for the whole organization; nil when this server does not ask.
	// An httputil.CodedError when it asks but has no list yet.
	SignupPapers(ctx context.Context) ([]storeapi.Paper, error)
	// AcceptPapers records the creator's tick on list, and that the trial
	// waits, in the sign-up's transaction q; shown is what the page showed.
	// An httputil.CodedError refuses it.
	AcceptPapers(ctx context.Context, q db.Querier, tenantID, userID int64, list []storeapi.Paper, shown []storeapi.AcceptedPaper) error
	// StartSignupTrial asks the Store for the trial that waits and approves
	// the organization when it runs. ErrNoTrialWaits when none waits; after
	// any other error the trial still waits.
	StartSignupTrial(ctx context.Context, tenantID int64) (TrialOutcome, error)
}

// ErrNoTrialWaits: the organization has no trial to start, or it started.
var ErrNoTrialWaits = errors.New("no trial waits for this organization")

// signupPapers are the papers a new organization's creator ticks, nil when
// none.
func (h *Handler) signupPapers(ctx context.Context) ([]storeapi.Paper, error) {
	if h.trials == nil {
		return nil, nil
	}
	return h.trials.SignupPapers(ctx)
}

// TrialOutcome is the Store's answer to a sign-up.
type TrialOutcome struct {
	// Started: the trial runs, so the organization is approved at once.
	Started bool
	// Refusal is the Store's message when the company already had its
	// trial; the organization waits for approval.
	Refusal string
}

// HandleStartSignupTrial is POST /api/auth/start-trial: an owner or admin of a
// new organization starts its trial. An identity route: the organization is
// not approved yet, so the tenant gate holds every other one. A refusal
// leaves the organization waiting for approval, with the Store's message,
// and the platform operators are told.
func (h *Handler) HandleStartSignupTrial(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, _ := ClaimsFromContext(ctx)
	if claims == nil || claims.Scope != ScopeTenant || claims.Impersonated || !IsAdminRole(claims.Role) {
		httputil.Error(w, http.StatusForbidden, "insufficient permissions")
		return
	}
	if h.trials == nil {
		httputil.ErrorCode(w, http.StatusConflict, "no_trial_waits", "This organization has no trial to start.")
		return
	}
	out, err := h.trials.StartSignupTrial(ctx, claims.TenantID)
	if errors.Is(err, ErrNoTrialWaits) {
		httputil.ErrorCode(w, http.StatusConflict, "no_trial_waits", "This organization has no trial to start.")
		return
	}
	if err != nil {
		logging.Error(ctx, err, "trial sign-up failed; the trial still waits", "auth-org-trial-failed", logging.TenantID(claims.TenantID))
		httputil.ErrorCode(w, http.StatusServiceUnavailable, "store_trial_not_started", "The trial could not be started. Try again in a minute.")
		return
	}
	status := statusApproved
	if !out.Started {
		status = statusPending
		h.notifyOperatorsOfRefusedTrial(ctx, claims)
	}
	logging.Info(ctx, "trial sign-up answered: organization "+status, "auth-org-trial-"+status, logging.TenantID(claims.TenantID), logging.UserID(claims.UserID))
	httputil.Data(w, map[string]string{"status": status, "trial_refused": out.Refusal})
}

// notifyOperatorsOfRefusedTrial tells the platform operators that the
// organization now waits for their approval. Best-effort, like every email,
// and sent once, so it does not stop when the person leaves the page.
func (h *Handler) notifyOperatorsOfRefusedTrial(ctx context.Context, claims *Claims) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refusedTrialNoticeTimeout)
	defer cancel()
	tenant, err := h.queries.GetTenant(ctx, claims.TenantID)
	if err == nil {
		var user db.User
		if user, err = h.queries.GetUser(ctx, claims.UserID); err == nil {
			h.notifyOperatorsOfSignup(ctx, tenant, user)
			return
		}
	}
	h.reportEmailFailure(ctx, "", "signup-operator-notice", err)
}

const refusedTrialNoticeTimeout = 30 * time.Second

// SetTrialSignup gives a new organization its trial step.
func (h *Handler) SetTrialSignup(t TrialSignup) { h.trials = t }

// storeClockSlack is how far the Store's clock, which sets every end, may be
// ahead of this server's without adding a day to DaysLeft.
const storeClockSlack = 5 * time.Minute

// DaysLeft is the days from now to end, an end the Store set: rounded up, at
// least 1.
func DaysLeft(end, now time.Time) int {
	return max(1, int(math.Ceil((end.Sub(now)-storeClockSlack).Hours()/24)))
}

// trialDays is the length of a trial in whole days, at least 1.
func trialDays(start, end time.Time) int {
	return max(1, int(math.Round(end.Sub(start).Hours()/24)))
}

func timeOf(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}
