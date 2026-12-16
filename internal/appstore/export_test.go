package appstore

import (
	"context"
	"time"

	"openloc/internal/planlimit"
	"openloc/pkg/storeapi"
)

// RecordUsage runs the usage step of the heartbeat as if it were now.
func (s *Service) RecordUsage(ctx context.Context, now time.Time) error {
	return s.recordUsage(ctx, now)
}

// ReportDay is the day a report made at now counts as its last day.
func ReportDay(now time.Time) time.Time { return reportDay(now) }

// YearStart is the start of the plan year that holds now.
func YearStart(since *time.Time, now time.Time) time.Time { return yearStart(since, now) }

// BulkWordsAt is BulkWords as if it were now, also for the takes.
func (s *Service) BulkWordsAt(ctx context.Context, tenantID int64, now time.Time) (planlimit.DayWords, error) {
	return s.bulkWords(ctx, tenantID, func() time.Time { return now })
}

// RetrySignupsUpTo is RetrySignups with a batch of max organizations.
func (s *Service) RetrySignupsUpTo(ctx context.Context, max int32) error {
	return s.retrySignups(ctx, max)
}

// SignupPapersAt is SignupPapers as if it were now.
func (s *Service) SignupPapersAt(ctx context.Context, now time.Time) ([]storeapi.Paper, error) {
	return s.signupPapers(ctx, now)
}

// SetHeartbeatNow makes the heartbeat run as if it were now().
func (s *Service) SetHeartbeatNow(now func() time.Time) { s.now = now }
