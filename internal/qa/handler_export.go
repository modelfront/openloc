package qa

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/editor"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// HandleExportQAReport answers POST /api/jobs/{jobID}/qa-report/export: it
// runs QA on the whole job, then sends the job's findings as one HTML page to
// download. Whoever may run QA on the job may export it: the job routes'
// gate, the customer route list and the vendor acting list take it next to
// run-qa.
func (h *Handler) HandleExportQAReport(w http.ResponseWriter, r *http.Request) {
	jobID, err := httputil.ParseID(r, "jobID")
	if err != nil {
		httputil.BadRequest(w, "invalid job ID")
		return
	}
	ctx := r.Context()
	tenantID := auth.TenantIDFromContext(ctx)
	job, err := h.queries.GetJobTenant(ctx, db.GetJobTenantParams{ID: jobID, TenantID: tenantID})
	if httputil.DBError(w, err, "job") {
		return
	}
	if !h.canReport(w, r, job, tenantID) {
		return
	}
	if _, err := h.service.RunAndPersistJob(ctx, jobID, tenantID, nil); err != nil {
		writeJobRunError(w, r, err, jobID)
		return
	}
	rep, ok := h.prepareReport(w, r, tenantID, job.TargetLanguage, []int64{job.FileID}, nil)
	if !ok {
		return
	}
	sendHTMLReport(w, r, rep, fmt.Sprintf("QA report - %s - %s - %s.html", rep.ProjectName, rep.Files[0].Name, job.TargetLanguage))
}

// HandleScopeExportQAReport answers POST
// /api/projects/{projectID}/editor/qa-report/export?jobs=: the stored findings
// of every file of the scope as one HTML page, a section per file, in scope
// order. It does not run QA: a scope of many files runs in several requests
// (POST run-qa with job_ids), which the editor sends first. editor.RequestScope
// checks tenant, project and a linguist's assignments.
func (h *Handler) HandleScopeExportQAReport(w http.ResponseWriter, r *http.Request) {
	scope, ok := editor.RequestScope(w, r, h.queries)
	if !ok {
		return
	}
	// Every job of a scope is in one project and one target language, so
	// they share the profile and its rules.
	first, err := h.queries.GetJobTenant(r.Context(), db.GetJobTenantParams{ID: scope.Jobs[0].JobID, TenantID: scope.TenantID})
	if httputil.DBError(w, err, "job") {
		return
	}
	if !h.canReport(w, r, first, scope.TenantID) {
		return
	}
	// Opened on a filtered view task, the report holds that task's rows only.
	rep, ok := h.prepareReport(w, r, scope.TenantID, scope.TargetLanguage, scope.FileIDs(), scope.ViewTasks)
	if !ok {
		return
	}
	sendHTMLReport(w, r, rep, fmt.Sprintf("QA report - %s - %s.html", rep.ProjectName, scope.TargetLanguage))
}

// canReport answers 409 when a report on the job would mean nothing: no QA
// profile, or no check turned on.
func (h *Handler) canReport(w http.ResponseWriter, r *http.Request, job db.Job, tenantID int64) bool {
	err := h.service.CanReport(r.Context(), job, tenantID)
	switch {
	case err == nil:
		return true
	case errors.Is(err, ErrNoQAProfile), errors.Is(err, ErrNoQARules):
		httputil.Error(w, http.StatusConflict, err.Error())
	default:
		logging.Error(r.Context(), err, "QA report check failed", "qa.export_can_report", logging.JobID(job.ID))
		httputil.ServerError(w, "get", "QA profile")
	}
	return false
}

func (h *Handler) prepareReport(w http.ResponseWriter, r *http.Request, tenantID int64, targetLanguage string, fileIDs []int64, viewTasks []int64) (*HTMLReport, bool) {
	rep, err := h.service.PrepareHTMLReport(r.Context(), tenantID, targetLanguage, fileIDs, viewTasks, time.Now())
	if err != nil {
		logging.Error(r.Context(), err, "QA report load failed", "qa.export_prepare")
		httputil.ServerError(w, "get", "QA results")
		return nil, false
	}
	return rep, true
}

// sendHTMLReport streams the report as a download. Once the page has started,
// a failure can no longer change the status, so it aborts the connection: the
// client sees a failed download, never a cut page that looks finished. A
// client that went away gets nothing more and is not an error.
func sendHTMLReport(w http.ResponseWriter, r *http.Request, rep *HTMLReport, filename string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	httputil.SetAttachmentFilename(w, filename)
	if err := rep.Write(r.Context(), w); err != nil {
		if r.Context().Err() != nil {
			return
		}
		logging.Error(r.Context(), err, "QA report write failed", "qa.export_write")
		panic(http.ErrAbortHandler)
	}
}
