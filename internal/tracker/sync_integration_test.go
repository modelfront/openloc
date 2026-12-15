package tracker_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/notification"
	"openloc/internal/testutil"
	"openloc/internal/tracker"
	"openloc/pkg/trackerapi"
)

func (f *fixture) sync(t *testing.T) error {
	t.Helper()
	return tracker.NewSyncer(f.svc, notification.NewService(f.q, &notification.RecordingSender{
		Next: &notification.ConsoleSender{}, Outbox: f.outbox}), tracker.NewPoolLocker(f.pool)).Sync(context.Background())
}

func event(t *testing.T, id int64, kind string, orgID, issueID int64, p trackerapi.EventPayload) trackerapi.Event {
	t.Helper()
	p.IssueID = issueID
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return trackerapi.Event{ID: id, Kind: kind, OrgID: orgID, IssueID: issueID, Payload: raw, CreatedAt: time.Now()}
}

// The team's answer reaches the reporter as before: the bell, and an email in
// the issue's thread under the title at filing. A resolve rings the org's
// managers but the reporter. The cursor moves past what was read.
func TestIntegrationTrackerSync_EventsTellTheReporter(t *testing.T) {
	f := newFixture(t)
	pm := testutil.SeedUserWithRole(t, f.q, f.tenant.ID, "pm@test.com", "pw", "project_manager")
	filed := time.Date(2026, 10, 1, 9, 0, 0, 0, time.UTC)
	p := trackerapi.EventPayload{ReporterID: f.reporter.ID, Title: "Export fails (renamed)", SubjectTitle: "Export fails",
		CreatedAt: filed, ActorName: "Dana", Status: "Needs info", Reason: "Which file?"}
	f.fake.AddEvent(event(t, 4, trackerapi.EventIssueUpdated, f.tenant.ID, 21, p))
	f.fake.AddEvent(event(t, 5, trackerapi.EventIssueResolved, f.tenant.ID, 21, p))
	if err := f.sync(t); err != nil {
		t.Fatal(err)
	}
	got := f.bells(t)
	want := []bell{{f.reporter.ID, f.tenant.ID, 21, "issue_updated"}}
	for _, id := range sortedIDs(f.owner.ID, pm.ID) {
		want = append(want, bell{id, f.tenant.ID, 21, "issue_resolved"})
	}
	if !slices.Equal(got, want) {
		t.Errorf("bells = %+v, want %+v", got, want)
	}
	mails := f.outbox.For("rep@test.com")
	if len(mails) != 1 || mails[0].Subject != "Issue #21: Export fails" || !strings.HasPrefix(mails[0].ThreadID, "issue-21-") ||
		!strings.Contains(mails[0].Body, "Which file?") {
		t.Errorf("emails = %+v", mails)
	}
	if n := len(f.outbox.For("own@test.com")); n != 0 {
		t.Errorf("a resolve emailed a manager %d times", n)
	}
	st, err := f.q.GetTrackerClientState(context.Background())
	if err != nil || st.EventsAfter != 5 {
		t.Errorf("cursor = %d (%v), want 5", st.EventsAfter, err)
	}

	// The next run asks after the cursor and tells nobody again.
	if err := f.sync(t); err != nil {
		t.Fatal(err)
	}
	calls := f.fake.CallsTo(http.MethodGet, trackerapi.PathEvents)
	if last := calls[len(calls)-1]; !strings.Contains(last.Query, "after=5") {
		t.Errorf("second read = %q, want after=5", last.Query)
	}
	if n := len(f.bells(t)); n != len(want) {
		t.Errorf("%d bells after a second run, want %d", n, len(want))
	}
}

func sortedIDs(ids ...int64) []int64 { slices.Sort(ids); return ids }

// An event delivered twice tells once.
func TestIntegrationTrackerSync_RepeatedEventTellsOnce(t *testing.T) {
	f := newFixture(t)
	p := trackerapi.EventPayload{ReporterID: f.reporter.ID, Title: "T", SubjectTitle: "T", CreatedAt: time.Now(), Reason: "Hi"}
	e := event(t, 7, trackerapi.EventIssueUpdated, f.tenant.ID, 3, p)
	f.fake.AddEvent(e)
	f.fake.AddEvent(e)
	if err := f.sync(t); err != nil {
		t.Fatal(err)
	}
	if n := len(f.bells(t)); n != 1 {
		t.Errorf("%d bells, want 1", n)
	}
	if n := len(f.outbox.For("rep@test.com")); n != 1 {
		t.Errorf("%d emails, want 1", n)
	}
}

// A reporter who muted issue emails gets the bell only.
func TestIntegrationTrackerSync_MutedReporterGetsTheBellOnly(t *testing.T) {
	f := newFixture(t)
	if _, err := f.q.UpsertNotificationPreferences(context.Background(), db.UpsertNotificationPreferencesParams{
		UserID: f.reporter.ID, EmailAssignment: true, EmailRejection: true, EmailCompletion: true, EmailDeadline: true,
		EmailIssueUpdates: false, EmailComments: true}); err != nil {
		t.Fatal(err)
	}
	f.fake.AddEvent(event(t, 1, trackerapi.EventIssueUpdated, f.tenant.ID, 3,
		trackerapi.EventPayload{ReporterID: f.reporter.ID, Title: "T", SubjectTitle: "T", CreatedAt: time.Now(), Reason: "Hi"}))
	if err := f.sync(t); err != nil {
		t.Fatal(err)
	}
	if n := len(f.bells(t)); n != 1 {
		t.Errorf("%d bells, want 1", n)
	}
	if n := len(f.outbox.For("rep@test.com")); n != 0 {
		t.Errorf("%d emails to a reporter who muted them", n)
	}
}

// An event of an org or a reporter gone from this server tells nobody, and
// never blocks the events after it.
func TestIntegrationTrackerSync_GoneOrgOrReporterIsSkipped(t *testing.T) {
	f := newFixture(t)
	now := time.Now()
	f.fake.AddEvent(event(t, 1, trackerapi.EventIssueUpdated, 999999, 3,
		trackerapi.EventPayload{ReporterID: f.reporter.ID, Title: "T", CreatedAt: now}))
	f.fake.AddEvent(event(t, 2, trackerapi.EventIssueUpdated, f.tenant.ID, 3,
		trackerapi.EventPayload{ReporterID: 999999, Title: "T", CreatedAt: now}))
	f.fake.AddEvent(event(t, 3, trackerapi.EventIssueUpdated, f.tenant.ID, 4,
		trackerapi.EventPayload{ReporterID: f.reporter.ID, Title: "T", CreatedAt: now, Reason: "Hi"}))
	if err := f.sync(t); err != nil {
		t.Fatal(err)
	}
	if got := f.bells(t); len(got) != 1 || got[0].IssueID != 4 {
		t.Errorf("bells = %+v, want only issue 4's", got)
	}
}

// Every path that changes a membership or deletes an org reaches the tracker
// through the outbox, in order: a role change, a member who left, and an org
// deleted, whose own member changes need no call.
func TestIntegrationTrackerSync_MembershipChangesReachTheTracker(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if err := f.q.UpdateMembershipRole(ctx, db.UpdateMembershipRoleParams{UserID: f.reporter.ID, TenantID: f.tenant.ID, Role: "admin"}); err != nil {
		t.Fatal(err)
	}
	if err := f.q.DeleteMembership(ctx, db.DeleteMembershipParams{UserID: f.owner.ID, TenantID: f.tenant.ID}); err != nil {
		t.Fatal(err)
	}
	if err := f.q.DeleteTenant(ctx, f.other.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.sync(t); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range f.fake.Calls() {
		if strings.HasPrefix(c.Path, "/orgs/") {
			got = append(got, c.Method+" "+c.Path+" "+string(c.Body))
		}
	}
	want := []string{
		"PUT " + trackerapi.MemberPath(f.tenant.ID, f.reporter.ID) + ` {"role":"admin"}`,
		"DELETE " + trackerapi.MemberPath(f.tenant.ID, f.owner.ID) + " ",
		"DELETE " + trackerapi.OrgPath(f.other.ID) + " ",
	}
	if !slices.Equal(got, want) {
		t.Errorf("calls = %q, want %q", got, want)
	}
	if rows, err := f.q.ListTrackerOutbox(ctx, db.ListTrackerOutboxParams{MaxRows: 10}); err != nil || len(rows) != 0 {
		t.Errorf("outbox = %+v (%v), want empty", rows, err)
	}
}

// A change the tracker cannot take now waits, in order: a refused key or a
// tracker that is down keeps it for the next run.
func TestIntegrationTrackerSync_ChangesWaitForTheTracker(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if err := f.q.UpdateMembershipRole(ctx, db.UpdateMembershipRoleParams{UserID: f.reporter.ID, TenantID: f.tenant.ID, Role: "admin"}); err != nil {
		t.Fatal(err)
	}
	f.fake.Fail(http.StatusServiceUnavailable)
	if err := f.sync(t); err == nil {
		t.Error("a tracker that is down synced")
	}
	f.fake.Fail(0)
	f.fake.Refuse(trackerapi.ErrRevoked)
	// A refused key is the store connection's state, not a failed run.
	if err := f.sync(t); err != nil {
		t.Errorf("a refused key failed the run: %v", err)
	}
	if rows, err := f.q.ListTrackerOutbox(ctx, db.ListTrackerOutboxParams{MaxRows: 10}); err != nil || len(rows) != 1 {
		t.Fatalf("outbox = %+v (%v), want the change kept", rows, err)
	}
	f.fake.Refuse("")
	if err := f.sync(t); err != nil {
		t.Fatal(err)
	}
	if rows, err := f.q.ListTrackerOutbox(ctx, db.ListTrackerOutboxParams{MaxRows: 10}); err != nil || len(rows) != 0 {
		t.Errorf("outbox = %+v (%v), want it sent", rows, err)
	}
}

// Without tracker access the task does nothing and fails nothing.
func TestIntegrationTrackerSync_OffDoesNothing(t *testing.T) {
	f := newFixture(t)
	if err := f.q.DeleteAppStoreConnection(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := tracker.NewSyncer(f.svc, nil, tracker.NewPoolLocker(f.pool)).HandleSync(context.Background(), tracker.NewSyncTask()); err != nil {
		t.Errorf("HandleSync = %v", err)
	}
	if n := len(f.fake.Calls()); n != 0 {
		t.Errorf("%d calls without store access", n)
	}
}

// A disabled member leaves the tracker's org at once; enabled again, they
// are back with their role. A role change while disabled waits for that.
func TestIntegrationTrackerSync_DisabledMemberLeavesTheTracker(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	exec := func(sql string) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, sql, f.reporter.ID, f.tenant.ID); err != nil {
			t.Fatal(err)
		}
	}
	calls := func() []string {
		var got []string
		for _, c := range f.fake.Calls() {
			if strings.HasPrefix(c.Path, "/orgs/") {
				got = append(got, c.Method+" "+string(c.Body))
			}
		}
		return got
	}
	exec(`UPDATE memberships SET disabled_at = now() WHERE user_id = $1 AND tenant_id = $2`)
	exec(`UPDATE memberships SET role = 'admin' WHERE user_id = $1 AND tenant_id = $2`)
	if err := f.sync(t); err != nil {
		t.Fatal(err)
	}
	if got, want := calls(), []string{"DELETE "}; !slices.Equal(got, want) {
		t.Errorf("after disable: calls = %q, want %q", got, want)
	}
	exec(`UPDATE memberships SET disabled_at = NULL WHERE user_id = $1 AND tenant_id = $2`)
	if err := f.sync(t); err != nil {
		t.Fatal(err)
	}
	if got, want := calls(), []string{"DELETE ", `PUT {"role":"admin"}`}; !slices.Equal(got, want) {
		t.Errorf("after enable: calls = %q, want %q", got, want)
	}
}

// An event tells only a live member of the event's org: a reporter id of
// another org, or a member who is disabled, gets nothing.
func TestIntegrationTrackerSync_RecipientMustBeALiveMember(t *testing.T) {
	f := newFixture(t)
	now := time.Now()
	f.fake.AddEvent(event(t, 1, trackerapi.EventIssueUpdated, f.tenant.ID, 3,
		trackerapi.EventPayload{ReporterID: f.outsider.ID, Title: "T", CreatedAt: now, Reason: "Hi"}))
	if _, err := f.pool.Exec(context.Background(),
		`UPDATE memberships SET disabled_at = now() WHERE user_id = $1 AND tenant_id = $2`, f.reporter.ID, f.tenant.ID); err != nil {
		t.Fatal(err)
	}
	f.fake.AddEvent(event(t, 2, trackerapi.EventIssueUpdated, f.tenant.ID, 4,
		trackerapi.EventPayload{ReporterID: f.reporter.ID, Title: "T", CreatedAt: now, Reason: "Hi"}))
	if err := f.sync(t); err != nil {
		t.Fatal(err)
	}
	if got := f.bells(t); len(got) != 0 {
		t.Errorf("bells = %+v, want none", got)
	}
	if n := len(f.outbox.For("out@test.com")) + len(f.outbox.For("rep@test.com")); n != 0 {
		t.Errorf("%d emails, want none", n)
	}
}
