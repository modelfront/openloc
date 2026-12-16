package chat

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"openloc/internal/auth"
)

// The rules for a question or feedback are part of the base prompt on every
// message, for every role and in a vendor org, and only where reports are on.
func TestLightReportRulesNeedIssueReports(t *testing.T) {
	vendor := &auth.VendorAIAccess{}
	for _, role := range []string{auth.RoleOwner, auth.RoleAdmin, auth.RoleProjectManager, auth.RoleLinguist} {
		for _, access := range []*auth.VendorAIAccess{nil, vendor} {
			claims := &auth.Claims{TenantID: 1, UserID: 1, Role: role}
			on := systemPrompt(claims, false, true, "", nil, access).Stable
			for _, want := range []string{
				`"Ask the support team"`, `"Send feedback"`, `"No, thanks"`,
				"You never send one by yourself: you offer it.",
				"you searched the docs and the data and found no answer, or the user says your answer did not help",
				"the user gives an opinion about OpenLoc",
				"the user wants something OpenLoc does not do, or something does not work as they expect",
				"One offer per problem.",
				"Do not load the report-an-issue playbook for it.",
				"at most 80 words of your own",
				"A question ends with one line that says what you already checked.",
				"Never cut what the user wrote or asks to add, also past 80 words.",
				`A message that starts with "My feedback for the support team:"`,
			} {
				if !strings.Contains(on, want) {
					t.Errorf("%s (vendor %t): the prompt lacks %q", role, access != nil, want)
				}
			}
			off := systemPrompt(claims, false, false, "", nil, access).Stable
			for _, never := range []string{"Send feedback", "Ask the support team", reportIssueToolName} {
				if strings.Contains(off, never) {
					t.Errorf("%s (vendor %t): with reports off the prompt says %q", role, access != nil, never)
				}
			}
		}
	}
}

// The words the "Give feedback" button puts in the message box, shared with
// the panel's chat-starters.test.ts: a message that starts with them is
// feedback the light way.
func TestFeedbackPromptStartsALightReport(t *testing.T) {
	raw, err := os.ReadFile("testdata/feedback_prompt.json")
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Prompt  string `json:"prompt"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	if c.Prompt != feedbackPrefix+" " {
		t.Errorf("the button's words = %q, want the prefix %q and a space (testdata/feedback_prompt.json)", c.Prompt, feedbackPrefix)
	}
	if !lightReportEntry(c.Message) {
		t.Errorf("%q does not start a light report", c.Message)
	}
}

func TestLightReportEntry(t *testing.T) {
	for message, want := range map[string]bool{
		"Ask the support team":                        true,
		"Send feedback":                               true,
		"  Send feedback\n":                           true,
		"My feedback for the support team: too slow":  true,
		"My feedback for the support team:":           true,
		"No, thanks":                                  false,
		"the export is broken":                        false,
		"Send feedback to my translators about job 3": false,
		"I have feedback for the support team":        false,
	} {
		if got := lightReportEntry(message); got != want {
			t.Errorf("lightReportEntry(%q) = %t, want %t", message, got, want)
		}
	}
}
