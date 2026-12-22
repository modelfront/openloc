package publicapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/filterprofile"
	"openloc/internal/httputil"
	"openloc/internal/job"
	"openloc/internal/logging"
	"openloc/internal/project"
)

func (h Handlers) listProjects(w http.ResponseWriter, r *http.Request) {
	page := httputil.ParseCursor(r, listMaxLimit)
	params, err := project.ListFilterParams(r, auth.TenantIDFromContext(r.Context()), page)
	if err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	project.ScopeToCustomer(r.Context(), &params)
	rows, err := h.Queries.ListProjectsFiltered(r.Context(), params)
	if err != nil {
		httputil.ServerError(w, "list", "projects")
		return
	}
	writePage(w, rows, page.Limit, func(p db.ListProjectsFilteredRow) int64 { return p.ID }, projectListDTO)
}

// customerFieldsMessage answers a create or update that sets the app's
// customer, client or domain fields: in v1 those are labels.
const customerFieldsMessage = "customer and domain are labels: set them with PUT /projects/{projectID}/labels"

// projectCreate is the v1 create body. There is no status: v1 creates live
// projects only; drafts are the app's New project form. Customer, Client and
// Domain are decoded only to be refused (customerFieldsMessage).
type projectCreate struct {
	Name            string   `json:"name"`
	Description     string   `json:"description"`
	SourceLanguage  string   `json:"source_language"`
	TargetLanguages []string `json:"target_languages"`
	Deadline        string   `json:"deadline"`
	TemplateID      *int64   `json:"template_id"`
	WorkflowID      *int64   `json:"workflow_id"`
	// SegmentationProfileID, left out, keeps the template's profile while it
	// fits the source language, else takes the suggested one.
	SegmentationProfileID *int64 `json:"segmentation_profile_id"`
	// Decoded only to be refused (filterprofile.ErrProjectChoice).
	FilterProfileIDs map[string]*int64 `json:"filter_profile_ids"`
	CustomerID       json.RawMessage   `json:"customer_id"`
	Client           json.RawMessage   `json:"client"`
	Domain           json.RawMessage   `json:"domain"`
}

func (h Handlers) createProject(w http.ResponseWriter, r *http.Request) {
	var req projectCreate
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	if req.CustomerID != nil || req.Client != nil || req.Domain != nil {
		httputil.BadRequest(w, customerFieldsMessage)
		return
	}
	if req.FilterProfileIDs != nil {
		httputil.ServiceError(w, filterprofile.ErrProjectChoice, "create", "project")
		return
	}
	params := project.CreateParams{
		Name:            req.Name,
		Description:     req.Description,
		SourceLanguage:  req.SourceLanguage,
		TargetLanguages: req.TargetLanguages,
		Deadline:        req.Deadline,
		CreatedVia:      project.CreatedViaAPI,
	}
	var templateID *int64
	if req.TemplateID != nil && *req.TemplateID != 0 {
		templateID = req.TemplateID
	}
	ctx := r.Context()
	p, err := project.CreateWithSetup(ctx, h.Pool, h.Queries, auth.TenantIDFromContext(ctx), auth.UserIDFromContext(ctx),
		params, templateID, project.SetupConfig{WorkflowID: req.WorkflowID, SegmentationProfileID: req.SegmentationProfileID})
	if err != nil {
		project.WriteCreateError(w, r, err)
		return
	}
	httputil.Created(w, projectDTO(p))
}

func (h Handlers) getProject(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}
	p, err := h.Queries.GetProject(r.Context(), db.GetProjectParams{ID: id, TenantID: auth.TenantIDFromContext(r.Context())})
	if httputil.DBError(w, err, "project") {
		return
	}
	httputil.Data(w, projectDTO(p))
}

func (h Handlers) updateProject(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}
	setsLabelFields, err := hasCustomerFields(r)
	if err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	if setsLabelFields {
		httputil.BadRequest(w, customerFieldsMessage)
		return
	}
	patch, err := project.DecodeMetadataPatch(r)
	if err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	p, err := project.UpdateMetadata(r.Context(), h.Queries, auth.TenantIDFromContext(r.Context()), id, patch)
	if err != nil {
		project.WriteServiceError(w, err, "update", "project")
		return
	}
	httputil.Data(w, projectDTO(p))
}

// archiveProject and unarchiveProject follow the app's rules: a draft or a
// project with automation running can't be archived, and both are no-ops
// when the project is already in the asked state.
func (h Handlers) archiveProject(w http.ResponseWriter, r *http.Request) {
	h.setProjectArchived(w, r, h.Projects.Archive, "archive")
}

func (h Handlers) unarchiveProject(w http.ResponseWriter, r *http.Request) {
	h.setProjectArchived(w, r, h.Projects.Unarchive, "unarchive")
}

func (h Handlers) setProjectArchived(w http.ResponseWriter, r *http.Request,
	set func(context.Context, int64, int64) (db.Project, error), verb string) {
	id, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}
	p, err := set(r.Context(), auth.TenantIDFromContext(r.Context()), id)
	if err != nil {
		project.WriteServiceError(w, err, verb, "project")
		return
	}
	httputil.Data(w, projectDTO(p))
}

func (h Handlers) listProjectJobs(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}
	page := httputil.ParseCursor(r, listMaxLimit)
	views, err := h.Jobs.ListPageByProject(r.Context(), auth.TenantIDFromContext(r.Context()), id, page.Cursor, page.Limit+1) // +1 to detect has_more
	if errors.Is(err, pgx.ErrNoRows) {
		httputil.NotFound(w, "project")
		return
	}
	if err != nil {
		logging.Error(r.Context(), err, "v1 job list failed", "v1-job-list-failed", logging.ProjectID(id))
		httputil.ServerError(w, "list", "jobs")
		return
	}
	writePage(w, views, page.Limit, func(v job.JobView) int64 { return v.ID }, jobDTO)
}

// projectExists writes a 404 for a project the caller's tenant does not have.
func (h Handlers) projectExists(w http.ResponseWriter, r *http.Request, id int64) bool {
	_, err := h.Queries.GetProject(r.Context(), db.GetProjectParams{ID: id, TenantID: auth.TenantIDFromContext(r.Context())})
	return !httputil.DBError(w, err, "project")
}

// hasCustomerFields reports whether a JSON body sets customer_id, client or
// domain, in any letter case as the JSON decoder matches them, which v1
// refuses: they are labels. The body is put back for the decoder that follows.
func hasCustomerFields(r *http.Request) (bool, error) {
	body, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, 1<<20))
	if err != nil {
		return false, err
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return false, err
	}
	for key := range fields {
		for _, f := range []string{"customer_id", "client", "domain"} {
			if strings.EqualFold(key, f) {
				return true, nil
			}
		}
	}
	return false, nil
}
