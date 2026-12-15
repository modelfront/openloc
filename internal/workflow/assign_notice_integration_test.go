package workflow_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// Assigning a person to a task tells them: a task in progress at once, a task
// whose step waits for an earlier one as a heads-up, followed by a "ready to
// start" notice when the step before it is done. Several tasks of a project
// given in one write make one grouped notice.

// assignJob is a job of a project with Translation (in progress) → Review
// (pending, due).
type assignJob struct {
	projectID   int64
	profileID   int64
	fileID      int64
	jobID       int64
	translation int64
	review      int64
}

var reviewDue = time.Date(2031, 3, 4, 15, 30, 0, 0, time.UTC)

func seedAssignJob(t *testing.T, q db.Querier, tenantID int64, name string) assignJob {
	t.Helper()
	project := testutil.SeedProject(t, q, tenantID, name, "en", []string{"es"})
	file := testutil.SeedFile(t, q, project.ID, name+".txt", db.FileFormatTxt)
	job := testutil.SeedJob(t, q, file.ID, "es")
	ids := testutil.SeedWorkflow(t, q, project.SettingsProfileID, job.ID,
		testutil.WorkflowStepSpec{Name: "Translation", StepType: "human", Status: "in_progress"},
		testutil.WorkflowStepSpec{Name: "Review", StepType: "human", Deadline: reviewDue},
	)
	return assignJob{projectID: project.ID, profileID: project.SettingsProfileID, fileID: file.ID, jobID: job.ID, translation: ids[0], review: ids[1]}
}

func TestIntegrationAssignmentNotices(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router, outbox := apptest.NewTestRouterWithNotifications(pool, nil, nil)

	ownerID, tenantID := testutil.RegisterUser(t, q, "assign-notice")
	ling := testutil.SeedUserWithRole(t, q, tenantID, "ling@assign-notice.test", "pass123", auth.RoleLinguist)
	testutil.SeedLanguagePair(t, q, tenantID, ling.ID, "en", "es")

	bells := func(userID int64) []db.Notification {
		t.Helper()
		rows, err := q.ListNotifications(ctx, db.ListNotificationsParams{UserID: userID, TenantID: tenantID, PageLimit: 100})
		if err != nil {
			t.Fatalf("ListNotifications: %v", err)
		}
		return rows
	}
	// waitBells waits for the user's n-th notification and returns them all,
	// newest first.
	waitBells := func(userID int64, n int) []db.Notification {
		t.Helper()
		testutil.WaitFor(t, func() bool { return len(bells(userID)) >= n }, fmt.Sprintf("notification %d", n))
		got := bells(userID)
		if len(got) != n {
			t.Fatalf("want %d notifications, got %d: %+v", n, len(got), got)
		}
		return got
	}
	assignStep := func(jobID, stepID, userID int64) {
		t.Helper()
		rec := testutil.DoRequest(t, router, "POST", fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", jobID, stepID),
			map[string]any{"user_id": userID}, ownerID, tenantID)
		testutil.AssertStatus(t, rec, http.StatusOK)
	}

	var count int
	t.Run("a later step gets a heads-up, then a ready notice when the step before it is done", func(t *testing.T) {
		j := seedAssignJob(t, q, tenantID, "heads-up")
		assignStep(j.jobID, j.review, ling.ID)
		count++
		n := waitBells(ling.ID, count)[0]
		if n.EventType != "assignment_upcoming" {
			t.Fatalf("event = %q, want assignment_upcoming", n.EventType)
		}
		if n.Subject != "Coming up: Review — heads-up.txt (es)" {
			t.Errorf("subject = %q", n.Subject)
		}
		for _, want := range []string{"due Mar 4, 2031 3:30 PM UTC", "It starts once Translation is done."} {
			if !strings.Contains(n.BodyPreview, want) {
				t.Errorf("preview %q lacks %q", n.BodyPreview, want)
			}
		}
		testutil.WaitFor(t, func() bool { return len(outbox.For(ling.Email)) >= 1 }, "heads-up email")

		// Assigning the same person again tells nobody.
		assignStep(j.jobID, j.review, ling.ID)

		advanceWith(t, router, j.jobID, map[string]any{}, ownerID, tenantID)
		count++
		n = waitBells(ling.ID, count)[0]
		if n.EventType != "assignment" || n.Subject != "Ready to start: Review — heads-up.txt (es)" {
			t.Fatalf("ready notice = %q %q", n.EventType, n.Subject)
		}
		if !strings.HasPrefix(n.BodyPreview, "Translation is done.") || !strings.Contains(n.BodyPreview, "Due Mar 4, 2031 3:30 PM UTC.") {
			t.Errorf("ready preview = %q", n.BodyPreview)
		}
	})

	t.Run("a task in progress is an assignment at once; one given to yourself tells nobody", func(t *testing.T) {
		j := seedAssignJob(t, q, tenantID, "now")
		assignStep(j.jobID, j.translation, ownerID)
		assignStep(j.jobID, j.translation, ling.ID)
		count++
		n := waitBells(ling.ID, count)[0]
		if n.EventType != "assignment" || n.Subject != "You've been assigned to Translation — now.txt (es)" {
			t.Fatalf("notice = %q %q", n.EventType, n.Subject)
		}
		testutil.Settle()
		if got := bells(ownerID); len(got) != 0 {
			t.Errorf("the owner assigned themself and got %d notifications", len(got))
		}
	})

	t.Run("the job's Assign tells the person once", func(t *testing.T) {
		j := seedAssignJob(t, q, tenantID, "job-assign")
		assignJobTo := func() {
			t.Helper()
			rec := testutil.DoRequest(t, router, "POST", fmt.Sprintf("/api/jobs/%d/assign", j.jobID),
				map[string]any{"user_id": ling.ID}, ownerID, tenantID)
			testutil.AssertStatus(t, rec, http.StatusOK)
		}
		assignJobTo()
		count++
		n := waitBells(ling.ID, count)[0]
		if n.EventType != "assignment" || n.Subject != "You've been assigned to Translation — job-assign.txt (es)" {
			t.Fatalf("notice = %q %q", n.EventType, n.Subject)
		}
		assignJobTo()
		testutil.Settle()
		if got := bells(ling.ID); len(got) != count {
			t.Errorf("assigning the same person again rang them: %d notifications, want %d", len(got), count)
		}
	})

	t.Run("bulk: several tasks of a project make one grouped notice; a task they already have is left out", func(t *testing.T) {
		a := seedAssignJob(t, q, tenantID, "bulk-a")
		file := testutil.SeedFile(t, q, a.projectID, "bulk-b.txt", db.FileFormatTxt)
		jobB := testutil.SeedJob(t, q, file.ID, "es")
		step, err := q.GetCurrentStepForJob(ctx, a.translation)
		if err != nil {
			t.Fatal(err)
		}
		bTranslation := testutil.AssignStep(t, q, jobB.ID, step.WorkflowStepID, testutil.WorkflowStepSpec{Status: "in_progress"})
		assignStep(a.jobID, a.translation, ling.ID)
		count++
		waitBells(ling.ID, count)

		rec := testutil.DoRequest(t, router, "POST", fmt.Sprintf("/api/projects/%d/tasks/assign", a.projectID),
			map[string]any{"task_ids": []int64{a.translation, a.review, bTranslation}, "user_id": ling.ID}, ownerID, tenantID)
		testutil.AssertStatus(t, rec, http.StatusOK)
		if got := testutil.DecodeData[struct{ Changed int }](t, rec).Changed; got != 2 {
			t.Errorf("changed = %d, want 2: the task the linguist already had does not count", got)
		}
		count++
		n := waitBells(ling.ID, count)[0]
		if n.EventType != "tasks_assigned" || n.Subject != "You've been assigned 2 tasks in bulk-a" {
			t.Fatalf("grouped notice = %q %q", n.EventType, n.Subject)
		}
		if want := "2 tasks in project bulk-a: 1 ready to start now, 1 once the steps before them are done."; n.BodyPreview != want {
			t.Errorf("preview = %q, want %q", n.BodyPreview, want)
		}
		for _, id := range []int64{a.translation, a.review, bTranslation} {
			if s, err := q.GetCurrentStepForJob(ctx, id); err != nil || s.AssignedTo == nil || *s.AssignedTo != ling.ID {
				t.Errorf("task %d not assigned to the linguist: %+v %v", id, s.AssignedTo, err)
			}
		}

		// The project's history gets one entry per task that changed hands,
		// in task order, with the file, the language and who did it.
		owner, err := q.GetUser(ctx, ownerID)
		if err != nil {
			t.Fatal(err)
		}
		evRows, err := pool.Query(ctx, `SELECT job_id, file_id, details->>'file_name', details->>'target_language', details->>'step',
				details->>'assignee_email', details->>'actor_name', actor_id
			FROM project_events WHERE project_id = $1 AND event_type = 'workflow.step_assigned' ORDER BY id`, a.projectID)
		if err != nil {
			t.Fatal(err)
		}
		type ev struct {
			job, file                              int64
			fileName, lang, step, email, actorName string
			actor                                  int64
		}
		var evs []ev
		for evRows.Next() {
			var e ev
			if err := evRows.Scan(&e.job, &e.file, &e.fileName, &e.lang, &e.step, &e.email, &e.actorName, &e.actor); err != nil {
				t.Fatal(err)
			}
			evs = append(evs, e)
		}
		if err := evRows.Err(); err != nil {
			t.Fatal(err)
		}
		// The first entry is the single-step assignment before the bulk one.
		if len(evs) != 3 {
			t.Fatalf("history entries = %+v, want 3 (one single, two bulk)", evs)
		}
		by := func(job, fileID int64, fileName, step string) ev {
			return ev{job: job, file: fileID, fileName: fileName, lang: "es", step: step, email: ling.Email, actorName: owner.Email, actor: ownerID}
		}
		want := []ev{by(a.jobID, a.fileID, "bulk-a.txt", "Review"), by(jobB.ID, file.ID, "bulk-b.txt", "Translation")}
		for i, w := range want {
			if evs[i+1] != w {
				t.Errorf("history entry %d = %+v, want %+v", i+1, evs[i+1], w)
			}
		}
	})

	t.Run("bulk: all or nothing, scoped to the project and the org", func(t *testing.T) {
		a := seedAssignJob(t, q, tenantID, "scope-a")
		b := seedAssignJob(t, q, tenantID, "scope-b")
		otherID, otherTenant := testutil.RegisterUser(t, q, "assign-notice-other")
		post := func(projectID int64, body map[string]any, userID, tenant int64) int {
			return testutil.DoRequest(t, router, "POST", fmt.Sprintf("/api/projects/%d/tasks/assign", projectID), body, userID, tenant).Code
		}
		cases := []struct {
			name string
			code int
			do   func() int
		}{
			{"a task of another project", http.StatusNotFound, func() int {
				return post(a.projectID, map[string]any{"task_ids": []int64{a.review, b.review}, "user_id": ling.ID}, ownerID, tenantID)
			}},
			{"another org", http.StatusNotFound, func() int {
				return post(a.projectID, map[string]any{"task_ids": []int64{a.review}, "user_id": otherID}, otherID, otherTenant)
			}},
			{"a person of another org", http.StatusBadRequest, func() int {
				return post(a.projectID, map[string]any{"task_ids": []int64{a.review}, "user_id": otherID}, ownerID, tenantID)
			}},
			{"no tasks", http.StatusBadRequest, func() int {
				return post(a.projectID, map[string]any{"task_ids": []int64{}, "user_id": ling.ID}, ownerID, tenantID)
			}},
			{"a linguist", http.StatusForbidden, func() int {
				return testutil.DoRequestWithRole(t, router, "POST", fmt.Sprintf("/api/projects/%d/tasks/assign", a.projectID),
					map[string]any{"task_ids": []int64{a.review}, "user_id": ling.ID}, ling.ID, tenantID, auth.RoleLinguist).Code
			}},
		}
		for _, c := range cases {
			if got := c.do(); got != c.code {
				t.Errorf("%s: status %d, want %d", c.name, got, c.code)
			}
		}

		// A completed task, or an automated step, refuses the whole request.
		if err := q.CompleteStepAssignment(ctx, b.translation); err != nil {
			t.Fatal(err)
		}
		if got := post(b.projectID, map[string]any{"task_ids": []int64{b.translation, b.review}, "user_id": ling.ID}, ownerID, tenantID); got != http.StatusBadRequest {
			t.Errorf("a completed task: status %d, want 400", got)
		}
		aiFile := testutil.SeedFile(t, q, a.projectID, "scope-ai.txt", db.FileFormatTxt)
		aiJob := testutil.SeedJob(t, q, aiFile.ID, "es")
		aiStep := testutil.SeedWorkflow(t, q, a.profileID, aiJob.ID,
			testutil.WorkflowStepSpec{Name: "AI review", StepType: "ai", Status: "in_progress"})[0]
		if got := post(a.projectID, map[string]any{"task_ids": []int64{a.review, aiStep}, "user_id": ling.ID}, ownerID, tenantID); got != http.StatusBadRequest {
			t.Errorf("an automated step: status %d, want 400", got)
		}
		for _, id := range []int64{a.review, b.review} {
			if s, _ := q.GetCurrentStepForJob(ctx, id); s.AssignedTo != nil {
				t.Errorf("task %d changed hands after a refused request", id)
			}
		}
		testutil.Settle()
		if got := bells(ling.ID); len(got) != count {
			t.Errorf("refused requests rang the linguist: %d notifications, want %d", len(got), count)
		}
	})

	t.Run("bulk to a vendor: its managers hear once with the count", func(t *testing.T) {
		vendor := testutil.SeedVendorTenant(t, q, tenantID, "Notice Vendors")
		vadmin := testutil.SeedUserWithRole(t, q, vendor.ID, "boss@notice-vendor.test", "pass123", auth.RoleAdmin)
		a := seedAssignJob(t, q, tenantID, "to-vendor")
		rec := testutil.DoRequest(t, router, "POST", fmt.Sprintf("/api/projects/%d/tasks/assign", a.projectID),
			map[string]any{"task_ids": []int64{a.translation, a.review}, "vendor_org_id": vendor.ID}, ownerID, tenantID)
		testutil.AssertStatus(t, rec, http.StatusOK)
		vbells := func() []db.Notification {
			rows, err := q.ListNotifications(ctx, db.ListNotificationsParams{UserID: vadmin.ID, TenantID: vendor.ID, PageLimit: 10})
			if err != nil {
				t.Fatal(err)
			}
			return rows
		}
		testutil.WaitFor(t, func() bool { return len(vbells()) >= 1 }, "vendor notice")
		testutil.Settle()
		got := vbells()
		if len(got) != 1 || got[0].EventType != "vendor_task_received" || !strings.Contains(got[0].Subject, "2 tasks") {
			t.Fatalf("vendor notices = %+v", got)
		}

		// A task the vendor gave one of its people stays with that person
		// when it is sent to the same vendor again.
		vling := testutil.SeedUserWithRole(t, q, vendor.ID, "ling@notice-vendor.test", "pass123", auth.RoleLinguist)
		if _, err := pool.Exec(ctx, `UPDATE job_step_assignments SET assigned_to = $1 WHERE id = $2`, vling.ID, a.translation); err != nil {
			t.Fatal(err)
		}
		rec = testutil.DoRequest(t, router, "POST", fmt.Sprintf("/api/projects/%d/tasks/assign", a.projectID),
			map[string]any{"task_ids": []int64{a.translation, a.review}, "vendor_org_id": vendor.ID}, ownerID, tenantID)
		testutil.AssertStatus(t, rec, http.StatusOK)
		if got := testutil.DecodeData[struct{ Changed int }](t, rec).Changed; got != 0 {
			t.Errorf("changed = %d, want 0: both tasks are already with the vendor", got)
		}
		var holder *int64
		if err := pool.QueryRow(ctx, `SELECT assigned_to FROM job_step_assignments WHERE id = $1`, a.translation).Scan(&holder); err != nil {
			t.Fatal(err)
		}
		if holder == nil || *holder != vling.ID {
			t.Errorf("the vendor's linguist lost the task: assigned_to = %v", holder)
		}
		testutil.Settle()
		if got := vbells(); len(got) != 1 {
			t.Errorf("re-sending tasks the vendor has rang its managers: %d notifications, want 1", len(got))
		}
	})
}
