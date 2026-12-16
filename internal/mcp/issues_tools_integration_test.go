package mcp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"openloc/internal/auth"
	"openloc/internal/file"
	"openloc/internal/mcp"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/tracker"
	"openloc/internal/tracker/trackertest"
	"openloc/pkg/trackerapi"
)

const (
	toolReportIssue = "openloc_report_issue"
	issueVia        = "AI assistant"
)

// issueFixture is a server whose tracker is a fake, connected to the
// Store, with an owner and a linguist holding READ tokens.
type issueFixture struct {
	*fixture
	fake *trackertest.Fake
	svc  *tracker.Service
}

func newIssueFixture(t *testing.T) *issueFixture {
	t.Helper()
	return newIssueFixtureWithStore(t, file.NewMemoryStore())
}

func newIssueFixtureWithStore(t *testing.T, store *file.MemoryStore) *issueFixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	fake := trackertest.New(t)
	router, svc, _ := apptest.NewTestRouterWithTracker(t, pool, store, fake.URL, nil)
	trackertest.Connect(t, q, trackertest.Key, time.Now().Add(24*time.Hour))
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	f := &fixture{q: q, pool: pool, url: srv.URL}
	f.tenantA = testutil.SeedTenant(t, q, "McpTenantA")
	f.ownerA = testutil.SeedUserWithRole(t, q, f.tenantA.ID, "mcp-a@test.com", "pass", "owner")
	f.linguistA = testutil.SeedUserWithRole(t, q, f.tenantA.ID, "mcp-l@test.com", "pass", "linguist")
	f.tokenA = testutil.SeedAPIToken(t, q, f.tenantA.ID, f.ownerA.ID, auth.CapabilityRead, time.Hour)
	f.tokenLingA = testutil.SeedAPIToken(t, q, f.tenantA.ID, f.linguistA.ID, auth.CapabilityRead, time.Hour)
	return &issueFixture{fixture: f, fake: fake, svc: svc}
}

// filed is the issues the fake holds that user reported.
func (f *issueFixture) filed(userID int64) []trackertest.Issue {
	var out []trackertest.Issue
	for _, i := range f.fake.Issues() {
		if i.ReporterID == userID {
			out = append(out, i)
		}
	}
	return out
}

// filedCalls is how many reports reached the tracker's create endpoint.
func (f *issueFixture) filedCalls() int {
	return len(f.fake.CallsTo("POST", trackerapi.PathIssues))
}

type reportOut struct {
	Status       string                 `json:"status"`
	ConfirmToken string                 `json:"confirm_token"`
	Preview      *mcp.Preview           `json:"preview"`
	Result       *mcp.ReportIssueResult `json:"result"`
}

func bugArgs(title string) map[string]any {
	return map[string]any{"kind": "bug", "severity": "critical", "priority": "high", "areas": []string{"editor", "chat"}, "title": title,
		"description": "The export button does nothing.", "page": "/projects/7/jobs/9/edit?tab=qa"}
}

// A READ token reports an issue: the first call previews and files nothing,
// the confirmed call files it with the caller's role, the page and how it was
// sent, and the reporter can then read it through the tools.
func TestIntegrationMCPReportIssue_ReadTokenPreviewsThenFiles(t *testing.T) {
	f := newIssueFixture(t)
	for name, c := range map[string]struct {
		token, role string
		userID      int64
	}{
		"owner":    {f.tokenA, "owner", f.ownerA.ID},
		"linguist": {f.tokenLingA, "linguist", f.linguistA.ID},
	} {
		t.Run(name, func(t *testing.T) {
			s := connect(t, f.url, c.token)
			args := bugArgs("Export does nothing for " + name)
			var first reportOut
			if isErr, text := callTool(t, s, toolReportIssue, args, &first); isErr {
				t.Fatalf("preview: %s", text)
			}
			if first.Status != "needs_confirmation" || first.ConfirmToken == "" || first.Preview == nil ||
				!strings.Contains(first.Preview.Summary, "Bug (Critical), High priority, AI assistant (chat), Editor") {
				t.Fatalf("preview = %+v", first)
			}
			created := f.filedCalls()
			if n := len(f.filed(c.userID)); n != 0 {
				t.Fatalf("the preview filed %d issues", n)
			}

			if f.filedCalls() != created {
				t.Fatal("the preview sent a create call to the tracker")
			}
			args["confirm_token"] = first.ConfirmToken
			var done reportOut
			if isErr, text := callTool(t, s, toolReportIssue, args, &done); isErr {
				t.Fatalf("confirm: %s", text)
			}
			if done.Status != "done" || done.Result == nil || done.Result.Status != "open" ||
				done.Result.Path != "/issues/"+itoa(done.Result.ID) {
				t.Fatalf("done = %+v", done)
			}
			filed := f.filed(c.userID)
			if len(filed) != 1 || filed[0].ID != done.Result.ID || filed[0].OrgID != f.tenantA.ID || filed[0].Title != args["title"] {
				t.Fatalf("the tracker holds %+v", filed)
			}
			if p := filed[0].ReportedPriority; p == nil || *p != "high" {
				t.Errorf("reported priority = %v, want high", p)
			}
			var issueCtx map[string]any
			if err := json.Unmarshal(filed[0].Context, &issueCtx); err != nil {
				t.Fatal(err)
			}
			if issueCtx["role"] != c.role || issueCtx["path"] != args["page"] || issueCtx["via"] != issueVia {
				t.Errorf("context = %v", issueCtx)
			}
		})
	}
}

// What the tracker refuses is refused at the preview, before the user is
// asked to confirm; a token for other arguments is refused.
func TestIntegrationMCPReportIssue_Refusals(t *testing.T) {
	f := newIssueFixture(t)
	s := connect(t, f.url, f.tokenA)
	noSeverity := bugArgs("No severity")
	delete(noSeverity, "severity")
	noPriority := bugArgs("No priority")
	delete(noPriority, "priority")
	unknownPriority := bugArgs("Urgent")
	unknownPriority["priority"] = "urgent"
	featureWithSeverity := bugArgs("Feature")
	featureWithSeverity["kind"] = "feature_request"
	noTitle := bugArgs("")
	delete(noTitle, "title")
	for name, args := range map[string]map[string]any{
		"bug without severity":  noSeverity,
		"no priority":           noPriority,
		"unknown priority":      unknownPriority,
		"severity on a non-bug": featureWithSeverity,
		"bug without a title":   noTitle,
		"unknown kind":          map[string]any{"kind": "praise", "priority": "low", "title": "x", "description": "y"},
		"empty description":     map[string]any{"kind": "enhancement", "title": "x", "description": " "},
	} {
		t.Run(name, func(t *testing.T) {
			if isErr, _ := callTool(t, s, toolReportIssue, args, nil); !isErr {
				t.Error("preview accepted it")
			}
		})
	}

	var first reportOut
	callTool(t, s, toolReportIssue, bugArgs("Original"), &first)
	changed := bugArgs("Changed after the preview")
	changed["confirm_token"] = first.ConfirmToken
	if isErr, _ := callTool(t, s, toolReportIssue, changed, nil); !isErr {
		t.Error("a confirm token for other arguments was accepted")
	}
	if n := len(f.fake.Issues()); n != 0 || f.filedCalls() != 0 {
		t.Errorf("%d issues filed, %d create calls", n, f.filedCalls())
	}
}

// A server with no tracker takes no reports: the tool is not listed, for any
// role, and one with a tracker lists it for every role.
func TestIntegrationMCPReportIssue_ListedOnlyWhenReportsAreOn(t *testing.T) {
	for name, c := range map[string]struct {
		fixture func(*testing.T) *fixture
		listed  bool
	}{
		"no tracker": {newFixture, false},
		"tracker":    {func(t *testing.T) *fixture { return newIssueFixture(t).fixture }, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := c.fixture(t)
			for role, token := range map[string]string{"owner": f.tokenA, "linguist": f.tokenLingA} {
				if got := slices.Contains(listToolNames(t, connect(t, f.url, token)), toolReportIssue); got != c.listed {
					t.Errorf("%s: listed = %v, want %v", role, got, c.listed)
				}
			}
		})
	}
}

// Without access to the Store the tools are still listed, and
// every issue tool answers an error that says reports are unavailable. The
// tracker is not called.
func TestIntegrationMCPIssues_NoStoreAccessSaysReportsAreUnavailable(t *testing.T) {
	f := newIssueFixture(t)
	if err := f.q.DeleteAppStoreConnection(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := connect(t, f.url, writeToken(t, f.fixture, f.tenantA.ID, f.ownerA.ID))
	for tool, args := range map[string]map[string]any{
		toolReportIssue:             bugArgs("Export does nothing"),
		"openloc_list_issues":       {},
		"openloc_get_issue":         {"issue_id": 1},
		"openloc_reply_to_issue":    {"issue_id": 1, "text": "Hi"},
		"openloc_confirm_issue_fix": {"issue_id": 1},
		"openloc_reopen_issue":      {"issue_id": 1},
		"openloc_update_issue":      {"issue_id": 1, "kind": "enhancement"},
		"openloc_answer_issue_questions": {"issue_id": 1, "entry_id": 1,
			"answers": []map[string]any{{"option": "Yes"}}},
	} {
		isErr, text := callTool(t, s, tool, args, nil)
		if !isErr || !strings.Contains(text, "Issue reports need") {
			t.Errorf("%s: error %v, %q", tool, isErr, text)
		}
	}
	if calls := f.fake.Calls(); len(calls) != 0 {
		t.Errorf("the tracker got %d calls without store access", len(calls))
	}
}

// A check from an MCP client other than the built-in assistant is the
// reporter's own claim: the preview signs none and the report sends none.
func TestIntegrationMCPReportIssue_ExternalClientCheckIsIgnored(t *testing.T) {
	f := newIssueFixture(t)
	s := connect(t, f.url, f.tokenA)
	args := bugArgs("Editor stops at 100")
	args["verification"], args["verification_note"] = "verified", "I saw it myself."
	var first reportOut
	if isErr, text := callTool(t, s, toolReportIssue, args, &first); isErr {
		t.Fatalf("preview: %s", text)
	}
	if first.Preview == nil || first.Preview.VerificationToken != "" {
		t.Fatalf("an external client got a verification token: %+v", first.Preview)
	}
	args["confirm_token"] = first.ConfirmToken
	var done reportOut
	if isErr, text := callTool(t, s, toolReportIssue, args, &done); isErr || done.Result == nil {
		t.Fatalf("confirm: %s", text)
	}
	filed := f.filed(f.ownerA.ID)
	if len(filed) != 1 {
		t.Fatalf("%d issues filed", len(filed))
	}
	if v := filed[0]; v.Verification != "" || v.VerificationNote != "" || v.VerificationTokenID != "" {
		t.Errorf("stored an external client's check: %+v", v)
	}
}

// The built-in assistant's check is kept: the preview hands the browser a
// token, and the confirmed report reaches the tracker as the result, the note
// and the token's id, never the token itself.
func TestIntegrationMCPReportIssue_BuiltInAssistantCheckIsKept(t *testing.T) {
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

	args := bugArgs("Editor stops at 100")
	args["verification"], args["verification_note"] = "verified", "The grid stops after row 100."
	var first reportOut
	isErr, text := callInProcess(t, cs, toolReportIssue, args)
	if err := json.Unmarshal([]byte(text), &first); isErr || err != nil || first.Preview == nil || first.Preview.VerificationToken == "" {
		t.Fatalf("preview: %v %v %s", isErr, err, text)
	}
	args["confirm_token"] = first.ConfirmToken
	if isErr, text := callInProcess(t, cs, toolReportIssue, args); isErr {
		t.Fatalf("confirm: %s", text)
	}
	filed := f.filed(f.ownerA.ID)
	if len(filed) != 1 || filed[0].Verification != "verified" || filed[0].VerificationNote != "The grid stops after row 100." ||
		filed[0].VerificationTokenID == "" {
		t.Fatalf("filed = %+v", filed)
	}
	for _, c := range f.fake.CallsTo("POST", trackerapi.PathIssues) {
		for k, v := range c.Form {
			if v == first.Preview.VerificationToken {
				t.Errorf("the token itself went to the tracker in %q", k)
			}
		}
	}
}

// The schema tells the model the screenshot limit the server enforces.
func TestIntegrationMCPReportIssue_ScreenshotLimit(t *testing.T) {
	f := newIssueFixture(t)
	s := connect(t, f.url, f.tokenA)
	tools, err := s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("At most %d.", tracker.MaxScreenshots)
	i := slices.IndexFunc(tools.Tools, func(tool *sdk.Tool) bool { return tool.Name == toolReportIssue })
	if i < 0 {
		t.Fatal("the report tool is not listed")
	}
	if raw, _ := json.Marshal(tools.Tools[i].InputSchema); !strings.Contains(string(raw), want) {
		t.Errorf("attachment_upload_ids does not say %q: %s", want, raw)
	}
	args := bugArgs("Too many")
	ids := make([]string, tracker.MaxScreenshots+1)
	for n := range ids {
		ids[n] = fmt.Sprintf("upload-%d", n)
	}
	args["attachment_upload_ids"] = ids
	refusal := fmt.Sprintf("at most %d screenshots", tracker.MaxScreenshots)
	if isErr, text := callTool(t, s, toolReportIssue, args, nil); !isErr || !strings.Contains(text, refusal) {
		t.Errorf("%d screenshots: %v %s", len(ids), isErr, text)
	}
}

// The report attaches the screenshots the user sent in the conversation: their
// own unexpired uploads, images only, checked at the preview.
func TestIntegrationMCPReportIssue_AttachesScreenshots(t *testing.T) {
	store := file.NewMemoryStore()
	f := newIssueFixtureWithStore(t, store)
	s := connect(t, f.url, f.tokenA)
	png := testutil.PNG("screenshot")
	shot := stageUpload(t, f.fixture, store, f.tenantA.ID, f.ownerA.ID, "screenshot.png", png)
	notImage := stageUpload(t, f.fixture, store, f.tenantA.ID, f.ownerA.ID, "notes.txt", []byte("plain text"))
	theirs := stageUpload(t, f.fixture, store, f.tenantA.ID, f.linguistA.ID, "theirs.png", png)

	for name, id := range map[string]string{"not an image": notImage, "a colleague's upload": theirs, "made up": "00000000-0000-0000-0000-000000000000"} {
		args := bugArgs("Bad attachment")
		args["attachment_upload_ids"] = []string{id}
		if isErr, _ := callTool(t, s, toolReportIssue, args, nil); !isErr {
			t.Errorf("%s: the preview accepted it", name)
		}
	}
	if n := len(f.fake.Calls()); n != 0 {
		t.Errorf("a refused attachment still reached the tracker (%d calls)", n)
	}

	args := bugArgs("Grid is empty")
	args["attachment_upload_ids"] = []string{shot}
	var first reportOut
	if isErr, text := callTool(t, s, toolReportIssue, args, &first); isErr {
		t.Fatalf("preview: %s", text)
	}
	args["confirm_token"] = first.ConfirmToken
	var done reportOut
	if isErr, text := callTool(t, s, toolReportIssue, args, &done); isErr || done.Result == nil {
		t.Fatalf("confirm: %s", text)
	}
	filed := f.filed(f.ownerA.ID)
	if len(filed) != 1 || len(filed[0].Attachments) != 1 || filed[0].Attachments[0].Filename != "screenshot.png" ||
		!slices.Equal(filed[0].FileData["screenshot.png"], png) {
		t.Errorf("attachments = %+v", filed)
	}
}
