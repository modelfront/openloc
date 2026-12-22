// Package project owns the /api/projects HTTP surface.
package project

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/analysisbands"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/featureuse"
	"openloc/internal/filterprofile"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/notification"
	"openloc/internal/projectdelete"
	"openloc/internal/settings"
	"openloc/internal/workflow"
)

type Handler struct {
	queries db.Querier
	pool    *pgxpool.Pool
	// aiEnqueuer runs the QE+APE step for a job whose appended hybrid/ai step
	// was started by a workflow edit. nil skips it.
	aiEnqueuer workflow.AIStepEnqueuer
	// files turns a draft's uploads into jobs at publish. nil skips it.
	files FileMaterializer
	// deleteQueue runs the purge of a deleted project. nil purges in the request.
	deleteQueue projectdelete.TaskEnqueuer
	// fileStore holds the stored files an in-request purge removes. nil
	// removes none.
	fileStore projectdelete.ObjectStore
	// notify sends the notices a project write causes (a vendor told of the
	// tasks it received). nil sends none.
	notify workflow.OnEventFunc
}

func NewHandler(q db.Querier, pool *pgxpool.Pool) *Handler {
	return &Handler{queries: q, pool: pool}
}

// SetAIStepEnqueuer wires predict-on-start for steps a workflow edit starts.
func (h *Handler) SetAIStepEnqueuer(e workflow.AIStepEnqueuer) { h.aiEnqueuer = e }

// SetNotifier wires the notices project writes send. Optional.
func (h *Handler) SetNotifier(n workflow.OnEventFunc) { h.notify = n }

// notifyVendorTasks tells each vendor how many tasks of the project a
// committed write put in its queue.
func (h *Handler) notifyVendorTasks(ctx context.Context, tenantID int64, project db.Project, counts map[int64]int) {
	if h.notify == nil {
		return
	}
	for vendorID, n := range counts {
		notification.NotifyVendorQueue(ctx, h.queries, h.notify, tenantID, vendorID, project.ID, project.Name, n)
	}
}

// createRequest is the body of POST /api/projects and of the draft autosave
// PUT /api/projects/{id}/draft — the wizard sends its whole form either way.
//
// Customer_id optional; status optional (defaults in_progress);
// created_by from JWT. Validation + creation live in project.Create
// — shared with the MCP create_project tool, so the two
// surfaces cannot drift.
type createRequest struct {
	Name            string   `json:"name"`
	Description     string   `json:"description"`
	SourceLanguage  string   `json:"source_language"`
	TargetLanguages []string `json:"target_languages"`
	CustomerID      *int64   `json:"customer_id"`
	Status          string   `json:"status"`
	Deadline        string   `json:"deadline"`
	// Optional: apply this template's settings + assignments at creation.
	// Templates are create-time-only — there is no post-create apply. A draft
	// save re-stamps the provenance and, when the template changes, takes its
	// file configuration per format; the wizard has already resolved the rest
	// of the template into the settings it sends.
	TemplateID *int64 `json:"template_id"`
	// Optional initial configuration, applied atomically with creation so
	// the audit log records ONE project.created event instead of a burst
	// of settings/assignment "changes".
	// Absent lists keep the template values / defaults; present lists are
	// full replaces (the PUT endpoints' semantics).
	Settings *struct {
		FuzzyThreshold     *float32 `json:"fuzzy_threshold"`
		MtOnUpload         *bool    `json:"mt_on_upload"`
		TmOnUpload         *bool    `json:"tm_on_upload"`
		AutoComplete       *bool    `json:"auto_complete"`
		TMSaveAutoApproved *bool    `json:"tm_save_auto_approved"`
		LinguistTerms      *string  `json:"linguist_terms"`
		// Match scoring; nil keeps the template's value or the column default.
		SublanguagePenaltyPct *int32  `json:"sublanguage_penalty_pct"`
		NearExactPenaltyPct   *int32  `json:"near_exact_penalty_pct"`
		ReversePenaltyPct     *int32  `json:"reverse_penalty_pct"`
		TMLookupOrder         *string `json:"tm_lookup_order"`
		// Own analysis bands with their weights: absent keeps the template's
		// (or follows the organization), null follows the organization.
		AnalysisBands json.RawMessage `json:"analysis_bands"`
		// Link the new project to a TM profile (its TMs + match scoring come
		// from the profile). Mutually exclusive with tm_assignments.
		TMProfileID *int64 `json:"tm_profile_id"`
		// Tri-state like PATCH /settings: absent = keep
		// (template value), null/0 = clear, N>0 = set. The wizard sends
		// null when the user cleared a template's prefilled profile.
		QAProfileID json.RawMessage `json:"qa_profile_id"`
		// Tri-state like qa_profile_id: absent = keep (template value),
		// null/0 = clear, N>0 = set.
		MTRouterID json.RawMessage `json:"mt_router_id"`
		// Segmentation profile; nil keeps the template's while it fits the
		// source language, else the suggested one for it.
		SegmentationProfileID *int64 `json:"segmentation_profile_id"`
		// Decoded only to be refused (filterprofile.ErrProjectChoice).
		FilterProfileIDs map[string]*int64 `json:"filter_profile_ids"`
	} `json:"settings"`
	// SourceProjectID is the project the New project page copies (Duplicate):
	// the new project names the same file configuration per format. Read on
	// create only: a draft holds the copy, so its saves do not need the
	// original to exist.
	SourceProjectID *int64                         `json:"source_project_id"`
	TMAssignments   []settings.TMAssignmentInput   `json:"tm_assignments"`
	TermAssignments []settings.TermAssignmentInput `json:"term_assignments"`
	// Optional library workflow to copy onto the project.
	WorkflowID    *int64               `json:"workflow_id"`
	WorkflowSteps []settings.StepInput `json:"workflow_steps"`
}

// params splits the body into the metadata and the setup halves. The returned
// error is a user-facing 400 message.
func (req *createRequest) params() (CreateParams, SetupConfig, error) {
	params := CreateParams{
		Name:            req.Name,
		Description:     req.Description,
		SourceLanguage:  req.SourceLanguage,
		TargetLanguages: req.TargetLanguages,
		CustomerID:      req.CustomerID,
		Status:          req.Status,
		Deadline:        req.Deadline,
	}
	cfg := SetupConfig{
		TMAssignments:   req.TMAssignments,
		TermAssignments: req.TermAssignments,
		WorkflowID:      req.WorkflowID,
		WorkflowSteps:   req.WorkflowSteps,
	}
	if req.Settings != nil {
		cfg.FuzzyThreshold = req.Settings.FuzzyThreshold
		cfg.MtOnUpload = req.Settings.MtOnUpload
		cfg.TmOnUpload = req.Settings.TmOnUpload
		cfg.AutoComplete = req.Settings.AutoComplete
		cfg.TMSaveAutoApproved = req.Settings.TMSaveAutoApproved
		cfg.LinguistTerms = req.Settings.LinguistTerms
		cfg.SublanguagePenaltyPct = req.Settings.SublanguagePenaltyPct
		cfg.NearExactPenaltyPct = req.Settings.NearExactPenaltyPct
		cfg.ReversePenaltyPct = req.Settings.ReversePenaltyPct
		cfg.TMLookupOrder = req.Settings.TMLookupOrder
		routerID, routerSet, err := settings.ParseNullableIDPatch(req.Settings.MTRouterID, "settings.mt_router_id")
		if err != nil {
			return params, cfg, err
		}
		if cfg.AnalysisBands, err = analysisbands.ParsePatch(req.Settings.AnalysisBands); err != nil {
			return params, cfg, err
		}
		cfg.MTRouterID, cfg.ClearMTRouter = routerID, routerSet && routerID == nil
		if req.Settings.TMProfileID != nil && *req.Settings.TMProfileID > 0 {
			cfg.TMProfileID = req.Settings.TMProfileID
		}
		cfg.SegmentationProfileID = req.Settings.SegmentationProfileID
		if len(req.Settings.QAProfileID) > 0 {
			if raw := strings.TrimSpace(string(req.Settings.QAProfileID)); raw == "null" {
				cfg.ClearQAProfile = true
			} else {
				var n int64
				if err := json.Unmarshal(req.Settings.QAProfileID, &n); err != nil || n < 0 {
					return params, cfg, errors.New("invalid settings.qa_profile_id (must be null, 0, or positive integer)")
				}
				if n == 0 {
					cfg.ClearQAProfile = true // legacy 0-clears
				} else {
					cfg.QaProfileID = &n
				}
			}
		}
	}
	return params, cfg, nil
}

// templateID is the template to apply, or nil (absent and 0 both mean none).
func (req *createRequest) templateID() *int64 {
	if req.TemplateID != nil && *req.TemplateID != 0 {
		return req.TemplateID
	}
	return nil
}

// decodeCreateRequest reads the body into the shape both POST /api/projects
// and the draft autosave PUT use. It has written the response when ok is false.
func (h *Handler) decodeCreateRequest(w http.ResponseWriter, r *http.Request) (req createRequest, params CreateParams, cfg SetupConfig, ok bool) {
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return req, params, cfg, false
	}
	if req.Settings != nil && req.Settings.FilterProfileIDs != nil {
		httputil.ServiceError(w, filterprofile.ErrProjectChoice, "create", "project")
		return req, params, cfg, false
	}
	params, cfg, err := req.params()
	if err != nil {
		httputil.BadRequest(w, err.Error())
		return req, params, cfg, false
	}
	return req, params, cfg, true
}

func (h *Handler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	tenantID := auth.TenantIDFromContext(r.Context())
	userID := auth.UserIDFromContext(r.Context())

	req, params, cfg, ok := h.decodeCreateRequest(w, r)
	if !ok {
		return
	}
	if req.SourceProjectID != nil {
		source, err := h.queries.GetProject(r.Context(), db.GetProjectParams{ID: *req.SourceProjectID, TenantID: tenantID})
		if httputil.DBError(w, err, "project") {
			return
		}
		cfg.FilterProfileIDs, err = filterprofile.AllChoices(r.Context(), h.queries, source.SettingsProfileID)
		if httputil.DBError(w, err, "project") {
			return
		}
	}
	project, err := CreateWithSetup(r.Context(), h.pool, h.queries, tenantID, userID, params, req.templateID(), cfg)
	if err != nil {
		WriteCreateError(w, r, err)
		return
	}
	httputil.Created(w, project)
}

// CreateInputError reports whether a CreateWithSetup error is the caller's
// input (a 400), and returns the message to show.
func CreateInputError(err error) (string, bool) {
	if errors.Is(err, ErrValidation) {
		// The wrapped message is authored user-facing; strip the sentinel prefix.
		return strings.TrimPrefix(err.Error(), ErrValidation.Error()+": "), true
	}
	return httputil.AsClientError(err)
}

// WriteCreateError writes the response for a failed create: 400 with the
// message for an input problem, 500 otherwise. A failed create leaves no
// project behind, so a retry is safe.
func WriteCreateError(w http.ResponseWriter, r *http.Request, err error) {
	writeCreateError(r.Context(), w, err, "create", "project", "project-create-failed")
}

// writeCreateError writes 400 with the message for an input problem
// (CreateInputError); any other error is logged under action and answered 500,
// described by verb + resource.
func writeCreateError(ctx context.Context, w http.ResponseWriter, err error, verb, resource, action string, attrs ...slog.Attr) {
	if msg, ok := CreateInputError(err); ok {
		httputil.BadRequest(w, msg)
		return
	}
	logging.Error(ctx, err, verb+" "+resource+" failed", action, attrs...)
	httputil.ServerError(w, verb, resource)
}

func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}

	// The project list's row (creator and customer names included), so the
	// project page renders what a list row does.
	project, err := h.queries.GetProjectListRow(r.Context(), db.GetProjectListRowParams{
		ID:       id,
		TenantID: auth.TenantIDFromContext(r.Context()),
	})
	if httputil.DBError(w, err, "project") {
		return
	}
	httputil.Data(w, project)
}

// Source and target languages are fixed after create: changing them would
// invalidate every existing translation, so no endpoint edits them. Metadata
// edits go through HandleUpdateMetadata (manager-level PATCH).

// HandleDelete soft-deletes a project: every read leaves it out at once. A
// published project goes to Trash for TrashDays, where an owner or admin may
// restore it; the purge sweep removes it after. A draft is purged at once, by
// projectdelete on the worker, or in the request without a worker queue.
func (h *Handler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}
	tenantID := auth.TenantIDFromContext(r.Context())
	purgeNow, err := h.Delete(r.Context(), tenantID, id, auth.IsAdmin(r))
	if err != nil {
		WriteServiceError(w, err, "delete", "project")
		return
	}
	if purgeNow && !h.purge(w, r, tenantID, id) {
		return
	}
	// A draft discarded on the New project page made no project.
	if purgeNow {
		featureuse.NoUse(r.Context())
	}
	httputil.NoContent(w)
}

// purge removes a project already due for its purge: on the worker, or in the
// request without a worker queue. false when it wrote an error response.
func (h *Handler) purge(w http.ResponseWriter, r *http.Request, tenantID, id int64) bool {
	if h.deleteQueue != nil {
		if err := projectdelete.Enqueue(h.deleteQueue, tenantID, id); err != nil {
			// The sweep enqueues it again; the project is already gone for users.
			logging.Error(r.Context(), err, "project purge not queued; the sweep retries it", "project-purge-enqueue-failed",
				logging.ProjectID(id))
		}
		return true
	}
	if err := projectdelete.New(h.pool, nil).WithStore(h.fileStore).Purge(r.Context(), tenantID, id); err != nil {
		httputil.ServiceError(w, err, "delete", "project")
		return false
	}
	return true
}

// SetDeleteQueue makes project purges run on the worker.
func (h *Handler) SetDeleteQueue(q projectdelete.TaskEnqueuer) { h.deleteQueue = q }

// SetFileStore makes an in-request purge remove the project's stored files.
func (h *Handler) SetFileStore(s projectdelete.ObjectStore) { h.fileStore = s }

// HandleClearTranslations — POST /api/projects/{projectID}/clear-translations
// {scope: "non_confirmed"|"all"}. Rules in ClearTranslations.
func (h *Handler) HandleClearTranslations(w http.ResponseWriter, r *http.Request) {
	projectID, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}
	var req struct {
		Scope string `json:"scope"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	res, err := h.ClearTranslations(r.Context(), auth.TenantIDFromContext(r.Context()), projectID, ClearScope(req.Scope))
	if err != nil {
		WriteServiceError(w, err, "clear", "translations")
		return
	}
	httputil.JSON(w, http.StatusOK, res)
}
