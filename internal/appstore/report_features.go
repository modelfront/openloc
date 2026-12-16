package appstore

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/ai"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/featureuse"
	"openloc/internal/logging"
	"openloc/pkg/storeapi"
)

// addFeatureUse adds to each listed organization whose feature use the
// server counts (always on a shared server, else while the organization's
// setting is on) its feature use and active users on the usage day, its
// first steps, and its step counts on the usage day and in total. Counts and
// UTC days only. Any other organization gets none of it.
func (s *Service) addFeatureUse(ctx context.Context, orgs []storeapi.ReportOrganization, dayStart time.Time) error {
	shared, err := s.shared(ctx)
	if err != nil {
		return err
	}
	dayEnd := dayStart.AddDate(0, 0, 1)
	day := pgtype.Date{Time: dayStart, Valid: true}
	steps, err := s.q.ListReportSteps(ctx, db.ListReportStepsParams{Day: day, Providers: ai.LLMProviders})
	if err != nil {
		return fmt.Errorf("list steps: %w", err)
	}
	byID := make(map[int64]*storeapi.ReportOrganization, len(orgs))
	for i := range orgs {
		id, err := strconv.ParseInt(orgs[i].ID, 10, 64)
		if err != nil {
			return fmt.Errorf("organization id %q: %w", orgs[i].ID, err)
		}
		byID[id] = &orgs[i]
	}
	counted := make(map[int64]*storeapi.ReportOrganization, len(steps))
	for _, r := range steps {
		if o := byID[r.TenantID]; o != nil && (shared || r.Send) {
			counted[r.TenantID] = o
		}
	}
	if len(counted) == 0 {
		return nil
	}
	uses, err := s.q.ListReportFeatureUses(ctx, db.ListReportFeatureUsesParams{
		Day: day, McpFeature: featureuse.MCP, DayStart: ts(dayStart), DayEnd: ts(dayEnd)})
	if err != nil {
		return fmt.Errorf("list feature use: %w", err)
	}
	active, err := s.q.ListReportActiveUsers(ctx, db.ListReportActiveUsersParams{Day: day, DayStart: ts(dayStart), DayEnd: ts(dayEnd)})
	if err != nil {
		return fmt.Errorf("count active users: %w", err)
	}

	// Every query answered: only now do the organizations get the fields, so
	// a failure leaves all of them out.
	for _, r := range steps {
		if o := counted[r.TenantID]; o != nil {
			o.FirstSteps = firstSteps(r)
			o.StepsLastDay = stepCounts(r.ConfirmedDay, r.AiKeysDay, r.InvitesDay)
			o.StepsTotal = stepCounts(r.ConfirmedTotal, r.AiKeysTotal, r.InvitesTotal)
		}
	}
	for _, u := range uses {
		o := counted[u.TenantID]
		if o == nil {
			continue
		}
		if o.FeatureUses == nil {
			o.FeatureUses = map[string]int64{}
		}
		o.FeatureUses[u.Feature] += u.Uses
	}
	for _, a := range active {
		if o := counted[a.TenantID]; o != nil {
			o.ActiveUsers = a.Users
		}
	}
	return nil
}

// firstSteps is an organization's first steps as UTC days, nil when it took
// none.
func firstSteps(r db.ListReportStepsRow) *storeapi.FirstSteps {
	f := storeapi.FirstSteps{
		Project: dayOf(r.FirstProjectAt), File: dayOf(r.FirstFileAt), AIKey: dayOf(r.FirstAiKeyAt), Invite: dayOf(r.FirstInviteAt),
	}
	if r.FirstConfirmedDay.Valid {
		f.ConfirmedSegment = r.FirstConfirmedDay.Time.Format(time.DateOnly)
	}
	if f == (storeapi.FirstSteps{}) {
		return nil
	}
	return &f
}

// stepCounts is the three counts, nil when all are 0.
func stepCounts(confirmed, aiKeys, invites int64) *storeapi.StepCounts {
	if confirmed == 0 && aiKeys == 0 && invites == 0 {
		return nil
	}
	return &storeapi.StepCounts{ConfirmedSegments: confirmed, AIKeys: aiKeys, Invites: invites}
}

// dayOf is t's UTC day, "" when t is not set.
func dayOf(t pgtype.Timestamptz) string {
	if !t.Valid {
		return ""
	}
	return t.Time.UTC().Format(time.DateOnly)
}

// forgetActiveUsersBefore deletes the active people of the days before day:
// at each report, those of the days before the day before its usage day,
// and once the Store took a report, also those of the day before it. A
// failure only logs: the next run deletes them.
func (s *Service) forgetActiveUsersBefore(ctx context.Context, day time.Time) {
	if err := s.q.DeleteActiveUsersBefore(ctx, pgtype.Date{Time: day, Valid: true}); err != nil {
		logging.Warn(ctx, err, "old active users not deleted", "app-store-active-users-cleanup-failed")
	}
}
