package job

import (
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/ptr"
	"openloc/internal/tasklist"
	"openloc/internal/workflow"
)

// taskResponse is one row of the "My Tasks" page. Deadline is a plain RFC3339
// string (or null) rather than leaking pgtype's {Time,Valid} shape to the FE.
type taskResponse struct {
	JobID          int64  `json:"job_id"`
	ProjectID      int64  `json:"project_id"`
	ProjectName    string `json:"project_name"`
	FileID         int64  `json:"file_id"`
	FileName       string `json:"file_name"`
	SourceLanguage string `json:"source_language"`
	TargetLanguage string `json:"target_language"`
	Status         string `json:"status"`
	// CurrentStep is the raw jobs.current_step label. The FE uses it with Status
	// (raw jobs.status) to detect a running QE+APE step (editor lock).
	CurrentStep     string  `json:"current_step"`
	StepName        string  `json:"step_name"`
	CustomerName    *string `json:"customer_name"`
	WordCount       int32   `json:"word_count"`
	TranslatedCount *int32  `json:"translated_count"`
	TotalCount      *int32  `json:"total_count"`
	Deadline        *string `json:"deadline"`
	// Only populated in the owner/admin "everybody's tasks" view. Name, or email
	// when the name is blank.
	AssigneeName *string `json:"assignee_name,omitempty"`
	// VendorOrgID is set when the task is with a vendor organization;
	// AssigneeName then names the vendor, never its person.
	VendorOrgID *int64 `json:"vendor_org_id,omitempty"`
	// VendorAnswer: waiting (for the vendor's answer), proposed
	// (VendorProposedDeadline waits for your verdict) or accepted. Only with
	// VendorOrgID.
	VendorAnswer           string  `json:"vendor_answer,omitempty"`
	VendorProposedDeadline *string `json:"vendor_proposed_deadline,omitempty"`
	// FilteredView is set on a task a filtered view created; JobID and
	// FileID are 0 then.
	FilteredView *taskViewRef `json:"filtered_view,omitempty"`
}

// taskViewRef names a task a filtered view created: its kind (repetitions,
// tm_match with its range, or rest) and the view's jobs, which the editor
// opens together.
type taskViewRef struct {
	ViewID   int64   `json:"view_id"`
	TaskID   int64   `json:"task_id"`
	Kind     string  `json:"kind"`
	MinMatch *int16  `json:"min_match"`
	MaxMatch *int16  `json:"max_match"`
	JobIDs   []int64 `json:"job_ids"`
}

// Tasks list page size: 50 by default, at most taskListMaxLimit.
const taskListMaxLimit int32 = 200

// taskScope is the assignee filter for the caller: nil (every assignee) for
// owner/admin, the caller's own id for everyone else.
func taskScope(r *http.Request) *int64 {
	if auth.IsAdmin(r) {
		return nil
	}
	userID := auth.UserIDFromContext(r.Context())
	return &userID
}

// taskPortalOwner holds a customer's tasks to their own portal requests:
// anything else a manager gave them stays out of their list. Nil for every
// other role.
func taskPortalOwner(r *http.Request) *int64 {
	if auth.RoleFromContext(r.Context()) != auth.RoleCustomer {
		return nil
	}
	userID := auth.UserIDFromContext(r.Context())
	return &userID
}

// HandleListMyTasks returns one page of the Tasks page. Owner/admin see
// EVERYONE's tasks in the tenant; project managers + linguists see only their
// own. Always tenant-scoped. Optional filters: q (file or project name), step
// (step name), deadline (overdue|24h|week|none); optional sort: one key
// (deadline, project, words, progress, job), "-" for descending. Paged by an
// opaque cursor string; the response is {data, cursor, has_more}.
func (h *Handler) HandleListMyTasks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	admin := auth.IsAdmin(r)
	params := tasklist.Params{
		TenantID:    auth.TenantIDFromContext(r.Context()),
		AssignedTo:  taskScope(r),
		PortalOwner: taskPortalOwner(r),
		Cursor:      strings.TrimSpace(q.Get("cursor")),
		Limit:       httputil.ParseCursor(r, taskListMaxLimit).Limit, // only Limit is used; the cursor is a string
	}
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		params.Q = &s
	}
	if s := strings.TrimSpace(q.Get("step")); s != "" {
		params.StepName = &s
	}
	if s := strings.TrimSpace(q.Get("deadline")); s != "" {
		if !tasklist.DeadlineFilters[s] {
			httputil.BadRequest(w, "invalid deadline filter")
			return
		}
		params.Deadline = &s
	}
	sort, err := tasklist.ParseSort(strings.TrimSpace(q.Get("sort")))
	if httputil.ServiceError(w, err, "sort", "tasks") {
		return
	}
	params.Sort = sort

	rows, next, err := tasklist.List(r.Context(), h.pool, params)
	if err != nil {
		if msg, ok := httputil.AsClientError(err); ok {
			httputil.BadRequest(w, msg)
			return
		}
		logging.Error(r.Context(), err, "list tasks failed", "task-list-failed")
		httputil.ServerError(w, "list", "tasks")
		return
	}

	tasks := make([]taskResponse, 0, len(rows))
	for _, row := range rows {
		t := taskResponse{
			JobID: row.ID, ProjectID: row.ProjectID, ProjectName: row.ProjectName,
			FileID: row.FileID, FileName: row.FileName, SourceLanguage: row.SourceLanguage,
			TargetLanguage: row.TargetLanguage, Status: row.Status, CurrentStep: row.CurrentStep,
			StepName:     row.StepName,
			CustomerName: row.CustomerName, WordCount: row.WordCount,
			TranslatedCount: row.TranslatedCount, TotalCount: row.TotalCount,
			Deadline: fmtTaskDeadline(row.Deadline),
		}
		if row.ViewTaskID != 0 {
			t.FilteredView = &taskViewRef{
				ViewID: ptr.Deref(row.ViewID), TaskID: row.ViewTaskID, Kind: ptr.Deref(row.ViewTaskKind),
				MinMatch: row.ViewMinMatch, MaxMatch: row.ViewMaxMatch, JobIDs: row.ViewJobIDs,
			}
		}
		if admin {
			name := row.AssigneeName
			t.AssigneeName = &name
			t.VendorOrgID = row.VendorOrgID
			if row.VendorOrgID != nil {
				t.VendorAnswer = ptr.Deref(row.VendorAnswer)
				t.VendorProposedDeadline = fmtTaskDeadline(row.VendorProposedDeadline)
			}
		}
		tasks = append(tasks, t)
	}
	httputil.JSON(w, http.StatusOK, map[string]any{"data": tasks, "cursor": next, "has_more": next != ""})
}

// HandleListTaskSteps returns the distinct step names across the caller's whole
// Tasks scope — the options for the page's Step filter.
func (h *Handler) HandleListTaskSteps(w http.ResponseWriter, r *http.Request) {
	names, err := h.queries.ListTaskStepNames(r.Context(), db.ListTaskStepNamesParams{
		TenantID:    auth.TenantIDFromContext(r.Context()),
		AssignedTo:  taskScope(r),
		PortalOwner: taskPortalOwner(r),
	})
	if err != nil {
		logging.Error(r.Context(), err, "list task steps failed", "task-steps-list-failed")
		httputil.ServerError(w, "list", "task steps")
		return
	}
	if names == nil {
		names = []string{}
	}
	httputil.Data(w, names)
}

func fmtTaskDeadline(ts pgtype.Timestamptz) *string {
	if !ts.Valid {
		return nil
	}
	s := ts.Time.Format(time.RFC3339)
	return &s
}

// HandleAssignJob assigns a user to the job's CURRENT active workflow step so the
// job surfaces on that user's Tasks page. Backs the "Assign" action on the
// project jobs list. Admin/owner-only (gated at the route) + the job group's
// RequireJobOwnership already scopes the job to the tenant; we re-verify here
// (defense-in-depth) and additionally verify the assignee belongs to the same
// tenant so a job can't be assigned to a user from another org.
func (h *Handler) HandleAssignJob(w http.ResponseWriter, r *http.Request) {
	jobID, err := httputil.ParseID(r, "jobID")
	if err != nil {
		httputil.BadRequest(w, "invalid job ID")
		return
	}
	to, ok := workflow.DecodeAssignRequest(w, r)
	if !ok {
		return
	}
	err = h.AssignJobTo(r.Context(), auth.TenantIDFromContext(r.Context()), jobID, to)
	if httputil.ServiceError(w, err, "assign", "job") {
		return
	}
	to.CountUse(r.Context())
	httputil.Data(w, to.Response())
}
