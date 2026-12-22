// Package aisetup makes AI translation ready to use in an organization: two
// AI engines, the routers and the workflow around them, and a template that
// ties them together, so a first project needs one id and no setup work. It
// runs on the organization's own key, or on the trial AI credit.
package aisetup

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"openloc/internal/ai"
	"openloc/internal/aiengine"
	"openloc/internal/aiprompt"
	"openloc/internal/airouter"
	"openloc/internal/auth"
	"openloc/internal/chat"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/mtrouter"
	"openloc/internal/ptr"
	"openloc/internal/settings"
	"openloc/internal/stepdef"
	"openloc/internal/template"
	"openloc/internal/trialcredit"
	"openloc/internal/workflowlib"
)

// Names of what the setup makes; a taken one gets a number.
const (
	Name       = "AI translation"
	ReviewName = "AI review"
)

// The built-in prompts the two engines run.
const (
	MTPrompt     = "Default"
	ReviewPrompt = "Default QE+APE"
)

// Reviews: this build has ReviewPrompt, so the setup adds a Hybrid step that
// checks and fixes the translation with AI. The public code has no reviewing
// prompt: there the setup runs the organization's default workflow.
func Reviews() bool { return aiprompt.HasDefault(ReviewPrompt) }

// ErrNoAI: the organization has no key it can translate with, and no credit.
var ErrNoAI = errors.New("no AI to translate with")

// ErrNoModel: the organization has a key, and its vendor lists no model to
// run, as when the vendor does not answer. It may pass.
var ErrNoModel = errors.New("the AI key's vendor lists no model")

// Service makes the setup. Credit may be nil: a server without the trial AI
// credit.
type Service struct {
	q       db.Querier
	pool    database.TxBeginner
	catalog *ai.Catalog
	credit  *trialcredit.Service
}

func NewService(q db.Querier, pool database.TxBeginner, catalog *ai.Catalog, credit *trialcredit.Service) *Service {
	return &Service{q: q, pool: pool, catalog: catalog, credit: credit}
}

// Source is what an organization's AI translation runs on.
type Source struct {
	// Provider is the key's vendor, or trialcredit.Provider.
	Provider string
	// TokenID is the key; 0 on the credit.
	TokenID int64
	// Ready: it can translate. A key its vendor rejected cannot, nor an Azure
	// key until its connection lists a deployment.
	Ready bool
	// Rejected: the key's vendor refused it.
	Rejected bool
	// connectionID is the key's connection.
	connectionID int64
}

// Sources lists what the organization translates with, best first: its own
// keys, or the trial AI credit when it has none. A key of its own rules the
// credit out also while it cannot run: files never move to the credit's model
// by themselves.
func Sources(ctx context.Context, q db.Querier, credit trialcredit.Status, tenantID int64) ([]Source, error) {
	keys, err := q.ListTranslationKeys(ctx, db.ListTranslationKeysParams{TenantID: tenantID, LlmProviders: ai.LLMProviders})
	if err != nil {
		return nil, fmt.Errorf("list translation keys: %w", err)
	}
	if len(keys) == 0 && credit.Translation.Active() {
		return []Source{{Provider: trialcredit.Provider, Ready: true}}, nil
	}
	out := make([]Source, 0, len(keys))
	for _, k := range keys {
		out = append(out, Source{Provider: k.Provider, TokenID: k.ID, Ready: k.Ready, Rejected: k.Rejected, connectionID: k.ConnectionID})
	}
	return out, nil
}

// State says whether AI can translate in the organization's projects.
type State struct {
	Ready bool
	// Provider is the vendor of the organization's own key, also of one that
	// cannot run; "" without one.
	Provider string
	// KeyRejected: Provider refused that key.
	KeyRejected bool
	// OnCredit: the setup's engines still run on the trial AI credit, although
	// the organization has a key of its own.
	OnCredit bool
}

// Translation is the organization's State. For the server's own setup it
// agrees with what Ensure answers: a setup that runs on the credit goes on
// beside a key that cannot run.
func Translation(ctx context.Context, q db.Querier, credit trialcredit.Status, tenantID int64) (State, error) {
	sources, err := Sources(ctx, q, credit, tenantID)
	if err != nil || len(sources) == 0 {
		return State{}, err
	}
	src := sources[0]
	for _, s := range sources {
		if s.Ready {
			src = s
			break
		}
	}
	if src.Provider == trialcredit.Provider {
		return State{Ready: true}, nil
	}
	have, err := q.GetAISetupTemplate(ctx, tenantID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return State{}, fmt.Errorf("get the AI setup: %w", err)
	}
	exists := err == nil
	return State{
		Ready:       src.Ready || (exists && runs(have, credit)),
		Provider:    src.Provider,
		KeyRejected: src.Rejected,
		OnCredit:    exists && have.OnCredit && credit.Translation.Active(),
	}, nil
}

// runs: every engine of the setup has something to run on.
func runs(have db.GetAISetupTemplateRow, credit trialcredit.Status) bool {
	return len(have.StuckRowIds) == 0 && (!have.OnCredit || credit.Translation.Active())
}

// pick is the first ready source with a model to run, and that model.
// ErrNoAI without a ready source, ErrNoModel when none of them lists a model.
func (s *Service) pick(ctx context.Context, tenantID int64, credit trialcredit.Status) (Source, string, error) {
	sources, err := Sources(ctx, s.q, credit, tenantID)
	if err != nil {
		return Source{}, "", err
	}
	none := ErrNoAI
	for _, src := range sources {
		if !src.Ready {
			continue
		}
		model, err := s.model(ctx, tenantID, src)
		if err != nil {
			return Source{}, "", err
		}
		if model != "" {
			return src, model, nil
		}
		none = ErrNoModel
		logging.Warn(ctx, nil, "no model to set AI translation up with", "ai-setup-no-model",
			logging.TenantID(tenantID), logging.Provider(src.Provider))
	}
	return Source{}, "", none
}

func (s *Service) model(ctx context.Context, tenantID int64, src Source) (string, error) {
	switch src.Provider {
	case trialcredit.Provider:
		return trialcredit.Provider, nil
	case ai.ProviderAzure:
		// An Azure model is a deployment an admin listed on the key's
		// connection; it ranks by the model behind it.
		rows, err := s.q.ListAIDeployments(ctx, tenantID)
		if err != nil {
			return "", fmt.Errorf("list deployments: %w", err)
		}
		var models []ai.Model
		base := map[string]string{}
		for _, d := range rows {
			if d.ConnectionID == src.connectionID {
				models = append(models, ai.Model{ID: d.Name})
				base[d.Name] = d.BaseModel
			}
		}
		return chat.EngineModel(src.Provider, models, func(m ai.Model) string { return base[m.ID] }), nil
	}
	return chat.EngineModel(src.Provider, s.catalog.Models(ctx, tenantID, src.Provider), func(m ai.Model) string { return m.ID }), nil
}

// NewSetup is what a setup made now runs on, and its model. made: the server
// made one already, so Ensure answers that. ErrNoAI or ErrNoModel when there
// is nothing to run on.
func (s *Service) NewSetup(ctx context.Context, tenantID int64) (src Source, model string, made bool, err error) {
	if _, err := s.q.GetAISetupTemplate(ctx, tenantID); err == nil {
		return Source{}, "", true, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Source{}, "", false, fmt.Errorf("get the AI setup: %w", err)
	}
	credit, err := s.credit.Status(ctx, tenantID)
	if err != nil {
		return Source{}, "", false, err
	}
	src, model, err = s.pick(ctx, tenantID, credit)
	return src, model, false, err
}

// Ensure returns the organization's "AI translation" template, making it and
// everything it needs when the organization has none. A setup that runs is
// answered as it is; engines with nothing to run on move to what the
// organization has now. ErrNoAI or ErrNoModel when that is nothing.
func (s *Service) Ensure(ctx context.Context, tenantID int64) (db.Template, error) {
	credit, err := s.credit.Status(ctx, tenantID)
	if err != nil {
		return db.Template{}, err
	}
	have, err := s.q.GetAISetupTemplate(ctx, tenantID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return db.Template{}, fmt.Errorf("get the AI setup: %w", err)
	}
	if err == nil && runs(have, credit) {
		return have.Template, nil
	}
	src, model, err := s.pick(ctx, tenantID, credit)
	if err != nil {
		return db.Template{}, err
	}
	var tmpl db.Template
	err = database.InTx(ctx, s.pool, func(tx pgx.Tx, q db.Querier) error {
		if err := q.LockAISetup(ctx, tenantID); err != nil {
			return fmt.Errorf("lock the AI setup: %w", err)
		}
		have, err := q.GetAISetupTemplate(ctx, tenantID)
		if err == nil {
			tmpl = have.Template
			return runEnginesOn(ctx, q, tenantID, src, model, have.StuckRowIds)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("get the AI template: %w", err)
		}
		tmpl, err = s.create(ctx, tx, q, tenantID, src, model)
		return err
	})
	return tmpl, err
}

// KeyAdded moves engines on the trial AI credit to the organization's own key
// once it has one that can run, so its projects go on when the trial ends.
// ErrNoModel when the key's vendor lists no model now: Sweep asks again.
func (s *Service) KeyAdded(ctx context.Context, tenantID int64) error {
	waiting, err := waitingTenants(ctx, s.q, &tenantID)
	if err != nil {
		return fmt.Errorf("find engines that wait for a key: %w", err)
	}
	if len(waiting) == 0 {
		return nil
	}
	// The credit is left out: only an own key takes engines over.
	src, model, err := s.pick(ctx, tenantID, trialcredit.Status{})
	if errors.Is(err, ErrNoAI) {
		return nil
	}
	if err != nil {
		return err
	}
	return runEnginesOn(ctx, s.q, tenantID, src, model, nil)
}

// waitingTenants lists the organizations whose engines run on the credit while
// a key of their own could; with tenantID, only that one.
func waitingTenants(ctx context.Context, q db.Querier, tenantID *int64) ([]int64, error) {
	return q.ListTenantsWithWaitingEngines(ctx, db.ListTenantsWithWaitingEnginesParams{TenantID: tenantID, LlmProviders: ai.LLMProviders})
}

// runEnginesOn moves the engines on the credit, and the rows in stuck, to src.
func runEnginesOn(ctx context.Context, q db.Querier, tenantID int64, src Source, model string, stuck []int64) error {
	if stuck == nil {
		stuck = []int64{}
	}
	if _, err := q.RunAISetupEnginesOn(ctx, db.RunAISetupEnginesOnParams{
		TenantID: tenantID, TokenID: ptr.NilIfZero(src.TokenID), Model: model, Provider: src.Provider, StuckRowIds: stuck,
	}); err != nil {
		return fmt.Errorf("move the AI setup's engines: %w", err)
	}
	return nil
}

// create makes the engines, the routers, the workflow and the template, on
// the caller's transaction.
func (s *Service) create(ctx context.Context, tx pgx.Tx, q db.Querier, tenantID int64, src Source, model string) (db.Template, error) {
	if err := aiprompt.EnsureDefaultPrompts(ctx, q, tenantID); err != nil {
		return db.Template{}, fmt.Errorf("ensure default prompts: %w", err)
	}
	prompts, err := q.ListAIPrompts(ctx, tenantID)
	if err != nil {
		return db.Template{}, fmt.Errorf("list prompts: %w", err)
	}
	engine := func(name, purpose, prompt string) (int64, error) {
		promptID, err := builtInPrompt(ctx, q, tenantID, prompts, prompt)
		if err != nil {
			return 0, err
		}
		e, _, err := aiengine.Create(ctx, q, tx, s.catalog, tenantID, aiengine.Input{
			Name: name, Purpose: purpose,
			Row: aiengine.RowInput{TokenID: src.TokenID, Model: model, SystemPromptID: &promptID, OnCredit: src.Provider == trialcredit.Provider},
		})
		if err != nil {
			return 0, fmt.Errorf("create engine %q: %w", name, err)
		}
		return e.ID, nil
	}
	mtEngine, err := engine(Name, aiengine.PurposeMT, MTPrompt)
	if err != nil {
		return db.Template{}, err
	}
	mtRouters, err := q.ListMTRouters(ctx, tenantID)
	if err != nil {
		return db.Template{}, fmt.Errorf("list MT routers: %w", err)
	}
	mtRouter, _, err := mtrouter.Create(ctx, q, tenantID, mtrouter.Input{
		Name:    freeName(Name, mtRouters, func(r db.MtRouter) string { return r.Name }),
		Default: mtrouter.EngineRef{AIEngineID: &mtEngine},
	})
	if err != nil {
		return db.Template{}, fmt.Errorf("create MT router: %w", err)
	}
	var reviewEngine *int64
	var workflowID int64
	if Reviews() {
		id, err := engine(ReviewName, aiengine.PurposeQEAPE, ReviewPrompt)
		if err != nil {
			return db.Template{}, err
		}
		reviewEngine = &id
		if workflowID, err = reviewWorkflow(ctx, q, tenantID, id); err != nil {
			return db.Template{}, err
		}
	} else if workflowID, err = defaultWorkflow(ctx, q, tenantID); err != nil {
		return db.Template{}, err
	}
	tmpl, _, err := template.Create(ctx, q, tx, tenantID, template.CreateInput{
		Name: Name, MtOnUpload: ptr.To(true),
		Setup: settings.Setup{MTRouterID: &mtRouter.ID, WorkflowID: &workflowID},
	})
	if err != nil {
		return db.Template{}, fmt.Errorf("create template: %w", err)
	}
	if err := q.SetAISetup(ctx, db.SetAISetupParams{
		TenantID: tenantID, TemplateID: tmpl.ID, MtEngineID: mtEngine, ReviewEngineID: reviewEngine,
	}); err != nil {
		return db.Template{}, fmt.Errorf("remember the AI setup: %w", err)
	}
	return tmpl, nil
}

// reviewWorkflow makes the AI router to the review engine, a Hybrid step on it
// and a workflow of that one step.
func reviewWorkflow(ctx context.Context, q db.Querier, tenantID, reviewEngine int64) (int64, error) {
	aiRouters, err := q.ListAIRouters(ctx, tenantID)
	if err != nil {
		return 0, fmt.Errorf("list AI routers: %w", err)
	}
	aiRouter, _, err := airouter.Create(ctx, q, tenantID, airouter.Input{
		Name:            freeName(ReviewName, aiRouters, func(r db.AiRouter) string { return r.Name }),
		DefaultEngineID: &reviewEngine,
	})
	if err != nil {
		return 0, fmt.Errorf("create AI router: %w", err)
	}
	steps, err := q.ListStepDefinitions(ctx, tenantID)
	if err != nil {
		return 0, fmt.Errorf("list steps: %w", err)
	}
	step, err := stepdef.Create(ctx, q, tenantID, stepdef.Input{
		Name:     freeName(ReviewName, steps, func(d db.ListStepDefinitionsRow) string { return d.Name }),
		StepType: stepdef.TypeHybrid, AIRouterID: &aiRouter.ID,
	})
	if err != nil {
		return 0, err
	}
	workflows, err := q.ListWorkflows(ctx, tenantID)
	if err != nil {
		return 0, fmt.Errorf("list workflows: %w", err)
	}
	wf, err := workflowlib.Create(ctx, q, tenantID, workflowlib.Input{
		Name:  freeName(Name, workflows, func(w db.Workflow) string { return w.Name }),
		Steps: []workflowlib.StepInput{{StepDefinitionID: step.ID}},
	})
	if err != nil {
		return 0, fmt.Errorf("create workflow: %w", err)
	}
	return wf.ID, nil
}

// defaultWorkflow is the organization's default workflow, made again when it
// was renamed or deleted.
func defaultWorkflow(ctx context.Context, q db.Querier, tenantID int64) (int64, error) {
	if err := auth.EnsureDefaultWorkflow(ctx, q, tenantID); err != nil {
		return 0, err
	}
	wf, err := q.GetWorkflowByName(ctx, db.GetWorkflowByNameParams{TenantID: tenantID, Name: auth.DefaultWorkflowName})
	if err != nil {
		return 0, fmt.Errorf("get the default workflow: %w", err)
	}
	return wf.ID, nil
}

// builtInPrompt is the organization's built-in prompt of that name. An
// organization whose own prompt took the name has no built-in one, so it gets
// a copy under a free name.
func builtInPrompt(ctx context.Context, q db.Querier, tenantID int64, prompts []db.AiPrompt, name string) (int64, error) {
	for _, p := range prompts {
		if p.IsDefault && p.Name == name {
			return p.ID, nil
		}
	}
	for _, d := range aiprompt.DefaultPrompts {
		if d.Name != name {
			continue
		}
		p, err := q.CreateAIPrompt(ctx, db.CreateAIPromptParams{
			TenantID:   tenantID,
			Name:       freeName(name, prompts, func(p db.AiPrompt) string { return p.Name }),
			PromptText: d.PromptText, OutStatus: d.OutStatus, OutText: d.OutText, OutNote: d.OutNote,
			OutComments: d.OutComments, SegmentContext: d.SegmentContext,
		})
		if err != nil {
			return 0, fmt.Errorf("copy prompt %q: %w", name, err)
		}
		return p.ID, nil
	}
	return 0, fmt.Errorf("no built-in prompt %q", name)
}

// freeName is base, or base with the first number no row of the organization
// has. Names are compared without case, as the unique indexes do.
func freeName[T any](base string, rows []T, name func(T) string) string {
	taken := make(map[string]bool, len(rows))
	for _, r := range rows {
		taken[strings.ToLower(name(r))] = true
	}
	out := base
	for n := 2; taken[strings.ToLower(out)]; n++ {
		out = fmt.Sprintf("%s %d", base, n)
	}
	return out
}
