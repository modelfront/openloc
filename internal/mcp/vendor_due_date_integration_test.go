package mcp_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// The vendor's managers set their own due date with the AI tools under the
// app's rule (never after the client's deadline); the vendor's linguist reads
// only the date they work to, and the client never reads the vendor's.
func TestIntegrationMCPVendorDueDate(t *testing.T) {
	f := newVendorMCPFixture(t)
	clientDue := time.Now().UTC().AddDate(0, 0, 5).Truncate(time.Second)
	vendorDue := clientDue.AddDate(0, 0, -2)
	f.http(t, f.owner, f.client, "owner", "PATCH",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/deadline", f.job.ID, f.translationTask), map[string]any{"deadline": clientDue.Format(time.RFC3339)})

	admin := connect(t, f.url, f.tokAdmin)
	set := func(due time.Time) (bool, string) {
		return callTool(t, admin, "openloc_set_vendor_task_due_date",
			map[string]any{"task_ids": []int64{f.translationTask}, "due_date": due.Format(time.RFC3339)}, nil)
	}
	if isErr, text := set(clientDue.Add(time.Hour)); !isErr || !strings.Contains(text, "after the client's deadline") {
		t.Errorf("a date after the client's deadline: isErr=%v %q", isErr, text)
	}
	if isErr, text := set(vendorDue); isErr {
		t.Fatalf("set the due date: %s", text)
	}
	var stored pgtype.Timestamptz
	if err := f.pool.QueryRow(context.Background(), `SELECT vendor_deadline FROM job_step_assignments WHERE id = $1`, f.translationTask).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !stored.Valid || !stored.Time.Equal(vendorDue) {
		t.Fatalf("stored vendor due date %v, want %v", stored.Time, vendorDue)
	}

	var tasks struct {
		Tasks []struct {
			TaskID         int64  `json:"task_id"`
			Deadline       string `json:"deadline"`
			VendorDeadline string `json:"vendor_deadline"`
		} `json:"tasks"`
	}
	if isErr, text := callTool(t, admin, "openloc_list_vendor_tasks", map[string]any{"view": "all"}, &tasks); isErr {
		t.Fatalf("the admin's task list: %s", text)
	}
	found := false
	for _, x := range tasks.Tasks {
		if x.TaskID == f.translationTask {
			found = true
			if !sameTime(x.Deadline, clientDue) || !sameTime(x.VendorDeadline, vendorDue) {
				t.Errorf("the admin reads deadline %q vendor %q, want %s and %s", x.Deadline, x.VendorDeadline, clientDue, vendorDue)
			}
		}
	}
	if !found {
		t.Fatal("the admin's list misses the task")
	}

	type jobRead struct {
		Deadline string `json:"deadline"`
		Steps    []struct {
			Deadline       string `json:"deadline"`
			VendorDeadline string `json:"vendor_deadline"`
		} `json:"steps"`
	}
	read := func(label, tok string) jobRead {
		t.Helper()
		var job jobRead
		if isErr, text := callTool(t, connect(t, f.url, tok), "openloc_get_job", map[string]any{"job_id": f.job.ID}, &job); isErr || len(job.Steps) == 0 {
			t.Fatalf("%s get_job: %s", label, text)
		}
		return job
	}
	if j := read("the linguist", f.tokLing); !sameTime(j.Deadline, vendorDue) || !sameTime(j.Steps[0].Deadline, vendorDue) || j.Steps[0].VendorDeadline != "" {
		t.Errorf("the linguist reads %+v, want only the vendor's date %s", j, vendorDue)
	}
	if j := read("the client", f.tokOwner); !sameTime(j.Deadline, clientDue) || !sameTime(j.Steps[0].Deadline, clientDue) || j.Steps[0].VendorDeadline != "" {
		t.Errorf("the client reads %+v, want its own deadline and no vendor date", j)
	}
}

func sameTime(s string, want time.Time) bool {
	at, err := time.Parse(time.RFC3339Nano, s)
	return err == nil && at.Equal(want)
}
