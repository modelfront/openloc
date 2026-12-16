package file

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/langcode"
	"openloc/internal/logging"
	"openloc/internal/parser"
	"openloc/internal/projectevents"
	"openloc/internal/reviewdoc"
	"openloc/internal/taskedit"
	"openloc/internal/textutil"
)

// langCodeMaxLen bounds raw `lang` input before normalization. BCP-47 codes are
// always under this size; anything bigger is malformed/abusive (length-bounding
// keeps a hostile caller from spamming the error log via the response echo).
const langCodeMaxLen = 35

// MaxReimportSegments is the hard cap on segments per re-import request. A
// re-import writes its changes in two statements inside one transaction
// (50,000 changed segments take about 8 s); the cap bounds the diff and how
// long the transaction holds its locks. The body, and so the parse, is bounded
// by MaxUploadSize. Above the cap, requests are rejected with 413; larger
// files need an async path, which does not exist yet.
const MaxReimportSegments = 50000

// ReimportTarget is a file and target language a re-import may reconcile,
// resolved tenant-scoped.
type ReimportTarget struct {
	File           db.File
	Project        db.Project
	TargetLanguage string
	// ViewTaskID: only that filtered view task's segments of the file.
	ViewTaskID int64
}

// ReimportOptions: DryRun computes the report without applying; Force
// applies what waits for confirmation (overwriting approved segments,
// unlocking the locked ones the file unlocks); KeepLocks leaves those locked
// segments locked instead. ConfirmChanged confirms the changed segments the
// file gives no status for (a review file never does) instead of sending
// them back to review; Reviewer names the person outside OpenLoc who edited
// the file.
type ReimportOptions struct {
	DryRun         bool
	Force          bool
	KeepLocks      bool
	ConfirmChanged bool
	Reviewer       string
	// IfSnapshot: apply only when the rows' approvals and locks are still as
	// the preview with this Snapshot saw them.
	IfSnapshot string
}

// TooManySegmentsError refuses a file over MaxReimportSegments.
type TooManySegmentsError struct{ Count int }

func (e *TooManySegmentsError) Error() string {
	return fmt.Sprintf("the file has %d segments; import is capped at %d. Split the file and import each part.", e.Count, MaxReimportSegments)
}

// importInput is what a file asks of the target's segments, in the shape the
// re-import core takes.
type importInput struct {
	format            ImportFormat
	segments          []parser.Segment
	comments          []IncomingComment
	rejected          []RejectedRow
	suggestedReviewer string
	sdlLineBreaks     map[string]bool
}

// ResolveReimportTarget checks that the file is the tenant's and that rawLang
// is one of its project's target languages. Shared by the REST re-import and
// the MCP reimport_xliff tool; caller mistakes are httputil.ClientError, an
// unknown or foreign file pgx.ErrNoRows.
func (h *Handler) ResolveReimportTarget(ctx context.Context, tenantID, fileID int64, rawLang string) (ReimportTarget, error) {
	f, err := h.queries.GetFileTenant(ctx, db.GetFileTenantParams{ID: fileID, TenantID: tenantID})
	if err != nil {
		return ReimportTarget{}, err
	}
	rawLang = strings.TrimSpace(rawLang)
	if rawLang == "" {
		return ReimportTarget{}, httputil.NewClientError("lang query param is required")
	}
	// Never echo malformed input back into the response or a log line.
	if len(rawLang) > langCodeMaxLen {
		return ReimportTarget{}, httputil.NewClientError("invalid language code")
	}
	targetLang := langcode.Normalize(rawLang)
	if targetLang == "" {
		return ReimportTarget{}, httputil.NewClientError("invalid language code")
	}
	project, err := h.queries.GetProject(ctx, db.GetProjectParams{ID: f.ProjectID, TenantID: tenantID})
	if err != nil {
		return ReimportTarget{}, fmt.Errorf("get project: %w", err)
	}
	if !slices.Contains(project.TargetLanguages, targetLang) {
		return ReimportTarget{}, httputil.NewClientError(fmt.Sprintf("target language %q is not in the project's target_languages", targetLang))
	}
	if err := h.requireLinguistLangAccess(ctx, f.ID, targetLang); err != nil {
		return ReimportTarget{}, err
	}
	return ReimportTarget{File: f, Project: project, TargetLanguage: targetLang}, nil
}

// requireLinguistLangAccess lets a linguist import only into a task assigned
// to them. The file route's check passes on any of the file's tasks, and an
// import writes one language. Every other role passes.
func (h *Handler) requireLinguistLangAccess(ctx context.Context, fileID int64, targetLang string) error {
	if auth.RoleFromContext(ctx) != auth.RoleLinguist {
		return nil
	}
	assigned, err := auth.LinguistMayAccessFileLanguage(ctx, h.queries, fileID, targetLang)
	if err != nil {
		return fmt.Errorf("verify job assignment: %w", err)
	}
	if !assigned {
		return httputil.NewForbiddenError("this task is not assigned to you")
	}
	return nil
}

// ImportFile reads an externally edited XLIFF or review file (by its name)
// and reconciles it against the target's translations (no-op on empty
// target, the file's status where it gives one, atomic apply in one
// transaction). Locking is a manager's decision, so only a manager's import
// applies the file's locks. An XLIFF's own target-language must match when
// present, so a German file cannot overwrite French translations, and its
// units must be this file's (checkReimportMatchesFile), so another file's
// export cannot either; a review file names its task in its properties.
func (h *Handler) ImportFile(ctx context.Context, t ReimportTarget, filename string, content []byte, opts ReimportOptions) (*ReimportResult, error) {
	var (
		in  importInput
		err error
	)
	review, isReview := reviewdoc.FormatFromName(filename)
	switch {
	case isReview:
		in, err = h.reviewInput(ctx, t, review, content)
	case parser.FormatFromFilename(filename) == "xliff":
		in, err = h.xliffInput(ctx, t, content)
	default:
		return nil, httputil.NewClientError("import needs an XLIFF file (.xliff, .xlf, .sdlxliff, .mxliff, .mqxliff) or a review file (.docx, .xlsx)")
	}
	if err != nil {
		return nil, err
	}
	return h.importInput(ctx, t, in, opts)
}

// xliffInput parses an XLIFF. Its own target-language must match when
// present, so a German file cannot overwrite French translations.
func (h *Handler) xliffInput(ctx context.Context, t ReimportTarget, content []byte) (importInput, error) {
	xliffParser, err := parser.GetParser("xliff")
	if err != nil {
		logging.Warn(ctx, err, "re-import parser lookup failed", "reimport-parser-lookup-failed", logging.FileID(t.File.ID))
		return importInput{}, httputil.NewClientError("re-import requires an XLIFF file")
	}
	segments, err := xliffParser.Parse(content)
	if err != nil {
		logging.Warn(ctx, err, "re-import XLIFF parse failed", "reimport-parse-failed", logging.FileID(t.File.ID))
		return importInput{}, httputil.NewClientError("could not parse XLIFF — check that the file is well-formed")
	}
	if len(segments) > MaxReimportSegments {
		return importInput{}, &TooManySegmentsError{Count: len(segments)}
	}
	if xliffLang, langErr := parser.XLIFFTargetLanguage(content); langErr == nil && xliffLang != "" {
		if !langcode.Names(xliffLang, t.TargetLanguage, t.Project.TargetLanguages) {
			return importInput{}, httputil.NewClientError(fmt.Sprintf("XLIFF target-language %q does not match requested lang %q", langcode.Normalize(xliffLang), t.TargetLanguage))
		}
	}
	return importInput{format: FormatXLIFF, segments: segments, sdlLineBreaks: parser.SDLLineBreakTagIDs(content)}, nil
}

// importInput runs the re-import of what a file asks, under the task edit
// guard.
func (h *Handler) importInput(ctx context.Context, t ReimportTarget, in importInput, opts ReimportOptions) (*ReimportResult, error) {

	// A re-import writes text into the job's current task, so the task edit
	// guard applies. The check refuses up front; the reopen of a completed
	// task runs inside the re-import transaction, so a run that writes nothing
	// (dry run, force required) reopens nothing.
	var task taskedit.Result
	var beforeWrite func(context.Context, pgx.Tx) error
	job, err := h.queries.GetJobByFileAndLang(ctx, db.GetJobByFileAndLangParams{FileID: t.File.ID, TargetLanguage: t.TargetLanguage})
	switch {
	case err == nil:
		edit, err := h.guard.Check(ctx, t.Project.TenantID, taskedit.Ref{JobID: job.ID}, taskedit.Opts{})
		if err != nil {
			return nil, err
		}
		if edit.PartLimited() {
			return nil, taskedit.ErrSplitWholeFile
		}
		beforeWrite = func(ctx context.Context, tx pgx.Tx) (err error) {
			task, err = h.guard.ApplyInTx(ctx, tx, t.Project.TenantID, edit)
			return err
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, fmt.Errorf("resolve job: %w", err)
	}

	actorID, actorName := projectevents.ActorFromContext(ctx)
	result, err := Reimport(ctx, h.pool, ReimportRequest{
		FileID:           t.File.ID,
		TargetLanguage:   t.TargetLanguage,
		ViewTaskID:       t.ViewTaskID,
		IncomingSegments: in.segments,
		Format:           in.format,
		ConfirmChanged:   opts.ConfirmChanged,
		IfSnapshot:       opts.IfSnapshot,
		Reviewer:         textutil.ClipRunes(strings.TrimSpace(opts.Reviewer), maxExternalAuthorRunes),
		Comments:         in.comments,
		SDLLineBreaks:    in.sdlLineBreaks,
		Rejected:         in.rejected,
		DryRun:           opts.DryRun,
		Force:            opts.Force,
		KeepLocks:        opts.KeepLocks,
		EditedBy:         auth.UserIDFromContext(ctx),
		CanLock:          auth.IsManagerRole(auth.RoleFromContext(ctx)),
		ProjectID:        t.Project.ID,
		TenantID:         t.Project.TenantID,
		FileName:         t.File.Name,
		ActorID:          actorID,
		ActorName:        actorName,
		BeforeWrite:      beforeWrite,
	})
	if err != nil {
		// Duplicate trans-unit keys are the user's input problem; name them.
		var dupErr *DuplicateKeysError
		if errors.As(err, &dupErr) {
			return nil, httputil.NewClientError(fmt.Sprintf("duplicate trans-unit IDs in upload — first occurrences would be lost. Keys: %q", dupErr.Keys))
		}
		var mismatch *FileMismatchError
		if errors.As(err, &mismatch) {
			return nil, httputil.NewClientError(mismatch.Message(t.File.Name))
		}
		return nil, fmt.Errorf("reimport %s: %w", in.format, err)
	}
	h.guard.AfterCommit(ctx, t.Project.TenantID, task)
	result.TaskReopened = task.Reopened
	result.Format = in.format
	result.SuggestedReviewer = in.suggestedReviewer
	return result, nil
}

// HandleReimport imports an XLIFF or a review file after external editing
// and returns the conflict report, with the changed rows for a preview. Open
// to every role; a linguist only into a task assigned to them
// (requireLinguistLangAccess). Served at /reimport and /reimport-xliff.
//
// Query params: lang (required), dry_run, force, keep_locks,
// confirm_changed (see ReimportOptions), and revision — an optional
// optimistic lock echoed from the export response; a mismatch with
// file.updated_at is a 409 carrying current_revision. Body: multipart `file`
// and an optional `reviewer`, a person's name, so it stays out of the URL
// (a `reviewer` query param is still read), and `if_snapshot`, the preview's
// snapshot (see ReimportOptions).
func (h *Handler) HandleReimport(w http.ResponseWriter, r *http.Request) {
	fileID, err := httputil.ParseID(r, "fileID")
	if err != nil {
		httputil.BadRequest(w, "invalid file ID")
		return
	}
	target, err := h.ResolveReimportTarget(r.Context(), auth.TenantIDFromContext(r.Context()), fileID, r.URL.Query().Get("lang"))
	if err != nil {
		httputil.ServiceError(w, err, "reimport", "file")
		return
	}

	if rawRev := strings.TrimSpace(r.URL.Query().Get("revision")); rawRev != "" {
		clientRev, parseErr := time.Parse(time.RFC3339Nano, rawRev)
		if parseErr != nil {
			httputil.BadRequest(w, "revision must be an RFC 3339 timestamp")
			return
		}
		updatedAt := target.File.UpdatedAt
		if !updatedAt.Valid || !clientRev.Equal(updatedAt.Time) {
			currentRev := ""
			if updatedAt.Valid {
				currentRev = updatedAt.Time.Format(time.RFC3339Nano)
			}
			httputil.JSON(w, http.StatusConflict, map[string]any{
				"error":            "file revision mismatch — refresh and retry",
				"current_revision": currentRev,
			})
			return
		}
	}

	name, content, ok := readReimportUpload(w, r)
	if !ok {
		return
	}
	result, err := h.ImportFile(r.Context(), target, name, content, reimportOptions(r))
	writeReimportResult(w, r, fileID, result, err)
}

// readReimportUpload reads the multipart `file` of an import, answering the
// request itself when it cannot.
func readReimportUpload(w http.ResponseWriter, r *http.Request) (string, []byte, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxUploadSize)
	if err := r.ParseMultipartForm(MaxUploadSize); err != nil {
		httputil.BadRequest(w, "file too large or invalid multipart form")
		return "", nil, false
	}
	f, header, err := r.FormFile("file")
	if err != nil {
		httputil.BadRequest(w, "missing file field")
		return "", nil, false
	}
	defer f.Close()
	content, err := io.ReadAll(f)
	if err != nil {
		httputil.ServerError(w, "read", "file")
		return "", nil, false
	}
	return header.Filename, content, true
}

// reimportOptions reads an import's options from its query and body.
func reimportOptions(r *http.Request) ReimportOptions {
	q := r.URL.Query()
	return ReimportOptions{
		DryRun:         strings.EqualFold(q.Get("dry_run"), "true"),
		Force:          strings.EqualFold(q.Get("force"), "true"),
		KeepLocks:      strings.EqualFold(q.Get("keep_locks"), "true"),
		ConfirmChanged: strings.EqualFold(q.Get("confirm_changed"), "true"),
		Reviewer:       r.FormValue("reviewer"),
		IfSnapshot:     r.FormValue("if_snapshot"),
	}
}

// writeReimportResult answers an import of fileID with its report or error.
func writeReimportResult(w http.ResponseWriter, r *http.Request, fileID int64, result *ReimportResult, err error) {
	if err != nil {
		// 413: well-formed but past what one synchronous request may apply.
		var tooMany *TooManySegmentsError
		if errors.As(err, &tooMany) {
			w.Header().Set("X-Reimport-Max-Segments", fmt.Sprintf("%d", MaxReimportSegments))
			http.Error(w, tooMany.Error(), http.StatusRequestEntityTooLarge)
			return
		}
		if _, ok := httputil.AsClientError(err); !ok {
			logging.Error(r.Context(), err, "reimport failed", "reimport-xliff-failed", logging.FileID(fileID))
		}
		httputil.ServiceError(w, err, "reimport", "file")
		return
	}
	httputil.JSON(w, http.StatusOK, taskedit.WithReopened(map[string]any{"data": result}, result.TaskReopened))
}
