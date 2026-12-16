package mcp_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"openloc/internal/auth"
	"openloc/internal/mcp"
	"openloc/pkg/trackerapi"
)

// hasPriority reports a priority on an issue the fake tracker holds. A
// question or feedback has an empty one there, as the tracker answers it.
func hasPriority(p *string) bool { return p != nil && *p != "" }

// A question and feedback go with no priority and no severity: the preview
// names the kind and the areas only and says what the support team does with
// it, and the confirmed call files it. The fake tracker refuses a priority on
// either kind and answers the filed issue with an empty one, which the tools
// show as no priority.
func TestIntegrationMCPReportIssue_QuestionAndFeedbackHaveNoPriority(t *testing.T) {
	f := newIssueFixture(t)
	s := connect(t, f.url, f.tokenA)
	for _, c := range []struct{ kind, summary, followUp string }{
		{"question", "Send “Locking a segment” to the support team: Question, Editor.", "The support team answers under Reported issues"},
		{"feedback", "Send “Locking a segment” to the support team: Feedback, Editor.", "The support team reads every feedback."},
	} {
		args := map[string]any{"kind": c.kind, "areas": []string{"editor"}, "title": "Locking a segment",
			"description": "I could not find how to lock a segment in job 34."}
		var first reportOut
		if isErr, text := callTool(t, s, toolReportIssue, args, &first); isErr {
			t.Fatalf("%s preview: %s", c.kind, text)
		}
		if first.Preview == nil || first.Preview.Summary != c.summary {
			t.Fatalf("%s preview = %+v, want %q", c.kind, first.Preview, c.summary)
		}
		if !strings.Contains(strings.Join(first.Preview.Effects, " "), c.followUp) {
			t.Errorf("%s effects = %q, want %q among them", c.kind, first.Preview.Effects, c.followUp)
		}
		args["confirm_token"] = first.ConfirmToken
		var done reportOut
		if isErr, text := callTool(t, s, toolReportIssue, args, &done); isErr || done.Result == nil {
			t.Fatalf("%s confirm: %s", c.kind, text)
		}
	}
	filed := f.filed(f.ownerA.ID)
	if len(filed) != 2 {
		t.Fatalf("%d issues filed, want 2", len(filed))
	}
	for _, i := range filed {
		if hasPriority(i.ReportedPriority) || i.Severity != nil {
			t.Errorf("%s filed with priority %v, severity %v", i.Kind, i.ReportedPriority, i.Severity)
		}
		var shown map[string]any
		if isErr, text := callTool(t, s, "openloc_get_issue", map[string]any{"issue_id": i.ID}, &shown); isErr {
			t.Fatalf("get the %s: %s", i.Kind, text)
		}
		if p, ok := shown["priority"]; ok || shown["kind"] != i.Kind {
			t.Errorf("the %s is shown as kind %v with priority %q, want no priority", i.Kind, shown["kind"], p)
		}
	}
	// Any other kind still needs its priority.
	args := map[string]any{"kind": "enhancement", "title": "Faster export", "description": "Export in the background."}
	if isErr, text := callTool(t, s, toolReportIssue, args, nil); !isErr || !strings.Contains(text, "Pick a priority") {
		t.Errorf("an enhancement without a priority: %v %s", isErr, text)
	}
}

// A model's stray priority, severity, check or screenshot on feedback does
// not block it and never reaches the tracker, also from the built-in
// assistant, whose check on a bug is kept. Without a title, the text's first
// words name it.
func TestIntegrationMCPReportIssue_FeedbackDropsWhatItDoesNotHave(t *testing.T) {
	f := newIssueFixture(t)
	b := mcp.NewDirectBackend(f.q)
	mcp.WireTracker(b, f.svc)
	srv, err := mcp.NewServer(mcp.Deps{Backend: b, Audit: f.q, Version: "test", IssueReports: true,
		ConfirmKey: mcp.DeriveConfirmKey([]byte("test-confirm-key"))})
	if err != nil {
		t.Fatal(err)
	}
	ctx := auth.WithClaims(context.Background(), &auth.Claims{TenantID: f.tenantA.ID, UserID: f.ownerA.ID, Role: "owner"})
	cs, err := srv.ConnectInProcess(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	args := map[string]any{"kind": "feedback", "severity": "major", "priority": "high", "description": "The editor is fast.",
		"verification": "verified", "verification_note": "Seen.", "attachment_upload_ids": []string{"not-an-upload"}}
	var first reportOut
	isErr, text := callInProcess(t, cs, toolReportIssue, args)
	if err := json.Unmarshal([]byte(text), &first); isErr || err != nil || first.Preview == nil {
		t.Fatalf("preview: %v %v %s", isErr, err, text)
	}
	if first.Preview.VerificationToken != "" {
		t.Error("feedback got a verification token")
	}
	if want := "Send “The editor is fast.” to the support team: Feedback, Other."; first.Preview.Summary != want {
		t.Errorf("summary = %q, want %q", first.Preview.Summary, want)
	}
	args["confirm_token"] = first.ConfirmToken
	if isErr, text := callInProcess(t, cs, toolReportIssue, args); isErr {
		t.Fatalf("confirm: %s", text)
	}
	filed := f.filed(f.ownerA.ID)
	if len(filed) != 1 {
		t.Fatalf("%d issues filed", len(filed))
	}
	i := filed[0]
	if i.Title != "The editor is fast." || hasPriority(i.ReportedPriority) || i.Severity != nil || i.Verification != "" ||
		i.VerificationTokenID != "" || len(i.Attachments) != 0 {
		t.Errorf("filed = %+v", i)
	}
	if calls := f.fake.CallsTo("POST", trackerapi.PathIssues); len(calls) != 1 || len(calls[0].Files) != 0 {
		t.Errorf("create calls = %+v", calls)
	}
}
