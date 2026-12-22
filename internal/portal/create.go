package portal

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/file"
	"openloc/internal/filterprofile"
	"openloc/internal/httputil"
	"openloc/internal/langcode"
	"openloc/internal/logging"
	"openloc/internal/parser"
	"openloc/internal/planlimit"
	"openloc/internal/project"
	"openloc/internal/projectevents"
)

// Limits on one send of files.
const (
	// MaxFiles caps the files of one request, sent together or added later.
	MaxFiles = 100
	// maxSendBytes caps all the files of one send together; each file also
	// stays within file.MaxUploadSize.
	maxSendBytes = 200 << 20
)

// busyMessage names a file a busy parser could not take: sending it again
// later works.
const busyMessage = "the server is busy; send this file again"

// CreateInput is one request: the files sent together, a source, targets and
// optionally a setup (0 = the last choice, else the org default). Text goes
// through TranslateText instead, with no project.
type CreateInput struct {
	SetupID int64
	Source  string
	Targets []string
	Files   []InFile
	// Draft stores the files without targets: nothing runs until Send.
	Draft bool
}

// InFile is one uploaded file. Its bytes are read only when needed, one file
// at a time, so a send never holds all its files in memory.
type InFile struct {
	Name string
	Size int64
	Read func() ([]byte, error)
}

// NotSent is a file left out of a request: it passed the checks but could
// not be stored.
type NotSent struct {
	Name  string `json:"name"`
	Error string `json:"error"`
}

// Create validates a request, makes one project from the setup and stores
// every file in it, which starts its workflow. Every file is
// checked before anything is made, so a file the portal cannot take refuses
// the whole send; a file that fails only when it is stored is left out and
// named in NotSent, and the others go on.
func (s *Service) Create(ctx context.Context, ing Ingester, tenantID, userID int64, in CreateInput) (Request, error) {
	if err := s.requireReady(ctx, tenantID); err != nil {
		return Request{}, err
	}
	tmpl, err := s.resolveSetup(ctx, tenantID, userID, in.SetupID, forFiles)
	if err != nil {
		return Request{}, err
	}
	params := project.CreateParams{Name: requestName(in.Files), CreatedVia: project.CreatedViaPortal}
	if in.Draft && len(in.Targets) == 0 {
		// A draft keeps a source already picked; its languages are checked
		// when it is sent.
		params.Status = string(db.ProjectStatusDraft)
		if src := langcode.Normalize(in.Source); isLanguage(src) {
			params.SourceLanguage = src
		}
	} else {
		params.SourceLanguage, params.TargetLanguages, err = checkLanguages(tmpl, in.Source, in.Targets)
		if err != nil {
			return Request{}, err
		}
	}
	if err := s.checkFiles(ctx, tenantID, in.Files, params.TargetLanguages, 0); err != nil {
		return Request{}, err
	}
	// The Portal chip on the project list says where it came from.
	p, err := project.CreateWithTemplate(ctx, s.pool, s.q, tenantID, userID, params, tmpl.ID)
	if err != nil {
		return Request{}, err
	}
	notSent, err := s.ingestAll(ctx, ing, p, in.Files)
	if err != nil {
		s.discard(ctx, tenantID, p.ID)
		return Request{}, err
	}
	// A file is stored, so the request stays even when the client went away.
	ctx = context.WithoutCancel(ctx)
	if len(notSent) > 0 {
		// The name lists the files sent; one left out leaves the name too, so
		// it stays the automatic one that grows with added files.
		if err := s.renameForFiles(ctx, p, nil); err != nil {
			return Request{}, err
		}
	}
	s.rememberSetup(ctx, tenantID, userID, tmpl.ID, p.ID)
	req, err := s.Get(ctx, tenantID, userID, p.ID)
	if err != nil {
		return Request{}, err
	}
	req.NotSent = notSent
	return req, nil
}

// rememberSetup keeps the setup as the user's last choice. A failure loses
// only the remembered choice, so it is logged, not returned.
func (s *Service) rememberSetup(ctx context.Context, tenantID, userID, templateID, projectID int64) {
	if err := s.q.UpsertPortalUserPref(ctx, db.UpsertPortalUserPrefParams{
		TenantID: tenantID, UserID: userID, LastTemplateID: &templateID,
	}); err != nil {
		logging.Warn(ctx, err, "portal: last setup not saved", "portal-last-setup-failed", logging.ProjectID(projectID))
	}
}

// ingestAll stores each file in the request's project. A file that fails,
// its reopen included, is left out and named. It fails the request only when
// no file is stored; once one is, a client that goes away leaves the rest out
// and the request stays.
//
// A file that meets a completed request reopens it and is stored again: the
// request was finished before the add, or the jobs of an earlier file of this
// very send finished and completed it. A request reopened for nothing (no
// file stored) is completed again.
func (s *Service) ingestAll(ctx context.Context, ing Ingester, p db.Project, files []InFile) (notSent []NotSent, err error) {
	if err := s.openSend(ctx, p); err != nil {
		return nil, err
	}
	defer s.closeSend(ctx, p)
	var firstErr error
	stored, reopened := 0, false
	defer func() {
		if reopened && stored == 0 {
			_, serr := s.setStatus(context.WithoutCancel(ctx), p, db.ProjectStatusCompleted)
			err = errors.Join(err, serr)
		}
	}()
	for i, f := range files {
		if ctx.Err() != nil {
			if stored == 0 {
				return nil, ctx.Err()
			}
			for _, rest := range files[i:] {
				notSent = append(notSent, NotSent{Name: rest.Name, Error: "the upload was cancelled"})
			}
			break
		}
		res, err := ingestOne(ctx, ing, p, f)
		if errors.Is(err, file.ErrProjectCompleted) && p.Status != db.ProjectStatusDraft {
			// A failed reopen leaves this file out like any failed store.
			changed, serr := s.setStatus(context.WithoutCancel(ctx), p, db.ProjectStatusInProgress)
			if serr != nil {
				err = serr
			} else {
				reopened = reopened || changed
				p.Status = db.ProjectStatusInProgress
				res, err = ingestOne(ctx, ing, p, f)
			}
		}
		if err == nil {
			stored++
			// The file is stored, so the request keeps it. A language left
			// waiting would wait forever: it is logged and reported, so a
			// person marks it failed.
			if err := s.failNotQueued(ctx, p.ID, res.NotQueued); err != nil {
				logging.Error(ctx, err, "portal: unqueued language not marked failed", "portal-not-queued-mark-failed", logging.ProjectID(p.ID))
				reportLeftOut(ctx, "portal language left waiting: not marked failed", "portal-not-queued-mark-failed")
			}
			continue
		}
		if ctx.Err() != nil {
			if stored == 0 {
				return nil, errors.Join(ctx.Err(), err)
			}
			notSent = append(notSent, NotSent{Name: f.Name, Error: "the upload was cancelled"})
			continue
		}
		notSent = append(notSent, NotSent{Name: f.Name, Error: s.notStoredText(ctx, p.ID, err)})
		if firstErr == nil {
			firstErr = err
		}
	}
	if stored == 0 {
		if _, ok := httputil.AsClientError(firstErr); ok {
			return nil, httputil.NewClientError(notSentText(notSent))
		}
		return nil, firstErr
	}
	return notSent, nil
}

// lockProject takes the project row's lock before a status write that
// depends on the request's jobs, as the automatic completion rule does: the
// write then starts after any upload holding the row has committed.
const lockProject = `SELECT 1 FROM projects WHERE id = $1 AND tenant_id = $2 FOR NO KEY UPDATE`

// setStatus reopens a completed request (in progress) or completes again one
// reopened for nothing, and reports whether it changed anything: a request
// whose state moved meanwhile (a manager's hold, another add's running jobs)
// is left as it is. A change gets the project history entry the automatic
// rule writes for it.
func (s *Service) setStatus(ctx context.Context, p db.Project, status db.ProjectStatus) (bool, error) {
	actorID, actorName := projectevents.ActorFromContext(ctx)
	changed := false
	err := database.InTx(ctx, s.pool, func(tx pgx.Tx, q db.Querier) error {
		if _, err := tx.Exec(ctx, lockProject, p.ID, p.TenantID); err != nil {
			return fmt.Errorf("lock project: %w", err)
		}
		var rows int64
		var err error
		eventType := projectevents.TypeAutoReopened
		if status == db.ProjectStatusCompleted {
			eventType = projectevents.TypeAutoCompleted
			rows, err = q.RecompletePortalProject(ctx, db.RecompletePortalProjectParams{ID: p.ID, TenantID: p.TenantID})
		} else {
			rows, err = q.ReopenPortalProject(ctx, db.ReopenPortalProjectParams{ID: p.ID, TenantID: p.TenantID})
		}
		if err != nil || rows == 0 {
			return err
		}
		changed = true
		return projectevents.EmitInTx(ctx, q, projectevents.Event{
			ProjectID: p.ID, TenantID: p.TenantID, Type: eventType,
			ActorID: actorID, ActorName: actorName,
			Details: map[string]any{"status": string(status)},
		})
	})
	if err != nil {
		return false, fmt.Errorf("set request status %s: %w", status, err)
	}
	return changed, nil
}

// ingestOne reads one file and stores it.
func ingestOne(ctx context.Context, ing Ingester, p db.Project, f InFile) (file.IngestResult, error) {
	content, err := f.Read()
	if err != nil {
		return file.IngestResult{}, fmt.Errorf("read %s: %w", f.Name, err)
	}
	return ing.Ingest(ctx, p, f.Name, content, file.IngestOptions{})
}

// notStoredText says why a file was left out: a bad file's own message, a
// busy parser's "send it again", or a fixed text for anything else, which is
// logged.
func (s *Service) notStoredText(ctx context.Context, projectID int64, err error) string {
	if msg, ok := httputil.AsClientError(err); ok {
		return msg
	}
	if msg, ok := planlimit.Message(err); ok {
		return msg
	}
	if errors.Is(err, parser.ErrBusy) {
		logging.Warn(ctx, err, "portal: parser busy, file left out", "portal-file-busy", logging.ProjectID(projectID))
		return busyMessage
	}
	// The send still answers 201, so nothing else would tell a person: an
	// outage or a failure goes to error tracking too. The notice carries a
	// fixed message, never the error, which may quote the file.
	if errors.Is(err, parser.ErrSidecarUnavailable) {
		logging.Error(ctx, err, "portal: parser unavailable, file left out", "portal-file-parser-down", logging.ProjectID(projectID))
		reportLeftOut(ctx, "portal file left out: parser unavailable", "portal-file-parser-down")
		return busyMessage
	}
	logging.Error(ctx, err, "portal: file not stored", "portal-file-failed", logging.ProjectID(projectID))
	reportLeftOut(ctx, "portal file left out: not stored", "portal-file-failed")
	return "the file could not be stored"
}

func reportLeftOut(ctx context.Context, message, event string) {
	errtrack.Capture(ctx, nil, errtrack.CaptureOptions{
		Class: errtrack.ClassHTTPServerError, Message: message, Subsystem: "portal", Event: event,
	})
}

// failNotQueued marks failed the languages whose translation was not queued:
// they would wait forever, and a customer cannot start them by hand. The
// languages that were queued go on.
func (s *Service) failNotQueued(ctx context.Context, projectID int64, jobIDs []int64) error {
	// The file is stored and its other languages queued: a client that went
	// away does not stop the bookkeeping.
	ctx = context.WithoutCancel(ctx)
	for _, jobID := range jobIDs {
		logging.Error(ctx, errors.New("pre-translation not queued"), "portal: translation not queued", "portal-dispatch-failed",
			logging.ProjectID(projectID), logging.JobID(jobID))
		if err := s.q.UpdateJobError(ctx, db.UpdateJobErrorParams{ID: jobID, ErrorMessage: &notQueuedMessage}); err != nil {
			return fmt.Errorf("mark job %d failed: %w", jobID, err)
		}
	}
	return nil
}

// nameRoom is how many characters of file names a request's name lists
// before the rest becomes "+ N more"; about what one line of the Portal shows.
const nameRoom = 60

// requestName names a request by its files.
func requestName(files []InFile) string {
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = f.Name
	}
	return listName(names)
}

// renamed reports a request name the user chose: it is not the name listName
// gives the request's files. A request with no files yet has no such name.
func renamed(name string, files []string) bool {
	return len(files) > 0 && name != listName(files)
}

// listName lists the names, comma-separated, as many as fit in nameRoom
// (always the first), then how many more.
func listName(names []string) string {
	name := names[0]
	n := 1
	for ; n < len(names); n++ {
		next := name + ", " + names[n]
		if utf8.RuneCountInString(next) > nameRoom {
			break
		}
		name = next
	}
	if rest := len(names) - n; rest > 0 {
		return fmt.Sprintf("%s + %d more", name, rest)
	}
	return name
}

// checkFiles checks every file of a send, reading one at a time; one the
// portal cannot take refuses the send, naming each such file. stored is how
// many files the request already holds.
func (s *Service) checkFiles(ctx context.Context, tenantID int64, files []InFile, targets []string, stored int) error {
	if len(files) == 0 {
		return httputil.NewClientError("upload a file; translate text with the portal's translate call")
	}
	if stored+len(files) > MaxFiles {
		return httputil.NewClientError(fmt.Sprintf("a request holds at most %d files", MaxFiles))
	}
	var total int64
	for _, f := range files {
		total += f.Size
	}
	if total > maxSendBytes {
		return httputil.NewClientError(fmt.Sprintf("the files are larger than %d MB in all", maxSendBytes>>20))
	}
	var bad []NotSent
	for _, f := range files {
		msg, err := s.fileProblem(ctx, tenantID, f, targets)
		if err != nil {
			return err
		}
		if msg != "" {
			bad = append(bad, NotSent{Name: f.Name, Error: msg})
		}
	}
	if len(bad) > 0 {
		return httputil.NewClientError(notSentText(bad))
	}
	return nil
}

// fileProblem says why the portal cannot take a file, or "" when it can.
func (s *Service) fileProblem(ctx context.Context, tenantID int64, f InFile, targets []string) (string, error) {
	if f.Size > file.MaxUploadSize {
		return fmt.Sprintf("the file is larger than %d MB", file.MaxUploadSize>>20), nil
	}
	content, err := f.Read()
	if err != nil {
		return "the file could not be read", nil
	}
	if len(content) == 0 {
		return "the file is empty", nil
	}
	// The organization's file configurations may name endings OpenLoc does
	// not read itself, as on a project upload.
	format, _, err := filterprofile.DetectFormat(ctx, s.q, tenantID, f.Name, content)
	if err != nil {
		return "", err
	}
	if err := checkFormat(f.Name, format, content, targets); err != nil {
		msg, _ := httputil.AsClientError(err)
		return msg, nil
	}
	return "", nil
}

// notSentText names each file with why it was not taken.
func notSentText(files []NotSent) string {
	parts := make([]string, len(files))
	for i, f := range files {
		parts[i] = f.Name + ": " + f.Error
	}
	return strings.Join(parts, "; ")
}

// checkFormat accepts a file of format (as detected; "" when unknown) that
// can be written back in its own form.
func checkFormat(name, format string, content []byte, targets []string) error {
	if format == "" {
		if msg, ok := parser.UnsupportedFormatMessage(name); ok {
			return httputil.NewClientError(msg)
		}
		return httputil.NewClientError("this file type is not supported")
	}
	if !parser.CanExportOriginal(format) {
		return httputil.NewClientError("the portal cannot give this file type back in its own format; upload a Word, text or other editable file")
	}
	if format == "xlsx" {
		// A workbook whose language columns do not fit the targets would be
		// translated and then fail to download.
		problem, err := parser.XLSXExportProblem(content, targets)
		if err != nil {
			return httputil.NewClientError("the workbook could not be read")
		}
		if problem != "" {
			return httputil.NewClientError(problem)
		}
	}
	return nil
}

// checkLanguages normalizes a request's languages and checks them against
// the setup's template: a template with a source language or target
// languages takes only those; one without takes any language.
func checkLanguages(tmpl db.Template, source string, targets []string) (string, []string, error) {
	src := langcode.Normalize(source)
	if !isLanguage(src) {
		return "", nil, httputil.NewClientError("pick a source language")
	}
	if tmpl.SourceLanguage != nil && *tmpl.SourceLanguage != "" && src != *tmpl.SourceLanguage {
		return "", nil, httputil.NewClientError(fmt.Sprintf("this portal setup translates from %s only", *tmpl.SourceLanguage))
	}
	out := make([]string, 0, len(targets))
	for _, t := range targets {
		n := langcode.Normalize(t)
		if !isLanguage(n) {
			return "", nil, httputil.NewClientError(fmt.Sprintf("%q is not a language code", t))
		}
		if len(tmpl.TargetLanguages) > 0 && !slices.Contains(tmpl.TargetLanguages, n) {
			return "", nil, httputil.NewClientError(fmt.Sprintf("this portal setup does not translate into %s", t))
		}
		if n == src {
			return "", nil, httputil.NewClientError("a target language must differ from the source language")
		}
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return "", nil, httputil.NewClientError("pick at least one target language")
	}
	if len(out) > maxTargets {
		return "", nil, httputil.NewClientError(fmt.Sprintf("at most %d target languages per request", maxTargets))
	}
	return src, out, nil
}

// isLanguage reports a normalized code that names a real language.
func isLanguage(code string) bool {
	return code != "" && code != langcode.Wildcard && langcode.Known(code)
}

// discard soft-deletes a request that could not start, so no empty project
// stays behind; the project purge sweep removes it. It runs even when the
// request was cancelled (the client went away mid-upload).
func (s *Service) discard(ctx context.Context, tenantID, projectID int64) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), discardTimeout)
	defer cancel()
	if _, err := s.q.MarkProjectDeleted(ctx, db.MarkProjectDeletedParams{ID: projectID, TenantID: tenantID}); err != nil {
		logging.Error(ctx, err, "portal: request without a file not discarded", "portal-discard-failed", logging.ProjectID(projectID))
	}
}

// openSend holds the request's notice while a send stores its files: a job
// of an earlier file may finish before the next file is stored, and the
// request would read as finished. closeSend ends the hold and checks the
// request once, so a send whose jobs all finished meanwhile still tells its
// customer.
func (s *Service) openSend(ctx context.Context, p db.Project) error {
	if err := s.q.OpenPortalSend(ctx, db.OpenPortalSendParams{ID: p.ID, TenantID: p.TenantID}); err != nil {
		return fmt.Errorf("open send: %w", err)
	}
	return nil
}

// closeSend runs whether the send stored anything or not. A request left
// held would never tell its customer, so a failure is reported.
func (s *Service) closeSend(ctx context.Context, p db.Project) {
	ctx = context.WithoutCancel(ctx)
	if err := s.q.ClosePortalSend(ctx, db.ClosePortalSendParams{ID: p.ID, TenantID: p.TenantID}); err != nil {
		logging.Error(ctx, err, "portal: send not closed, the request notice waits", "portal-send-close-failed", logging.ProjectID(p.ID))
		reportLeftOut(ctx, "portal send not closed: the request notice waits", "portal-send-close-failed")
		return
	}
	if s.notifier != nil {
		s.notifier.ProjectSettled(ctx, p.TenantID, p.ID)
	}
}
