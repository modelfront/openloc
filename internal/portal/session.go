package portal

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/httputil"
)

// A portal session keeps adding files to one request: AddFiles puts files in
// a request already made, and a draft (files stored before the languages are
// picked) starts with Send.

// Publisher turns a draft project into a running one (project.Handler).
type Publisher interface {
	Publish(ctx context.Context, tenantID, userID, id int64, analyze bool) (db.Project, error)
}

// SourceReader reads a stored file's source back (file.Handler).
type SourceReader interface {
	StoredSource(ctx context.Context, tenantID, fileID int64) ([]byte, error)
}

// SendInput is the languages a draft is sent with. SetupID 0 keeps the
// draft's own setup; another one is refused, since the draft's project was
// made from its setup.
type SendInput struct {
	SetupID int64    `json:"setup_id"`
	Source  string   `json:"source"`
	Targets []string `json:"targets"`
}

// AddFiles stores more files in one of the user's requests, made with a
// portal setup still offered. On a running or finished request each new
// file runs with the request's languages (ingestAll reopens a finished one);
// on a draft it waits for Send; a request on hold takes none. pgx.ErrNoRows
// when the request is not theirs.
func (s *Service) AddFiles(ctx context.Context, ing Ingester, tenantID, userID, id int64, files []InFile) (Request, error) {
	p, err := s.q.GetMyPortalProject(ctx, db.GetMyPortalProjectParams{ID: id, TenantID: tenantID, UserID: &userID})
	if err != nil {
		return Request{}, err
	}
	if err := s.requireReady(ctx, tenantID); err != nil {
		return Request{}, err
	}
	if p.TemplateID == nil {
		return Request{}, httputil.NewClientError("this request has no portal setup; send the files as a new request")
	}
	if p.Status == db.ProjectStatusOnHold {
		return Request{}, httputil.NewClientError("this request takes no more files; send them as a new request")
	}
	if _, err := s.resolveSetup(ctx, tenantID, userID, *p.TemplateID, forFiles); err != nil {
		return Request{}, err
	}
	stored, err := s.q.ListPortalProjectFiles(ctx, p.ID)
	if err != nil {
		return Request{}, fmt.Errorf("list request files: %w", err)
	}
	if err := s.checkFiles(ctx, tenantID, files, p.TargetLanguages, len(stored)); err != nil {
		return Request{}, err
	}
	notSent, err := s.ingestAll(ctx, ing, p, files)
	if err != nil {
		return Request{}, err
	}
	// A file is stored: the rest of the bookkeeping runs even when the
	// client went away.
	ctx = context.WithoutCancel(ctx)
	if err := s.renameForFiles(ctx, p, stored); err != nil {
		return Request{}, err
	}
	req, err := s.Get(ctx, tenantID, userID, p.ID)
	if err != nil {
		return Request{}, err
	}
	req.NotSent = notSent
	return req, nil
}

// Send starts a draft with its languages: the same checks as a new request
// (a workbook's language columns against the targets too), then the draft's
// files run. A language whose translation could not be queued fails, as on a
// new request. pgx.ErrNoRows when the draft is not the user's.
func (s *Service) Send(ctx context.Context, pub Publisher, src SourceReader, tenantID, userID, id int64, in SendInput) (Request, error) {
	p, err := s.q.GetMyPortalProject(ctx, db.GetMyPortalProjectParams{ID: id, TenantID: tenantID, UserID: &userID})
	if err != nil {
		return Request{}, err
	}
	if err := s.requireReady(ctx, tenantID); err != nil {
		return Request{}, err
	}
	if p.Status != db.ProjectStatusDraft {
		return Request{}, httputil.NewClientError("this request is already sent")
	}
	if p.TemplateID == nil || (in.SetupID != 0 && in.SetupID != *p.TemplateID) {
		return Request{}, httputil.NewClientError("this draft uses another portal setup; remove its files to change the setup")
	}
	tmpl, err := s.resolveSetup(ctx, tenantID, userID, *p.TemplateID, forFiles)
	if err != nil {
		return Request{}, err
	}
	source, targets, err := checkLanguages(tmpl, in.Source, in.Targets)
	if err != nil {
		return Request{}, err
	}
	if err := s.checkStartedLanguages(ctx, p, source, targets); err != nil {
		return Request{}, err
	}
	if err := s.checkDraftFiles(ctx, src, tenantID, p.ID, targets); err != nil {
		return Request{}, err
	}
	// The checks passed: a client that goes away does not stop the send
	// halfway, with languages stored and some files running.
	ctx = context.WithoutCancel(ctx)
	if _, err := s.q.UpdateProjectDraft(ctx, db.UpdateProjectDraftParams{
		ID: p.ID, TenantID: tenantID, Name: p.Name, SourceLanguage: source, TargetLanguages: targets,
		CustomerID: p.CustomerID, Deadline: p.Deadline,
	}); err != nil {
		return Request{}, fmt.Errorf("set draft languages: %w", err)
	}
	// The jobs a publish made stay even when it stops at a later file, and a
	// second send skips them: what was not queued fails either way.
	pubCtx, notQueued := file.WithNotQueuedSink(ctx)
	if err := s.openSend(ctx, p); err != nil {
		return Request{}, err
	}
	_, pubErr := pub.Publish(pubCtx, tenantID, userID, p.ID, false)
	err = errors.Join(pubErr, s.failNotQueued(ctx, p.ID, notQueued.IDs()))
	// After the languages that were not queued are marked failed, so the
	// check sees them.
	s.closeSend(ctx, p)
	if err != nil {
		return Request{}, err
	}
	s.rememberSetup(ctx, tenantID, userID, tmpl.ID, p.ID)
	return s.Get(ctx, tenantID, userID, p.ID)
}

// checkDraftFiles checks a draft's workbooks against the targets it is sent
// with: a draft's files were checked with none, so a workbook whose language
// columns do not fit them would translate and then fail to download.
func (s *Service) checkDraftFiles(ctx context.Context, src SourceReader, tenantID, projectID int64, targets []string) error {
	files, err := s.q.ListPortalProjectFiles(ctx, projectID)
	if err != nil {
		return fmt.Errorf("list draft files: %w", err)
	}
	var bad []NotSent
	for _, f := range files {
		if f.Format != db.FileFormatXlsx {
			continue
		}
		content, err := src.StoredSource(ctx, tenantID, f.ID)
		if err != nil {
			return fmt.Errorf("read draft file %d: %w", f.ID, err)
		}
		if err := checkFormat(f.Name, string(f.Format), content, targets); err != nil {
			msg, _ := httputil.AsClientError(err)
			bad = append(bad, NotSent{Name: f.Name, Error: msg})
		}
	}
	if len(bad) > 0 {
		return httputil.NewClientError(notSentText(bad))
	}
	return nil
}

// checkStartedLanguages refuses to send a draft again with other languages
// once some of its files run: a send skips the files that have jobs, so they
// would keep the languages they started with.
func (s *Service) checkStartedLanguages(ctx context.Context, p db.Project, source string, targets []string) error {
	jobs, err := s.q.ListPortalProjectJobs(ctx, p.ID)
	if err != nil {
		return fmt.Errorf("list draft jobs: %w", err)
	}
	if len(jobs) == 0 {
		return nil
	}
	if source != p.SourceLanguage || !slices.Equal(slices.Sorted(slices.Values(targets)), slices.Sorted(slices.Values(p.TargetLanguages))) {
		return httputil.NewClientError(fmt.Sprintf("some files of this request already run from %s into %s; send it again with these languages",
			p.SourceLanguage, strings.Join(p.TargetLanguages, ", ")))
	}
	return nil
}

// renameForFiles names a request after the files it holds now. A name the
// user gave it stays: only a request still named after before, the files it
// held until now, is renamed (a new request, with none before, always is).
func (s *Service) renameForFiles(ctx context.Context, p db.Project, before []db.ListPortalProjectFilesRow) error {
	if renamed(p.Name, fileNames(before)) {
		return nil
	}
	now, err := s.q.ListPortalProjectFiles(ctx, p.ID)
	if err != nil {
		return fmt.Errorf("list request files: %w", err)
	}
	if len(now) == 0 {
		return nil
	}
	name := listName(fileNames(now))
	if name == p.Name {
		return nil
	}
	if _, err := s.q.UpdateProjectMetadata(ctx, db.UpdateProjectMetadataParams{
		ID: p.ID, TenantID: p.TenantID, Name: &name,
	}); err != nil {
		return fmt.Errorf("rename request: %w", err)
	}
	return nil
}

func fileNames(files []db.ListPortalProjectFilesRow) []string {
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = f.Name
	}
	return names
}
