package appstore

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/planlimit"
	"openloc/pkg/storeapi"
)

// A plan past its processed words is not blocked. Its bulk machine work
// (machine pre-translation, AI steps) runs on an allowance of words a day,
// and what does not fit waits for the next day. A day is a UTC day. The words
// are counted as the work runs (plan_day_words), because the daily usage rows
// are a day late.

// DefaultProcessedWordsPerDayOver is the day's allowance when the Store
// sends none.
const DefaultProcessedWordsPerDayOver = 5000

// DayAllowance is the day's allowance of a plan past its processed words.
type DayAllowance struct {
	// Used is the bulk machine words that ran today, in UTC.
	Used int64 `json:"used"`
	// Allowed is the words a day that run before the rest waits.
	Allowed int64 `json:"allowed"`
}

// dayAllowed is the words a day limits l allows past the processed words.
func dayAllowed(l *storeapi.Limits) int64 {
	if l.ProcessedWordsPerDayOver > 0 {
		return l.ProcessedWordsPerDayOver
	}
	return DefaultProcessedWordsPerDayOver
}

// pastProcessedWords reports whether plan p has a number for processed
// words and used counts at least that many.
func pastProcessedWords(p planScope, used PlanUsed) bool {
	return p.limits != nil && p.limits.ProcessedWords > 0 && used.ProcessedWords >= p.limits.ProcessedWords
}

// dayKey is the plan_day_words tenant of plan p: the organization, or nil
// for the server's plan.
func dayKey(p planScope, tenantID int64) *int64 {
	if p.org {
		return &tenantID
	}
	return nil
}

func dbDay(t time.Time) pgtype.Date { return pgtype.Date{Time: utcDay(t), Valid: true} }

// dayAllowance is what plan p of tenantID ran today against its allowance.
func (s *Service) dayAllowance(ctx context.Context, tenantID int64, p planScope, now time.Time) (*DayAllowance, error) {
	used, err := s.q.GetPlanDayWords(ctx, db.GetPlanDayWordsParams{Day: dbDay(now), TenantID: dayKey(p, tenantID)})
	if err != nil {
		return nil, fmt.Errorf("read the day's words: %w", err)
	}
	return &DayAllowance{Used: used, Allowed: dayAllowed(p.limits)}, nil
}

// BulkWords implements planlimit.Allowance: the day's allowance of
// tenantID's plan (a vendor org: its client's) once the plan is past its
// processed words.
func (s *Service) BulkWords(ctx context.Context, tenantID int64) (planlimit.DayWords, error) {
	return s.bulkWords(ctx, tenantID, time.Now)
}

// bulkWords is BulkWords on the clock now.
func (s *Service) bulkWords(ctx context.Context, tenantID int64, now func() time.Time) (planlimit.DayWords, error) {
	planTenant, err := s.q.GetPlanTenant(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("find the organization's plan: %w", err)
	}
	at := now()
	p, err := s.planScope(ctx, planTenant, at)
	if err != nil || p.limits == nil || p.limits.ProcessedWords <= 0 {
		return nil, err
	}
	used, _, err := s.wordsUsed(ctx, planTenant, p, at)
	if err != nil {
		return nil, err
	}
	if p.test {
		// Today's count may go on by the words left of the month. used holds
		// today's count already, so every run of the day gets the same line.
		// A run that goes past UTC midnight may take its line again on the new
		// day: at most one line more, then the next run counts the month right.
		// A chunk taken before midnight that fails after it is given back on the
		// new day's row (never below 0), so it may stay counted (the safe side).
		today, err := s.q.GetPlanDayWords(ctx, db.GetPlanDayWordsParams{Day: dbDay(at), TenantID: &planTenant})
		if err != nil {
			return nil, fmt.Errorf("read the day's words: %w", err)
		}
		allowed := max(today+p.limits.ProcessedWords-used.ProcessedWords, 0)
		if testUsedUp(p, used) {
			allowed = 0
		}
		return dayWords{q: s.q, tenantID: &planTenant, allowed: allowed, now: now}, nil
	}
	if !pastProcessedWords(p, used) {
		return nil, nil
	}
	return dayWords{q: s.q, tenantID: dayKey(p, planTenant), allowed: dayAllowed(p.limits), now: now}, nil
}

// dayWords counts against one plan's allowance, on the UTC day of each call.
// A test organization's allowance is the words left of its month.
type dayWords struct {
	q        db.Querier
	tenantID *int64
	allowed  int64
	now      func() time.Time
}

func (d dayWords) Take(ctx context.Context, words int64) (bool, error) {
	if d.allowed <= 0 {
		return false, nil
	}
	_, err := d.q.TakePlanDayWords(ctx, db.TakePlanDayWordsParams{
		Day: dbDay(d.now()), TenantID: d.tenantID, Words: words, Allowance: d.allowed,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("count the day's words: %w", err)
	}
	return true, nil
}

func (d dayWords) HasRoom(ctx context.Context) (bool, error) {
	used, err := d.q.GetPlanDayWords(ctx, db.GetPlanDayWordsParams{Day: dbDay(d.now()), TenantID: d.tenantID})
	if err != nil {
		return false, fmt.Errorf("read the day's words: %w", err)
	}
	return used < d.allowed, nil
}

func (d dayWords) GiveBack(ctx context.Context, words int64) {
	err := d.q.GivePlanDayWordsBack(ctx, db.GivePlanDayWordsBackParams{Day: dbDay(d.now()), TenantID: d.tenantID, Words: words})
	if err != nil {
		logging.Warn(ctx, err, "could not give the day's words back", "plan-day-words-give-back-failed")
	}
}
