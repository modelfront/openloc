// Package trackertest is a fake issue tracker for tests: an httptest server
// that answers the instance API as pkg/trackerapi describes it, keeps issues
// in memory with the tracker's visibility rules, and records every call.
package trackertest

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"openloc/pkg/trackerapi"
)

// Key is the instance key the fake accepts.
const Key = "test-instance-key"

// Call is one request the fake received. Actor is the decoded actor header,
// nil without one. Form holds a multipart request's fields, Files its file
// names.
type Call struct {
	Method, Path, Query string
	Actor               *trackerapi.Actor
	Body                []byte
	Form                map[string]string
	Files               []string
}

// Issue is an issue the fake holds.
type Issue struct {
	trackerapi.IssueView
	OrgID, ReporterID              int64
	Verification, VerificationNote string
	VerificationTokenID            string
	Comments                       []trackerapi.CommentView
	FileData                       map[string][]byte
}

// Fake is the fake tracker.
type Fake struct {
	*httptest.Server
	mu     sync.Mutex
	calls  []Call
	issues []*Issue
	events []trackerapi.Event
	// refuse, when set, is the code every call is refused with.
	refuse string
	// fail, when set, is the status every call answers with; failCode its code.
	fail     int
	failCode string
	// embedURL, when set, is the page address every pass answers with.
	embedURL string
	// team holds the emails a pass for the team's view is given to.
	team map[string]bool
	// ignoreTeam answers a request for the team's view with a member's pass.
	ignoreTeam bool
	// failPaths answer their status to every call on that path.
	failPaths map[string]int
}

// New starts a fake tracker, closed when the test ends.
func New(t testing.TB) *Fake {
	t.Helper()
	f := &Fake{}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

// Refuse makes every call answer with a key refusal of code ("" stops it).
func (f *Fake) Refuse(code string) { f.mu.Lock(); f.refuse = code; f.mu.Unlock() }

// Fail makes every call answer status (0 stops it).
func (f *Fake) Fail(status int) { f.FailWith(status, "unexpected") }

// FailWith makes every call answer status with code (0 stops it).
func (f *Fake) FailWith(status int, code string) {
	f.mu.Lock()
	f.fail, f.failCode = status, code
	f.mu.Unlock()
}

// FailPath makes every call on one path answer status.
func (f *Fake) FailPath(path string, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failPaths == nil {
		f.failPaths = map[string]int{}
	}
	f.failPaths[path] = status
}

// SetEmbedURL makes every pass answer with this page address.
func (f *Fake) SetEmbedURL(u string) { f.mu.Lock(); f.embedURL = u; f.mu.Unlock() }

// IgnoreTeam makes the fake a tracker that does not know the team's view: it
// answers every pass request with a pass for the member's view.
func (f *Fake) IgnoreTeam() { f.mu.Lock(); f.ignoreTeam = true; f.mu.Unlock() }

// SetTeam names the emails a pass for the team's view is given to; anyone
// else is refused it, as a server the tracker does not name is.
func (f *Fake) SetTeam(emails ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.team = map[string]bool{}
	for _, e := range emails {
		f.team[e] = true
	}
}

// AddEvent queues an event for GET /events.
func (f *Fake) AddEvent(e trackerapi.Event) {
	f.mu.Lock()
	f.events = append(f.events, e)
	f.mu.Unlock()
}

// Calls is every call so far.
func (f *Fake) Calls() []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

// CallsTo is the calls of one method and path.
func (f *Fake) CallsTo(method, path string) []Call {
	var out []Call
	for _, c := range f.Calls() {
		if c.Method == method && c.Path == path {
			out = append(out, c)
		}
	}
	return out
}

// Issues is a copy of the issues held.
func (f *Fake) Issues() []Issue {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Issue, 0, len(f.issues))
	for _, i := range f.issues {
		out = append(out, *i)
	}
	return out
}

// SetStatus changes an issue's status, as the team would.
func (f *Fake) SetStatus(id int64, status string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i := f.find(id); i != nil {
		i.Status = status
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) //nolint:errcheck // a test server writing to its client
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	var b trackerapi.ErrorBody
	b.Error.Code, b.Error.Message = code, msg
	writeJSON(w, status, b)
}

func (f *Fake) serve(w http.ResponseWriter, r *http.Request) {
	path, ok := strings.CutPrefix(r.URL.Path, trackerapi.Prefix)
	if !ok {
		writeError(w, http.StatusNotFound, "Not Found", "not found")
		return
	}
	call := Call{Method: r.Method, Path: path, Query: r.URL.RawQuery}
	if raw := r.Header.Get(trackerapi.ActorHeader); raw != "" {
		b, err := base64.RawURLEncoding.DecodeString(raw)
		var a trackerapi.Actor
		if err != nil || json.Unmarshal(b, &a) != nil || a.Org.ID <= 0 || a.User.ID <= 0 || !slices.Contains(trackerapi.Roles, a.User.Role) {
			writeError(w, http.StatusBadRequest, trackerapi.ErrActorInvalid, "bad actor")
			return
		}
		call.Actor = &a
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			writeError(w, http.StatusBadRequest, "Bad Request", "malformed form")
			return
		}
		call.Form = map[string]string{}
		for k, v := range r.MultipartForm.Value {
			call.Form[k] = v[0]
		}
		for _, fh := range r.MultipartForm.File[trackerapi.FieldFiles] {
			call.Files = append(call.Files, fh.Filename)
		}
	} else if r.Body != nil {
		call.Body, _ = io.ReadAll(r.Body) //nolint:errcheck // a short test body
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
	switch {
	case f.fail != 0:
		writeError(w, f.fail, f.failCode, "The tracker is down.")
		return
	case f.failPaths[path] != 0:
		writeError(w, f.failPaths[path], "Bad Request", "The tracker refused this.")
		return
	case r.Header.Get("Authorization") != "Bearer "+Key:
		writeError(w, http.StatusUnauthorized, trackerapi.ErrKeyInvalid, "The instance key is not valid.")
		return
	case f.refuse != "":
		status := http.StatusUnauthorized
		if f.refuse == trackerapi.ErrRevoked {
			status = http.StatusForbidden
		}
		writeError(w, status, f.refuse, "The Store no longer allows this server.")
		return
	}
	f.route(w, r, call)
}

func (f *Fake) route(w http.ResponseWriter, r *http.Request, c Call) {
	parts := strings.Split(strings.Trim(c.Path, "/"), "/")
	switch {
	case c.Method == http.MethodGet && c.Path == trackerapi.PathStatus:
		writeJSON(w, http.StatusOK, trackerapi.Data[trackerapi.Status]{Data: trackerapi.Status{InstanceID: "test", Plan: "own_content"}})
	case c.Method == http.MethodGet && c.Path == trackerapi.PathEvents:
		f.listEvents(w, r)
	case c.Path == trackerapi.PathIssues || c.Path == trackerapi.PathIssuesCheck || c.Path == trackerapi.PathIssuesCount ||
		c.Path == trackerapi.PathEmbedPasses || parts[0] == "issues":
		if c.Actor == nil {
			writeError(w, http.StatusBadRequest, trackerapi.ErrActorInvalid, "send the acting user")
			return
		}
		f.issueRoute(w, r, c, parts)
	case parts[0] == "orgs" && (c.Method == http.MethodDelete || c.Method == http.MethodPut):
		w.WriteHeader(http.StatusNoContent)
	default:
		writeError(w, http.StatusNotFound, "Not Found", "not found")
	}
}

func (f *Fake) listEvents(w http.ResponseWriter, r *http.Request) {
	after, _ := strconv.ParseInt(r.URL.Query().Get(trackerapi.QueryAfter), 10, 64) //nolint:errcheck // 0 reads all
	limit, err := strconv.Atoi(r.URL.Query().Get(trackerapi.QueryLimit))
	if err != nil || limit <= 0 {
		limit = 100
	}
	out := trackerapi.Events{Data: []trackerapi.Event{}, Next: after}
	for _, e := range f.events {
		if e.ID <= after {
			continue
		}
		if len(out.Data) == limit {
			out.HasMore = true
			break
		}
		out.Data = append(out.Data, e)
		out.Next = e.ID
	}
	writeJSON(w, http.StatusOK, out)
}

func manager(role string) bool {
	return role == "owner" || role == "admin" || role == "project_manager"
}

// visible is the issue the actor may see: their org's, and for anyone but a
// manager their own.
func (f *Fake) visible(a *trackerapi.Actor, id int64) *Issue {
	i := f.find(id)
	if i == nil || i.OrgID != a.Org.ID || (!manager(a.User.Role) && i.ReporterID != a.User.ID) {
		return nil
	}
	return i
}

func (f *Fake) find(id int64) *Issue {
	for _, i := range f.issues {
		if i.ID == id {
			return i
		}
	}
	return nil
}

var kinds = []string{"bug", "enhancement", "feature_request", "question", "feedback"}

// plain reports a question or feedback, which has no severity and no priority.
func plain(kind string) bool { return kind == "question" || kind == "feedback" }

// check is the tracker's validation of a report, enough for the tests.
func check(kind, severity, priority, title, description string) string {
	switch {
	case !slices.Contains(kinds, kind):
		return "The kind is bug, enhancement, feature_request, question or feedback."
	case kind == "bug" && severity == "":
		return "A bug needs a severity."
	case kind != "bug" && severity != "":
		return "Only a bug has a severity."
	case plain(kind) && priority != "":
		return "A question or feedback has no priority."
	case strings.TrimSpace(title) == "" || len(title) > 200:
		return "The title has 1 to 200 characters."
	case strings.TrimSpace(description) == "":
		return "The description cannot be empty."
	}
	return ""
}

func (f *Fake) issueRoute(w http.ResponseWriter, r *http.Request, c Call, parts []string) {
	a := c.Actor
	switch {
	case c.Method == http.MethodPost && c.Path == trackerapi.PathIssuesCheck:
		var req trackerapi.Check
		if json.Unmarshal(c.Body, &req) != nil {
			writeError(w, http.StatusBadRequest, "Bad Request", "invalid request body")
		} else if msg := check(req.Kind, req.Severity, req.ReportedPriority, req.Title, req.Description); msg != "" {
			writeError(w, http.StatusBadRequest, "Bad Request", msg)
		} else {
			w.WriteHeader(http.StatusNoContent)
		}
	case c.Method == http.MethodPost && c.Path == trackerapi.PathIssues:
		f.create(w, r, c)
	case c.Method == http.MethodGet && c.Path == trackerapi.PathIssuesCount:
		writeJSON(w, http.StatusOK, trackerapi.Count{Count: int64(len(f.list(a)))})
	case c.Method == http.MethodGet && c.Path == trackerapi.PathIssues:
		page := trackerapi.Page[trackerapi.IssueView]{Data: []trackerapi.IssueView{}}
		for _, i := range f.list(a) {
			page.Data = append(page.Data, f.view(a, i))
		}
		writeJSON(w, http.StatusOK, page)
	case c.Method == http.MethodPost && c.Path == trackerapi.PathEmbedPasses:
		var req trackerapi.EmbedPassRequest
		if json.Unmarshal(c.Body, &req) != nil || req.Origin == "" {
			writeError(w, http.StatusBadRequest, "Bad Request", "origin must be scheme://host[:port]")
			return
		}
		team := req.Team && !f.ignoreTeam
		if team && !f.team[a.User.Email] {
			writeError(w, http.StatusForbidden, trackerapi.ErrTeamRefused, "The team's view is not available to this user on this server.")
			return
		}
		view := ""
		if team {
			view = "&" + trackerapi.QueryView + "=" + trackerapi.ViewTeam
		}
		u := fmt.Sprintf("%s/embed/?i=test%s&theme=%s#/issues", f.URL, view, req.Theme)
		if req.IssueID > 0 {
			u += fmt.Sprintf("/%d", req.IssueID)
		}
		if f.embedURL != "" {
			u = f.embedURL
		}
		writeJSON(w, http.StatusCreated, trackerapi.Data[trackerapi.EmbedPass]{Data: trackerapi.EmbedPass{
			Pass: "pass-1", ExpiresAt: time.Now().Add(2 * time.Minute), URL: u + "?pass=pass-1"}})
	case len(parts) >= 2:
		id, err := strconv.ParseInt(parts[1], 10, 64)
		i := f.visible(a, id)
		if err != nil || i == nil {
			writeError(w, http.StatusNotFound, "Not Found", "issue not found")
			return
		}
		f.oneIssue(w, r, c, parts, i)
	default:
		writeError(w, http.StatusNotFound, "Not Found", "not found")
	}
}

func (f *Fake) list(a *trackerapi.Actor) []*Issue {
	var out []*Issue
	for _, i := range f.issues {
		if f.visible(a, i.ID) != nil {
			out = append(out, i)
		}
	}
	return out
}

func (f *Fake) view(a *trackerapi.Actor, i *Issue) trackerapi.IssueView {
	v := i.IssueView
	v.CanEdit = i.ReporterID == a.User.ID
	v.CanDelete = v.CanEdit || a.User.Role == "owner"
	return v
}

func (f *Fake) detail(a *trackerapi.Actor, i *Issue) trackerapi.Data[trackerapi.IssueDetail] {
	return trackerapi.Data[trackerapi.IssueDetail]{Data: trackerapi.IssueDetail{Issue: f.view(a, i),
		Comments: append([]trackerapi.CommentView{}, i.Comments...)}}
}

func (f *Fake) create(w http.ResponseWriter, r *http.Request, c Call) {
	v := c.Form
	if v == nil {
		writeError(w, http.StatusBadRequest, "Bad Request", "The upload is too large (max 10 files of 25 MB) or malformed.")
		return
	}
	if msg := check(v[trackerapi.FieldKind], v[trackerapi.FieldSeverity], v[trackerapi.FieldReportedPriority], v[trackerapi.FieldTitle], v[trackerapi.FieldDescription]); msg != "" {
		writeError(w, http.StatusBadRequest, "Bad Request", msg)
		return
	}
	for _, i := range f.issues {
		if id := v[trackerapi.FieldVerificationTokenID]; id != "" && i.VerificationTokenID == id {
			writeError(w, http.StatusBadRequest, "Bad Request", "This check was already used.")
			return
		}
	}
	ctx := map[string]any{}
	_ = json.Unmarshal([]byte(v[trackerapi.FieldContext]), &ctx) //nolint:errcheck // a bad context is dropped, as the tracker does
	ctx["role"] = c.Actor.User.Role
	rawCtx, _ := json.Marshal(ctx) //nolint:errcheck // a map of JSON values
	areas := r.MultipartForm.Value[trackerapi.FieldAreas]
	if len(areas) == 0 && v[trackerapi.FieldArea] != "" {
		areas = []string{v[trackerapi.FieldArea]}
	}
	if len(areas) == 0 {
		areas = []string{"other"}
	}
	var sev *string
	if s := v[trackerapi.FieldSeverity]; s != "" {
		sev = &s
	}
	// A question or feedback is answered with an empty priority, not a missing one.
	var prio *string
	if p := v[trackerapi.FieldReportedPriority]; p != "" || plain(v[trackerapi.FieldKind]) {
		prio = &p
	}
	now := time.Now().UTC()
	i := &Issue{IssueView: trackerapi.IssueView{ID: int64(len(f.issues) + 1), Kind: v[trackerapi.FieldKind], Severity: sev,
		ReportedPriority: prio,
		Areas:            areas, Title: v[trackerapi.FieldTitle], Description: v[trackerapi.FieldDescription], Status: "open",
		Context: rawCtx, Attachments: []trackerapi.AttachmentView{}, LastActivityBy: "reporter", CreatedAt: now, UpdatedAt: now},
		OrgID: c.Actor.Org.ID, ReporterID: c.Actor.User.ID, Verification: v[trackerapi.FieldVerification],
		VerificationNote: v[trackerapi.FieldVerificationNote], VerificationTokenID: v[trackerapi.FieldVerificationTokenID],
		FileData: map[string][]byte{}}
	for n, fh := range r.MultipartForm.File[trackerapi.FieldFiles] {
		file, err := fh.Open()
		if err == nil {
			i.FileData[fh.Filename], _ = io.ReadAll(file) //nolint:errcheck // a test upload
			_ = file.Close()                              //nolint:errcheck // a test upload
		}
		i.Attachments = append(i.Attachments, trackerapi.AttachmentView{ID: int64(n + 1), Filename: fh.Filename, SizeBytes: fh.Size})
	}
	f.issues = append(f.issues, i)
	writeJSON(w, http.StatusCreated, trackerapi.Data[trackerapi.IssueView]{Data: f.view(c.Actor, i)})
}

func (f *Fake) oneIssue(w http.ResponseWriter, r *http.Request, c Call, parts []string, i *Issue) {
	a := c.Actor
	switch {
	case len(parts) == 2 && c.Method == http.MethodGet:
		writeJSON(w, http.StatusOK, f.detail(a, i))
	case len(parts) == 2 && c.Method == http.MethodPatch:
		var u trackerapi.Update
		if json.Unmarshal(c.Body, &u) != nil {
			writeError(w, http.StatusBadRequest, "Bad Request", "invalid request body")
			return
		}
		if (u.Title != nil || u.Description != nil) && i.ReporterID != a.User.ID {
			writeError(w, http.StatusForbidden, "Forbidden", "Only the reporter can edit the title and description.")
			return
		}
		set := func(dst *string, v *string) {
			if v != nil {
				*dst = *v
			}
		}
		set(&i.Kind, u.Kind)
		if u.Areas != nil {
			i.Areas = *u.Areas
		}
		set(&i.Title, u.Title)
		set(&i.Description, u.Description)
		if u.Severity != nil {
			i.Severity = u.Severity
		}
		if u.ReportedPriority != nil {
			i.ReportedPriority = u.ReportedPriority
		}
		writeJSON(w, http.StatusOK, f.detail(a, i))
	case len(parts) == 5 && parts[2] == "questions" && parts[4] == "answers" && c.Method == http.MethodPost:
		f.answer(w, c, parts[3], i)
	case len(parts) == 3 && c.Method == http.MethodPost:
		f.issueAction(w, c, parts[2], i)
	default:
		writeError(w, http.StatusNotFound, "Not Found", "not found")
	}
}
