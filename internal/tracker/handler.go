package tracker

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"

	"openloc/internal/auth"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/pkg/trackerapi"
)

// Codes of this server's own answers about the tracker; the report form and
// the issue pages branch on them.
const (
	// CodeUnavailable: no tracker access (no store connection, a refused
	// key). The message says what to do.
	CodeUnavailable = "tracker_unavailable"
	// CodeUnreachable: the tracker did not answer.
	CodeUnreachable = "tracker_unreachable"
)

// Handler serves the member routes. Any member of the org may use them, every
// role and vendor orgs alike: the tracker shows each what the app showed
// before (managers the org's issues, anyone else their own).
type Handler struct{ svc *Service }

// NewHandler returns the member routes' handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// maxReportBody bounds a report: the files and a few text fields.
const maxReportBody = trackerapi.MaxFiles*trackerapi.MaxFileSize + 2<<20

// ErrOperatorSession: a platform operator viewing an org ("log in as", the
// org or one member) makes no tracker call; the team works on the tracker.
var ErrOperatorSession = httputil.NewForbiddenError(
	"Reported issues are not open while you view an organization as a platform operator. Use the issue tracker itself.")

// SessionMember is the session's member, as the tracker hears of them; an
// operator's "log in as" session is refused.
func SessionMember(c *auth.Claims) (Member, error) {
	if c.Impersonated {
		return Member{}, ErrOperatorSession
	}
	return Member{TenantID: c.TenantID, UserID: c.UserID, Role: c.Role}, nil
}

// MemberFrom is the request's member (SessionMember).
func MemberFrom(ctx context.Context) (Member, error) {
	c, ok := auth.ClaimsFromContext(ctx)
	if !ok {
		return Member{}, httputil.NewForbiddenError("unauthorized")
	}
	return SessionMember(c)
}

// HandleCreate is POST /api/issues, the report form (multipart: kind,
// severity, reported_priority, area, title, description, context, trail, recording,
// verification, verification_note, verification_token, files): filed on the
// tracker as the session's member.
func (h *Handler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	m, err := MemberFrom(r.Context())
	if WriteError(w, r, err, "open", "issues") {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxReportBody)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		httputil.BadRequest(w, "The upload is too large (max 10 files of 25 MB) or malformed.")
		return
	}
	defer func() {
		if err := r.MultipartForm.RemoveAll(); err != nil {
			logging.Warn(r.Context(), err, "removing temporary upload files failed", "tracker-upload-cleanup-failed")
		}
	}()
	var files []Upload
	for _, fh := range r.MultipartForm.File[trackerapi.FieldFiles] {
		files = append(files, Upload{Name: fh.Filename, Open: func() (io.ReadCloser, error) { return fh.Open() }})
	}
	v := r.FormValue
	issue, err := h.svc.Create(r.Context(), m, NewIssue{
		Kind: v("kind"), Severity: v("severity"), ReportedPriority: v(trackerapi.FieldReportedPriority), Areas: formAreas(r), Title: v("title"), Description: v("description"),
		Context: v("context"), Trail: v("trail"), Recording: v("recording"), Files: files,
		Verification:      Verification{Result: v("verification"), Note: v("verification_note")},
		VerificationToken: v("verification_token"),
	})
	if WriteError(w, r, err, "send", "issue report") {
		return
	}
	httputil.Created(w, issue)
}

// formAreas is the form's areas: one "areas" field per area, or one "area".
func formAreas(r *http.Request) []string {
	if a := r.MultipartForm.Value["areas"]; len(a) > 0 {
		return a
	}
	if a := r.FormValue("area"); a != "" {
		return []string{a}
	}
	return nil
}

// palettePattern is a built-in palette id.
var palettePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

// HandleEmbedPass is POST /api/issues/embed-pass ({"issue_id", "theme",
// "palette"}): the address of the tracker's issue pages for the session's
// member, opened once within two minutes. issue_id opens that issue. Any
// member may call it.
func (h *Handler) HandleEmbedPass(w http.ResponseWriter, r *http.Request) { h.embedPass(w, r, false) }

// HandleTeamEmbedPass is POST /api/platform/issues/embed-pass, the same for
// the support team's view: every org's issues, with the team's tools. Mount
// it behind the platform admin gate: platform admins only, on a server that
// offers the view (Service.TeamView). The tracker decides whether this server
// and this user get it, and answers 403 team_refused otherwise.
func (h *Handler) HandleTeamEmbedPass(w http.ResponseWriter, r *http.Request) {
	h.embedPass(w, r, true)
}

func (h *Handler) embedPass(w http.ResponseWriter, r *http.Request, team bool) {
	m, err := MemberFrom(r.Context())
	if WriteError(w, r, err, "open", "issues") {
		return
	}
	var req struct {
		IssueID int64  `json:"issue_id"`
		Theme   string `json:"theme"`
		Palette string `json:"palette"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	if req.IssueID < 0 || (req.Theme != "" && req.Theme != trackerapi.ThemeLight && req.Theme != trackerapi.ThemeDark) ||
		(req.Palette != "" && !palettePattern.MatchString(req.Palette)) {
		httputil.BadRequest(w, "invalid issue_id, theme or palette")
		return
	}
	p, err := h.svc.EmbedPass(r.Context(), m, EmbedPage{IssueID: req.IssueID, Theme: req.Theme, Palette: req.Palette, Team: team})
	var te *Error
	if errors.As(err, &te) && te.Code == trackerapi.ErrTeamRefused {
		// The page tells the admin what to do; this line shows the operator
		// each refusal, so a server the tracker does not name for the view
		// stands out: there every platform admin is refused.
		logging.Info(r.Context(), "the issue tracker gave no pass for the support team's view", "tracker-team-view-refused")
	}
	if WriteError(w, r, err, "open", "issue pages") {
		return
	}
	httputil.Created(w, map[string]any{"url": p.URL, "expires_at": p.ExpiresAt})
}

// WriteError writes err (if any) and reports whether it did: no tracker
// access as 503 with what to do, the tracker's own refusal with its status
// and message, a tracker that does not answer as 503. Anything else is
// logged and answered as a server error.
func WriteError(w http.ResponseWriter, r *http.Request, err error, verb, resource string) bool {
	if err == nil {
		return false
	}
	var ue *UnavailableError
	if errors.As(err, &ue) {
		httputil.ErrorCode(w, http.StatusServiceUnavailable, CodeUnavailable, ue.Message)
		return true
	}
	if msg, ok := httputil.AsClientError(err); ok {
		httputil.BadRequest(w, msg)
		return true
	}
	if msg, ok := httputil.AsForbiddenError(err); ok {
		httputil.Error(w, http.StatusForbidden, msg)
		return true
	}
	var te *Error
	// A 401 that is no key refusal is the tracker's trouble, never the
	// user's session: the app signs a user out on a 401.
	if errors.As(err, &te) && te.Status/100 == 4 && te.Status != http.StatusUnauthorized {
		httputil.ErrorCode(w, te.Status, te.Code, te.Message)
		return true
	}
	if !errors.Is(err, context.Canceled) {
		logging.Error(r.Context(), err, verb+" "+resource+" on the issue tracker failed", "tracker-request-failed")
	}
	if errors.As(err, &te) || IsUnreachable(err) {
		httputil.ErrorCode(w, http.StatusServiceUnavailable, CodeUnreachable, msgUnreachable)
		return true
	}
	httputil.ServerError(w, verb, resource)
	return true
}

// IsUnreachable reports a call the tracker never answered.
func IsUnreachable(err error) bool { return errors.Is(err, errUnreachable) }
