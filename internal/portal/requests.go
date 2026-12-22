package portal

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/httputil"
	"openloc/internal/langcode"
	"openloc/internal/pipeline"
	"openloc/internal/project"
)

// ErrNotSetUp refuses portal use until an admin has published a setup.
var ErrNotSetUp = &codedError{status: http.StatusConflict, code: "portal_not_set_up", msg: "The translation portal is not set up yet. Ask your admin."}

// notQueuedMessage is the error of a job whose translation was not queued.
var notQueuedMessage = "The translation could not be started."

// discardTimeout bounds the clean-up of a request that could not start.
const discardTimeout = 10 * time.Second

type codedError struct {
	status    int
	code, msg string
}

func (e *codedError) Error() string     { return e.msg }
func (e *codedError) StatusCode() int   { return e.status }
func (e *codedError) ErrorCode() string { return e.code }

// Ingester stores an uploaded file and starts its jobs (file.Handler).
type Ingester interface {
	Ingest(ctx context.Context, project db.Project, filename string, content []byte, opts file.IngestOptions) (file.IngestResult, error)
}

// Exporter rebuilds a file in its own format for one language
// (pipeline.Service).
type Exporter interface {
	ExportFile(ctx context.Context, tenantID, fileID int64, targetLang string) ([]byte, string, error)
}

// Config is what a portal user needs to fill the form.
type Config struct {
	// Ready is false until an admin has published a setup.
	Ready        bool  `json:"ready"`
	MaxTextChars int   `json:"max_text_chars"`
	MaxFileBytes int64 `json:"max_file_bytes"`
	MaxTargets   int   `json:"max_targets"`
	MaxFiles     int   `json:"max_files"`
	// MaxSendBytes caps all the files of one request together.
	MaxSendBytes int64  `json:"max_send_bytes"`
	LastSetupID  *int64 `json:"last_setup_id"`
	// FileEndings are the extra file endings of the organization's file
	// configurations, which the portal takes as well as OpenLoc's own.
	FileEndings []string `json:"file_endings"`
}

// GetConfig reads the portal's configuration as a portal user sees it.
func (s *Service) GetConfig(ctx context.Context, tenantID, userID int64) (Config, error) {
	ready, err := s.ready(ctx, tenantID)
	if err != nil {
		return Config{}, err
	}
	last, err := s.q.GetPortalUserPref(ctx, db.GetPortalUserPrefParams{TenantID: tenantID, UserID: userID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Config{}, fmt.Errorf("get last setup: %w", err)
	}
	rows, err := s.q.ListFilterProfileExtensions(ctx, tenantID)
	if err != nil {
		return Config{}, fmt.Errorf("list file endings: %w", err)
	}
	endings := make([]string, len(rows))
	for i, r := range rows {
		endings[i] = r.Extension
	}
	return Config{
		Ready:        ready,
		MaxTextChars: MaxTextChars, MaxFileBytes: file.MaxUploadSize, MaxTargets: maxTargets, MaxFiles: MaxFiles, MaxSendBytes: maxSendBytes,
		LastSetupID: last, FileEndings: endings,
	}, nil
}

// Request is a portal request as its owner sees it: the files sent together,
// each with its target languages.
type Request struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Renamed is true once the user gave the request a name of their own;
	// until then the name lists its files (listName).
	Renamed         bool      `json:"renamed"`
	CreatedAt       time.Time `json:"created_at"`
	SetupID         *int64    `json:"setup_id"`
	SourceLanguage  string    `json:"source_language"`
	TargetLanguages []string  `json:"target_languages"`
	Status          string    `json:"status"`
	Progress        int       `json:"progress"`
	WordCount       int32     `json:"word_count"`
	// TMWords counts the words filled from the translation memory, over
	// every target language; TMPercent is their share of all the words to
	// translate (word_count times the languages), 0 to 100. Both are 0 on a
	// running request and in a list (fillTM).
	TMWords   int32        `json:"tm_words"`
	TMPercent int          `json:"tm_percent"`
	Files     []FileResult `json:"files"`
	// NotSent names the files left out when the request was made; only the
	// create response carries it.
	NotSent []NotSent `json:"not_sent,omitempty"`
}

// FileResult is one file of a request and its target languages.
type FileResult struct {
	ID        int64            `json:"id"`
	Name      string           `json:"name"`
	WordCount int32            `json:"word_count"`
	TMWords   int32            `json:"tm_words"`
	TMPercent int              `json:"tm_percent"`
	Languages []LanguageResult `json:"languages"`
}

// LanguageResult is the state of one target language of a file.
type LanguageResult struct {
	Language string `json:"language"`
	Status   string `json:"status"`
	Error    string `json:"error,omitempty"`
	// JobID opens the language in the CAT editor.
	JobID int64 `json:"job_id"`
}

// Request and language states.
const (
	StatusRunning = "running"
	StatusDone    = "done"
	// StatusEditing is a finished language the customer who sent it reopened in the CAT
	// editor; it downloads with their edits so far.
	StatusEditing = "editing"
	StatusFailed  = "failed"
	// StatusDraft is a request whose files are stored but whose languages
	// are not picked yet; nothing runs until it is sent.
	StatusDraft = "draft"
)

// Delete soft-deletes one of the user's requests; the project purge sweep
// removes its files. pgx.ErrNoRows when it is not theirs.
func (s *Service) Delete(ctx context.Context, tenantID, userID, id int64) error {
	if _, err := s.q.GetMyPortalProject(ctx, db.GetMyPortalProjectParams{ID: id, TenantID: tenantID, UserID: &userID}); err != nil {
		return err
	}
	if _, err := s.q.MarkProjectDeleted(ctx, db.MarkProjectDeletedParams{ID: id, TenantID: tenantID}); err != nil {
		return fmt.Errorf("delete request: %w", err)
	}
	return nil
}

// Rename gives one of the user's requests a new name, through the project
// rename, so the project's history records it. pgx.ErrNoRows when it is not
// theirs; an empty name is a httputil.ClientError.
func (s *Service) Rename(ctx context.Context, tenantID, userID, id int64, name string) (Request, error) {
	if _, err := s.q.GetMyPortalProject(ctx, db.GetMyPortalProjectParams{ID: id, TenantID: tenantID, UserID: &userID}); err != nil {
		return Request{}, err
	}
	if _, err := project.UpdateMetadata(ctx, s.q, tenantID, id, project.MetadataPatch{Name: &name}); err != nil {
		return Request{}, err
	}
	return s.Get(ctx, tenantID, userID, id)
}

// Get returns one of the user's requests; pgx.ErrNoRows when it is not
// theirs.
func (s *Service) Get(ctx context.Context, tenantID, userID, id int64) (Request, error) {
	p, err := s.q.GetMyPortalProject(ctx, db.GetMyPortalProjectParams{ID: id, TenantID: tenantID, UserID: &userID})
	if err != nil {
		return Request{}, err
	}
	return s.request(ctx, p)
}

// Draft returns the user's latest draft; pgx.ErrNoRows when there is none.
func (s *Service) Draft(ctx context.Context, tenantID, userID int64) (Request, error) {
	p, err := s.q.GetMyPortalDraft(ctx, db.GetMyPortalDraftParams{TenantID: tenantID, UserID: &userID})
	if err != nil {
		return Request{}, err
	}
	return s.request(ctx, p)
}

// request builds a request the caller already resolved as the user's own.
func (s *Service) request(ctx context.Context, p db.Project) (Request, error) {
	if p.Status == db.ProjectStatusDraft {
		return s.draftRequest(ctx, p)
	}
	jobs, err := s.q.ListPortalProjectJobs(ctx, p.ID)
	if err != nil {
		return Request{}, fmt.Errorf("list request jobs: %w", err)
	}
	r := buildRequest(p, toJobRows(jobs))
	if r.Status == StatusRunning {
		return r, nil
	}
	if err := s.fillTM(ctx, &r); err != nil {
		return Request{}, err
	}
	return r, nil
}

// fillTM sets the request's and its files' TM words and share. Only a
// request that is not running gets them, and only when it is read alone: a
// running request is polled, and so is the list.
func (s *Service) fillTM(ctx context.Context, r *Request) error {
	rows, err := s.q.ListPortalTMWords(ctx, r.ID)
	if err != nil {
		return fmt.Errorf("count TM words: %w", err)
	}
	byFile := make(map[int64]int32, len(rows))
	for _, row := range rows {
		byFile[row.FileID] = row.TmWords
	}
	var all int32
	for i := range r.Files {
		f := &r.Files[i]
		total := f.WordCount * int32(len(f.Languages))
		f.TMWords = byFile[f.ID]
		f.TMPercent = percent(f.TMWords, total)
		r.TMWords += f.TMWords
		all += total
	}
	r.TMPercent = percent(r.TMWords, all)
	return nil
}

// draftRequest is a draft as a request: its files with their words, and no
// languages to run yet.
func (s *Service) draftRequest(ctx context.Context, p db.Project) (Request, error) {
	files, err := s.q.ListPortalProjectFiles(ctx, p.ID)
	if err != nil {
		return Request{}, fmt.Errorf("list draft files: %w", err)
	}
	r := Request{
		ID: p.ID, Name: p.Name, CreatedAt: p.CreatedAt.Time, SetupID: p.TemplateID,
		SourceLanguage: p.SourceLanguage, TargetLanguages: p.TargetLanguages,
		Status: StatusDraft, Files: make([]FileResult, 0, len(files)),
	}
	if r.TargetLanguages == nil {
		r.TargetLanguages = []string{}
	}
	for _, f := range files {
		r.Files = append(r.Files, FileResult{ID: f.ID, Name: f.Name, WordCount: f.WordCount, Languages: []LanguageResult{}})
		r.WordCount += f.WordCount
	}
	r.Renamed = renamed(p.Name, fileNames(files))
	return r, nil
}

// List returns one keyset page of the user's requests, newest first, and
// the cursor of the next page (0 on the last).
func (s *Service) List(ctx context.Context, tenantID, userID, cursor int64, limit int32) ([]Request, int64, error) {
	rows, err := s.q.ListMyPortalProjects(ctx, db.ListMyPortalProjectsParams{
		TenantID: tenantID, UserID: &userID, Cursor: cursor, Lim: limit + 1,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list requests: %w", err)
	}
	var next int64
	if len(rows) > int(limit) {
		rows = rows[:limit]
		next = rows[len(rows)-1].ID
	}
	ids := make([]int64, len(rows))
	for i, p := range rows {
		ids[i] = p.ID
	}
	jobs, err := s.q.ListPortalProjectJobsBatch(ctx, ids)
	if err != nil {
		return nil, 0, fmt.Errorf("list request jobs: %w", err)
	}
	byProject := map[int64][]jobRow{}
	for _, j := range jobs {
		byProject[j.ProjectID] = append(byProject[j.ProjectID], jobRow{
			ID: j.ID, FileID: j.FileID, TargetLanguage: j.TargetLanguage, Status: j.Status, CurrentStep: j.CurrentStep,
			ErrorMessage: j.ErrorMessage, TranslatedCount: j.TranslatedCount, TotalCount: j.TotalCount,
			MtSkipReason: j.MtSkipReason, WordCount: j.WordCount, FileName: j.FileName,
		})
	}
	out := make([]Request, 0, len(rows))
	for _, p := range rows {
		out = append(out, buildRequest(p, byProject[p.ID]))
	}
	return out, next, nil
}

// jobRow is a request's job, from either jobs query.
type jobRow struct {
	ID, FileID      int64
	TargetLanguage  string
	Status          string
	CurrentStep     string
	ErrorMessage    *string
	TranslatedCount *int32
	TotalCount      *int32
	MtSkipReason    *string
	WordCount       int32
	FileName        string
}

func toJobRows(rows []db.ListPortalProjectJobsRow) []jobRow {
	out := make([]jobRow, len(rows))
	for i, j := range rows {
		out[i] = jobRow{ID: j.ID, FileID: j.FileID, TargetLanguage: j.TargetLanguage, Status: j.Status, CurrentStep: j.CurrentStep,
			ErrorMessage: j.ErrorMessage, TranslatedCount: j.TranslatedCount, TotalCount: j.TotalCount,
			MtSkipReason: j.MtSkipReason, WordCount: j.WordCount, FileName: j.FileName}
	}
	return out
}

func buildRequest(p db.Project, jobs []jobRow) Request {
	r := Request{
		ID: p.ID, Name: p.Name, CreatedAt: p.CreatedAt.Time, SetupID: p.TemplateID,
		SourceLanguage: p.SourceLanguage, TargetLanguages: p.TargetLanguages,
		Files: []FileResult{},
	}
	// Files in the order they were sent, languages in code order.
	slices.SortStableFunc(jobs, func(a, b jobRow) int {
		return cmp.Or(cmp.Compare(a.FileID, b.FileID), cmp.Compare(a.TargetLanguage, b.TargetLanguage))
	})
	// Every language weighs the same, so one whose segment count arrives
	// late does not pull the percent down when it arrives.
	var share float64
	failed, editing, running := false, false, len(jobs) == 0
	for _, j := range jobs {
		if n := len(r.Files); n == 0 || r.Files[n-1].ID != j.FileID {
			// A file's word count is its source's, the same on every job.
			r.Files = append(r.Files, FileResult{ID: j.FileID, Name: j.FileName, WordCount: j.WordCount, Languages: []LanguageResult{}})
			r.WordCount += j.WordCount
		}
		lr := LanguageResult{Language: j.TargetLanguage, Status: jobState(j), JobID: j.ID}
		switch lr.Status {
		case StatusFailed:
			failed = true
			lr.Error = failureText(j)
		case StatusRunning:
			running = true
		case StatusEditing:
			editing = true
		}
		f := &r.Files[len(r.Files)-1]
		f.Languages = append(f.Languages, lr)
		share += jobShare(j, lr.Status)
	}
	switch {
	case running:
		r.Status = StatusRunning
	case failed:
		r.Status = StatusFailed
	case editing:
		r.Status = StatusEditing
	default:
		r.Status = StatusDone
	}
	if r.Status != StatusRunning {
		r.Progress = 100
	} else if len(jobs) > 0 {
		r.Progress = int(share * 100 / float64(len(jobs)))
	}
	names := make([]string, len(r.Files))
	for i, f := range r.Files {
		names[i] = f.Name
	}
	r.Renamed = renamed(p.Name, names)
	return r
}

// jobShare is how much of one language is done, 0 to 1: all of it once it
// can be downloaded, none before its segments are counted.
func jobShare(j jobRow, state string) float64 {
	switch {
	case downloadable(state):
		return 1
	case j.TotalCount == nil || *j.TotalCount <= 0 || j.TranslatedCount == nil:
		return 0
	default:
		return float64(min(*j.TranslatedCount, *j.TotalCount)) / float64(*j.TotalCount)
	}
}

// percent is part's share of whole, 0 to 100, rounded down; 0 when whole is 0.
func percent(part, whole int32) int {
	if whole <= 0 {
		return 0
	}
	return int(min(int64(part)*100/int64(whole), 100))
}

// mtFailurePrefix starts the job errors the MT step writes for people (the
// engine's own reason, already made safe to show). Other job errors are
// internal and stay in the logs.
const mtFailurePrefix = "Machine translation failed: "

// failureText says why a language failed, and what to do.
func failureText(j jobRow) string {
	const hint = " Try another portal setup, or ask your admin."
	switch {
	case j.MtSkipReason != nil:
		return "This portal setup has no machine translation engine for this language." + hint
	case j.ErrorMessage != nil && *j.ErrorMessage == notQueuedMessage:
		return notQueuedMessage + " Send the request again."
	case j.ErrorMessage != nil && strings.HasPrefix(*j.ErrorMessage, mtFailurePrefix):
		return *j.ErrorMessage + hint
	default:
		return "Machine translation failed for this language." + hint
	}
}

// jobState maps a job onto the states a portal user sees. A job the
// router had no engine for stays open, so its skip reason marks it failed. A
// job that waits for its plan's allowance goes on by itself, so it is still
// running.
func jobState(j jobRow) string {
	switch {
	case j.Status == "completed":
		return StatusDone
	case j.Status == "in_progress" && j.CurrentStep == pipeline.ReopenedStepLabel:
		return StatusEditing
	case j.Status == "stopped" && strings.HasPrefix(j.CurrentStep, pipeline.WaitingStepPrefix):
		return StatusRunning
	case j.Status == "failed" || j.Status == "stopped" || j.MtSkipReason != nil:
		return StatusFailed
	default:
		return StatusRunning
	}
}

// downloadable reports a language whose translation can be downloaded:
// finished, or reopened in the editor (with the edits so far).
func downloadable(state string) bool { return state == StatusDone || state == StatusEditing }

// Result rebuilds one file of a finished request in one target language, in
// its own format, and returns it with its file name and language. fileID 0 is
// the request's only file and an empty lang its only target language.
// pgx.ErrNoRows when the request, or the file in it, is not the user's.
func (s *Service) Result(ctx context.Context, exp Exporter, tenantID, userID, id, fileID int64, lang string) ([]byte, string, string, error) {
	req, err := s.Get(ctx, tenantID, userID, id)
	if err != nil {
		return nil, "", "", err
	}
	if fileID == 0 {
		if len(req.Files) != 1 {
			return nil, "", "", httputil.NewClientError("file must name one of the request's files")
		}
		fileID = req.Files[0].ID
	}
	i := slices.IndexFunc(req.Files, func(f FileResult) bool { return f.ID == fileID })
	if i < 0 {
		return nil, "", "", pgx.ErrNoRows
	}
	lang = langcode.Normalize(lang)
	if lang == "" && len(req.TargetLanguages) == 1 {
		lang = req.TargetLanguages[0]
	}
	j := slices.IndexFunc(req.Files[i].Languages, func(l LanguageResult) bool { return l.Language == lang })
	if j < 0 {
		return nil, "", "", httputil.NewClientError("lang must be one of the request's target languages")
	}
	if !downloadable(req.Files[i].Languages[j].Status) {
		return nil, "", "", &codedError{status: http.StatusConflict, code: "not_ready", msg: "This translation is not ready yet."}
	}
	data, name, err := exp.ExportFile(ctx, tenantID, fileID, lang)
	if err != nil {
		return nil, "", "", err
	}
	return data, name, lang, nil
}

func randomSuffix() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b) // crypto/rand.Read never fails on supported platforms
	return hex.EncodeToString(b)
}
