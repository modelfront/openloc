package settings

// Profile workflow steps. Every writer of a settings
// profile's workflow_steps rows — project PUT, template PUT, project create,
// library apply — goes through ReplaceWorkflowSteps so the in-place diff that
// keeps job_step_assignments alive exists exactly once.

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/airouter"
	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/notification"
	"openloc/internal/ptr"
	"openloc/internal/stepdef"
)

// StepInput is one position of a profile's workflow as a client submits it.
// Identity comes from the library (StepDefinitionID); the only way to keep a
// pre-library row whose name is not in the library is ExistingStepID, which
// carries that row's snapshot forward unchanged. Exactly one of the two is set.
type StepInput struct {
	StepDefinitionID *int64 `json:"step_definition_id"`
	ExistingStepID   *int64 `json:"existing_step_id"`
	DefaultAssignee  *int64 `json:"default_assignee"`
	// DefaultVendorID sends the step's tasks to a vendor organization's queue
	// instead of a person; at most one of the two defaults is set.
	DefaultVendorID *int64  `json:"default_vendor_tenant_id"`
	Deadline        *string `json:"deadline"` // ISO 8601, or null/empty
	// LanguageDeadlines override Deadline for named target languages; see
	// step_deadlines.go. Sent as a set — a language left out has no override.
	LanguageDeadlines []LanguageDeadlineInput `json:"language_deadlines"`
	// LanguageScope and ScopeLanguages say which target languages the step
	// runs for; see step_languages.go. Sent with every step: an empty scope
	// is "all".
	LanguageScope  string   `json:"language_scope"`
	ScopeLanguages []string `json:"scope_languages"`
	// AIRouterID swaps the AI router a hybrid/ai step runs, for this profile
	// only (the library definition keeps its own). nil keeps the current
	// snapshot; anything on a human step is refused.
	AIRouterID *int64 `json:"ai_router_id"`
}

// resolvedStep is a StepInput with its identity fields filled in.
type resolvedStep struct {
	name         string
	stepType     string
	role         string
	aiRouterID   *int64
	definitionID *int64
	// scope is the step's scope (stepdef.Scope), copied from its definition.
	scope         []byte
	assignee      *int64
	vendor        *int64
	deadline      pgtype.Timestamptz
	langDeadlines []resolvedLanguageDeadline
	// Never nil: the column is NOT NULL.
	languageScope  string
	scopeLanguages []string
}

// ValidateStepInputs resolves each input against the library and the
// profile's current rows (existing may be nil when the profile has none yet).
// Client-fixable problems come back as httputil.ClientError.
// The profile does not exist yet at pre-create validation time, so there is no
// project whose target languages a per-language deadline could be checked
// against; ReplaceWorkflowSteps does that check on the real write.
func ValidateStepInputs(ctx context.Context, q db.Querier, tenantID int64, existing []db.WorkflowStep, steps []StepInput) error {
	_, err := resolveSteps(ctx, q, tenantID, existing, steps, nil)
	return err
}

// allowedLangs bounds which target languages a per-language deadline or a
// language scope may name, and each of them must keep at least one step; nil
// skips both checks.
func resolveSteps(ctx context.Context, q db.Querier, tenantID int64, existing []db.WorkflowStep, steps []StepInput, allowedLangs map[string]bool) ([]resolvedStep, error) {
	if len(steps) == 0 {
		return nil, httputil.NewClientError("at least one workflow step is required")
	}
	if len(steps) > stepdef.MaxWorkflowSteps {
		return nil, httputil.NewClientError(fmt.Sprintf("a workflow can have at most %d steps", stepdef.MaxWorkflowSteps))
	}
	byID := make(map[int64]db.WorkflowStep, len(existing))
	for _, e := range existing {
		byID[e.ID] = e
	}
	kept := newKeptDefaults(existing)
	out := make([]resolvedStep, 0, len(steps))
	for i, s := range steps {
		var r resolvedStep
		switch {
		case s.StepDefinitionID != nil && s.ExistingStepID != nil:
			return nil, httputil.NewClientError(fmt.Sprintf("step %d: give either step_definition_id or existing_step_id, not both", i+1))
		case s.StepDefinitionID != nil:
			def, err := q.GetApplicableStepDefinition(ctx, db.GetApplicableStepDefinitionParams{ID: *s.StepDefinitionID, TenantID: tenantID})
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil, httputil.NewClientError(fmt.Sprintf("step %d: step definition %d not found", i+1, *s.StepDefinitionID))
				}
				return nil, fmt.Errorf("get step definition: %w", err)
			}
			r = resolvedStep{name: def.Name, stepType: def.StepType, role: def.RoleRequired, aiRouterID: def.AiRouterID, definitionID: &def.ID, scope: def.Scope}
		case s.ExistingStepID != nil:
			e, ok := byID[*s.ExistingStepID]
			if !ok {
				return nil, httputil.NewClientError(fmt.Sprintf("step %d: existing step %d is not part of this workflow", i+1, *s.ExistingStepID))
			}
			r = resolvedStep{name: e.Name, stepType: e.StepType, role: e.RoleRequired, aiRouterID: e.AiRouterID, definitionID: e.StepDefinitionID, scope: e.Scope}
		default:
			return nil, httputil.NewClientError(fmt.Sprintf("step %d: step_definition_id is required — steps are created in the step library", i+1))
		}
		// Router: a row that keeps its definition keeps its snapshot (a later
		// router change on the definition does not silently reach the
		// profile); a new or re-pointed row takes the definition's router. An
		// explicit ai_router_id overrides either, and is validated only when it
		// actually changes the router — a resave echoing the current one must
		// not trip a rule the definition itself was never held to.
		if i < len(existing) && s.StepDefinitionID != nil && ptr.Equal(existing[i].StepDefinitionID, s.StepDefinitionID) && stepdef.RunsAI(r.stepType) {
			r.aiRouterID = existing[i].AiRouterID
		}
		// Scope: the same rule. A row that keeps its definition keeps the
		// scope it copied, so a library edit never reaches a running project.
		if i < len(existing) && s.StepDefinitionID != nil && ptr.Equal(existing[i].StepDefinitionID, s.StepDefinitionID) {
			r.scope = existing[i].Scope
		}
		if s.AIRouterID != nil {
			if !stepdef.RunsAI(r.stepType) {
				return nil, httputil.NewClientError(fmt.Sprintf("step %d: a human step cannot have an AI router", i+1))
			}
			if !ptr.Equal(r.aiRouterID, s.AIRouterID) {
				if msg := airouter.ValidateStepRouter(ctx, q, tenantID, s.AIRouterID); msg != "" {
					return nil, httputil.NewClientError(fmt.Sprintf("step %d: %s", i+1, msg))
				}
			}
			r.aiRouterID = s.AIRouterID
		}
		if !stepdef.IsAutomated(r.stepType) && s.DefaultAssignee != nil {
			// The assignee picker only offers members of this org; enforce it
			// here too — the assignee is propagated onto real job assignments.
			ok, err := auth.MayHoldTask(ctx, q, tenantID, nil, *s.DefaultAssignee)
			if err != nil {
				return nil, fmt.Errorf("verify step assignee: %w", err)
			}
			if !ok {
				return nil, httputil.NewClientError(fmt.Sprintf("step %d: assignee is not a member of this organization", i+1))
			}
			r.assignee = s.DefaultAssignee
		}
		if !stepdef.IsAutomated(r.stepType) && s.DefaultVendorID != nil {
			if r.assignee != nil {
				return nil, httputil.NewClientError(fmt.Sprintf("step %d: give a default assignee or a default vendor, not both", i+1))
			}
			// The row at this place keeping its step and its default vendor
			// keeps it, also a vendor on hold (its defaults only skip it), and
			// moves no task; any other default must be a vendor that takes
			// work. Both share-lock the vendor, so a vendor turned off at the
			// same moment is refused either way.
			check := auth.CheckClientVendor
			if keepsVendorDefault(i, existing, r, s.DefaultVendorID) {
				check = auth.CheckClientVendorKept
			}
			if _, err := check(ctx, q, tenantID, *s.DefaultVendorID); err != nil {
				if msg, ok := httputil.AsClientError(err); ok {
					return nil, httputil.NewClientError(fmt.Sprintf("step %d: %s", i+1, msg))
				}
				return nil, err
			}
			r.vendor = s.DefaultVendorID
		}
		if err := checkDefaultStepLimit(ctx, q, tenantID, i+1, r, kept.keeps(s, r, byID)); err != nil {
			return nil, err
		}
		deadline, ok := httputil.ParseDeadline(s.Deadline)
		if !ok {
			return nil, httputil.NewClientError(fmt.Sprintf("step %d: invalid deadline format (use ISO 8601)", i+1))
		}
		if deadline.Valid && stepdef.IsAutomated(r.stepType) {
			return nil, httputil.NewClientError(fmt.Sprintf("step %d: an automated step runs by itself and cannot have a deadline", i+1))
		}
		r.deadline = deadline
		lds, err := resolveLanguageDeadlines(i+1, r.stepType, allowedLangs, s.LanguageDeadlines)
		if err != nil {
			return nil, err
		}
		r.langDeadlines = lds
		r.languageScope, r.scopeLanguages, err = resolveLanguageScope(i+1, allowedLangs, s.LanguageScope, s.ScopeLanguages)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := checkPretranslateAlone(out); err != nil {
		return nil, err
	}
	if allowedLangs != nil {
		if err := checkEveryLanguageHasStep(out, allowedLangs); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ReplaceResult is what a step replace did: the rows before and after (for
// audit diffs) and the jobs whose new step was started right away because
// their workflow had already run out of steps — callers that own an AI
// enqueuer kick off the QE+APE run for the ai/hybrid ones.
type ReplaceResult struct {
	Before, After []db.WorkflowStep
	StartedSteps  []StartedStep
	// VendorTasks counts, per vendor org, the tasks the edit moved into its
	// queue: callers tell the vendor once they commit.
	VendorTasks map[int64]int
	// VendorDeadlinesMoved counts the vendor tasks whose own due date an
	// earlier deadline moved back: callers tell the vendor once they commit.
	VendorDeadlinesMoved notification.VendorDeadlineMoves
	// Changed counts the positions kept from Before that now hold another step.
	Changed int
	// TaskChanges says, per kept step whose language scope changed, what
	// that did to the open jobs. In step order.
	TaskChanges []StepTaskChange
}

// StepsEdited reports whether the replace changed which steps the workflow
// has or their order; an assignee or deadline edit does not count.
func (r ReplaceResult) StepsEdited() bool {
	return r.Changed > 0 || len(r.Before) != len(r.After)
}

// StartedStep is a job whose new step went straight to in_progress.
type StartedStep struct {
	JobID      int64
	Step       db.WorkflowStep
	AssignedTo *int64
	VendorID   *int64
}

// sameIdentity reports whether a resolved input keeps an existing row's
// identity — what the step IS and what runs it: the same library definition
// (or the same name / type, which also lets a pre-library row be linked to
// the same-named definition) AND the same AI router. Position fields
// (assignee, deadline) are not identity.
func sameIdentity(e db.WorkflowStep, r resolvedStep) bool {
	if !ptr.Equal(e.AiRouterID, r.aiRouterID) {
		return false
	}
	if e.StepDefinitionID != nil && r.definitionID != nil && *e.StepDefinitionID == *r.definitionID {
		return true
	}
	return e.Name == r.name && e.StepType == r.stepType
}

// ReplaceWorkflowSteps makes profileID's steps equal to steps. Existing rows
// are updated IN PLACE by position so their ids — and the job_step_assignments
// hanging off them — survive an edit that reorders, renames or appends; only
// trailing rows the edit dropped are deleted.
//
// Jobs already running on the profile constrain the edit: every position up
// to the furthest one a job has reached (see StepLocks) keeps its identity —
// swapping it for another step or removing it is refused with a conflict
// error. The positions after it may change freely. Appended steps, and kept
// steps whose language scope changed (locked ones too), reach the open jobs
// through syncJobTasks.
//
// A step whose assignee changed to a real user, or whose deadline inputs
// changed (see deadlineInputsChanged), is pushed onto the jobs already sitting
// on it. Call inside a transaction.
func ReplaceWorkflowSteps(ctx context.Context, q db.Querier, tenantID, profileID int64, steps []StepInput) (ReplaceResult, error) {
	// The edit writes the tasks of the profile's jobs and may start a step on
	// them, so it locks the jobs first, as a step change does, and reads them
	// after.
	if _, err := q.LockProfileJobsForWrite(ctx, db.LockProfileJobsForWriteParams{TenantID: tenantID, SettingsProfileID: profileID}); err != nil {
		return ReplaceResult{}, fmt.Errorf("lock jobs on profile: %w", err)
	}
	existing, err := q.ListSettingsWorkflowSteps(ctx, profileID)
	if err != nil {
		return ReplaceResult{}, fmt.Errorf("list workflow steps: %w", err)
	}
	project, err := projectForProfile(ctx, q, profileID)
	if err != nil {
		return ReplaceResult{}, err
	}
	var allowedLangs map[string]bool
	if project != nil {
		allowedLangs = project.langs
	}
	resolved, err := resolveSteps(ctx, q, tenantID, existing, steps, allowedLangs)
	if err != nil {
		return ReplaceResult{}, err
	}
	if project != nil && project.draft {
		// The New project form has no control for it, and a draft's target
		// languages still change under the steps.
		for i, r := range resolved {
			if r.languageScope != ScopeAll {
				return ReplaceResult{}, httputil.NewClientError(fmt.Sprintf(
					"step %d: the languages a step runs for are set after the project is created", i+1))
			}
		}
	}
	if project == nil {
		// A template profile. Scheduling is per project, so a template stores
		// no dates — see projectForProfile. The same goes for which
		// languages a step runs for: a template's steps run for all.
		for i := range resolved {
			resolved[i].deadline = pgtype.Timestamptz{}
			resolved[i].langDeadlines = nil
			resolved[i].languageScope, resolved[i].scopeLanguages = ScopeAll, []string{}
		}
	}

	// Safety rule: every locked position (up to the furthest step a job has
	// reached) must keep its identity, and must not be dropped.
	locks, err := LoadStepLocks(ctx, q, tenantID, profileID, existing)
	if err != nil {
		return ReplaceResult{}, err
	}
	for i, e := range existing {
		if !locks.Locked(i) || (i < len(resolved) && sameIdentity(e, resolved[i])) {
			continue
		}
		verb := "changed"
		if i >= len(resolved) {
			verb = "removed"
		}
		if n := locks.ReachedJobs[e.ID]; n > 0 {
			return ReplaceResult{}, httputil.NewConflictError(fmt.Sprintf(
				"step %d (%q) has already been reached by %d job(s) and cannot be %s — only the steps after step %d can change",
				i+1, e.Name, n, verb, locks.LockedThrough+1))
		}
		return ReplaceResult{}, httputil.NewConflictError(fmt.Sprintf(
			"step %d (%q) comes before a step a job has reached and cannot be %s — only the steps after step %d can change",
			i+1, e.Name, verb, locks.LockedThrough+1))
	}

	// Read before the loop rewrites them: the per-language rows each step had.
	stored, err := LoadStepDeadlines(ctx, q, profileID)
	if err != nil {
		return ReplaceResult{}, err
	}

	var appended []db.WorkflowStep
	// The kept rows whose language scope the edit changed.
	rescoped := map[int64]bool{}
	changed := 0
	vendorTasks := map[int64]int{}
	deadlineMoves := notification.VendorDeadlineMoves{}
	for i, r := range resolved {
		if i < len(existing) {
			if err := q.UpdateSettingsWorkflowStep(ctx, db.UpdateSettingsWorkflowStepParams{
				ID: existing[i].ID, SettingsProfileID: profileID,
				Name: r.name, StepOrder: int32(i), RoleRequired: r.role,
				DefaultAssignee: r.assignee, Deadline: r.deadline, AiRouterID: r.aiRouterID,
				StepType: r.stepType, StepDefinitionID: r.definitionID, DefaultVendorTenantID: r.vendor, Scope: r.scope,
				LanguageScope: r.languageScope, ScopeLanguages: r.scopeLanguages,
			}); err != nil {
				return ReplaceResult{}, fmt.Errorf("update workflow step: %w", err)
			}
			if !sameScope(existing[i], r) {
				rescoped[existing[i].ID] = true
			}
			if !sameIdentity(existing[i], r) {
				// Another step now sits here (only past the locked prefix): its
				// waiting tasks are that step's, with its assignee and dates.
				changed++
				skip, err := refusedOpenTasks(ctx, q, tenantID, existing[i].ID, false, r)
				if err != nil {
					return ReplaceResult{}, err
				}
				n, err := q.ReseedWaitingStepAssignments(ctx, db.ReseedWaitingStepAssignmentsParams{
					AssignedTo: r.assignee, VendorTenantID: r.vendor, WorkflowStepID: existing[i].ID, TenantID: tenantID, SkipIds: skip,
				})
				if err != nil {
					return ReplaceResult{}, fmt.Errorf("reseed step assignments: %w", err)
				}
				countVendorTasks(vendorTasks, r.vendor, n-int64(len(skip)))
				if err := writeLanguageDeadlines(ctx, q, tenantID, existing[i].ID, r.langDeadlines, deadlineMoves); err != nil {
					return ReplaceResult{}, err
				}
				continue
			}
			// A default changed to a real person or vendor moves the step's open
			// tasks to it; clearing the default leaves them where they are.
			if (r.assignee != nil && !ptr.Equal(existing[i].DefaultAssignee, r.assignee)) ||
				(r.vendor != nil && !ptr.Equal(existing[i].DefaultVendorTenantID, r.vendor)) {
				skip, err := refusedOpenTasks(ctx, q, tenantID, existing[i].ID, true, r)
				if err != nil {
					return ReplaceResult{}, err
				}
				n, err := q.ReassignInFlightStepAssignments(ctx, db.ReassignInFlightStepAssignmentsParams{
					AssignedTo: r.assignee, VendorTenantID: r.vendor, WorkflowStepID: existing[i].ID, TenantID: tenantID, SkipIds: skip,
				})
				if err != nil {
					return ReplaceResult{}, fmt.Errorf("reassign step assignments: %w", err)
				}
				countVendorTasks(vendorTasks, r.vendor, n)
			}
			// Only when the date inputs changed: an assignee-only edit, or a
			// patch of another step, leaves a date a PM set on one job alone.
			if deadlineInputsChanged(existing[i], r, stored.Languages(existing[i].ID)) {
				if err := writeLanguageDeadlines(ctx, q, tenantID, existing[i].ID, r.langDeadlines, deadlineMoves); err != nil {
					return ReplaceResult{}, err
				}
			}
			continue
		}
		row, err := q.CreateSettingsWorkflowStep(ctx, db.CreateSettingsWorkflowStepParams{
			SettingsProfileID: profileID, Name: r.name, StepOrder: int32(i), RoleRequired: r.role,
			DefaultAssignee: r.assignee, Deadline: r.deadline, AiRouterID: r.aiRouterID,
			StepType: r.stepType, StepDefinitionID: r.definitionID, DefaultVendorTenantID: r.vendor, Scope: r.scope,
			LanguageScope: r.languageScope, ScopeLanguages: r.scopeLanguages,
		})
		if err != nil {
			return ReplaceResult{}, fmt.Errorf("create workflow step: %w", err)
		}
		// A brand-new row has no assignments yet; the refresh inside is a no-op
		// until syncJobTasks creates them just below.
		if err := writeLanguageDeadlines(ctx, q, tenantID, row.ID, r.langDeadlines, deadlineMoves); err != nil {
			return ReplaceResult{}, err
		}
		appended = append(appended, row)
	}
	for j := len(resolved); j < len(existing); j++ {
		if err := q.DeleteSettingsWorkflowStep(ctx, db.DeleteSettingsWorkflowStepParams{ID: existing[j].ID, SettingsProfileID: profileID}); err != nil {
			return ReplaceResult{}, fmt.Errorf("delete workflow step: %w", err)
		}
	}

	after, err := q.ListSettingsWorkflowSteps(ctx, profileID)
	if err != nil {
		return ReplaceResult{}, fmt.Errorf("list workflow steps: %w", err)
	}
	started, taskChanges, err := syncJobTasks(ctx, q, tenantID, profileID, after, appended, rescoped, vendorTasks)
	if err != nil {
		return ReplaceResult{}, err
	}
	if err := ensurePretranslateMT(ctx, q, profileID); err != nil {
		return ReplaceResult{}, err
	}
	res := ReplaceResult{
		Before: existing, After: after, StartedSteps: started, Changed: changed,
		VendorTasks: vendorTasks, VendorDeadlinesMoved: deadlineMoves, TaskChanges: taskChanges,
	}
	if res.StepsEdited() {
		if err := q.MarkSettingsProfileWorkflowEdited(ctx, profileID); err != nil {
			return ReplaceResult{}, fmt.Errorf("mark workflow edited: %w", err)
		}
	}
	return res, nil
}

// countVendorTasks adds n tasks to vendor's count; no vendor counts nothing.
func countVendorTasks(counts map[int64]int, vendor *int64, n int64) {
	if vendor != nil && n > 0 {
		counts[*vendor] += int(n)
	}
}

// ReplaceWorkflowStepsTx is ReplaceWorkflowSteps in its own transaction.
func ReplaceWorkflowStepsTx(ctx context.Context, pool database.TxBeginner, tenantID, profileID int64, steps []StepInput) (ReplaceResult, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return ReplaceResult{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx)
	res, err := ReplaceWorkflowSteps(ctx, db.New(tx), tenantID, profileID, steps)
	if err != nil {
		return ReplaceResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ReplaceResult{}, fmt.Errorf("commit: %w", err)
	}
	return res, nil
}

// ClearWorkflow removes a profile's steps and its library workflow link: a
// draft whose form has no workflow.
func ClearWorkflow(ctx context.Context, q db.Querier, profileID int64) error {
	if err := q.DeleteSettingsWorkflowSteps(ctx, profileID); err != nil {
		return fmt.Errorf("clear workflow steps: %w", err)
	}
	if err := q.SetSettingsProfileWorkflow(ctx, db.SetSettingsProfileWorkflowParams{ID: profileID, WorkflowID: nil}); err != nil {
		return fmt.Errorf("clear profile workflow: %w", err)
	}
	return nil
}
