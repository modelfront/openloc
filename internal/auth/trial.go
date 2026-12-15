package auth

import (
	"context"
	"math"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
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
	// DeleteAt: the trial ended with nothing bought, and the organization's
	// data goes then.
	DeleteAt *time.Time `json:"delete_at,omitempty"`
}

// SharedStateTrialRefused is an organization whose company already had its
// trial: it waits for approval, and Reason says why.
const SharedStateTrialRefused = "trial_refused"

// TrialSignup asks the Store for the trial of a new
// organization on a server we host and share.
type TrialSignup interface {
	// SignupPapers are the papers that the person creating an organization
	// ticks, for the whole organization; nil when this server does not ask.
	// An httputil.CodedError when it asks but has no list yet.
	SignupPapers(ctx context.Context) ([]storeapi.Paper, error)
	// AcceptPapers records the creator's tick on list, in the sign-up's
	// transaction q; shown is what the page showed. An httputil.CodedError
	// refuses it.
	AcceptPapers(ctx context.Context, q db.Querier, tenantID, userID int64, list []storeapi.Paper, shown []storeapi.AcceptedPaper) ([]storeapi.AcceptedPaper, error)
	// SignUpOrganization asks for the trial; papers is the creator's tick.
	SignUpOrganization(ctx context.Context, tenantID int64, emailDomain, company string, papers []storeapi.AcceptedPaper) (TrialOutcome, error)
}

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

// SetTrialSignup makes a new organization ask the Store for its trial.
func (h *Handler) SetTrialSignup(t TrialSignup) { h.trials = t }

// storeClockSlack is how far the Store's clock, which sets every end, may be
// ahead of this server's without adding a day to DaysLeft.
const storeClockSlack = 5 * time.Minute

// DaysLeft is the days from now to end, an end the Store set: rounded up, at
// least 1.
func DaysLeft(end, now time.Time) int {
	return max(1, int(math.Ceil((end.Sub(now)-storeClockSlack).Hours()/24)))
}

func timeOf(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}
