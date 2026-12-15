package workflow_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// The heads-up and the grouped notice follow the org's Task assignment rule
// and the person's assignment email setting, like the assignment notice.
func TestIntegrationAssignmentNoticeRules(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router, outbox := apptest.NewTestRouterWithNotifications(pool, nil, nil)

	ownerID, tenantID := testutil.RegisterUser(t, q, "assign-rules")
	ling := testutil.SeedUserWithRole(t, q, tenantID, "ling@assign-rules.test", "pass123", auth.RoleLinguist)
	testutil.SeedLanguagePair(t, q, tenantID, ling.ID, "en", "es")

	bells := func() []db.Notification {
		t.Helper()
		rows, err := q.ListNotifications(ctx, db.ListNotificationsParams{UserID: ling.ID, TenantID: tenantID, PageLimit: 100})
		if err != nil {
			t.Fatalf("ListNotifications: %v", err)
		}
		return rows
	}
	// assignLater gives the linguist a job's later step on its own, then two
	// tasks of another project in one request: a heads-up and a grouped notice.
	assignLater := func(name string) {
		t.Helper()
		one := seedAssignJob(t, q, tenantID, name+"-one")
		rec := testutil.DoRequest(t, router, "POST", fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", one.jobID, one.review),
			map[string]any{"user_id": ling.ID}, ownerID, tenantID)
		testutil.AssertStatus(t, rec, http.StatusOK)
		bulk := seedAssignJob(t, q, tenantID, name+"-bulk")
		rec = testutil.DoRequest(t, router, "POST", fmt.Sprintf("/api/projects/%d/tasks/assign", bulk.projectID),
			map[string]any{"task_ids": []int64{bulk.translation, bulk.review}, "user_id": ling.ID}, ownerID, tenantID)
		testutil.AssertStatus(t, rec, http.StatusOK)
	}
	setOrgRule := func(on bool) {
		t.Helper()
		if _, err := q.UpsertOrgNotificationRules(ctx, db.UpsertOrgNotificationRulesParams{
			TenantID: tenantID, NotifyAssignment: on, NotifyRejection: true, NotifyCompletion: true, NotifyDeadline: true,
		}); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("the org's Task assignment rule off: no notice at all", func(t *testing.T) {
		setOrgRule(false)
		assignLater("rule-off")
		testutil.Settle()
		if got := bells(); len(got) != 0 {
			t.Fatalf("the rule is off and the linguist got %d notifications: %+v", len(got), got)
		}
		if got := outbox.For(ling.Email); len(got) != 0 {
			t.Fatalf("the rule is off and the linguist got %d emails", len(got))
		}
	})

	t.Run("the person's assignment email off: bell only", func(t *testing.T) {
		setOrgRule(true)
		if _, err := q.UpsertNotificationPreferences(ctx, db.UpsertNotificationPreferencesParams{
			UserID: ling.ID, EmailAssignment: false, EmailRejection: true, EmailCompletion: true, EmailDeadline: true, EmailIssueUpdates: true,
		}); err != nil {
			t.Fatal(err)
		}
		assignLater("mute")
		testutil.WaitFor(t, func() bool { return len(bells()) >= 2 }, "two notices")
		testutil.Settle()
		got := bells()
		types := map[string]bool{}
		for _, n := range got {
			types[n.EventType] = true
		}
		if len(got) != 2 || !types["assignment_upcoming"] || !types["tasks_assigned"] {
			t.Fatalf("notices = %+v, want one heads-up and one grouped notice", got)
		}
		if emails := outbox.For(ling.Email); len(emails) != 0 {
			t.Fatalf("assignment emails are off and the linguist got %d", len(emails))
		}
	})
}
