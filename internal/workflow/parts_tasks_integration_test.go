package workflow_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"openloc/internal/auth"
	"openloc/internal/testutil"
)

// A part's linguist sees their part on the Tasks page: its words and its due
// date, not the whole file's. Position 0 has 10 words, every other 1, so
// ling1's part (0–4) has 14 words and ling2's (5–9) has 5.
func TestIntegrationSplitTaskTasksPageShowsThePart(t *testing.T) {
	f := newPartsFixture(t, "split-taskrow")
	if code, body := f.put(t, auth.RoleOwner, f.owner, []map[string]any{
		{"start_position": 0, "assigned_to": f.ling1, "deadline": "2031-01-10T12:00:00Z"},
		{"start_position": 5, "assigned_to": f.ling2, "deadline": "2031-02-20T12:00:00Z"},
	}); code != http.StatusOK {
		t.Fatalf("split = %d: %v", code, body)
	}
	for _, c := range []struct {
		user     int64
		words    int32
		deadline string
	}{
		{f.ling1, 14, "2031-01-10T12:00:00Z"},
		{f.ling2, 5, "2031-02-20T12:00:00Z"},
	} {
		rec := testutil.DoRequestWithRole(t, f.router, "GET", "/api/tasks", nil, c.user, f.tenantID, auth.RoleLinguist)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var resp struct {
			Data []struct {
				WordCount int32   `json:"word_count"`
				Deadline  *string `json:"deadline"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(resp.Data) != 1 {
			t.Fatalf("user %d: %d tasks, want 1: %s", c.user, len(resp.Data), rec.Body.String())
		}
		got := resp.Data[0]
		if got.WordCount != c.words {
			t.Errorf("user %d: word_count = %d, want %d (the part's words)", c.user, got.WordCount, c.words)
		}
		want, _ := time.Parse(time.RFC3339, c.deadline)
		var have time.Time
		if got.Deadline != nil {
			have, _ = time.Parse(time.RFC3339, *got.Deadline)
		}
		if !have.Equal(want) {
			t.Errorf("user %d: deadline = %v, want %s (the part's due date)", c.user, have, c.deadline)
		}
	}
}

// The Deadline filter reads each linguist's own part: ling1's part is due in
// two days and ling2's in years, so "this week" finds the task for ling1 only.
func TestIntegrationSplitTaskTasksDeadlineFilterReadsThePart(t *testing.T) {
	f := newPartsFixture(t, "split-taskdue")
	soon := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	if code, body := f.put(t, auth.RoleOwner, f.owner, []map[string]any{
		{"start_position": 0, "assigned_to": f.ling1, "deadline": soon},
		{"start_position": 5, "assigned_to": f.ling2, "deadline": "2031-02-20T12:00:00Z"},
	}); code != http.StatusOK {
		t.Fatalf("split = %d: %v", code, body)
	}
	// The task's own due date is years away: only the part's is this week.
	if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_assignments SET deadline = '2040-01-01' WHERE id = $1`, f.taskID); err != nil {
		t.Fatalf("task deadline: %v", err)
	}
	for _, c := range []struct {
		user int64
		want int
	}{{f.ling1, 1}, {f.ling2, 0}} {
		rec := testutil.DoRequestWithRole(t, f.router, "GET", "/api/tasks?deadline=week", nil, c.user, f.tenantID, auth.RoleLinguist)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var resp struct {
			Data []json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(resp.Data) != c.want {
			t.Errorf("user %d: %d tasks due this week, want %d: %s", c.user, len(resp.Data), c.want, rec.Body.String())
		}
	}
}

// The Tasks tab reads each part of a split task: its start, whether it is
// done and its due date (RFC 3339 in UTC, ” for none), in file order.
func TestIntegrationSplitTaskProjectTasksListParts(t *testing.T) {
	f := newPartsFixture(t, "split-projtasks")
	code, parts := f.put(t, auth.RoleOwner, f.owner, []map[string]any{
		{"start_position": 0, "assigned_to": f.ling1, "deadline": "2031-01-10T12:00:00Z"},
		{"start_position": 5, "assigned_to": f.ling2},
	})
	if code != http.StatusOK {
		t.Fatalf("split = %d", code)
	}
	if code, _ := f.completePart(t, f.ling1, auth.RoleLinguist, parts[0].ID); code != http.StatusOK {
		t.Fatalf("complete = %d", code)
	}
	rec := testutil.DoRequestWithRole(t, f.router, "GET", fmt.Sprintf("/api/projects/%d/tasks", f.projectID), nil, f.owner, f.tenantID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct {
		Data []struct {
			ID        int64    `json:"id"`
			Starts    []int32  `json:"part_starts"`
			Statuses  []string `json:"part_statuses"`
			Deadlines []string `json:"part_deadlines"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	for _, task := range resp.Data {
		if task.ID != f.taskID {
			continue
		}
		if fmt.Sprint(task.Starts) != "[0 5]" || fmt.Sprint(task.Statuses) != "[completed open]" ||
			fmt.Sprint(task.Deadlines) != "[2031-01-10T12:00:00Z ]" {
			t.Errorf("parts = %v %v %q, want [0 5] [completed open] [2031-01-10T12:00:00Z \"\"]", task.Starts, task.Statuses, task.Deadlines)
		}
		return
	}
	t.Fatalf("task %d not listed: %s", f.taskID, rec.Body.String())
}

// The Tasks tab's part rows read each part's words in a request of their
// own: one row per part of every split task in the project. Managers only,
// and a project of another org is a 404.
func TestIntegrationSplitTaskProjectPartWords(t *testing.T) {
	f := newPartsFixture(t, "split-partwords")
	if code, _ := f.put(t, auth.RoleOwner, f.owner, []map[string]any{
		{"start_position": 0, "assigned_to": f.ling1},
		{"start_position": 5, "assigned_to": f.ling2},
	}); code != http.StatusOK {
		t.Fatalf("split = %d", code)
	}
	path := fmt.Sprintf("/api/projects/%d/tasks/part-words", f.projectID)
	rec := testutil.DoRequestWithRole(t, f.router, "GET", path, nil, f.owner, f.tenantID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct {
		Data []struct {
			TaskID int64 `json:"task_id"`
			Start  int32 `json:"start_position"`
			Words  int32 `json:"words"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	// Segment 1 holds 10 words and every other 1: the first part's five
	// segments are 14 words, the second part's five are 5. The review step
	// is not split, so it has no rows.
	got := fmt.Sprint(resp.Data)
	want := fmt.Sprintf("[{%d 0 14} {%d 5 5}]", f.taskID, f.taskID)
	if got != want {
		t.Errorf("part words = %s, want %s", got, want)
	}

	rec = testutil.DoRequestWithRole(t, f.router, "GET", path, nil, f.ling1, f.tenantID, auth.RoleLinguist)
	testutil.AssertStatus(t, rec, http.StatusForbidden)

	other, otherTenant := testutil.RegisterUser(t, f.q, "split-partwords-other")
	rec = testutil.DoRequestWithRole(t, f.router, "GET", path, nil, other, otherTenant, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusNotFound)
}
