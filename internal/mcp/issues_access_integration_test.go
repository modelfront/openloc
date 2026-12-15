package mcp_test

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/mcp"
	"openloc/internal/mtengine"
	"openloc/internal/testutil"
	"openloc/internal/tracker"
	"openloc/internal/tracker/trackertest"
	"openloc/pkg/trackerapi"
)

var issueAccessTools = []string{
	"openloc_list_issues", "openloc_get_issue", "openloc_reply_to_issue",
	"openloc_confirm_issue_fix", "openloc_reopen_issue", "openloc_update_issue", "openloc_answer_issue_questions",
}

// issueWorld is an issue fixture with issues in two orgs.
type issueWorld struct {
	*issueFixture
	peer     db.User // a second linguist of org A
	ownerB   db.User
	bTenant  db.Tenant
	own      trackerapi.IssueView // the linguist's bug
	peerIss  trackerapi.IssueView // the peer's feature request, resolved
	ownerIss trackerapi.IssueView // the owner's enhancement
	otherIss trackerapi.IssueView // org B's issue
}

func newIssueWorld(t *testing.T) *issueWorld {
	t.Helper()
	ctx := context.Background()
	w := &issueWorld{issueFixture: newIssueFixture(t)}
	w.peer = testutil.SeedUserWithRole(t, w.q, w.tenantA.ID, "mcp-peer@test.com", "pass", "linguist")
	w.bTenant = testutil.SeedTenant(t, w.q, "McpIssuesB")
	w.ownerB = testutil.SeedUserWithRole(t, w.q, w.bTenant.ID, "mcp-ib@test.com", "pass", "owner")

	file := func(u db.User, tenantID int64, role, kind, severity, title string) trackerapi.IssueView {
		v, err := w.svc.Create(ctx, tracker.Member{TenantID: tenantID, UserID: u.ID, Role: role},
			tracker.NewIssue{Kind: kind, Severity: severity, ReportedPriority: "medium", Areas: []string{"editor"}, Title: title, Description: "Seeded for MCP."})
		if err != nil {
			t.Fatalf("file %s: %v", title, err)
		}
		return v
	}
	w.own = file(w.linguistA, w.tenantA.ID, "linguist", "bug", "major", "Linguist bug")
	w.peerIss = file(w.peer, w.tenantA.ID, "linguist", "feature_request", "", "Peer request")
	w.ownerIss = file(w.ownerA, w.tenantA.ID, "owner", "enhancement", "", "Owner enhancement")
	w.otherIss = file(w.ownerB, w.bTenant.ID, "owner", "bug", "minor", "Other org secret title")
	w.fake.SetStatus(w.peerIss.ID, "resolved")
	return w
}

type issueListOut struct {
	Issues []struct {
		ID    int64  `json:"id"`
		Title string `json:"title"`
	} `json:"issues"`
	Count int   `json:"count"`
	Total int64 `json:"total"`
}

type issueThreadOut struct {
	ID          int64    `json:"id"`
	Kind        string   `json:"kind"`
	Severity    *string  `json:"severity"`
	Priority    *string  `json:"priority"`
	Areas       []string `json:"areas"`
	Status      string   `json:"status"`
	ConfirmedAt *string  `json:"confirmed_at"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Entries     []struct {
		AuthorSide string  `json:"author_side"`
		Text       *string `json:"text"`
	} `json:"entries"`
}

func listIssues(t *testing.T, s *sdk.ClientSession, args map[string]any) (titles []string, total int64) {
	t.Helper()
	var page issueListOut
	if isErr, text := callTool(t, s, "openloc_list_issues", args, &page); isErr {
		t.Fatalf("list issues: %s", text)
	}
	for _, i := range page.Issues {
		titles = append(titles, i.Title)
	}
	if page.Count != len(page.Issues) {
		t.Errorf("count %d for %d issues", page.Count, len(page.Issues))
	}
	slices.Sort(titles)
	return titles, page.Total
}

// Each caller lists what the app's Reported issues page shows them: a manager
// the org's issues, a linguist their own; another org's never. total counts
// the same list.
func TestIntegrationMCPIssues_ListFollowsTheApp(t *testing.T) {
	w := newIssueWorld(t)
	owner, linguist := connect(t, w.url, w.tokenA), connect(t, w.url, w.tokenLingA)
	ownerB := connect(t, w.url, testutil.SeedAPIToken(t, w.q, w.bTenant.ID, w.ownerB.ID, auth.CapabilityRead, time.Hour))
	for name, c := range map[string]struct {
		s    *sdk.ClientSession
		want []string
	}{
		"owner, the org's":    {owner, []string{"Linguist bug", "Owner enhancement", "Peer request"}},
		"linguist, their own": {linguist, []string{"Linguist bug"}},
		"other org's owner":   {ownerB, []string{"Other org secret title"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, total := listIssues(t, c.s, nil)
			if !slices.Equal(got, c.want) || total != int64(len(c.want)) {
				t.Errorf("titles %v (total %d), want %v", got, total, c.want)
			}
		})
	}
}

// The list tool passes the caller's filters on to the tracker, and the call
// carries the caller's org, user and role.
func TestIntegrationMCPIssues_ListSendsFiltersAsTheCaller(t *testing.T) {
	w := newIssueWorld(t)
	linguist := connect(t, w.url, w.tokenLingA)
	listIssues(t, linguist, map[string]any{"statuses": []string{"open", "needs_info"}, "kinds": []string{"bug"},
		"areas": []string{"tm"}, "severities": []string{"major"}, "query": "export", "sort": "-kind", "limit": 7})
	calls := w.fake.CallsTo("GET", trackerapi.PathIssues)
	last := calls[len(calls)-1]
	q, err := url.ParseQuery(last.Query)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		trackerapi.QueryStatus: "open,needs_info", trackerapi.QueryKind: "bug", trackerapi.QueryArea: "tm",
		trackerapi.QuerySeverity: "major", trackerapi.QueryText: "export", trackerapi.QuerySort: "-kind", trackerapi.QueryLimit: "7",
	} {
		if q.Get(key) != want {
			t.Errorf("%s = %q, want %q", key, q.Get(key), want)
		}
	}
	if a := last.Actor; a == nil || a.Org.ID != w.tenantA.ID || a.User.ID != w.linguistA.ID || a.User.Role != "linguist" {
		t.Errorf("actor = %+v", a)
	}
}

// One issue reads as the app shows it: never another org's, never a
// colleague's to a linguist.
func TestIntegrationMCPIssues_GetFollowsTheApp(t *testing.T) {
	w := newIssueWorld(t)
	owner, linguist := connect(t, w.url, w.tokenA), connect(t, w.url, w.tokenLingA)
	for name, c := range map[string]struct {
		s  *sdk.ClientSession
		id int64
	}{"another org's issue": {owner, w.otherIss.ID}, "a colleague's, to a linguist": {linguist, w.peerIss.ID}} {
		isErr, text := callTool(t, c.s, "openloc_get_issue", map[string]any{"issue_id": c.id}, nil)
		if !isErr || strings.Contains(text, "Other org secret title") || strings.Contains(text, "Peer request") {
			t.Errorf("%s: read (%s)", name, text)
		}
		assertOpaqueNotFound(t, text)
	}

	var own issueThreadOut
	if isErr, text := callTool(t, linguist, "openloc_get_issue", map[string]any{"issue_id": w.own.ID}, &own); isErr ||
		own.ID != w.own.ID || own.Title != "Linguist bug" || own.Description != "Seeded for MCP." {
		t.Errorf("the linguist's own issue: %s", text)
	}
	var colleague issueThreadOut
	if isErr, text := callTool(t, owner, "openloc_get_issue", map[string]any{"issue_id": w.peerIss.ID}, &colleague); isErr || colleague.Title != "Peer request" {
		t.Errorf("a manager reads a colleague's issue: %s", text)
	}
}

// Replies, fix confirmations and updates need write access, act only where
// the app lets the caller act, and do what the app does.
func TestIntegrationMCPIssues_Actions(t *testing.T) {
	w := newIssueWorld(t)
	readOwner := connect(t, w.url, w.tokenA)
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"openloc_reply_to_issue", map[string]any{"issue_id": w.peerIss.ID, "text": "Still broken."}},
		{"openloc_confirm_issue_fix", map[string]any{"issue_id": w.peerIss.ID}},
		{"openloc_reopen_issue", map[string]any{"issue_id": w.peerIss.ID}},
		{"openloc_update_issue", map[string]any{"issue_id": w.peerIss.ID, "kind": "enhancement"}},
	} {
		if isErr, _ := callTool(t, readOwner, c.tool, c.args, nil); !isErr {
			t.Errorf("%s with a read key ran", c.tool)
		}
	}
	writes := func() int {
		n := 0
		for _, c := range w.fake.Calls() {
			if c.Method != "GET" && c.Path != trackerapi.PathIssues {
				n++
			}
		}
		return n
	}
	if n := writes(); n != 0 {
		t.Fatalf("read keys reached the tracker with %d writes", n)
	}

	// The peer's issue, fixed and waiting in QA for the reporter to test it.
	qaIss, err := w.svc.Create(context.Background(), tracker.Member{TenantID: w.tenantA.ID, UserID: w.peer.ID, Role: "linguist"},
		tracker.NewIssue{Kind: "bug", Severity: "minor", ReportedPriority: "medium", Areas: []string{"editor"}, Title: "Peer bug", Description: "In QA."})
	if err != nil {
		t.Fatal(err)
	}
	w.fake.SetStatus(qaIss.ID, "qa")

	owner := connect(t, w.url, writeToken(t, w.fixture, w.tenantA.ID, w.ownerA.ID))
	linguist := connect(t, w.url, writeToken(t, w.fixture, w.tenantA.ID, w.linguistA.ID))
	ownerB := connect(t, w.url, writeToken(t, w.fixture, w.bTenant.ID, w.ownerB.ID))

	// Outside the caller's scope: not found, nothing changes.
	for name, c := range map[string]struct {
		s    *sdk.ClientSession
		tool string
		args map[string]any
	}{
		"a linguist replies to a colleague's": {linguist, "openloc_reply_to_issue", map[string]any{"issue_id": w.peerIss.ID, "text": "Hi"}},
		"another org replies":                 {ownerB, "openloc_reply_to_issue", map[string]any{"issue_id": w.peerIss.ID, "text": "Hi"}},
		"another org confirms":                {ownerB, "openloc_confirm_issue_fix", map[string]any{"issue_id": w.peerIss.ID}},
		"another org reopens":                 {ownerB, "openloc_reopen_issue", map[string]any{"issue_id": qaIss.ID}},
		"a linguist reopens a colleague's":    {linguist, "openloc_reopen_issue", map[string]any{"issue_id": qaIss.ID}},
		"another org changes the kind":        {ownerB, "openloc_update_issue", map[string]any{"issue_id": w.own.ID, "kind": "enhancement"}},
		"another org edits the title":         {ownerB, "openloc_update_issue", map[string]any{"issue_id": w.own.ID, "title": "Taken over"}},
	} {
		isErr, text := callTool(t, c.s, c.tool, c.args, nil)
		if !isErr {
			t.Errorf("%s: ran", name)
			continue
		}
		assertOpaqueNotFound(t, text)
	}
	for _, i := range w.fake.Issues() {
		if i.ID == qaIss.ID && i.Status != "qa" ||
			i.ID == w.peerIss.ID && (i.Status != "resolved" || len(i.Comments) != 0) || i.ID == w.own.ID && (i.Kind != "bug" || i.Title != "Linguist bug") {
			t.Fatalf("a refused call changed %+v", i)
		}
	}

	// A manager's reply to a colleague's resolved issue reopens it.
	var replied issueThreadOut
	if isErr, text := callTool(t, owner, "openloc_reply_to_issue", map[string]any{"issue_id": w.peerIss.ID, "text": "The fix does not work."}, &replied); isErr ||
		replied.Status != "open" || len(replied.Entries) != 1 || replied.Entries[0].Text == nil || *replied.Entries[0].Text != "The fix does not work." {
		t.Errorf("reply: %s", text)
	}

	// Confirming needs a resolved issue.
	if isErr, text := callTool(t, linguist, "openloc_confirm_issue_fix", map[string]any{"issue_id": w.own.ID}, nil); !isErr || strings.Contains(text, "tracker is not reachable") {
		t.Errorf("an open issue's fix was confirmed, or the refusal hides its reason: %v %s", isErr, text)
	}
	w.fake.SetStatus(w.own.ID, "resolved")
	var confirmed issueThreadOut
	if isErr, text := callTool(t, linguist, "openloc_confirm_issue_fix", map[string]any{"issue_id": w.own.ID}, &confirmed); isErr || confirmed.ConfirmedAt == nil {
		t.Errorf("confirm: %s", text)
	}

	// An issue in QA: a manager's reopen sends it back to open, as the
	// caller, on the reopen route; reopening is refused on any other status.
	var reopened issueThreadOut
	if isErr, text := callTool(t, owner, "openloc_reopen_issue", map[string]any{"issue_id": qaIss.ID}, &reopened); isErr || reopened.Status != "open" {
		t.Errorf("reopen: %s", text)
	}
	if n := slices.IndexFunc(w.fake.CallsTo("POST", trackerapi.ReopenPath(qaIss.ID)), func(c trackertest.Call) bool {
		return c.Actor != nil && c.Actor.User.ID == w.ownerA.ID
	}); n < 0 {
		t.Error("the reopen did not reach the tracker's reopen route as the caller")
	}
	if isErr, text := callTool(t, owner, "openloc_reopen_issue", map[string]any{"issue_id": qaIss.ID}, nil); !isErr || strings.Contains(text, "tracker is not reachable") {
		t.Errorf("an open issue was reopened, or the refusal hides its reason: %v %s", isErr, text)
	}
	// Confirming the fix of an issue in QA resolves it.
	w.fake.SetStatus(qaIss.ID, "qa")
	var qaConfirmed issueThreadOut
	if isErr, text := callTool(t, owner, "openloc_confirm_issue_fix", map[string]any{"issue_id": qaIss.ID}, &qaConfirmed); isErr ||
		qaConfirmed.Status != "resolved" || qaConfirmed.ConfirmedAt == nil {
		t.Errorf("confirm in QA: %s", text)
	}

	// Updates change what they are given and leave the rest.
	var changed issueThreadOut
	if isErr, text := callTool(t, linguist, "openloc_update_issue", map[string]any{"issue_id": w.own.ID, "kind": "enhancement"}, &changed); isErr ||
		changed.Kind != "enhancement" || changed.Title != "Linguist bug" {
		t.Errorf("kind change: %s", text)
	}
	var moved issueThreadOut
	if isErr, text := callTool(t, linguist, "openloc_update_issue", map[string]any{"issue_id": w.own.ID, "areas": []string{"tm", "qa"}}, &moved); isErr || !slices.Equal(moved.Areas, []string{"qa", "tm"}) {
		t.Errorf("area change: %s", text)
	}
	var kept issueThreadOut
	if isErr, text := callTool(t, linguist, "openloc_update_issue", map[string]any{"issue_id": w.own.ID, "kind": "bug"}, &kept); isErr || !slices.Equal(kept.Areas, []string{"qa", "tm"}) {
		t.Errorf("areas left out changed: %s", text)
	}
	var raised issueThreadOut
	if isErr, text := callTool(t, linguist, "openloc_update_issue", map[string]any{"issue_id": w.own.ID, "priority": "high"}, &raised); isErr ||
		raised.Priority == nil || *raised.Priority != "high" {
		t.Errorf("priority change: %s", text)
	}
	if isErr, text := callTool(t, linguist, "openloc_update_issue", map[string]any{"issue_id": w.own.ID, "priority": "urgent"}, nil); !isErr ||
		!strings.Contains(text, "Pick a priority") {
		t.Errorf("an unknown priority: %v %s", isErr, text)
	}
	var cleared issueThreadOut
	if isErr, text := callTool(t, linguist, "openloc_update_issue", map[string]any{"issue_id": w.own.ID, "areas": []string{}}, &cleared); isErr || !slices.Equal(cleared.Areas, []string{"other"}) {
		t.Errorf("an empty areas list: %s", text)
	}

	// Only the reporter edits the title and description; a manager who sees
	// the issue may not.
	isErr, text := callTool(t, owner, "openloc_update_issue", map[string]any{"issue_id": w.own.ID, "title": "Taken over"}, nil)
	if !isErr || !strings.Contains(text, "Only the reporter") {
		t.Errorf("a manager edited a colleague's title: %v %s", isErr, text)
	}
	var edited issueThreadOut
	isErr, text = callTool(t, linguist, "openloc_update_issue",
		map[string]any{"issue_id": w.own.ID, "title": "Export fails on DOCX", "description": "It fails on **DOCX** only."}, &edited)
	if isErr || edited.Title != "Export fails on DOCX" || edited.Description != "It fails on **DOCX** only." {
		t.Fatalf("edit: %s", text)
	}
}

// The issue tools are listed for every role exactly when the server has a
// tracker; the list and the read are allowed in read-only mode, the actions
// are not, and replies and confirmations are marked as reaching outside.
func TestIntegrationMCPIssues_ListedWithTheirGates(t *testing.T) {
	off := newFixture(t)
	if names := listToolNames(t, connect(t, off.url, off.tokenA)); slices.ContainsFunc(issueAccessTools, func(n string) bool { return slices.Contains(names, n) }) {
		t.Error("issue tools listed on a server with no tracker")
	}
	w := newIssueFixture(t)
	want := map[string]struct{ readOnly, openWorld bool }{
		"openloc_list_issues": {true, false}, "openloc_get_issue": {true, false},
		"openloc_reply_to_issue": {false, true}, "openloc_confirm_issue_fix": {false, true}, "openloc_reopen_issue": {false, true},
		"openloc_update_issue": {false, true}, "openloc_answer_issue_questions": {false, true},
	}
	for role, token := range map[string]string{"owner": w.tokenA, "linguist": w.tokenLingA} {
		res, err := connect(t, w.url, token).ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		seen := 0
		for _, tool := range res.Tools {
			c, ok := want[tool.Name]
			if !ok {
				continue
			}
			seen++
			if tool.Annotations.ReadOnlyHint != c.readOnly || mcp.AllowedInReadOnly(tool) != c.readOnly ||
				tool.Annotations.OpenWorldHint == nil || *tool.Annotations.OpenWorldHint != c.openWorld {
				t.Errorf("%s %s: read-only %v, allowed in read-only %v, open world %v", role, tool.Name,
					tool.Annotations.ReadOnlyHint, mcp.AllowedInReadOnly(tool), tool.Annotations.OpenWorldHint)
			}
		}
		if seen != len(want) {
			t.Errorf("%s: %d of the %d issue tools listed", role, seen, len(want))
		}
	}
}

// An operator signed in as an org or as one of its members reaches no issue
// tool: the tracker would file and show the work under the member's name.
func TestIntegrationMCPIssues_OperatorSessionIsRefused(t *testing.T) {
	w := newIssueWorld(t)
	backend := mcp.NewDirectBackendWithPool(w.q, w.pool, nil, nil, mtengine.Languages{}, file.NewMemoryStore())
	mcp.WireTracker(backend, w.svc)
	srv, err := mcp.NewServer(mcp.Deps{Backend: backend, Audit: w.q, Version: "test", IssueReports: true})
	if err != nil {
		t.Fatal(err)
	}
	// As one member: the claims name a real, live member of the org.
	ctx := auth.WithWriteGrant(auth.WithClaims(context.Background(), &auth.Claims{
		TenantID: w.tenantA.ID, UserID: w.linguistA.ID, Role: "linguist", Impersonated: true,
	}))
	cs, err := srv.ConnectInProcess(ctx, "linguist")
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	calls := len(w.fake.Calls())
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"openloc_list_issues", map[string]any{}},
		{"openloc_get_issue", map[string]any{"issue_id": w.own.ID}},
		{toolReportIssue, bugArgs("As an operator")},
	} {
		if isErr, text := callInProcess(t, cs, c.tool, c.args); !isErr {
			t.Errorf("%s as an operator = %s, want a refusal", c.tool, text)
		}
	}
	if n := len(w.fake.Calls()) - calls; n != 0 {
		t.Errorf("the tracker got %d calls from an operator session", n)
	}
}
