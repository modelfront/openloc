package project

import (
	"context"
	"fmt"
	"net/http"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/settings"
)

// WorkflowPreview is what a workflow change would do, found by making it in
// a transaction that is rolled back: the same checks and the same effects as
// the real write, so a preview that passes is a save that passes (unless a
// job reaches another step in between).
type WorkflowPreview struct {
	Added    int `json:"added"`
	Removed  int `json:"removed"`
	Changed  int `json:"changed"`
	OpenJobs int `json:"open_jobs"`
	// StartNow lists, in step order, the steps that start at once on jobs
	// that had already finished every step. Never nil.
	StartNow []StepStart `json:"start_now"`
	// Effects says the above in sentences, for the confirm dialog and MCP.
	Effects []string `json:"effects"`
	// taskChanges: what a changed language scope does to the open jobs.
	taskChanges []settings.StepTaskChange
}

// StepStart is a step a workflow change starts on jobs right away.
type StepStart struct {
	StepName string `json:"step_name"`
	RunsAI   bool   `json:"runs_ai"`
	Jobs     int    `json:"jobs"`
}

// PreviewWorkflowSteps is SetWorkflowSteps without the write.
func (h *Handler) PreviewWorkflowSteps(ctx context.Context, tenantID, id int64, steps []settings.StepInput) (WorkflowPreview, error) {
	return h.previewWorkflow(ctx, tenantID, id, func(q db.Querier, profileID int64) (settings.ReplaceResult, error) {
		return settings.ReplaceWorkflowSteps(ctx, q, tenantID, profileID, steps)
	})
}

// PreviewApplyWorkflow is ApplyWorkflow without the write.
func (h *Handler) PreviewApplyWorkflow(ctx context.Context, tenantID, id, workflowID int64) (WorkflowPreview, error) {
	return h.previewWorkflow(ctx, tenantID, id, func(q db.Querier, profileID int64) (settings.ReplaceResult, error) {
		return settings.ApplyWorkflow(ctx, q, tenantID, workflowID, profileID)
	})
}

func (h *Handler) previewWorkflow(ctx context.Context, tenantID, id int64, write func(db.Querier, int64) (settings.ReplaceResult, error)) (WorkflowPreview, error) {
	project, err := h.queries.GetProject(ctx, db.GetProjectParams{ID: id, TenantID: tenantID})
	if err != nil {
		return WorkflowPreview{}, err
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return WorkflowPreview{}, fmt.Errorf("begin: %w", err)
	}
	// Never committed: the preview only reads what the write would do.
	defer tx.Rollback(ctx) //nolint:errcheck // the rollback is the point
	txq := db.New(tx)
	res, err := write(txq, project.SettingsProfileID)
	if err != nil {
		return WorkflowPreview{}, err
	}
	if err := checkLiveWorkflow(project, res); err != nil {
		return WorkflowPreview{}, err
	}
	// ListJobsByProject is project-scoped; project came from the tenant-scoped lookup.
	jobs, err := txq.ListJobsByProject(ctx, project.ID)
	if err != nil {
		return WorkflowPreview{}, fmt.Errorf("list jobs: %w", err)
	}
	p := WorkflowPreview{Changed: res.Changed, StartNow: []StepStart{}, taskChanges: res.TaskChanges}
	if d := len(res.After) - len(res.Before); d > 0 {
		p.Added = d
	} else {
		p.Removed = -d
	}
	for _, j := range jobs {
		if j.Status != "completed" {
			p.OpenJobs++
		}
	}
	for _, st := range res.StartedSteps {
		if n := len(p.StartNow); n > 0 && p.StartNow[n-1].StepName == st.Step.Name {
			p.StartNow[n-1].Jobs++
			continue
		}
		p.StartNow = append(p.StartNow, StepStart{StepName: st.Step.Name, RunsAI: st.Step.AiRouterID != nil, Jobs: 1})
	}
	p.Effects = p.effects()
	return p, nil
}

func (p WorkflowPreview) effects() []string {
	if p.OpenJobs == 0 {
		return []string{"No job is in progress: only files added from now on use the new steps."}
	}
	out := []string{fmt.Sprintf("%s in progress. Each one follows the new steps when it gets to them.", plural(p.OpenJobs, "job is", "jobs are"))}
	for _, s := range p.StartNow {
		line := fmt.Sprintf("%s finished every step and %s “%s” now.", plural(s.Jobs, "job has", "jobs have"), pick(s.Jobs, "starts", "start"), s.StepName)
		if s.RunsAI {
			line += " Its AI runs at once, which may cost money."
		}
		out = append(out, line)
	}
	// A step that changed the languages it runs for: the jobs that have not
	// got to it follow the change, the others stay as they are.
	for _, c := range p.taskChanges {
		name := c.Step.Name
		if c.Added > 0 {
			out = append(out, fmt.Sprintf("%s “%s”.", plural(c.Added, "job gets", "jobs get"), name))
		}
		if c.Passed > 0 {
			out = append(out, fmt.Sprintf("%s already past “%s” and %s not get it.", plural(c.Passed, "job is", "jobs are"), name, pick(c.Passed, "does", "do")))
		}
		if c.Removed > 0 {
			out = append(out, fmt.Sprintf("%s no longer %s “%s”.", plural(c.Removed, "job", "jobs"), pick(c.Removed, "gets", "get"), name))
		}
		if c.Kept > 0 {
			out = append(out, fmt.Sprintf("%s already reached “%s” and %s it.", plural(c.Kept, "job has", "jobs have"), name, pick(c.Kept, "keeps", "keep")))
		}
		if c.InView > 0 {
			out = append(out, fmt.Sprintf("%s “%s”: %s in a view.", plural(c.InView, "job keeps", "jobs keep"), name, pick(c.InView, "its task is", "their tasks are")))
		}
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func pick(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// HandlePreviewWorkflowSteps answers what PUT /workflow-steps would do with
// the same body, without doing it: 200 with a WorkflowPreview, or the 400/409
// the PUT would return. POST /api/projects/{projectID}/workflow-steps/preview
// — manager surface.
func (h *Handler) HandlePreviewWorkflowSteps(w http.ResponseWriter, r *http.Request) {
	id, steps, ok := decodeWorkflowSteps(w, r)
	if !ok {
		return
	}
	p, err := h.PreviewWorkflowSteps(r.Context(), auth.TenantIDFromContext(r.Context()), id, steps)
	if err != nil {
		WriteServiceError(w, err, "preview", "workflow steps")
		return
	}
	httputil.Data(w, p)
}
