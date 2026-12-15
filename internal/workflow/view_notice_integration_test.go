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

// A filtered view's linguist hears once, about their own created tasks, not
// about every joined file: ling1 holds the repetitions and the rest of the
// three files (2 tasks), ling2 the TM task (1 task). Giving ling2 another
// task of the view later tells them about that 1 task.
func TestIntegrationViewAssignmentNotice(t *testing.T) {
	f := newViewFixture(t, "view-notice")
	router, _ := apptest.NewTestRouterWithNotifications(f.pool, nil, nil)
	f.router = router
	rec := testutil.DoRequestWithRole(t, f.router, "POST", f.viewsPath(), map[string]any{
		"task_ids": f.translate[:],
		"tasks": []map[string]any{
			{"kind": "repetitions", "assigned_to": f.ling1},
			{"kind": "tm_match", "min_match": 99, "max_match": 101, "assigned_to": f.ling2},
		},
		"rest": map[string]any{"assigned_to": f.ling1},
	}, f.owner, f.tenantID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data viewJSON `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)

	bells := func(userID int64) []db.Notification {
		rows, err := f.q.ListNotifications(context.Background(), db.ListNotificationsParams{UserID: userID, TenantID: f.tenantID, PageLimit: 100})
		if err != nil {
			t.Fatalf("ListNotifications: %v", err)
		}
		return rows
	}
	wait := func(userID int64, n int, want string) {
		t.Helper()
		testutil.WaitFor(t, func() bool { return len(bells(userID)) >= n }, fmt.Sprintf("notification %d", n))
		got := bells(userID)
		if len(got) != n || got[0].Subject != want {
			subjects := []string{}
			for _, b := range got {
				subjects = append(subjects, b.Subject)
			}
			t.Fatalf("notices = %q, want %d, the newest %q", subjects, n, want)
		}
	}
	wait(f.ling1, 1, "You've been assigned 2 tasks in a view of view-notice project")
	wait(f.ling2, 1, "You've been assigned 1 task in a view of view-notice project")

	reps := taskOf(t, resp.Data, "repetitions")
	code, body := f.as(t, f.owner, auth.RoleOwner, "PATCH", f.taskPath(resp.Data.ID, reps.ID, ""), map[string]any{"assigned_to": f.ling2})
	if code != http.StatusOK {
		t.Fatalf("give the repetitions to ling2 = %d: %s", code, body)
	}
	wait(f.ling2, 2, "You've been assigned 1 task in a view of view-notice project")
}
