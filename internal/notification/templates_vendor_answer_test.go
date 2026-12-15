package notification

import (
	"strings"
	"testing"
	"time"
)

// The client's verdict on several proposed deadlines of one project is one
// notice that names the count, never the step and file of one task, and a
// verdict on tasks with different proposals names no single deadline.
func TestVendorDeadlineAnsweredNamesTheCount(t *testing.T) {
	due := time.Date(2027, 3, 4, 12, 0, 0, 0, time.UTC)
	one := Event{Type: EventVendorDeadlineAnswered, Approved: true, ClientOrgName: "Client", ProjectName: "Handbook",
		TaskCount: 1, StepName: "Translation", FileName: "guide.docx", TargetLang: "de", DeadlineAt: due}
	many := Event{Type: EventVendorDeadlineAnswered, Approved: true, ClientOrgName: "Client", ProjectName: "Handbook",
		TaskCount: 3, DeadlineAt: due}
	mixed := many
	mixed.DeadlineAt = time.Time{}
	rejected := many
	rejected.Approved = false

	if s := Subject(one); !strings.Contains(s, "guide.docx") {
		t.Errorf("one-task subject %q does not name the file", s)
	}
	for _, e := range []Event{many, mixed, rejected} {
		if s := Subject(e); !strings.Contains(s, "3 tasks") || strings.Contains(s, "()") {
			t.Errorf("subject %q does not name the count", s)
		}
		p := BodyPreview(e)
		if !strings.Contains(p, "3 tasks") {
			t.Errorf("preview %q does not name the count", p)
		}
		if strings.Contains(p, "Jan 1, 0001") {
			t.Errorf("preview %q prints a zero deadline", p)
		}
		mail, err := RenderHTML(e, "https://app.example.com")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(mail.HTML(), "3 tasks") {
			t.Errorf("approved %v: the email does not name the count", e.Approved)
		}
	}
	if p := BodyPreview(many); !strings.Contains(p, "Mar 4, 2027") {
		t.Errorf("preview %q does not name the shared deadline", p)
	}
}
