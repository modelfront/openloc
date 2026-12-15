package vendorwork_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/notification"
	"openloc/internal/ptr"
	"openloc/internal/testutil"
)

// dueFixture is a handInFixture (the vendor's linguist holds the Translation
// task; notices are written) with the client's deadline on the task.
type dueFixture struct {
	actingFixture
	clientDue time.Time
}

func newDueFixture(t *testing.T) dueFixture {
	t.Helper()
	f := dueFixture{actingFixture: newHandInFixture(t), clientDue: day(5)}
	f.setClientDeadline(t, f.clientDue)
	return f
}

// day is midday UTC n days from now, to the second, as the API stores it.
func day(n int) time.Time {
	return time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, n).Add(12 * time.Hour)
}

func iso(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func (f dueFixture) setClientDeadline(t *testing.T, at time.Time) {
	t.Helper()
	want(t, "the client sets its deadline", f.as(t, f.owner, f.client, "owner", "PATCH",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/deadline", f.job.ID, f.translation), map[string]any{"deadline": iso(at)}), http.StatusOK)
}

func (f dueFixture) setDueDate(t *testing.T, due any) *testRec {
	t.Helper()
	return f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/due-date",
		map[string]any{"task_ids": []int64{f.translation}, "due_date": due})
}

// stored is the task's two dates as the database holds them.
func (f dueFixture) stored(t *testing.T) (deadline, vendorDeadline pgtype.Timestamptz) {
	t.Helper()
	if err := f.pool.QueryRow(context.Background(),
		`SELECT deadline, vendor_deadline FROM job_step_assignments WHERE id = $1`, f.translation).Scan(&deadline, &vendorDeadline); err != nil {
		t.Fatal(err)
	}
	return deadline, vendorDeadline
}

func (f dueFixture) wantVendorDue(t *testing.T, label string, at *time.Time) {
	t.Helper()
	_, got := f.stored(t)
	switch {
	case at == nil && got.Valid:
		t.Errorf("%s: vendor due date %v, want none", label, got.Time)
	case at != nil && (!got.Valid || !got.Time.Equal(*at)):
		t.Errorf("%s: vendor due date %v (set %v), want %v", label, got.Time, got.Valid, *at)
	}
}

// The vendor's managers set their own due date on a task, never later than
// the client's deadline; the server refuses a later one and keeps the date
// it had. Only the vendor's managers may set it, only on their own open
// tasks, and null clears it.
func TestIntegrationVendorDueDateStaysBeforeTheClientDeadline(t *testing.T) {
	f := newDueFixture(t)
	early := day(3)

	want(t, "an earlier date", f.setDueDate(t, iso(early)), http.StatusOK)
	f.wantVendorDue(t, "an earlier date", &early)
	want(t, "the client's own date", f.setDueDate(t, iso(f.clientDue)), http.StatusOK)
	f.wantVendorDue(t, "the client's own date", &f.clientDue)

	r := f.setDueDate(t, iso(day(6)))
	want(t, "a later date", r, http.StatusBadRequest)
	if !strings.Contains(r.body, "after the client's deadline") {
		t.Errorf("refusal does not say why: %s", r.body)
	}
	f.wantVendorDue(t, "after the refusal", &f.clientDue)

	want(t, "a linguist", f.as(t, f.vLing, f.vendor, "linguist", "POST", "/api/vendor-work/tasks/due-date",
		map[string]any{"task_ids": []int64{f.translation}, "due_date": iso(early)}), http.StatusForbidden)
	r = f.as(t, f.otherAdmin, f.otherVendor, "admin", "POST", "/api/vendor-work/tasks/due-date",
		map[string]any{"task_ids": []int64{f.translation}, "due_date": iso(early)})
	if r.code == http.StatusOK {
		t.Errorf("another client's vendor set the due date: %s", r.body)
	}
	sibling := testutil.SeedVendorTenant(t, f.q, f.client.ID, "Vendor Three")
	sibAdmin := testutil.SeedUserWithRole(t, f.q, sibling.ID, "admin@three.test", "pw", "admin")
	r = f.as(t, sibAdmin, sibling, "admin", "POST", "/api/vendor-work/tasks/due-date",
		map[string]any{"task_ids": []int64{f.translation}, "due_date": iso(early)})
	if r.code == http.StatusOK {
		t.Errorf("a sibling vendor's admin set the due date: %s", r.body)
	}
	f.wantVendorDue(t, "after other orgs tried", &f.clientDue)

	want(t, "a missing due_date", f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/due-date",
		map[string]any{"task_ids": []int64{f.translation}}), http.StatusBadRequest)
	want(t, "a malformed due_date", f.setDueDate(t, "next friday"), http.StatusBadRequest)

	want(t, "clear", f.setDueDate(t, nil), http.StatusOK)
	f.wantVendorDue(t, "cleared", nil)

	want(t, "the review task, still waiting", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.review), map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusOK)
	f.handInAndDeliver(t)
	r = f.setDueDate(t, iso(early))
	want(t, "a delivered task", r, http.StatusBadRequest)
	if !strings.Contains(r.body, "completed task") {
		t.Errorf("refusal does not say why: %s", r.body)
	}
}

// Without a client deadline, any vendor date goes.
func TestIntegrationVendorDueDateWithoutAClientDeadline(t *testing.T) {
	f := dueFixture{actingFixture: newHandInFixture(t)}
	late := day(60)
	want(t, "any date", f.setDueDate(t, iso(late)), http.StatusOK)
	f.wantVendorDue(t, "any date", &late)
}

// The Assign dialog's due date goes in the same write as the person: a date
// after the client's deadline refuses the whole assignment, a good one sets
// both, and an assignment without due_date keeps the date the task has.
func TestIntegrationVendorAssignSetsTheDueDate(t *testing.T) {
	f := newDueFixture(t)
	assign := func(user int64, due ...any) *testRec {
		body := map[string]any{"task_ids": []int64{f.translation}, "user_id": user}
		if len(due) > 0 {
			body["due_date"] = due[0]
		}
		return f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign", body)
	}

	want(t, "a later date", assign(f.vPM.ID, iso(day(6))), http.StatusBadRequest)
	if got := f.task(t, f.translation); got.AssignedTo == nil || *got.AssignedTo != f.vLing.ID {
		t.Errorf("a refused assignment changed the person: %v", got.AssignedTo)
	}
	f.wantVendorDue(t, "after the refusal", nil)

	early := day(2)
	want(t, "with a date", assign(f.vPM.ID, iso(early)), http.StatusOK)
	if got := f.task(t, f.translation); got.AssignedTo == nil || *got.AssignedTo != f.vPM.ID {
		t.Errorf("the person did not change: %v", got.AssignedTo)
	}
	f.wantVendorDue(t, "with a date", &early)

	want(t, "without a date", assign(f.vLing.ID), http.StatusOK)
	f.wantVendorDue(t, "without a date", &early)

	want(t, "clearing it", assign(f.vLing.ID, nil), http.StatusOK)
	f.wantVendorDue(t, "cleared on assign", nil)
}

// The client moving its deadline earlier than the vendor's date moves the
// vendor's date with it, in the same write, and tells the vendor's managers
// once; moving it later leaves the vendor's date alone. So does an edit of
// the step's deadlines on the Workflow tab. A task given to someone else
// loses the vendor's date.
func TestIntegrationClientDeadlineMovesTheVendorDueDate(t *testing.T) {
	f := newDueFixture(t)
	vendorDue := day(4)
	want(t, "the vendor's date", f.setDueDate(t, iso(vendorDue)), http.StatusOK)

	moved := func(u int64) int { return f.noticeCount(t, u, f.vendor.ID, "vendor_deadline_moved") }

	earlier := day(3)
	f.setClientDeadline(t, earlier)
	f.wantVendorDue(t, "the client moved earlier", &earlier)
	testutil.WaitFor(t, func() bool { return moved(f.vAdmin.ID) == 1 && moved(f.vPM.ID) == 1 }, "the managers' moved-date notices")

	f.setClientDeadline(t, day(8))
	f.wantVendorDue(t, "the client moved later", &earlier)

	// The Workflow tab: the Translation step's deadline for every language.
	first := day(1)
	want(t, "the steps editor", f.as(t, f.owner, f.client, "owner", "PUT",
		fmt.Sprintf("/api/projects/%d/workflow-steps", f.project.ID), map[string]any{"steps": f.stepsWithDeadline(t, iso(first))}), http.StatusOK)
	f.wantVendorDue(t, "the steps editor moved it", &first)
	// The later client deadline sent none: one notice for each earlier move.
	testutil.WaitFor(t, func() bool { return moved(f.vAdmin.ID) >= 2 }, "the steps editor's notice")
	if n := moved(f.vAdmin.ID); n != 2 {
		t.Errorf("the admin got %d moved-date notices, want 2", n)
	}
	if n := moved(f.vLing.ID); n != 0 {
		t.Errorf("the vendor's linguist got %d moved-date notices, want 0", n)
	}

	want(t, "the client takes the task back", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.translation), map[string]any{"user_id": f.inLinguist.ID}), http.StatusOK)
	f.wantVendorDue(t, "the task left the vendor", nil)
}

// stepsWithDeadline is the project's two steps as the Workflow tab sends
// them, from the step library, the Translation step due at deadline.
func (f dueFixture) stepsWithDeadline(t *testing.T, deadline string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, s := range []struct {
		name string
		id   int64
	}{{"Translation", f.translationStep}, {"Review", f.reviewStep}} {
		step := testutil.LibraryStep(t, f.q, f.client.ID, s.name, map[string]any{"role_required": "linguist"})
		if _, err := f.pool.Exec(context.Background(), `UPDATE workflow_steps SET step_definition_id = $1 WHERE id = $2`, step["step_definition_id"], s.id); err != nil {
			t.Fatal(err)
		}
		out = append(out, step)
	}
	out[0]["deadline"] = deadline
	return out
}

// What each reader sees of the two dates: the vendor's linguist only the
// date they work to, the vendor's managers both, the client its own
// deadline and never the vendor's.
func TestIntegrationVendorDueDateVisibility(t *testing.T) {
	f := newDueFixture(t)
	vendorDue := day(3)
	want(t, "the vendor's date", f.setDueDate(t, iso(vendorDue)), http.StatusOK)

	type dates struct {
		Deadline       *string `json:"deadline"`
		VendorDeadline *string `json:"vendor_deadline"`
	}
	check := func(label string, got dates, deadline time.Time, vendor *time.Time) {
		t.Helper()
		if got.Deadline == nil || !sameInstant(*got.Deadline, deadline) {
			t.Errorf("%s: deadline %q, want %s", label, ptr.Deref(got.Deadline), iso(deadline))
		}
		switch {
		case vendor == nil && got.VendorDeadline != nil:
			t.Errorf("%s: sees the vendor's date %s", label, *got.VendorDeadline)
		case vendor != nil && (got.VendorDeadline == nil || !sameInstant(*got.VendorDeadline, *vendor)):
			t.Errorf("%s: vendor date %q, want %s", label, ptr.Deref(got.VendorDeadline), iso(*vendor))
		}
	}
	tasks := func(u string) dates {
		t.Helper()
		r := f.as(t, f.vLing, f.vendor, "linguist", "GET", "/api/vendor-work/tasks?view=mine", nil)
		if u == "admin" {
			r = f.as(t, f.vAdmin, f.vendor, "admin", "GET", "/api/vendor-work/tasks?view=all", nil)
		}
		want(t, u+" tasks", r, http.StatusOK)
		var out struct{ Data []dates }
		if err := json.Unmarshal([]byte(r.body), &out); err != nil || len(out.Data) != 1 {
			t.Fatalf("%s tasks: %v %s", u, err, r.body)
		}
		return out.Data[0]
	}
	steps := func(label string, r *testRec) dates {
		t.Helper()
		want(t, label, r, http.StatusOK)
		var out struct{ Data []dates }
		if err := json.Unmarshal([]byte(r.body), &out); err != nil || len(out.Data) != 2 {
			t.Fatalf("%s: %v %s", label, err, r.body)
		}
		return out.Data[0]
	}
	stepsPath := fmt.Sprintf("/api/jobs/%d/workflow/steps", f.job.ID)

	check("the linguist's Tasks page", tasks("linguist"), vendorDue, nil)
	check("the admin's Tasks page", tasks("admin"), f.clientDue, &vendorDue)
	check("the linguist's editor", steps("linguist steps", f.as(t, f.vLing, f.vendor, "linguist", "GET", stepsPath, nil)), vendorDue, nil)
	check("the admin's editor", steps("admin steps", f.as(t, f.vAdmin, f.vendor, "admin", "GET", stepsPath, nil)), f.clientDue, &vendorDue)
	check("the client's editor", steps("client steps", f.as(t, f.owner, f.client, "owner", "GET", stepsPath, nil)), f.clientDue, nil)

	// No read of the client's carries the vendor's date.
	for _, path := range []string{
		stepsPath,
		fmt.Sprintf("/api/jobs/%d", f.job.ID),
		fmt.Sprintf("/api/projects/%d/jobs", f.project.ID),
		fmt.Sprintf("/api/projects/%d/tasks", f.project.ID),
		"/api/tasks",
	} {
		r := f.as(t, f.owner, f.client, "owner", "GET", path, nil)
		want(t, "client "+path, r, http.StatusOK)
		if strings.Contains(r.body, vendorDue.Format("2006-01-02")) {
			t.Errorf("the client's %s shows the vendor's date: %s", path, r.body)
		}
	}
	r := f.as(t, f.vLing, f.vendor, "linguist", "GET", fmt.Sprintf("/api/jobs/%d", f.job.ID), nil)
	want(t, "linguist job", r, http.StatusOK)
	if strings.Contains(r.body, f.clientDue.Format("2006-01-02T15")) {
		t.Errorf("the vendor's linguist reads the client's deadline on the job: %s", r.body)
	}
}

// sameInstant reports whether an API timestamp names the instant want.
func sameInstant(got string, want time.Time) bool {
	at, err := time.Parse(time.RFC3339Nano, got)
	return err == nil && at.Equal(want)
}

// runDeadlineScan runs the hourly deadline scan once.
func (f dueFixture) runDeadlineScan(t *testing.T) {
	t.Helper()
	svc := notification.NewService(f.q, &notification.ConsoleSender{})
	if _, err := notification.NewScheduledHandler(f.q, svc).RunDeadlineCheck(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// The vendor's linguist is reminded 24 hours before the date they work to,
// the vendor's own; the vendor's managers 24 hours before the client's
// deadline, once per project, whoever holds the task.
func TestIntegrationVendorDeadlineReminders(t *testing.T) {
	soon := func(h int) time.Time { return time.Now().UTC().Add(time.Duration(h) * time.Hour).Truncate(time.Second) }

	t.Run("the linguist works to the vendor's date", func(t *testing.T) {
		f := dueFixture{actingFixture: newHandInFixture(t)}
		f.setClientDeadline(t, soon(72))
		want(t, "the vendor's date", f.setDueDate(t, iso(soon(10))), http.StatusOK)
		f.runDeadlineScan(t)
		if n := f.noticeCount(t, f.vLing.ID, f.vendor.ID, "deadline"); n != 1 {
			t.Errorf("the linguist got %d reminders, want 1", n)
		}
		if n := f.noticeCount(t, f.vAdmin.ID, f.vendor.ID, "vendor_due_soon"); n != 0 {
			t.Errorf("the admin was reminded of a client deadline 3 days out: %d", n)
		}
	})

	t.Run("the managers answer for the client's deadline", func(t *testing.T) {
		f := dueFixture{actingFixture: newHandInFixture(t)}
		f.setClientDeadline(t, soon(20))
		want(t, "the vendor's date", f.setDueDate(t, iso(soon(10))), http.StatusOK)
		f.runDeadlineScan(t)
		f.runDeadlineScan(t)
		for _, m := range []struct {
			name string
			id   int64
		}{{"admin", f.vAdmin.ID}, {"project manager", f.vPM.ID}} {
			if n := f.noticeCount(t, m.id, f.vendor.ID, "vendor_due_soon"); n != 1 {
				t.Errorf("the vendor's %s got %d client-deadline reminders, want 1", m.name, n)
			}
		}
		if n := f.noticeCount(t, f.vLing.ID, f.vendor.ID, "vendor_due_soon"); n != 0 {
			t.Errorf("the linguist got the managers' reminder: %d", n)
		}
		if n := f.noticeCount(t, f.vLing.ID, f.vendor.ID, "deadline"); n != 1 {
			t.Errorf("the linguist got %d reminders, want 1", n)
		}
	})

	t.Run("a vendor date far out does not hide a close client deadline from the linguist", func(t *testing.T) {
		f := dueFixture{actingFixture: newHandInFixture(t)}
		f.setClientDeadline(t, soon(72))
		want(t, "the vendor's date", f.setDueDate(t, iso(soon(60))), http.StatusOK)
		// The client brings its deadline close: the vendor's date, 60 hours
		// out, may not stay after it.
		closeDue := soon(10)
		f.setClientDeadline(t, closeDue)
		f.wantVendorDue(t, "after the client's deadline moved close", &closeDue)
		f.runDeadlineScan(t)
		if n := f.noticeCount(t, f.vLing.ID, f.vendor.ID, "deadline"); n != 1 {
			t.Errorf("the linguist got %d reminders, want 1", n)
		}
	})
}
