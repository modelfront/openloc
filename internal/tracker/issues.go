package tracker

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"

	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/pkg/trackerapi"
)

// Upload is one file of a report or a reply. Open is called once, while the
// request streams to the tracker.
type Upload struct {
	Name string
	Open func() (io.ReadCloser, error)
}

// BytesUpload is an Upload of data held in memory.
func BytesUpload(name string, data []byte) Upload {
	return Upload{Name: name, Open: func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(data)), nil
	}}
}

// NewIssue is a report as the form or the assistant sends it (Normalized is
// what the tracker gets). Areas are the parts of the app it touches (none is
// other). Context is the client's JSON
// (the tracker keeps its known keys and adds the role); Trail and Recording
// are the browser's captures. VerificationToken proves the assistant's check
// (SignVerification); without a valid one the check is dropped and the
// report still goes.
type NewIssue struct {
	Kind, Severity, Title, Description, Context string
	// ReportedPriority is the reporter's priority: low, medium or high; a
	// question or feedback has none.
	ReportedPriority  string
	Areas             []string
	Trail, Recording  string
	Files             []Upload
	Verification      Verification
	VerificationToken string
}

// Normalized is the report as it goes to the tracker. A question or feedback
// carries no severity, priority or assistant's check, and takes its title
// from its first words when it has none (its kind's name when it has no
// words).
func (n NewIssue) Normalized() NewIssue {
	if !PlainKind(n.Kind) {
		return n
	}
	n.Severity, n.ReportedPriority = "", ""
	n.Verification, n.VerificationToken = Verification{}, ""
	if strings.TrimSpace(n.Title) == "" {
		if n.Title = TitleFromText(n.Description); n.Title == "" {
			n.Title = kindLabels[n.Kind]
		}
	}
	return n
}

// checkFields is what this server checks itself before the tracker does:
// the priority of a kind that has one, which a tracker takes missing from
// older servers, and the areas, sorted as CheckAreas sorts them.
func (n NewIssue) checkFields() ([]string, error) {
	if !PlainKind(n.Kind) {
		if err := CheckPriority(n.ReportedPriority); err != nil {
			return nil, err
		}
	}
	return CheckAreas(n.Areas)
}

// Check answers what Create would refuse, without filing anything.
func (s *Service) Check(ctx context.Context, m Member, n NewIssue) error {
	actor, err := s.actor(ctx, m)
	if err != nil {
		return err
	}
	n = n.Normalized()
	areas, err := n.checkFields()
	if err != nil {
		return err
	}
	body, err := jsonBody(trackerapi.Check{Kind: n.Kind, Severity: n.Severity, ReportedPriority: n.ReportedPriority,
		Areas: areas, Area: areas[0], Title: n.Title, Description: n.Description, Verification: n.Verification.Result, VerificationNote: n.Verification.Note})
	if err != nil {
		return err
	}
	return s.call(ctx, request{method: http.MethodPost, path: trackerapi.PathIssuesCheck, actor: actor,
		contentType: "application/json", newBody: body, retry: true}, nil)
}

// Create files the report. The upload is not repeated on a failure: a
// second try could file it twice.
func (s *Service) Create(ctx context.Context, m Member, n NewIssue) (trackerapi.IssueView, error) {
	if len(n.Files) > trackerapi.MaxFiles {
		return trackerapi.IssueView{}, &Error{Status: http.StatusBadRequest, Code: "Bad Request",
			Message: fmt.Sprintf("Attach at most %d files.", trackerapi.MaxFiles)}
	}
	n = n.Normalized()
	areas, err := n.checkFields()
	if err != nil {
		return trackerapi.IssueView{}, err
	}
	actor, err := s.actor(ctx, m)
	if err != nil {
		return trackerapi.IssueView{}, err
	}
	fields := [][2]string{
		{trackerapi.FieldKind, n.Kind}, {trackerapi.FieldSeverity, n.Severity},
		{trackerapi.FieldReportedPriority, n.ReportedPriority}, {trackerapi.FieldArea, areas[0]},
		{trackerapi.FieldTitle, n.Title}, {trackerapi.FieldDescription, n.Description},
		{trackerapi.FieldContext, n.Context}, {trackerapi.FieldTrail, n.Trail}, {trackerapi.FieldRecording, n.Recording},
	}
	for _, a := range areas {
		fields = append(fields, [2]string{trackerapi.FieldAreas, a})
	}
	if c := s.acceptedVerification(ctx, m, n.Verification, n.VerificationToken); c.Result != "" {
		fields = append(fields, [2]string{trackerapi.FieldVerification, c.Result},
			[2]string{trackerapi.FieldVerificationNote, c.Note}, [2]string{trackerapi.FieldVerificationTokenID, c.tokenID})
	}
	var out trackerapi.Data[trackerapi.IssueView]
	err = s.upload(ctx, trackerapi.PathIssues, actor, fields, n.Files, &out)
	return out.Data, err
}

// Comment adds the member's reply.
func (s *Service) Comment(ctx context.Context, m Member, issueID int64, text string) (trackerapi.IssueDetail, error) {
	actor, err := s.actor(ctx, m)
	if err != nil {
		return trackerapi.IssueDetail{}, err
	}
	var out trackerapi.Data[trackerapi.IssueDetail]
	err = s.upload(ctx, trackerapi.CommentsPath(issueID), actor, [][2]string{{trackerapi.FieldBody, text}}, nil, &out)
	return out.Data, err
}

// upload posts a multipart form, streaming the files.
func (s *Service) upload(ctx context.Context, path string, actor *trackerapi.Actor, fields [][2]string, files []Upload, out any) error {
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() { pw.CloseWithError(writeForm(mw, fields, files)) }()
	used := false
	err := s.call(ctx, request{method: http.MethodPost, path: path, actor: actor, contentType: mw.FormDataContentType(),
		timeout: uploadTimeout, newBody: func() (io.Reader, error) {
			if used {
				return nil, fmt.Errorf("tracker %s: the upload cannot be sent twice", path)
			}
			used = true
			return pr, nil
		}}, out)
	// A call that never read the body (no key, a refusal) must not leave
	// the writer blocked.
	if cerr := pr.Close(); cerr != nil {
		logging.Warn(ctx, cerr, "closing an issue upload failed", "tracker-upload-close-failed")
	}
	return err
}

func writeForm(mw *multipart.Writer, fields [][2]string, files []Upload) error {
	for _, f := range fields {
		if f[1] == "" {
			continue
		}
		if err := mw.WriteField(f[0], f[1]); err != nil {
			return err
		}
	}
	for _, f := range files {
		if err := writeFile(mw, f); err != nil {
			return err
		}
	}
	return mw.Close()
}

func writeFile(mw *multipart.Writer, f Upload) error {
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, trackerapi.FieldFiles,
		strings.NewReplacer("\r", "", "\n", "").Replace(f.Name)))
	h.Set("Content-Type", "application/octet-stream")
	part, err := mw.CreatePart(h)
	if err != nil {
		return err
	}
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	_, err = io.Copy(part, io.LimitReader(r, trackerapi.MaxFileSize+1))
	return err
}

// Filter is a list's filters and order, as the tracker reads them.
type Filter struct {
	Statuses, Kinds, Areas, Severities []string
	Search, Sort                       string
}

func (f Filter) query() url.Values {
	q := url.Values{}
	set := func(k string, v []string) {
		if len(v) > 0 {
			q.Set(k, strings.Join(v, ","))
		}
	}
	set(trackerapi.QueryStatus, f.Statuses)
	set(trackerapi.QueryKind, f.Kinds)
	set(trackerapi.QueryArea, f.Areas)
	set(trackerapi.QuerySeverity, f.Severities)
	if f.Search != "" {
		q.Set(trackerapi.QueryText, f.Search)
	}
	if f.Sort != "" {
		q.Set(trackerapi.QuerySort, f.Sort)
	}
	return q
}

// List is one page of the issues the member sees.
func (s *Service) List(ctx context.Context, m Member, f Filter, cursor string, limit int) (trackerapi.Page[trackerapi.IssueView], error) {
	var out trackerapi.Page[trackerapi.IssueView]
	q := f.query()
	if cursor != "" {
		q.Set(trackerapi.QueryCursor, cursor)
	}
	q.Set(trackerapi.QueryLimit, strconv.Itoa(limit))
	err := s.get(ctx, m, trackerapi.PathIssues, q, &out)
	return out, err
}

// Count is how many issues the list shows with the same filters.
func (s *Service) Count(ctx context.Context, m Member, f Filter) (int64, error) {
	var out trackerapi.Count
	err := s.get(ctx, m, trackerapi.PathIssuesCount, f.query(), &out)
	return out.Count, err
}

// Get is one issue the member sees, with its conversation.
func (s *Service) Get(ctx context.Context, m Member, issueID int64) (trackerapi.IssueDetail, error) {
	var out trackerapi.Data[trackerapi.IssueDetail]
	err := s.get(ctx, m, trackerapi.IssuePath(issueID), nil, &out)
	return out.Data, err
}

func (s *Service) get(ctx context.Context, m Member, path string, q url.Values, out any) error {
	actor, err := s.actor(ctx, m)
	if err != nil {
		return err
	}
	return s.call(ctx, request{method: http.MethodGet, path: path, query: q, actor: actor, retry: true}, out)
}

// Update changes the issue's fields; nil fields stay.
func (s *Service) Update(ctx context.Context, m Member, issueID int64, u trackerapi.Update) (trackerapi.IssueDetail, error) {
	actor, err := s.actor(ctx, m)
	if err != nil {
		return trackerapi.IssueDetail{}, err
	}
	body, err := jsonBody(u)
	if err != nil {
		return trackerapi.IssueDetail{}, err
	}
	var out trackerapi.Data[trackerapi.IssueDetail]
	err = s.call(ctx, request{method: http.MethodPatch, path: trackerapi.IssuePath(issueID), actor: actor,
		contentType: "application/json", newBody: body}, &out)
	return out.Data, err
}

// Answer sends the member's answers to the questions the entry asks. A set
// of questions is answered once; the tracker refuses a second time.
func (s *Service) Answer(ctx context.Context, m Member, issueID, entryID int64, a trackerapi.Answers) (trackerapi.IssueDetail, error) {
	actor, err := s.actor(ctx, m)
	if err != nil {
		return trackerapi.IssueDetail{}, err
	}
	body, err := jsonBody(a)
	if err != nil {
		return trackerapi.IssueDetail{}, err
	}
	var out trackerapi.Data[trackerapi.IssueDetail]
	err = s.call(ctx, request{method: http.MethodPost, path: trackerapi.AnswersPath(issueID, entryID), actor: actor,
		contentType: "application/json", newBody: body}, &out)
	return out.Data, err
}

// Confirm says the fix of an issue in QA or resolved works; one in QA moves
// to resolved.
func (s *Service) Confirm(ctx context.Context, m Member, issueID int64) (trackerapi.IssueDetail, error) {
	return s.post(ctx, m, trackerapi.ConfirmPath(issueID))
}

// Reopen says the fix of an issue in QA does not work: it goes back to open.
func (s *Service) Reopen(ctx context.Context, m Member, issueID int64) (trackerapi.IssueDetail, error) {
	return s.post(ctx, m, trackerapi.ReopenPath(issueID))
}

// post is a bodiless POST on one issue that answers the issue.
func (s *Service) post(ctx context.Context, m Member, path string) (trackerapi.IssueDetail, error) {
	actor, err := s.actor(ctx, m)
	if err != nil {
		return trackerapi.IssueDetail{}, err
	}
	var out trackerapi.Data[trackerapi.IssueDetail]
	err = s.call(ctx, request{method: http.MethodPost, path: path, actor: actor}, &out)
	return out.Data, err
}

// EmbedPage is what a pass opens: the issue (0: the list), in the app's theme
// and built-in palette. Team opens the support team's view in place of the
// member's.
type EmbedPage struct {
	IssueID int64
	Theme   string
	Palette string
	Team    bool
}

// ErrTeamViewOff: the server does not offer the support team's view.
var ErrTeamViewOff = httputil.NewForbiddenError("The support team's view of reported issues is not turned on on this server.")

// EmbedPass is a single-use pass that opens the embedded pages for the
// member, framed only by this server's origin. A pass for the team's view
// needs TeamView; the caller checks the member is a platform admin.
func (s *Service) EmbedPass(ctx context.Context, m Member, page EmbedPage) (trackerapi.EmbedPass, error) {
	if page.Team && !s.TeamView() {
		return trackerapi.EmbedPass{}, ErrTeamViewOff
	}
	origin, err := s.origin(ctx)
	if err != nil {
		return trackerapi.EmbedPass{}, err
	}
	actor, err := s.actor(ctx, m)
	if err != nil {
		return trackerapi.EmbedPass{}, err
	}
	body, err := jsonBody(trackerapi.EmbedPassRequest{Origin: origin, IssueID: page.IssueID, Theme: page.Theme,
		Palette: page.Palette, Team: page.Team})
	if err != nil {
		return trackerapi.EmbedPass{}, err
	}
	var out trackerapi.Data[trackerapi.EmbedPass]
	// A second pass after a lost answer is harmless: each opens the same pages.
	err = s.call(ctx, request{method: http.MethodPost, path: trackerapi.PathEmbedPasses, actor: actor,
		contentType: "application/json", newBody: body, retry: true}, &out)
	if err != nil {
		return trackerapi.EmbedPass{}, err
	}
	if !s.isTrackerPage(out.Data.URL) {
		return trackerapi.EmbedPass{}, errForeignPass
	}
	if page.Team && !isTeamPage(out.Data.URL) {
		return trackerapi.EmbedPass{}, errNoTeamPass
	}
	return out.Data, nil
}

// errNoTeamPass: asked for the team's view, the tracker gave a pass for the
// member's (a tracker that does not know the request's team field). It reads
// as the tracker's own refusal, so the page never shows the member's view as
// the team's.
var errNoTeamPass = &Error{Status: http.StatusForbidden, Code: trackerapi.ErrTeamRefused,
	Message: "The issue tracker did not open the support team's view."}

// isTeamPage reports a page address that opens the team's view.
func isTeamPage(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Query().Get(trackerapi.QueryView) == trackerapi.ViewTeam
}

// errForeignPass: the tracker answered with a page address that is not on its
// own origin. The address is not logged: it carries the pass.
var errForeignPass = fmt.Errorf("tracker embed pass: the page is not on the tracker's origin: %w", errUnreachable)

// isTrackerPage reports an address on the configured tracker's origin, so
// the app never frames anything else.
func (s *Service) isTrackerPage(raw string) bool {
	u, err := url.Parse(raw)
	base, berr := url.Parse(s.client.baseURL)
	return err == nil && berr == nil && (u.Scheme == "https" || u.Scheme == "http") &&
		u.Scheme == base.Scheme && u.Host == base.Host
}
