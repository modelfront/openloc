package job

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/langcode"
	"openloc/internal/pipeline"
)

// SaveToTMRequest is the body of the job Save to TM route.
type SaveToTMRequest struct {
	IncludeUnconfirmed bool `json:"include_unconfirmed"`
}

// SaveFileToTMRequest is the body of the file Save to TM route.
// TargetLanguages omitted saves every language of the file; given, it must
// name at least one, and each must have a job in the file.
type SaveFileToTMRequest struct {
	IncludeUnconfirmed bool     `json:"include_unconfirmed"`
	TargetLanguages    []string `json:"target_languages,omitempty"`
}

// SaveJobToTM writes the job's segments to the project's write TMs on demand,
// in any workflow step. The caller resolved the job tenant-scoped.
func (s *Service) SaveJobToTM(ctx context.Context, tenantID int64, job db.Job, opts pipeline.TMSaveOptions) (pipeline.TMSaveSummary, error) {
	return s.pipeline.SaveFileToTM(ctx, tenantID, job.FileID, []string{job.TargetLanguage}, opts)
}

// SaveFileToTM is SaveJobToTM for the jobs of a file in targetLangs, or for
// every job when targetLangs is nil. A file of another tenant comes back as
// pgx.ErrNoRows; a language with no job in the file, or an empty non-nil
// list, as a ClientError.
func (s *Service) SaveFileToTM(ctx context.Context, tenantID, fileID int64, targetLangs []string, opts pipeline.TMSaveOptions) (pipeline.TMSaveSummary, error) {
	if _, err := s.queries.GetFileTenant(ctx, db.GetFileTenantParams{ID: fileID, TenantID: tenantID}); err != nil {
		return pipeline.TMSaveSummary{}, err
	}
	jobs, err := s.queries.ListJobsByFile(ctx, fileID)
	if err != nil {
		return pipeline.TMSaveSummary{}, fmt.Errorf("list jobs of file: %w", err)
	}
	langs, err := chooseFileLanguages(jobs, targetLangs)
	if err != nil {
		return pipeline.TMSaveSummary{}, err
	}
	return s.pipeline.SaveFileToTM(ctx, tenantID, fileID, langs, opts)
}

// chooseFileLanguages returns the job languages of the file that targetLangs
// names (all of them for nil), in job order, each once.
func chooseFileLanguages(jobs []db.Job, targetLangs []string) ([]string, error) {
	if targetLangs != nil && len(targetLangs) == 0 {
		return nil, httputil.NewClientError("target_languages must name at least one language")
	}
	want := make(map[string]bool, len(targetLangs))
	for _, l := range targetLangs {
		want[langcode.Normalize(l)] = true
	}
	langs := make([]string, 0, len(jobs))
	seen := make(map[string]bool, len(jobs))
	for _, j := range jobs {
		lang := langcode.Normalize(j.TargetLanguage)
		if seen[lang] || (targetLangs != nil && !want[lang]) {
			continue
		}
		seen[lang] = true
		langs = append(langs, j.TargetLanguage)
	}
	for l := range want {
		if !seen[l] {
			return nil, httputil.NewClientError(fmt.Sprintf("target language %q has no job in this file", l))
		}
	}
	return langs, nil
}

// HandleSaveJobToTM is POST /api/jobs/{jobID}/save-to-tm. Managers only (the
// route's gate).
func (h *Handler) HandleSaveJobToTM(w http.ResponseWriter, r *http.Request) {
	job, _, err := h.resolveJob(r)
	if err != nil {
		httputil.NotFound(w, "job")
		return
	}
	opts, ok := decodeSaveToTM(w, r)
	if !ok {
		return
	}
	sum, err := h.SaveJobToTM(r.Context(), auth.TenantIDFromContext(r.Context()), job, opts)
	if httputil.ServiceError(w, err, "save to TM", "job") {
		return
	}
	httputil.Data(w, sum)
}

// HandleSaveFileToTM is POST /api/files/{fileID}/save-to-tm. Managers only
// (the route's gate).
func (h *Handler) HandleSaveFileToTM(w http.ResponseWriter, r *http.Request) {
	fileID, err := httputil.ParseID(r, "fileID")
	if err != nil {
		httputil.BadRequest(w, "invalid file id")
		return
	}
	var req SaveFileToTMRequest
	if !decodeOptionalBody(w, r, &req) {
		return
	}
	opts := pipeline.TMSaveOptions{IncludeUnconfirmed: req.IncludeUnconfirmed}
	sum, err := h.SaveFileToTM(r.Context(), auth.TenantIDFromContext(r.Context()), fileID, req.TargetLanguages, opts)
	if httputil.ServiceError(w, err, "save to TM", "file") {
		return
	}
	httputil.Data(w, sum)
}

// decodeSaveToTM reads the job route's optional body.
func decodeSaveToTM(w http.ResponseWriter, r *http.Request) (pipeline.TMSaveOptions, bool) {
	var req SaveToTMRequest
	if !decodeOptionalBody(w, r, &req) {
		return pipeline.TMSaveOptions{}, false
	}
	return pipeline.TMSaveOptions{IncludeUnconfirmed: req.IncludeUnconfirmed}, true
}

// decodeOptionalBody decodes the body into req; an empty body keeps the
// zero value.
func decodeOptionalBody(w http.ResponseWriter, r *http.Request, req any) bool {
	if err := httputil.Decode(r, req); err != nil && !errors.Is(err, io.EOF) {
		httputil.BadRequest(w, "invalid request body")
		return false
	}
	return true
}
