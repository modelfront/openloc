package appstore

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/pkg/storeapi"
)

// usagePath is the Usage page in the app.
const usagePath = "/org/usage"

// usageMonths is how many months the Usage page shows, this one included.
const usageMonths = 12

// Usage is an organization's Usage page: the numbers the report sends the
// store, per month.
type Usage struct {
	// Months are oldest first; a month with no recorded day is left out.
	Months []UsageMonth `json:"months"`
	// CountedThrough is the newest day counted, "YYYY-MM-DD" in UTC; "" when
	// no day is counted yet.
	CountedThrough string `json:"counted_through"`
	// Plan is the Store's plan of the organization (on a server we host and
	// share) or of the server; "" when there is none.
	Plan string `json:"plan"`
	// Limits are the plan's numbers; nil when it has none. A full storage
	// refuses a new file. Past the processed words, bulk machine work runs
	// on Today's allowance. The new human words are only shown.
	Limits *storeapi.Limits `json:"limits,omitempty"`
	// Used is what counts against Limits: the words since PeriodStart and the
	// storage now. Nil when the plan sets no limit.
	Used *PlanUsed `json:"used,omitempty"`
	// PeriodStart is the first day of the plan year (a test organization:
	// of the month), "YYYY-MM-DD" in UTC.
	PeriodStart string `json:"period_start,omitempty"`
	// LimitsScope says whose use counts: ScopeOrganization, or ScopeServer
	// for all the organizations of the server together.
	LimitsScope string `json:"limits_scope,omitempty"`
	// Today is the day's allowance of bulk machine words; nil while the plan
	// is within its processed words.
	Today *DayAllowance `json:"today,omitempty"`
}

// UsageMonth is one UTC month: its words, and the storage of its newest day.
type UsageMonth struct {
	// Month is "YYYY-MM".
	Month          string `json:"month"`
	NewHumanWords  int64  `json:"new_human_words"`
	ProcessedWords int64  `json:"processed_words"`
	StorageBytes   int64  `json:"storage_bytes"`
}

// OrgUsage is the Usage page of tenantID at now.
func (s *Service) OrgUsage(ctx context.Context, tenantID int64, now time.Time) (Usage, error) {
	y, m, _ := now.UTC().Date()
	from := time.Date(y, m, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1-usageMonths, 0)
	rows, err := s.q.ListTenantUsageMonths(ctx, db.ListTenantUsageMonthsParams{TenantID: tenantID, FromDay: pgtype.Date{Time: from, Valid: true}})
	if err != nil {
		return Usage{}, fmt.Errorf("list usage months: %w", err)
	}
	out := Usage{Months: make([]UsageMonth, len(rows))}
	for i, r := range rows {
		out.Months[i] = UsageMonth{Month: r.Month, NewHumanWords: r.NewHumanWords, ProcessedWords: r.ProcessedWords, StorageBytes: r.StorageBytes}
		out.CountedThrough = r.LastDay.Time.Format(time.DateOnly)
	}
	p, err := s.planScope(ctx, tenantID, now)
	if err != nil {
		return Usage{}, err
	}
	out.Plan, out.Limits = p.plan, p.limits
	if !p.limited() {
		return out, nil
	}
	used, from, err := s.planUsed(ctx, tenantID, p, now)
	if err != nil {
		return Usage{}, err
	}
	out.Used, out.PeriodStart, out.LimitsScope = &used, from.Format(time.DateOnly), p.name()
	if !p.test && pastProcessedWords(p, used) {
		if out.Today, err = s.dayAllowance(ctx, tenantID, p, now); err != nil {
			return Usage{}, err
		}
	}
	return out, nil
}

// limitsJSON is a plan's limits as stored; nil when there are none.
func limitsJSON(l *storeapi.Limits) []byte {
	if l == nil {
		return nil
	}
	data, err := json.Marshal(l)
	if err != nil {
		return nil // a struct of strings and numbers always marshals
	}
	return data
}

// parseLimits reads stored limits; nil when there are none or they do not
// read, which only hides them on the Usage page.
func parseLimits(ctx context.Context, data []byte) *storeapi.Limits {
	if data == nil {
		return nil
	}
	var l storeapi.Limits
	if err := json.Unmarshal(data, &l); err != nil {
		logging.Warn(ctx, err, "stored plan limits do not read", "app-store-limits-unreadable")
		return nil
	}
	return &l
}

// UsageHandler serves GET /api/org/usage, for owners and admins.
type UsageHandler struct{ svc *Service }

// NewUsageHandler returns a UsageHandler.
func NewUsageHandler(svc *Service) *UsageHandler { return &UsageHandler{svc: svc} }

// HandleGet returns the caller's organization's Usage page.
func (h *UsageHandler) HandleGet(w http.ResponseWriter, r *http.Request) {
	u, err := h.svc.OrgUsage(r.Context(), auth.TenantIDFromContext(r.Context()), time.Now())
	if err != nil {
		logging.Error(r.Context(), err, "load organization usage", "org-usage-failed")
		httputil.ServerError(w, "load", "usage")
		return
	}
	httputil.Data(w, u)
}
