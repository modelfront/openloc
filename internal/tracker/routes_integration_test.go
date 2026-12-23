package tracker_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"openloc/internal/auth"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/tracker"
	"openloc/pkg/trackerapi"
)

// A report from the form reaches the tracker as the session's member: their
// org, their name and email, their role. The files go with it, and the
// tracker's answer comes back as the created issue.
func TestIntegrationTracker_ReportGoesAsTheSessionsMember(t *testing.T) {
	f := newFixture(t)
	fields := bug("Export does nothing")
	fields["context"] = `{"path":"/projects/7"}`
	rec := f.report(t, f.reporter.ID, f.tenant.ID, "linguist", fields, upload{"shot.png", testutil.PNG("")})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	var out trackerapi.Data[trackerapi.IssueView]
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Data.ID == 0 || out.Data.Title != "Export does nothing" {
		t.Fatalf("answer = %s (%v)", rec.Body, err)
	}
	calls := f.fake.CallsTo(http.MethodPost, trackerapi.PathIssues)
	if len(calls) != 1 {
		t.Fatalf("tracker got %d creates", len(calls))
	}
	a := calls[0].Actor
	if a == nil || a.Org.ID != f.tenant.ID || a.Org.Name != "Acme Org" || a.User.ID != f.reporter.ID ||
		a.User.Email != "rep@test.com" || a.User.Role != "linguist" {
		t.Errorf("actor = %+v", a)
	}
	if len(calls[0].Files) != 1 || calls[0].Files[0] != "shot.png" || calls[0].Form["context"] != `{"path":"/projects/7"}` {
		t.Errorf("form = %+v files %v", calls[0].Form, calls[0].Files)
	}
	// The other org's owner never sees it: the tracker scopes by the actor's org.
	if issues := f.fake.Issues(); len(issues) != 1 || issues[0].OrgID != f.tenant.ID {
		t.Errorf("issues = %+v", issues)
	}
}

// Every role files reports; a customer and a vendor org's member too, as
// before.
func TestIntegrationTracker_EveryRoleReports(t *testing.T) {
	f := newFixture(t)
	q := f.q
	vendor := testutil.SeedVendorTenant(t, q, f.tenant.ID, "Vendor Org")
	for _, c := range []struct {
		role     string
		tenantID int64
	}{
		{"owner", f.tenant.ID}, {"admin", f.tenant.ID}, {"project_manager", f.tenant.ID},
		{"linguist", f.tenant.ID}, {"requester", f.tenant.ID}, {"linguist", vendor.ID},
	} {
		u := testutil.SeedUserWithRole(t, q, c.tenantID, c.role+"-"+itoa(c.tenantID)+"@test.com", "pw", c.role)
		if rec := f.report(t, u.ID, c.tenantID, c.role, bug("From "+c.role)); rec.Code != http.StatusCreated {
			t.Errorf("%s in %d: %d %s", c.role, c.tenantID, rec.Code, rec.Body)
		}
	}
}

// The tracker's own refusal reaches the form with its message.
func TestIntegrationTracker_TrackerRefusalReachesTheForm(t *testing.T) {
	f := newFixture(t)
	fields := bug("No severity")
	delete(fields, "severity")
	rec := f.report(t, f.reporter.ID, f.tenant.ID, "linguist", fields)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "A bug needs a severity.") {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
}

// A report needs a known priority. A tracker takes one without from older
// servers, so this server refuses it before any call.
func TestIntegrationTracker_ReportNeedsAPriority(t *testing.T) {
	f := newFixture(t)
	for name, value := range map[string]string{"missing": "", "unknown": "urgent"} {
		fields := bug("Priority " + name)
		fields["reported_priority"] = value
		rec := f.report(t, f.reporter.ID, f.tenant.ID, "linguist", fields)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Pick a priority: Low, Medium or High.") {
			t.Errorf("%s: create = %d %s", name, rec.Code, rec.Body)
		}
	}
	if n := len(f.fake.CallsTo(http.MethodPost, trackerapi.PathIssues)); n != 0 {
		t.Errorf("%d reports reached the tracker, want none", n)
	}
	rec := f.report(t, f.reporter.ID, f.tenant.ID, "linguist", bug("With a priority"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	issues := f.fake.Issues()
	if len(issues) != 1 || issues[0].ReportedPriority == nil || *issues[0].ReportedPriority != "high" {
		t.Errorf("filed = %+v, want one issue of priority high", issues)
	}
}

// A question or feedback is sent with no priority, no severity and no title:
// the tracker gets none of the first two, and a title made from the text's
// first words. The fake tracker refuses a priority on either kind.
func TestIntegrationTracker_QuestionAndFeedbackNeedNoPriorityOrTitle(t *testing.T) {
	f := newFixture(t)
	long := "The editor keeps my place when I come back to a job, and that saves me a lot of time every single morning."
	for _, c := range []struct{ kind, text, title string }{
		{"question", "How do I lock a segment?", "How do I lock a segment?"},
		{"feedback", long, "The editor keeps my place when I come back to a job, and that saves me a lot of…"},
	} {
		rec := f.report(t, f.reporter.ID, f.tenant.ID, "linguist", map[string]string{"kind": c.kind, "description": c.text})
		if rec.Code != http.StatusCreated {
			t.Fatalf("%s: create = %d %s", c.kind, rec.Code, rec.Body)
		}
		var out trackerapi.Data[trackerapi.IssueView]
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Data.Title != c.title {
			t.Errorf("%s: title = %q (%v), want %q", c.kind, out.Data.Title, err, c.title)
		}
	}
	// A stale priority or severity from the form, and a check, never reach the tracker.
	rec := f.report(t, f.reporter.ID, f.tenant.ID, "linguist", map[string]string{"kind": "feedback", "severity": "major",
		"reported_priority": "high", "title": "Export", "description": "It is fast.", "verification": "verified", "verification_note": "Seen."})
	if rec.Code != http.StatusCreated {
		t.Fatalf("feedback with a stale priority = %d %s", rec.Code, rec.Body)
	}
	calls := f.fake.CallsTo(http.MethodPost, trackerapi.PathIssues)
	if len(calls) != 3 {
		t.Fatalf("tracker got %d creates, want 3", len(calls))
	}
	for _, c := range calls {
		for _, field := range []string{trackerapi.FieldSeverity, trackerapi.FieldReportedPriority, trackerapi.FieldVerification} {
			if v, sent := c.Form[field]; sent {
				t.Errorf("%s %q went to the tracker with %s=%q", c.Form[trackerapi.FieldKind], c.Form[trackerapi.FieldTitle], field, v)
			}
		}
	}
	if got := calls[2].Form[trackerapi.FieldTitle]; got != "Export" {
		t.Errorf("a given title went as %q", got)
	}
	// Any other kind still needs its title: the tracker refuses it.
	fields := bug("")
	if rec := f.report(t, f.reporter.ID, f.tenant.ID, "linguist", fields); rec.Code != http.StatusBadRequest {
		t.Errorf("a bug without a title = %d %s", rec.Code, rec.Body)
	}
}

// A platform operator who opened the org with "log in as" sends no report of
// any kind: the report route refuses the session before any tracker call.
func TestIntegrationTracker_OperatorSessionSendsNoReport(t *testing.T) {
	f := newFixture(t)
	ops := testutil.SeedTenant(t, f.q, "Ops Org")
	operator := testutil.SeedUserWithRole(t, f.q, ops.ID, "ops@test.com", "pw", "owner")
	asOrg, err := auth.GenerateImpersonationToken(auth.Session{At: time.Now()}, operator.ID, f.tenant.ID, "owner", testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	asMember, err := auth.GenerateUserImpersonationToken(auth.Session{At: time.Now()}, operator.ID, f.reporter.ID, f.tenant.ID, "linguist", testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for name, tok := range map[string]string{"viewing the org": asOrg, "as a member": asMember} {
		for _, fields := range []map[string]string{bug("Export does nothing"), {"kind": "feedback", "description": "It is fast."}} {
			rec := f.reportAs(t, "Bearer "+tok, fields)
			if rec.Code != http.StatusForbidden {
				t.Errorf("operator %s, %s = %d %s", name, fields["kind"], rec.Code, rec.Body)
			}
		}
	}
	if n := len(f.fake.Calls()); n != 0 {
		t.Errorf("the tracker got %d calls", n)
	}
}

// The assistant's check reaches the tracker only with a token signed for this
// member and these words, and then as the token's id, never the token.
func TestIntegrationTracker_VerificationNeedsItsToken(t *testing.T) {
	f := newFixture(t)
	// The form field names the report form sends, shared with web/src/api/issues.test.ts.
	var names struct{ Result, Note, Token string }
	raw, err := os.ReadFile("testdata/report_form_check.json")
	if err != nil || json.Unmarshal(raw, &names) != nil || names.Token == "" {
		t.Fatalf("form names: %v", err)
	}
	check := tracker.Verification{Result: tracker.VerificationVerified, Note: "Job 9 has 120 segments."}
	good, err := f.svc.SignVerification(f.member(), check)
	if err != nil || good == "" {
		t.Fatalf("sign = %q, %v", good, err)
	}
	other, err := f.svc.SignVerification(tracker.Member{TenantID: f.tenant.ID, UserID: f.owner.ID, Role: "owner"}, check)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		token, note string
		kept        bool
	}{
		"its own token":          {good, check.Note, true},
		"another member's token": {other, check.Note, false},
		"other words":            {good, "Job 9 has 100 segments.", false},
		"no token":               {"", check.Note, false},
	} {
		t.Run(name, func(t *testing.T) {
			fields := bug("Checked " + name)
			fields[names.Result], fields[names.Note], fields[names.Token] = "verified", c.note, c.token
			if rec := f.report(t, f.reporter.ID, f.tenant.ID, "linguist", fields); rec.Code != http.StatusCreated {
				t.Fatalf("create = %d %s", rec.Code, rec.Body)
			}
			calls := f.fake.CallsTo(http.MethodPost, trackerapi.PathIssues)
			form := calls[len(calls)-1].Form
			id, _, _ := strings.Cut(good, ".")
			if c.kept && (form["verification"] != "verified" || form["verification_note"] != check.Note || form["verification_token_id"] != id) {
				t.Errorf("form = %v, want the check with id %s", form, id)
			}
			if !c.kept && (form["verification"] != "" || form["verification_token_id"] != "") {
				t.Errorf("form = %v, want no check", form)
			}
			if _, sent := form["verification_token"]; sent {
				t.Error("the token itself went to the tracker")
			}
		})
	}
}

// The pass endpoint asks the tracker for a pass for the session's member,
// framed by this server's origin only, with the theme, palette and issue
// asked for; the page gets the address.
func TestIntegrationTracker_EmbedPass(t *testing.T) {
	f := newFixture(t)
	rec := f.asJSON(t, http.MethodPost, "/api/issues/embed-pass", f.owner.ID, f.tenant.ID, "owner",
		map[string]any{"issue_id": 12, "theme": "dark", "palette": "nord-dark"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("pass = %d %s", rec.Code, rec.Body)
	}
	var out struct {
		Data struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || !strings.HasPrefix(out.Data.URL, f.fake.URL+"/embed/") ||
		!strings.Contains(out.Data.URL, "#/issues/12?pass=") {
		t.Fatalf("answer = %s", rec.Body)
	}
	calls := f.fake.CallsTo(http.MethodPost, trackerapi.PathEmbedPasses)
	var req trackerapi.EmbedPassRequest
	if len(calls) != 1 || json.Unmarshal(calls[0].Body, &req) != nil {
		t.Fatalf("calls = %+v", calls)
	}
	if req.Origin != apptest.TrackerBaseURL || req.IssueID != 12 || req.Theme != "dark" || req.Palette != "nord-dark" {
		t.Errorf("request = %+v", req)
	}
	if a := calls[0].Actor; a == nil || a.Org.ID != f.tenant.ID || a.User.ID != f.owner.ID || a.User.Role != "owner" {
		t.Errorf("actor = %+v", a)
	}

	for name, body := range map[string]map[string]any{
		"unknown theme":  {"theme": "blue"},
		"palette string": {"palette": "x; frame-ancestors *"},
		"negative issue": {"issue_id": -1},
	} {
		if rec := f.asJSON(t, http.MethodPost, "/api/issues/embed-pass", f.owner.ID, f.tenant.ID, "owner", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}

	// An origin in the body changes nothing: only this server frames the pages.
	f.asJSON(t, http.MethodPost, "/api/issues/embed-pass", f.owner.ID, f.tenant.ID, "owner",
		map[string]any{"origin": "https://evil.example.com"})
	calls = f.fake.CallsTo(http.MethodPost, trackerapi.PathEmbedPasses)
	if err := json.Unmarshal(calls[len(calls)-1].Body, &req); err != nil || req.Origin != apptest.TrackerBaseURL {
		t.Errorf("origin = %q (%v), want %s", req.Origin, err, apptest.TrackerBaseURL)
	}
}

// With two hosts the page that frames the issue pages is on the host the
// request came to, never one a forged Host header names.
func TestIntegrationTracker_EmbedPassOriginFollowsTheHost(t *testing.T) {
	f := newFixture(t)
	r := apptest.NewTestRouterWithPortalHostTracker(t, f.pool, f.fake.URL)
	for _, c := range []struct {
		host, origin string
		portal       bool
	}{
		{apptest.AppHost, "https://" + apptest.AppHost, false},
		{apptest.PortalHost, "https://" + apptest.PortalHost, true},
		{"evil.example.net", "https://" + apptest.AppHost, false},
	} {
		t.Run(c.host, func(t *testing.T) {
			tok, err := auth.GenerateTokenSince(auth.Session{Portal: c.portal}, f.owner.ID, f.tenant.ID, "owner", testutil.TestJWTSecret, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			rec := apptest.DoOnHost(t, r, c.host, http.MethodPost, "/api/issues/embed-pass", map[string]any{"issue_id": 12}, tok)
			testutil.AssertStatus(t, rec, http.StatusCreated)
			calls := f.fake.CallsTo(http.MethodPost, trackerapi.PathEmbedPasses)
			var req trackerapi.EmbedPassRequest
			if err := json.Unmarshal(calls[len(calls)-1].Body, &req); err != nil {
				t.Fatal(err)
			}
			if req.Origin != c.origin {
				t.Errorf("origin = %q, want %q", req.Origin, c.origin)
			}
		})
	}
}

// The routes nothing calls any more are gone: the tracker's own pages list,
// read and change issues.
func TestIntegrationTracker_OldMemberRoutesAreGone(t *testing.T) {
	f := newFixture(t)
	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/api/issues"}, {http.MethodGet, "/api/issues/count"}, {http.MethodGet, "/api/issues/1"},
		{http.MethodPost, "/api/issues/1/comments"}, {http.MethodGet, "/api/platform/issues"},
	} {
		rec := f.asJSON(t, c.method, c.path, f.owner.ID, f.tenant.ID, "owner", nil)
		if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s = %d", c.method, c.path, rec.Code)
		}
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// The form sends one "areas" field per area; the tracker gets them all, and
// the first by label as the one area an older tracker reads.
func TestIntegrationTracker_ReportAreas(t *testing.T) {
	f := newFixture(t)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, kv := range [][2]string{{"kind", "enhancement"}, {"reported_priority", "low"}, {"title", "Areas"}, {"description", "d"},
		{"areas", "tm"}, {"areas", "editor"}} {
		if err := mw.WriteField(kv[0], kv[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/issues", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", testutil.AuthHeaderWithRole(f.reporter.ID, f.tenant.ID, "linguist"))
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	calls := f.fake.CallsTo(http.MethodPost, trackerapi.PathIssues)
	if got := calls[0].Form[trackerapi.FieldArea]; got != "editor" {
		t.Errorf("area = %q, want editor", got)
	}
	if got := f.fake.Issues()[0].Areas; !slices.Equal(got, []string{"editor", "tm"}) {
		t.Errorf("areas = %v, want editor and tm", got)
	}
	// An unknown area is the reporter's mistake, refused before the tracker.
	fields := bug("Unknown area")
	fields["areas"] = "kitchen"
	if rec := f.report(t, f.reporter.ID, f.tenant.ID, "linguist", fields); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown area = %d %s", rec.Code, rec.Body)
	}
}

// The tracker hears only of the org's own members: a platform operator who
// opens the org with "log in as", the org or one member, gets no pass.
func TestIntegrationTracker_ActorMustBeALiveMember(t *testing.T) {
	f := newFixture(t)
	ops := testutil.SeedTenant(t, f.q, "Ops Org")
	operator := testutil.SeedUserWithRole(t, f.q, ops.ID, "ops@test.com", "pw", "owner")
	tok, err := auth.GenerateImpersonationToken(auth.Session{At: time.Now()}, operator.ID, f.tenant.ID, "owner", testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	rec := testutil.DoRequestWithRawToken(t, f.router, http.MethodPost, "/api/issues/embed-pass", map[string]any{}, tok)
	if rec.Code != http.StatusForbidden {
		t.Errorf("operator viewing the org = %d %s", rec.Code, rec.Body)
	}
	// Signed in as one member: still the operator, still no tracker call.
	asMember, err := auth.GenerateUserImpersonationToken(auth.Session{At: time.Now()}, operator.ID, f.reporter.ID, f.tenant.ID, "linguist", testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if rec := testutil.DoRequestWithRawToken(t, f.router, http.MethodPost, "/api/issues/embed-pass", map[string]any{}, asMember); rec.Code != http.StatusForbidden {
		t.Errorf("operator as a member = %d %s", rec.Code, rec.Body)
	}
	if n := len(f.fake.Calls()); n != 0 {
		t.Errorf("the tracker got %d calls", n)
	}
}
