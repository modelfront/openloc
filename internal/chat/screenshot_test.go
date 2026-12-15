package chat

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// The stored shape of a screenshot message, shared with the panel's
// chat-history.test.ts, which must strip exactly this marker.
func TestScreenshotMessageShape(t *testing.T) {
	raw, err := os.ReadFile("testdata/screenshot_message.json")
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		UploadID string `json:"upload_id"`
		Sent     string `json:"sent"`
		Stored   string `json:"stored"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	if got := withScreenshotMarker(c.Sent, c.UploadID); got != c.Stored {
		t.Errorf("stored message =\n%q\nwant (testdata/screenshot_message.json)\n%q", got, c.Stored)
	}
}

// One ask brings one screenshot: a model that promises "attach both" leaves
// the user with a card that takes one. Several come one ask at a time.
func TestScreenshotToolTakesOneAtATime(t *testing.T) {
	desc := screenshotToolDef().Description
	for _, want := range []string{"One screenshot per ask", "ask for the next"} {
		if !strings.Contains(desc, want) {
			t.Errorf("ask_for_screenshot description lacks %q:\n%s", want, desc)
		}
	}
}

// Anything about what a page shows gets a screenshot ask before the draft,
// even when the data already explains it: the support team sees the page.
func TestScreenshotToolCoversEveryVisualProblem(t *testing.T) {
	desc := screenshotToolDef().Description
	for _, want := range []string{"what a page shows", "before you draft", "even when the data already explains"} {
		if !strings.Contains(desc, want) {
			t.Errorf("ask_for_screenshot description lacks %q:\n%s", want, desc)
		}
	}
}

// The report playbook asks for a screenshot on every visual problem, and
// keeps "I could not see the screen" out of the report body: that belongs in
// the chat and in the verdict.
func TestReportPlaybookScreenshotRules(t *testing.T) {
	body, isErr := executeGetPlaybook(json.RawMessage(`{"name":"report-an-issue"}`), RunOptions{IssueReports: true})
	if isErr {
		t.Fatalf("get_playbook: %s", body)
	}
	for _, want := range []string{
		"what a page shows",
		"even when the data already explains",
		"never in the description",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("report-an-issue playbook lacks %q", want)
		}
	}
	if strings.Contains(body, "Only when the problem is visual") {
		t.Error("report-an-issue playbook still limits screenshots to visual problems only")
	}
}

// A report in QA goes back to the team only through a reopen: the playbook
// sends the assistant to the reopen and confirm tools there, not to a reply.
func TestReportPlaybookQARules(t *testing.T) {
	body, isErr := executeGetPlaybook(json.RawMessage(`{"name":"report-an-issue"}`), RunOptions{IssueReports: true})
	if isErr {
		t.Fatalf("get_playbook: %s", body)
	}
	for _, want := range []string{"status `qa`", "`openloc_reopen_issue`", "`openloc_confirm_issue_fix`"} {
		if !strings.Contains(body, want) {
			t.Errorf("report-an-issue playbook lacks %q", want)
		}
	}
}
