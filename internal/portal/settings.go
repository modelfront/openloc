// Package portal is the customer portal: self-service translation for the
// org's own people. A request is a project (created_via 'portal') made from a
// setup — a template published to the portal by an owner/admin, whose
// settings carry the MT router, TMs and term bases. An AI setup finishes on
// its own; a human one has a step a person works, and a customer uses it only
// with the right to (humanAllowed). Pasted text uses Pre-translation-only
// setups.
//
// Access scope: owners, admins, project managers and customers use the
// portal for their own requests (auth.RequirePortalUser), never a linguist;
// owners and admins configure it. A customer reaches the portal and the CAT editor
// on their own requests, and nothing else (auth.customerAllowed).
package portal

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/mtengine"
	"openloc/internal/ptr"
	"openloc/internal/stepdef"
)

// Limits on what one request carries.
const (
	// MaxTextChars caps a text translated on the spot; a longer one goes as a
	// file.
	MaxTextChars = 10_000
	// maxTargets caps the target languages of one request.
	maxTargets = 20
	// maxOrgSetups caps the org setups an admin publishes.
	maxOrgSetups = 50
)

// Service holds the portal's writes and reads.
type Service struct {
	q    db.Querier
	pool *pgxpool.Pool
	dec  mtengine.Decryptor
	// texts limits text translations per user, from the app, the API and
	// MCP alike.
	texts *httputil.KeyedLimiter[int64]
	// notifier tells a request's customer once it is finished; nil sends
	// nothing (WithNotifier).
	notifier *Notifier
}

// NewService builds the service.
func NewService(q db.Querier, pool *pgxpool.Pool, dec mtengine.Decryptor) *Service {
	return &Service{q: q, pool: pool, dec: dec,
		texts: httputil.NewKeyedLimiter[int64](textRPS, textBurst, maxTrackedUsers, "portal-text")}
}

// WithNotifier checks a request for its notice when a send ends.
func (s *Service) WithNotifier(n *Notifier) *Service {
	s.notifier = n
	return s
}

// Settings is the portal's configuration as the admin page reads and writes
// it.
type Settings struct {
	OrgSetups []OrgSetup `json:"org_setups"`
	// Candidates are the templates that may be published as setups (read
	// only; ignored on save).
	Candidates []OrgSetup `json:"candidates"`
}

// OrgSetup is one published template. The template's name, languages and
// MT router are read only.
type OrgSetup struct {
	TemplateID   int64  `json:"template_id"`
	Label        string `json:"label"`
	IsDefault    bool   `json:"is_default"`
	TemplateName string `json:"template_name,omitempty"`
	Languages
	MTRouterID   *int64 `json:"mt_router_id,omitempty"`
	MTRouterName string `json:"mt_router_name,omitempty"`
	// Kind is KindAI or KindHuman (read only).
	Kind string `json:"kind"`
	// Automated reports whether a step runs on its own, AI or machine
	// translation (read only). A human setup with one is both.
	Automated bool `json:"automated"`
	// Labels are the template's label values: Customer, Domain, then the
	// org's own (read only).
	Labels []TemplateLabel `json:"labels"`
	// Text reports whether the setup also translates pasted text (read only).
	Text bool `json:"text"`
	// Engines are the engines its MT router and its AI steps' routers may
	// use, one per provider (read only; set on a published setup).
	Engines []Engine `json:"engines,omitempty"`
	// missingRouter: the workflow has a Pre-translation step and no MT router,
	// so it cannot run.
	missingRouter bool
}

// TemplateLabel is one label value of a setup's template.
type TemplateLabel struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	// SystemKey names a built-in label (customer, domain); empty on the org's
	// own labels.
	SystemKey string `json:"system_key,omitempty"`
}

// The two kinds of setup. An AI one finishes on its own: every step of its
// workflow is automated. A human one has a step a person works, and a
// customer uses it only with the right to (humanAllowed).
const (
	KindAI    = "ai"
	KindHuman = "human"
)

// workflowFacts is what the setup queries say about a template's workflow.
type workflowFacts struct {
	stepCount       int32
	hasPretranslate bool
	hasHuman        bool
	hasAutomated    bool
	hasRouter       bool
}

// describe fills in what the setup's workflow allows: its kind, whether it
// translates pasted text (a workflow that is Pre-translation alone, with an MT
// router), and whether it can run at all.
func (o *OrgSetup) describe(f workflowFacts) {
	o.Kind = KindAI
	if f.hasHuman {
		o.Kind = KindHuman
	}
	o.Automated = f.hasAutomated
	o.missingRouter = f.hasPretranslate && !f.hasRouter
	o.Text = f.stepCount == 1 && f.hasPretranslate && f.hasRouter
}

// Languages are the languages a setup translates, from its template: an
// empty source or an empty target list means any language.
type Languages struct {
	SourceLanguage  string   `json:"source_language"`
	TargetLanguages []string `json:"target_languages"`
}

func templateLanguages(source *string, targets []string) Languages {
	if targets == nil {
		targets = []string{}
	}
	return Languages{SourceLanguage: ptr.Deref(source), TargetLanguages: targets}
}

// ready is true once the org has published at least one setup.
func (s *Service) ready(ctx context.Context, tenantID int64) (bool, error) {
	setups, err := s.orgSetups(ctx, tenantID)
	if err != nil {
		return false, err
	}
	return len(setups) > 0, nil
}

// requireReady refuses a translation until the portal is set up.
func (s *Service) requireReady(ctx context.Context, tenantID int64) error {
	ok, err := s.ready(ctx, tenantID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotSetUp
	}
	return nil
}

// GetSettings reads the whole configuration for the admin page, each setup
// and candidate with its template's labels, and each setup with its engines.
func (s *Service) GetSettings(ctx context.Context, tenantID int64) (Settings, error) {
	setups, err := s.orgSetups(ctx, tenantID)
	if err != nil {
		return Settings{}, err
	}
	candidates, err := s.candidates(ctx, tenantID)
	if err != nil {
		return Settings{}, err
	}
	rows, err := s.q.ListPortalTemplateLabels(ctx, tenantID)
	if err != nil {
		return Settings{}, fmt.Errorf("list template labels: %w", err)
	}
	engines, err := s.setupEngines(ctx, tenantID)
	if err != nil {
		return Settings{}, err
	}
	for i := range setups {
		setups[i].Engines = engines.of(setups[i].TemplateID)
	}
	labels := map[int64][]TemplateLabel{}
	for _, r := range rows {
		labels[r.TemplateID] = append(labels[r.TemplateID], TemplateLabel{Name: r.LabelName, Value: r.LabelValue, SystemKey: ptr.Deref(r.SystemKey)})
	}
	for _, list := range [][]OrgSetup{setups, candidates} {
		for i := range list {
			list[i].Labels = labels[list[i].TemplateID]
			if list[i].Labels == nil {
				list[i].Labels = []TemplateLabel{}
			}
		}
	}
	return Settings{Candidates: candidates, OrgSetups: setups}, nil
}

func (s *Service) orgSetups(ctx context.Context, tenantID int64) ([]OrgSetup, error) {
	rows, err := s.q.ListPortalOrgSetups(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list org setups: %w", err)
	}
	out := make([]OrgSetup, 0, len(rows))
	for _, r := range rows {
		o := OrgSetup{TemplateID: r.TemplateID, Label: r.Label, IsDefault: r.IsDefault,
			TemplateName: r.TemplateName, Languages: templateLanguages(r.SourceLanguage, r.TargetLanguages),
			MTRouterID: r.MtRouterID}
		if r.MtRouterName != nil {
			o.MTRouterName = *r.MtRouterName
		}
		o.describe(workflowFacts{r.StepCount, r.HasPretranslate, r.HasHuman, r.HasAutomated, r.MtRouterID != nil && r.MtRouterName != nil})
		out = append(out, o)
	}
	return out, nil
}

func (s *Service) candidates(ctx context.Context, tenantID int64) ([]OrgSetup, error) {
	rows, err := s.q.ListPortalCandidateTemplates(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list candidate templates: %w", err)
	}
	out := make([]OrgSetup, 0, len(rows))
	for _, r := range rows {
		o := OrgSetup{TemplateID: r.TemplateID, TemplateName: r.Name,
			Languages: templateLanguages(r.SourceLanguage, r.TargetLanguages), MTRouterID: r.MtRouterID}
		if r.MtRouterName != nil {
			o.MTRouterName = *r.MtRouterName
		}
		o.describe(workflowFacts{r.StepCount, r.HasPretranslate, r.HasHuman, r.HasAutomated, r.MtRouterID != nil && r.MtRouterName != nil})
		out = append(out, o)
	}
	return out, nil
}

// SaveSettings validates and replaces the configuration in one transaction.
func (s *Service) SaveSettings(ctx context.Context, tenantID int64, in Settings) (Settings, error) {
	if len(in.OrgSetups) > maxOrgSetups {
		return Settings{}, httputil.NewClientError(fmt.Sprintf("at most %d portal setups", maxOrgSetups))
	}
	err := database.InTx(ctx, s.pool, func(_ pgx.Tx, q db.Querier) error {
		return writeOrgSetups(ctx, q, tenantID, in.OrgSetups)
	})
	if err != nil {
		return Settings{}, err
	}
	return s.GetSettings(ctx, tenantID)
}

// writeOrgSetups replaces the published setups. Each must be a template of
// the org whose workflow can run (requireRunnable); exactly one is the
// default.
func writeOrgSetups(ctx context.Context, q db.Querier, tenantID int64, setups []OrgSetup) error {
	if err := q.DeletePortalOrgSetups(ctx, tenantID); err != nil {
		return fmt.Errorf("clear org setups: %w", err)
	}
	defaults := 0
	seen := map[int64]bool{}
	for i, o := range setups {
		label := strings.TrimSpace(o.Label)
		if label == "" {
			return httputil.NewClientError("every portal setup needs a name")
		}
		if seen[o.TemplateID] {
			return httputil.NewClientError("a template is listed twice")
		}
		seen[o.TemplateID] = true
		tmpl, err := q.GetTemplate(ctx, db.GetTemplateParams{ID: o.TemplateID, TenantID: tenantID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httputil.NewClientError(fmt.Sprintf("template %d not found", o.TemplateID))
		}
		if err != nil {
			return fmt.Errorf("get template: %w", err)
		}
		if err := requireRunnable(ctx, q, tmpl); err != nil {
			return err
		}
		if o.IsDefault {
			defaults++
		}
		if err := q.InsertPortalOrgSetup(ctx, db.InsertPortalOrgSetupParams{
			TenantID: tenantID, TemplateID: o.TemplateID, Label: label,
			IsDefault: o.IsDefault, Position: int32(i),
		}); err != nil {
			return fmt.Errorf("save org setup: %w", err)
		}
	}
	if len(setups) > 0 && defaults != 1 {
		return httputil.NewClientError("mark exactly one portal setup as the default")
	}
	return nil
}

// requireRunnable refuses a template the portal cannot run: one with no
// workflow steps, or one whose Pre-translation step has no MT router.
func requireRunnable(ctx context.Context, q db.Querier, tmpl db.Template) error {
	steps, err := q.ListSettingsWorkflowSteps(ctx, tmpl.SettingsProfileID)
	if err != nil {
		return fmt.Errorf("list workflow steps: %w", err)
	}
	if len(steps) == 0 {
		return httputil.NewClientError(fmt.Sprintf("template %q has no workflow steps", tmpl.Name))
	}
	if !slices.ContainsFunc(steps, func(st db.WorkflowStep) bool { return st.StepType == stepdef.TypePretranslate }) {
		return nil
	}
	profile, err := q.GetSettingsProfile(ctx, tmpl.SettingsProfileID)
	if err != nil {
		return fmt.Errorf("get settings profile: %w", err)
	}
	if profile.MtRouterID == nil {
		return httputil.NewClientError(fmt.Sprintf("template %q has no MT router", tmpl.Name))
	}
	return nil
}
