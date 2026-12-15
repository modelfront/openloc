package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/tracker"
	"openloc/pkg/trackerapi"
)

// WireTracker hands the issue tracker to a backend built by
// NewDirectBackendWithPool. Without it the issue tools answer that the server
// takes no reports.
func WireTracker(b Backend, svc *tracker.Service) {
	if d, ok := b.(*directBackend); ok {
		d.tracker = svc
	}
}

// newIssue is the report the arguments describe. The assistant's check is
// kept only from the built-in assistant: another MCP client's model is the
// reporter's own, so its check would be the reporter's claim.
func (b *directBackend) newIssue(ctx context.Context, in ReportIssueIn) (tracker.NewIssue, error) {
	page, err := json.Marshal(map[string]string{"path": in.Page, "via": trackerapi.ViaAssistant})
	if err != nil {
		return tracker.NewIssue{}, fmt.Errorf("issue context: %w", err)
	}
	n := tracker.NewIssue{
		Kind: in.Kind, Severity: in.Severity, ReportedPriority: in.Priority, Areas: in.Areas, Title: in.Title,
		Description: in.Description, Context: string(page),
	}
	if fromBuiltInAssistant(ctx) {
		n.Verification = tracker.Verification{Result: in.Verification, Note: in.VerificationNote}
	}
	return n, nil
}

// member is the caller as the tracker knows them.
func member(ctx context.Context) (tracker.Member, error) {
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok {
		return tracker.Member{}, errDenied
	}
	m, err := tracker.SessionMember(claims)
	return m, trackerErr(err, "issue member")
}

// issueMember is the tracker and the caller as it knows them.
func (b *directBackend) issueMember(ctx context.Context) (*tracker.Service, tracker.Member, error) {
	if !b.tracker.Configured() {
		return nil, tracker.Member{}, invalidf("this OpenLoc installation does not take issue reports")
	}
	m, err := member(ctx)
	return b.tracker, m, err
}

// trackerErr words a tracker failure for the model: its refusals and the
// tracker's own messages as they are, an issue the caller cannot see as not
// found, a tracker that does not answer as a retry later.
func trackerErr(err error, what string) error {
	if err == nil {
		return nil
	}
	var ue *tracker.UnavailableError
	if errors.As(err, &ue) {
		return errInvalid{msg: ue.Message, cause: err}
	}
	if msg, ok := httputil.AsClientError(err); ok {
		return errInvalid{msg: msg, cause: err}
	}
	if msg, ok := httputil.AsForbiddenError(err); ok {
		return errInvalid{msg: msg, cause: err}
	}
	var te *tracker.Error
	if errors.As(err, &te) && te.Status == http.StatusNotFound {
		return errNotFound
	}
	if errors.As(err, &te) && te.Status/100 == 4 {
		return errInvalid{msg: te.Message, cause: err}
	}
	if errors.As(err, &te) || tracker.IsUnreachable(err) {
		return errInvalid{msg: "The issue tracker is not reachable right now. Try again later.", cause: err}
	}
	return fmt.Errorf("%s: %w", what, err)
}

// openScreenshot opens one of the caller's unexpired uploads that is an image
// of at most tracker.MaxScreenshotSize, and returns its first bytes. The
// caller closes the body.
func (b *directBackend) openScreenshot(ctx context.Context, id string) (db.ChatUpload, []byte, io.ReadCloser, error) {
	row, body, err := b.openUpload(ctx, id)
	if errors.Is(err, errNotFound) {
		return row, nil, nil, invalidf("upload %s is not one of this user's screenshots, or it has expired", id)
	}
	if err != nil {
		return row, nil, nil, err
	}
	fail := func(err error) (db.ChatUpload, []byte, io.ReadCloser, error) {
		if cerr := body.Close(); cerr != nil {
			logging.Warn(ctx, cerr, "closing an assistant upload failed", "mcp-upload-close-failed")
		}
		return row, nil, nil, err
	}
	head := make([]byte, 512)
	n, err := io.ReadFull(body, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return fail(fmt.Errorf("read upload: %w", err))
	}
	if _, image := tracker.SniffImage(head[:n]); !image || row.SizeBytes > tracker.MaxScreenshotSize {
		return fail(invalidf("upload %s is not a screenshot", id))
	}
	return row, head[:n], body, nil
}

// screenshotFiles reads the screenshots a report attaches. With read false it
// only checks them, as the preview does.
func (b *directBackend) screenshotFiles(ctx context.Context, ids []string, read bool) ([]tracker.Upload, error) {
	if len(ids) > tracker.MaxScreenshots {
		return nil, invalidf("attach at most %d screenshots", tracker.MaxScreenshots)
	}
	out := make([]tracker.Upload, 0, len(ids))
	for _, id := range ids {
		row, head, body, err := b.openScreenshot(ctx, id)
		if err != nil {
			return nil, err
		}
		var rest []byte
		if read {
			rest, err = io.ReadAll(io.LimitReader(body, tracker.MaxScreenshotSize))
		}
		if cerr := body.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return nil, fmt.Errorf("read upload: %w", err)
		}
		out = append(out, tracker.BytesUpload(row.Filename, append(head, rest...)))
	}
	return out, nil
}

func (b *directBackend) PreviewReportIssue(ctx context.Context, in ReportIssueIn) (Preview, error) {
	svc, m, err := b.issueMember(ctx)
	if err != nil {
		return Preview{}, err
	}
	n, err := b.newIssue(ctx, in)
	if err != nil {
		return Preview{}, err
	}
	if _, err := b.screenshotFiles(ctx, in.AttachmentUploadIDs, false); err != nil {
		return Preview{}, err
	}
	if err := svc.Check(ctx, m, n); err != nil {
		return Preview{}, trackerErr(err, "check issue")
	}
	token, err := svc.SignVerification(m, n.Verification)
	if err != nil {
		return Preview{}, serviceErr(err, "sign issue verification")
	}
	areas, err := tracker.CheckAreas(in.Areas)
	if err != nil {
		return Preview{}, serviceErr(err, "check issue areas")
	}
	return Preview{
		Summary: fmt.Sprintf("Send “%s” to the support team: %s, %s priority, %s.", in.Title,
			tracker.KindSummary(in.Kind, in.Severity), tracker.PriorityLabel(in.Priority), tracker.AreasLabel(areas)),
		Effects: []string{
			"The support team's issue tracker gets the report, the page, your role, your name and email, and your organization's name.",
			"You follow the answer under Reported issues in the account menu.",
		},
		VerificationToken: token,
	}, nil
}

func (b *directBackend) ReportIssue(ctx context.Context, in ReportIssueIn) (ReportIssueResult, error) {
	svc, m, err := b.issueMember(ctx)
	if err != nil {
		return ReportIssueResult{}, err
	}
	n, err := b.newIssue(ctx, in)
	if err != nil {
		return ReportIssueResult{}, err
	}
	if n.Files, err = b.screenshotFiles(ctx, in.AttachmentUploadIDs, true); err != nil {
		return ReportIssueResult{}, err
	}
	// The user confirmed these exact arguments, the check among them.
	if n.VerificationToken, err = svc.SignVerification(m, n.Verification); err != nil {
		return ReportIssueResult{}, serviceErr(err, "sign issue verification")
	}
	issue, err := svc.Create(ctx, m, n)
	if err != nil {
		return ReportIssueResult{}, trackerErr(err, "report issue")
	}
	return ReportIssueResult{ID: issue.ID, Title: issue.Title, Status: issue.Status,
		Path: fmt.Sprintf("/issues/%d", issue.ID)}, nil
}
