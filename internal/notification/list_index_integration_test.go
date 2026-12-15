package notification_test

import (
	"testing"

	"openloc/internal/testutil"
)

const (
	listIndexHistory = 500 // notifications of the member who pages
	listIndexUnread  = 100 // of the member's own, the unread ones (every 5th)
	listIndexPage    = 50  // the Notifications page's page size
)

// A page of a member's notifications, all or unread only, reads about one
// page of rows from an index in id order, not every notification the member
// or the table holds. The first page and a later one (after a cursor) both.
func TestIntegrationListNotifications_PageReadsOnlyThePage(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	tenant := testutil.SeedTenant(t, q, "NotifIndexCorp")
	member := testutil.SeedUser(t, q, tenant.ID, "member@test.com", "password")
	other := testutil.SeedUser(t, q, tenant.ID, "other@test.com", "password")

	// The member's notifications come between many of others', as in an
	// organization where the member gets one in 50; every 5th of the
	// member's own is unread.
	testutil.Exec(t, pool, `INSERT INTO notifications (tenant_id, user_id, event_type, subject, body_preview, reference_type, reference_id, emailed, read)
		SELECT $1, CASE WHEN g % 50 = 0 THEN $2::bigint ELSE $3::bigint END, 'assignment', 'Notice ' || g, '', 'job', 0, false,
		       g % 250 <> 0
		FROM generate_series(1, $4::int) g`, tenant.ID, member.ID, other.ID, 50*listIndexHistory)
	testutil.Exec(t, pool, `ANALYZE notifications`)

	var midCursor int64
	if err := pool.QueryRow(t.Context(),
		`SELECT id FROM notifications WHERE user_id = $1 ORDER BY id DESC OFFSET $2 LIMIT 1`,
		member.ID, listIndexHistory/4).Scan(&midCursor); err != nil {
		t.Fatalf("pick a cursor: %v", err)
	}

	for _, tc := range []struct {
		query string
		want  float64
	}{
		{"ListNotifications", listIndexPage},
		{"ListUnreadNotifications", listIndexPage},
	} {
		sql := testutil.GeneratedSQL(t, tc.query)
		for _, cursor := range []int64{0, midCursor} {
			// user_id, tenant_id, cursor, page_limit.
			plan := testutil.ExplainAnalyze(t, pool, sql, member.ID, tenant.ID, cursor, int32(listIndexPage))
			if got := plan.RowsRead("notifications"); got != tc.want {
				t.Errorf("%s (cursor %d): returned %.0f rows, want %.0f", tc.query, cursor, got, tc.want)
			}
			if scanned := plan.RowsScanned("notifications"); scanned > 10*listIndexPage {
				t.Errorf("%s (cursor %d): scanned %.0f notifications for a page of %d (member has %d, %d unread)",
					tc.query, cursor, scanned, listIndexPage, listIndexHistory, listIndexUnread)
			}
		}
	}
}
