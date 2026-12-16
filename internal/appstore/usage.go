package appstore

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"openloc/internal/ai"
	db "openloc/internal/database/sqlcgen"
	"openloc/pkg/storeapi"
)

// usageSettle is how long a UTC day must be over before it is recorded and
// reported. History and portal rows carry their transaction's start time, so
// a transaction that starts before midnight can commit just after it.
const usageSettle = time.Hour

// reportDay is the start of the newest UTC day that has been over for
// usageSettle: the day the report counts as its last day.
func reportDay(now time.Time) time.Time {
	return utcDay(now.Add(-usageSettle)).AddDate(0, 0, -1)
}

// recordUsage writes the words of every settled UTC day not recorded yet, up
// to reportDay: from the day after the newest recorded day, or reportDay
// itself when none is. A server that was down for a day loses no day, and a
// second run for the same report day writes nothing.
func (s *Service) recordUsage(ctx context.Context, now time.Time) error {
	from := reportDay(now)
	to := from.AddDate(0, 0, 1)
	newest, err := s.q.GetNewestAppStoreUsageDay(ctx)
	if err != nil {
		return fmt.Errorf("newest usage day: %w", err)
	}
	if newest.Valid {
		from = newest.Time.AddDate(0, 0, 1)
	}
	if !from.Before(to) {
		return nil
	}
	shared, err := s.shared(ctx)
	if err != nil {
		return err
	}
	if err := s.q.RecordAppStoreUsage(ctx, db.RecordAppStoreUsageParams{FromAt: ts(from), ToAt: ts(to), Providers: ai.LLMProviders, Shared: shared}); err != nil {
		return fmt.Errorf("record usage: %w", err)
	}
	return nil
}

// fitRequest cuts the report to the store's limits: the first maxOrgs
// organizations, then fewer from the end while the request is over maxBytes.
// OrganizationCount keeps the real number.
func fitRequest(req storeapi.HeartbeatRequest, maxOrgs, maxBytes int) (storeapi.HeartbeatRequest, error) {
	orgs := req.Report.Organizations
	if len(orgs) > maxOrgs {
		orgs = orgs[:maxOrgs]
	}
	for {
		req.Report.Organizations = orgs
		body, err := json.Marshal(req)
		if err != nil {
			return req, fmt.Errorf("marshal report: %w", err)
		}
		over := len(body) - maxBytes
		if over <= 0 || len(orgs) == 0 {
			return req, nil
		}
		// Drop from the end until the dropped organizations (each with its
		// comma) cover the excess, then measure again.
		for over > 0 && len(orgs) > 0 {
			one, err := json.Marshal(orgs[len(orgs)-1])
			if err != nil {
				return req, fmt.Errorf("marshal organization: %w", err)
			}
			over -= len(one) + 1
			orgs = orgs[:len(orgs)-1]
		}
	}
}

// reportName is an organization's name as the report sends it: a word that
// looks like an email address (text, "@", a dot after it) becomes the part
// after "@", and the name is cut to MaxReportText bytes.
func reportName(name string) string {
	words := strings.Fields(name)
	for i, w := range words {
		if at := strings.LastIndex(w, "@"); at > 0 && strings.Contains(w[at+1:], ".") {
			words[i] = w[at+1:]
		}
	}
	return cutText(strings.Join(words, " "), storeapi.MaxReportText)
}
