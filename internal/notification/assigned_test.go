package notification

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
)

func taskNotice(id, projectID int64, status string) db.ListTaskNoticesRow {
	return db.ListTaskNoticesRow{
		ID: id, JobID: id * 10, Status: status, StepName: "Review", PreviousStepName: "Translation",
		TargetLanguage: "de", FileName: "guide.docx", ProjectID: projectID, ProjectName: "Manuals",
	}
}

func TestTaskAssigned_ByState(t *testing.T) {
	due := time.Date(2031, 1, 2, 9, 5, 0, 0, time.UTC)
	tests := []struct {
		status string
		want   EventType
		ok     bool
	}{
		{"in_progress", EventAssignment, true},
		{"pending", EventAssignmentUpcoming, true},
		{"rejected", EventAssignmentUpcoming, true},
		{"completed", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.status, func(t *testing.T) {
			row := taskNotice(1, 7, tt.status)
			row.Deadline = pgtype.Timestamptz{Time: due, Valid: true}
			e, ok := TaskAssigned(row, 3, 4, 5, "Alice")
			if ok != tt.ok || e.Type != tt.want {
				t.Fatalf("TaskAssigned(%s) = %q, %v; want %q, %v", tt.status, e.Type, ok, tt.want, tt.ok)
			}
			if !ok {
				return
			}
			if !e.DeadlineAt.Equal(due) || e.JobID != 10 || e.TenantID != 3 || e.RecipientID != 4 {
				t.Errorf("event = %+v", e)
			}
			// Only a heads-up names the step it waits for; an assignment to a
			// running task has no "is done" wording.
			if (e.PreviousStep != "") != (tt.want == EventAssignmentUpcoming) {
				t.Errorf("PreviousStep = %q for %s", e.PreviousStep, tt.want)
			}
		})
	}
}

func TestTasksAssigned_GroupsPerProject(t *testing.T) {
	rows := []db.ListTaskNoticesRow{
		taskNotice(1, 7, "in_progress"),
		taskNotice(2, 7, "pending"),
		taskNotice(3, 7, "in_progress"),
		taskNotice(4, 7, "completed"),
		taskNotice(5, 8, "pending"),
	}
	got := TasksAssigned(rows, 3, 4, 5, "Alice")
	if len(got) != 2 {
		t.Fatalf("want 2 notices (one per project), got %d: %+v", len(got), got)
	}
	group, single := got[0], got[1]
	if group.Type != EventTasksAssigned || group.ProjectID != 7 || group.TaskCount != 3 || group.ReadyCount != 2 || group.JobID != 0 {
		t.Errorf("grouped notice = %+v", group)
	}
	if single.Type != EventAssignmentUpcoming || single.ProjectID != 8 || single.JobID != 50 {
		t.Errorf("single notice = %+v", single)
	}
}

func TestTasksAssigned_Texts(t *testing.T) {
	e := Event{Type: EventTasksAssigned, ProjectName: "Manuals", ProjectID: 7, ActorName: "Alice"}
	tests := []struct {
		count, ready int
		preview      string
	}{
		{4, 4, "4 tasks in project Manuals, ready to start now."},
		{4, 0, "4 tasks in project Manuals. They start once the steps before them are done; you'll get a notification for each."},
		{4, 1, "4 tasks in project Manuals: 1 ready to start now, 3 once the steps before them are done."},
	}
	for _, tt := range tests {
		e.TaskCount, e.ReadyCount = tt.count, tt.ready
		if got := BodyPreview(e); got != tt.preview {
			t.Errorf("BodyPreview(%d/%d) = %q, want %q", tt.ready, tt.count, got, tt.preview)
		}
	}
	if got := Subject(e); got != "You've been assigned 4 tasks in Manuals" {
		t.Errorf("Subject = %q", got)
	}
	if got := EmailSubject(e); got != "[OpenLoc] Manuals" {
		t.Errorf("EmailSubject = %q, want the project thread", got)
	}
	if ref, id := reference(e); ref != "project" || id != 7 {
		t.Errorf("reference = %s %d, want the project", ref, id)
	}
	email, err := RenderHTML(e, "https://app.example.com")
	if err != nil {
		t.Fatal(err)
	}
	html := email.HTML()
	for _, want := range []string{`href="https://app.example.com/tasks"`, ">Open tasks</a>", ">Alice</td>"} {
		if !strings.Contains(html, want) {
			t.Errorf("email lacks %q", want)
		}
	}
}

func TestAssignment_ReadyAndUpcomingTexts(t *testing.T) {
	e := makeEvent(EventAssignment)
	e.PreviousStep = "Translation"
	if got := Subject(e); got != "Ready to start: Review — demo.txt (es)" {
		t.Errorf("ready subject = %q", got)
	}
	if want := "Translation is done. The \"Review\" step for demo.txt (es) in project Demo Project is ready for you. Due Apr 15, 2026 2:30 PM UTC."; BodyPreview(e) != want {
		t.Errorf("ready preview = %q", BodyPreview(e))
	}
	if html := renderHTML(t, e, testBaseURL); !strings.Contains(html, "Your step is ready to start") {
		t.Error("ready email lacks its heading")
	}

	up := makeEvent(EventAssignmentUpcoming)
	up.PreviousStep = "Translation"
	if got := Subject(up); got != "Coming up: Review — demo.txt (es)" {
		t.Errorf("upcoming subject = %q", got)
	}
	want := "You're assigned the \"Review\" step for demo.txt (es) in project Demo Project, due Apr 15, 2026 2:30 PM UTC. It starts once Translation is done. You'll get another notification when it's ready."
	if got := BodyPreview(up); got != want {
		t.Errorf("upcoming preview:\n got %q\nwant %q", got, want)
	}
	up.DeadlineAt = time.Time{}
	if got := BodyPreview(up); strings.Contains(got, "due") {
		t.Errorf("upcoming preview without a deadline names one: %q", got)
	}
}
