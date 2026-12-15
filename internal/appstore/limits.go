package appstore

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/planlimit"
	"openloc/pkg/storeapi"
)

// A plan's numbers are counted here for the Usage page, and its storage
// refuses a new file that does not fit (planlimit.Checker). The Store sends
// them with every report answer and they are read from the database at each
// check, so a change needs no restart. A number of 0 is no limit. Words are
// counted from the daily usage rows, so up to a day late; storage is counted
// now.

// Whose plan a limit belongs to.
const (
	ScopeOrganization = "organization"
	ScopeServer       = "server"
)

// A test organization has the same limits on every server, for a UTC month:
// testLimits. Past its processed words or its new human words, new work in
// it stops until the month turns: a new file is refused and bulk machine work
// waits. Its bulk machine words are also counted as they run, since the daily
// rows are a day late. Its words count toward no other plan.
var testLimits = storeapi.Limits{Period: PeriodMonth, ProcessedWords: 100_000, NewHumanWords: 10_000, StorageBytes: 1 << 30}

// PeriodMonth is the period of a test organization's limits: a UTC month.
const PeriodMonth = "month"

// planScope is the plan that counts for an organization: testLimits for a
// test organization, on every server; its own on a server we host and
// share; else the server's.
type planScope struct {
	plan   string
	limits *storeapi.Limits
	// since is the Store's date for the access state: the plan year starts
	// on it and again on each anniversary. nil when the Store gave no date.
	since *time.Time
	// org: the plan is the organization's own.
	org bool
	// test: the organization is a test organization, with testLimits.
	test bool
}

func (p planScope) name() string {
	if p.org {
		return ScopeOrganization
	}
	return ScopeServer
}

// limited: the plan sets at least one limit.
func (p planScope) limited() bool {
	l := p.limits
	return l != nil && (l.ProcessedWords > 0 || l.NewHumanWords > 0 || l.StorageBytes > 0)
}

// planScope reads the plan of tenantID. On a shared server an organization
// with no plan of its own has none: the server's plan covers all its
// organizations.
func (s *Service) planScope(ctx context.Context, tenantID int64, now time.Time) (planScope, error) {
	testOf, err := s.q.GetTenantTestOf(ctx, tenantID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return planScope{}, fmt.Errorf("check for a test organization: %w", err)
	}
	if testOf != nil {
		l := testLimits
		return planScope{limits: &l, org: true, test: true}, nil
	}
	shared, err := s.q.GetSharedOrgAccess(ctx, tenantID)
	switch {
	case err == nil:
		return planScope{plan: shared.Plan, limits: parseLimits(ctx, shared.Limits), since: timePtr(shared.Since.Time, shared.Since.Valid), org: true}, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return planScope{}, fmt.Errorf("get organization access: %w", err)
	}
	a, err := s.access(ctx, now)
	if err != nil {
		return planScope{}, err
	}
	if s.isHosted(a) {
		shares, err := s.q.SharesOrganizations(ctx)
		if err != nil {
			return planScope{}, fmt.Errorf("check shared organizations: %w", err)
		}
		if shares {
			return planScope{}, nil
		}
	}
	if a.conn == nil {
		return planScope{}, nil
	}
	sc := planScope{plan: a.conn.Plan, limits: parseLimits(ctx, a.conn.Limits)}
	if a.latest != nil {
		sc.since = a.latest.Since
	}
	return sc, nil
}

// PlanUsed is what counts against a plan's limits: the words since the
// start of the period (the plan year, or the UTC month for a test
// organization), and the storage now.
type PlanUsed struct {
	NewHumanWords  int64 `json:"new_human_words"`
	ProcessedWords int64 `json:"processed_words"`
	StorageBytes   int64 `json:"storage_bytes"`
}

// yearStart is the start of the plan year that holds now: since, moved on
// by whole years. With no date, or one still to come, it is a year before
// now.
func yearStart(since *time.Time, now time.Time) time.Time {
	if since == nil || since.After(now) {
		return now.AddDate(-1, 0, 0)
	}
	start := since.AddDate(now.Year()-since.Year(), 0, 0)
	if start.After(now) {
		start = since.AddDate(now.Year()-since.Year()-1, 0, 0)
	}
	return start
}

// periodStart is the start of plan p's period that holds now: a UTC month
// for a test organization, else the plan year.
func (p planScope) periodStart(now time.Time) time.Time {
	if p.test {
		return monthStart(now)
	}
	return yearStart(p.since, now)
}

func monthStart(now time.Time) time.Time {
	y, m, _ := now.UTC().Date()
	return time.Date(y, m, 1, 0, 0, 0, 0, time.UTC)
}

// testUsedUp reports whether the test organization of plan p used its
// processed words or its new human words this month.
func testUsedUp(p planScope, used PlanUsed) bool {
	return p.test && (used.ProcessedWords >= p.limits.ProcessedWords || used.NewHumanWords >= p.limits.NewHumanWords)
}

// testUsedUpError is the refusal of new work in a test organization that
// used its words of the month at now.
func testUsedUpError(now time.Time) error {
	return &planlimit.Error{Message: "This test organization used its words for this month (100,000 words, of them up to 10,000 new human words). " +
		"New work in it stops until " + monthStart(now).AddDate(0, 1, 0).Format("January 2") + " (UTC). Your organization is not affected."}
}

// wordsUsed counts the words tenantID's plan p has used since the start of
// its period at now: the organization's own, or the whole server's. It
// returns the first day counted.
func (s *Service) wordsUsed(ctx context.Context, tenantID int64, p planScope, now time.Time) (PlanUsed, time.Time, error) {
	from := utcDay(p.periodStart(now))
	day := pgtype.Date{Time: from, Valid: true}
	if p.org {
		w, err := s.q.SumTenantWordsSince(ctx, db.SumTenantWordsSinceParams{TenantID: tenantID, FromDay: day})
		if err != nil {
			return PlanUsed{}, from, fmt.Errorf("sum organization words: %w", err)
		}
		used := PlanUsed{NewHumanWords: w.NewHumanWords, ProcessedWords: w.ProcessedWords}
		if p.test {
			// The daily rows are a day late: add the bulk machine words
			// counted live on the days they do not hold yet.
			live, err := s.q.SumTestOrgUncountedWords(ctx, db.SumTestOrgUncountedWordsParams{TenantID: &tenantID, FromDay: day})
			if err != nil {
				return PlanUsed{}, from, fmt.Errorf("sum the words counted live: %w", err)
			}
			used.ProcessedWords += live
		}
		return used, from, nil
	}
	w, err := s.q.SumServerWordsSince(ctx, day)
	if err != nil {
		return PlanUsed{}, from, fmt.Errorf("sum server words: %w", err)
	}
	return PlanUsed{NewHumanWords: w.NewHumanWords, ProcessedWords: w.ProcessedWords}, from, nil
}

// planUsed is wordsUsed plus the storage now.
func (s *Service) planUsed(ctx context.Context, tenantID int64, p planScope, now time.Time) (PlanUsed, time.Time, error) {
	u, from, err := s.wordsUsed(ctx, tenantID, p, now)
	if err != nil {
		return u, from, err
	}
	u.StorageBytes, err = s.storageUsed(ctx, tenantID, p)
	return u, from, err
}

// storageUsed is the bytes stored now under tenantID's plan p: the
// organization's own, or the whole server's.
func (s *Service) storageUsed(ctx context.Context, tenantID int64, p planScope) (int64, error) {
	if p.org {
		n, err := s.q.GetTenantStorageBytes(ctx, tenantID)
		if err != nil {
			return 0, fmt.Errorf("sum organization storage: %w", err)
		}
		return n, nil
	}
	n, err := s.q.GetServerStorageBytes(ctx)
	if err != nil {
		return 0, fmt.Errorf("sum server storage: %w", err)
	}
	return n, nil
}

// NewFile refuses a new file of size bytes when it would put the stored
// bytes over the storage of the plan (a vendor org: its client's plan). The
// word numbers of a plan refuse nothing, but those of a test organization do.
func (s *Service) NewFile(ctx context.Context, tenantID, size int64) error {
	planTenant, err := s.q.GetPlanTenant(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("find the organization's plan: %w", err)
	}
	now := time.Now()
	p, err := s.planScope(ctx, planTenant, now)
	if err != nil || p.limits == nil || p.limits.StorageBytes <= 0 {
		return err
	}
	if p.test {
		words, _, err := s.wordsUsed(ctx, planTenant, p, now)
		if err != nil {
			return err
		}
		if testUsedUp(p, words) {
			return testUsedUpError(now)
		}
	}
	used, err := s.storageUsed(ctx, planTenant, p)
	if err != nil {
		return err
	}
	if used+size <= p.limits.StorageBytes {
		return nil
	}
	if p.test {
		return &planlimit.Error{Message: "This test organization has no room left for this file in its 1 GB of storage, so the file cannot be added. Deleting projects frees storage."}
	}
	subject, contact := "This server", "licensing@modelfront.com"
	if p.org {
		subject, contact = "This organization", "support@openloc.com"
	}
	return &planlimit.Error{Message: subject + " has no room left for this file in the storage of its plan, so the file cannot be added. Deleting projects frees storage. An owner or admin sees the numbers on the organization's Usage page. To get more storage, write to " + contact + "."}
}
