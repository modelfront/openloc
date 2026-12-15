package notification

import (
	"strings"
	"testing"
)

// The "tasks received" notice has two readers: the vendor's managers, when the
// client's tasks enter the queue and wait for their answer, and a member a
// manager gave several tasks to, whose tasks were accepted already. Only the
// first is asked to answer.
func TestVendorTaskReceivedAsksOnlyTheQueueToAnswer(t *testing.T) {
	queued := Event{Type: EventVendorTaskReceived, ClientOrgName: "Client", ProjectName: "Handbook", TaskCount: 2}
	assigned := queued
	assigned.ActorID = 7 // the manager who gave them

	if p := BodyPreview(queued); !strings.Contains(p, "wait for your answer") {
		t.Errorf("queue notice %q does not ask for an answer", p)
	}
	if p := BodyPreview(assigned); strings.Contains(p, "answer") {
		t.Errorf("a member's notice %q asks for an answer to tasks already accepted", p)
	}
	for _, e := range []Event{queued, assigned} {
		mail, err := RenderHTML(e, "https://app.example.com")
		if err != nil {
			t.Fatal(err)
		}
		asks := strings.Contains(mail.HTML(), "Accept them")
		if asks != (e.ActorID == 0) {
			t.Errorf("actor %d: email asks to accept = %v", e.ActorID, asks)
		}
	}
}
