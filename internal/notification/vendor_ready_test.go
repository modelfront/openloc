package notification

import (
	"context"
	"slices"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
)

// A hand-in notice names the task, who completed it and their comment, and
// its email links to the task; it threads with the project's other emails.
func TestVendorTaskReadyNotice(t *testing.T) {
	e := makeEvent(EventVendorTaskReady)
	e.ActorName, e.Comment = "Lina", "Watch the brand names"
	if got, want := Subject(e), "Ready to deliver: Review — demo.txt (es)"; got != want {
		t.Errorf("Subject = %q, want %q", got, want)
	}
	preview := BodyPreview(e)
	for _, want := range []string{"Lina", `"Review"`, "demo.txt", "Demo Project", "ready to deliver", "Watch the brand names"} {
		if !strings.Contains(preview, want) {
			t.Errorf("BodyPreview misses %q: %s", want, preview)
		}
	}
	html := renderHTML(t, e, testBaseURL)
	for _, want := range []string{"Lina", "Watch the brand names", "/projects/50/jobs/100/edit", "Review task"} {
		if !strings.Contains(html, want) {
			t.Errorf("email misses %q", want)
		}
	}
	if EmailSubject(e) != "[OpenLoc] Demo Project" {
		t.Errorf("EmailSubject = %q, want the project's thread", EmailSubject(e))
	}
	if !e.Type.skipsOrgRules() || e.Type.bellOnly() {
		t.Error("a hand-in notice skips the org rules and may be emailed")
	}
}

// managersQuerier lists the vendor's managers; any other call panics on the
// nil embedded interface.
type managersQuerier struct {
	db.Querier
	ids []int64
}

func (q managersQuerier) ListVendorManagerIDs(context.Context, int64) ([]int64, error) {
	return q.ids, nil
}

// The hand-in notice goes to every manager of the vendor but the one who
// handed the task in, in the vendor's org.
func TestNotifyVendorHandInSkipsTheActor(t *testing.T) {
	var got []Event
	send := func(_ context.Context, e Event) { got = append(got, e) }
	NotifyVendorHandIn(context.Background(), managersQuerier{ids: []int64{4, 7, 9}}, send, 30, Event{ActorID: 7, JobID: 2})
	var to []int64
	for _, e := range got {
		if e.Type != EventVendorTaskReady || e.TenantID != 30 || e.JobID != 2 {
			t.Errorf("notice %+v, want a ready notice about job 2 in the vendor org", e)
		}
		to = append(to, e.RecipientID)
	}
	if !slices.Equal(to, []int64{4, 9}) {
		t.Errorf("recipients %v, want [4 9]", to)
	}
}
