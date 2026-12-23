// Package getstarted serves the Start page (/start): the
// steps a new organization takes to its first project, which of them the
// caller may see and do, and how far the organization got. A step ticks
// itself from real data; clicks are remembered: a skipped step per
// organization, a skipped Connect MCP and a guide put away per person.
package getstarted

import (
	"context"
	"net/http"
	"slices"

	"openloc/internal/ai"
	"openloc/internal/aisetup"
	"openloc/internal/appstore"
	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/trialcredit"
	"openloc/pkg/storeapi"
)

// Steps, in the order the card shows them.
const (
	StepStore        = "store"
	StepAI           = "ai"
	StepMCP          = "mcp"
	StepProject      = "project"
	StepInvite       = "invite"
	StepIntegrations = "integrations"
)

// SkipTranslation is the skip of the AI step's key for translation. The
// assistant's key has none: the trial AI credit is its other way.
const SkipTranslation = "translation"

const (
	StateTodo    = "todo"
	StateDone    = "done"
	StateSkipped = "skipped"
)

// DetailTrialAICredit is the AI step's detail when the trial AI credit is
// on.
const DetailTrialAICredit = "trial_ai_credit"

const (
	AudienceAdmin   = "admin"
	AudienceManager = "manager"
	AudienceNone    = "none"
)

// Store is this server's Store connection (appstore.Service).
type Store interface {
	Status(ctx context.Context) (appstore.Status, error)
	// HostedPapers: the papers of a server the Store shares.
	HostedPapers(ctx context.Context) (papers []storeapi.Paper, shared bool, err error)
}

// Step is one step of the card. Detail says how a done step was done: the
// assistant key's vendor for the AI step.
type Step struct {
	ID     string `json:"id"`
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
}

// Response is what every route answers.
type Response struct {
	Audience string `json:"audience"`
	Hidden   bool   `json:"hidden"`
	Steps    []Step `json:"steps"`
	// ViewOnly: the caller looks at these steps and does none of them: an owner
	// or admin looking at a project manager's, or an operator viewing the
	// organization.
	ViewOnly bool `json:"view_only,omitempty"`
	// MCPConnected: the person has a live connection on MCP settings.
	MCPConnected bool `json:"mcp_connected"`
	// AssistantReady: the organization's assistant has a key that its vendor
	// does not refuse, or can run on the trial AI credit.
	AssistantReady bool `json:"assistant_ready"`
	// AssistantKeyRejected: the vendor refuses the key the assistant would use,
	// and no other vendor's key works.
	AssistantKeyRejected bool `json:"assistant_key_rejected,omitempty"`
	// TranslationReady: AI can translate in projects, on a key of the
	// organization's own or on the trial AI credit. TranslationProvider is the
	// key's vendor, also of a key that cannot run: one the vendor rejected
	// (TranslationKeyRejected), or an Azure key whose connection lists no
	// deployment.
	TranslationReady       bool   `json:"translation_ready"`
	TranslationProvider    string `json:"translation_provider,omitempty"`
	TranslationKeyRejected bool   `json:"translation_key_rejected,omitempty"`
	// AIReview: AI translation adds a Hybrid step that checks and fixes the
	// translation with AI (aisetup.Reviews). Without it, people translate and
	// review what AI translated.
	AIReview bool `json:"ai_review"`
	// TranslationSkipped: an owner or admin skipped the key for translation.
	TranslationSkipped bool `json:"translation_skipped,omitempty"`
	// TranslationOnCredit: projects still translate on the trial AI credit,
	// although the organization has that key.
	TranslationOnCredit bool `json:"translation_on_credit,omitempty"`
	// TrialAICredit: the trial AI credit is offered to this organization,
	// its assistant budget with a limit of TrialAICreditCents, its AI
	// translation budget with TrialAICreditTranslationCents; a budget with
	// no limit is not offered.
	TrialAICredit                 bool  `json:"trial_ai_credit"`
	TrialAICreditCents            int64 `json:"trial_ai_credit_cents,omitempty"`
	TrialAICreditTranslationCents int64 `json:"trial_ai_credit_translation_cents,omitempty"`
	// TrialAICreditAssistantOn and TrialAICreditTranslationOn: the credit is
	// offered, and the budget of the assistant, or of AI translation, is on.
	TrialAICreditAssistantOn   bool `json:"trial_ai_credit_assistant_on,omitempty"`
	TrialAICreditTranslationOn bool `json:"trial_ai_credit_translation_on,omitempty"`
	// TrialAICreditTranslationEnded: AI translation's budget is on and no longer
	// offered, as when the trial ended.
	TrialAICreditTranslationEnded bool `json:"trial_ai_credit_translation_ended,omitempty"`
	// TrialAICreditAssistantSpentCents and TrialAICreditTranslationSpentCents:
	// what each budget spent, rounded up.
	TrialAICreditAssistantSpentCents   int64 `json:"trial_ai_credit_assistant_spent_cents,omitempty"`
	TrialAICreditTranslationSpentCents int64 `json:"trial_ai_credit_translation_spent_cents,omitempty"`
	// TrialAICreditAssistantUsedUp and TrialAICreditTranslationUsedUp: the
	// budget is on and its limit is spent, so the credit runs nothing.
	TrialAICreditAssistantUsedUp   bool `json:"trial_ai_credit_assistant_used_up,omitempty"`
	TrialAICreditTranslationUsedUp bool `json:"trial_ai_credit_translation_used_up,omitempty"`
	// TrialAICreditArea is where the credit's model runs: "eu", "us" or empty.
	TrialAICreditArea string `json:"trial_ai_credit_area,omitempty"`
	// TrialAICreditPrivacyURL is the hosted privacy notice the Store gives
	// the server, linked beside the credit.
	TrialAICreditPrivacyURL string `json:"trial_ai_credit_privacy_url,omitempty"`
	// HasProject: the organization has a project that is not a draft.
	HasProject bool `json:"has_project"`
}

// Handler serves /api/get-started. Every route sits behind
// auth.RequireManager; the steps an owner or admin alone may do check it
// again here or carry auth.RequireRole.
type Handler struct {
	q      db.Querier
	store  Store
	credit *trialcredit.Service
	// instanceAdmin tells the person who may connect this server to the Store.
	instanceAdmin func(ctx context.Context, email string, claims *auth.Claims) bool
	setup         AISetup
	pool          database.TxBeginner
}

// NewHandler returns a Handler. store may be nil: the server has no Store,
// and the card has no Store step. credit may be nil: no trial AI credit.
func NewHandler(q db.Querier, store Store, credit *trialcredit.Service, instanceAdmin func(ctx context.Context, email string, claims *auth.Claims) bool) *Handler {
	return &Handler{q: q, store: store, credit: credit, instanceAdmin: instanceAdmin}
}

// WithFirstProject serves the first project's prompt: setup prepares the AI
// translation it uses.
func (h *Handler) WithFirstProject(setup AISetup, pool database.TxBeginner) *Handler {
	h.setup, h.pool = setup, pool
	return h
}

// HandleGet is GET /api/get-started. With ?as=manager an owner or admin gets
// the steps a new project manager of the organization sees, to look at.
func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Query().Get("as") {
	case "":
		h.answer(w, r)
	case AudienceManager:
		claims, _ := auth.ClaimsFromContext(r.Context())
		if audience(claims) != AudienceAdmin {
			httputil.Error(w, http.StatusForbidden, "Only an owner or admin sees another role's steps.")
			return
		}
		h.answerAs(w, r, AudienceManager)
	default:
		httputil.BadRequest(w, "as must be 'manager'")
	}
}

type skipRequest struct {
	Step string `json:"step"`
}

// HandleSkip is POST /api/get-started/skip, owner/admin: "Skip for now" on
// the Store, integrations, first project and invite steps and on the key for
// translation in Set up AI.
// The Store step only for whom the card shows it.
func (h *Handler) HandleSkip(w http.ResponseWriter, r *http.Request) {
	if !h.mayWrite(w, r) {
		return
	}
	var req skipRequest
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	claims, _ := auth.ClaimsFromContext(r.Context())
	switch req.Step {
	case StepIntegrations, StepInvite, StepProject, SkipTranslation:
	case StepStore:
		show, _, err := h.storeStep(r)
		if err != nil {
			logging.Error(r.Context(), err, "Start: Store status", "get-started-store-failed")
			httputil.ServerError(w, "load", "the Store connection")
			return
		}
		if !show {
			httputil.Error(w, http.StatusForbidden, "Only the server's admin can connect it to the Store.")
			return
		}
	default:
		httputil.BadRequest(w, "step must be 'store', 'integrations', 'invite', 'project' or 'translation'")
		return
	}
	if err := h.q.SkipGetStartedStep(r.Context(), db.SkipGetStartedStepParams{TenantID: claims.TenantID, Step: req.Step}); err != nil {
		logging.Error(r.Context(), err, "Start: skip a step", "get-started-skip-failed")
		httputil.ServerError(w, "save", "the step")
		return
	}
	h.answer(w, r)
}

// HandleSkipMCP is POST /api/get-started/mcp-skip: the person's "Skip for now"
// on Connect MCP, an optional step.
func (h *Handler) HandleSkipMCP(w http.ResponseWriter, r *http.Request) {
	if !h.mayWrite(w, r) {
		return
	}
	claims, _ := auth.ClaimsFromContext(r.Context())
	if err := h.q.SkipGetStartedMCP(r.Context(), db.SkipGetStartedMCPParams{TenantID: claims.TenantID, UserID: claims.UserID}); err != nil {
		logging.Error(r.Context(), err, "Start: skip MCP", "get-started-mcp-skip-failed")
		httputil.ServerError(w, "save", "the step")
		return
	}
	h.answer(w, r)
}

type hiddenRequest struct {
	Hidden bool `json:"hidden"`
}

// HandleHidden is PUT /api/get-started/hidden: the person puts the guide
// away (Ask the assistant) or brings it back (Start in the account menu).
func (h *Handler) HandleHidden(w http.ResponseWriter, r *http.Request) {
	if !h.mayWrite(w, r) {
		return
	}
	var req hiddenRequest
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	claims, _ := auth.ClaimsFromContext(r.Context())
	if err := h.q.SetGetStartedHidden(r.Context(), db.SetGetStartedHiddenParams{TenantID: claims.TenantID, UserID: claims.UserID, Hidden: req.Hidden}); err != nil {
		logging.Error(r.Context(), err, "Start: hide", "get-started-hide-failed")
		httputil.ServerError(w, "save", "the card")
		return
	}
	h.answer(w, r)
}

// mayWrite refuses a write from whom the card is not shown, as in the demo,
// and from an operator, who only looks at it.
func (h *Handler) mayWrite(w http.ResponseWriter, r *http.Request) bool {
	claims, _ := auth.ClaimsFromContext(r.Context())
	if audience(claims) == AudienceNone {
		httputil.Error(w, http.StatusForbidden, "Start is not shown here.")
		return false
	}
	if claims.Impersonated {
		httputil.Error(w, http.StatusForbidden, "Only the organization's own people do the steps of Start.")
		return false
	}
	return true
}

func (h *Handler) answer(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	h.answerAs(w, r, audience(claims))
}

func (h *Handler) answerAs(w http.ResponseWriter, r *http.Request, as string) {
	resp, err := h.status(r, as)
	if err != nil {
		logging.Error(r.Context(), err, "Start: load", "get-started-load-failed")
		httputil.ServerError(w, "load", "the steps of the Start page")
		return
	}
	httputil.Data(w, resp)
}

// status builds the card of an audience: the caller's own, or the one an
// owner or admin looks at.
func (h *Handler) status(r *http.Request, as string) (Response, error) {
	ctx := r.Context()
	claims, _ := auth.ClaimsFromContext(ctx)
	resp := Response{Audience: as, Steps: []Step{}}
	if as == AudienceNone {
		return resp, nil
	}
	f, err := h.q.GetStartedFacts(ctx, db.GetStartedFactsParams{TenantID: claims.TenantID, UserID: claims.UserID, LlmProviders: ai.LLMProviders})
	if err != nil {
		return resp, err
	}
	preview := as != audience(claims)
	resp.ViewOnly = preview || claims.Impersonated
	if preview {
		// The caller's own clicks and connection are not the project manager's.
		f.Hidden, f.McpConnected, f.McpSkipped = false, false, false
	}
	credit, err := h.credit.Status(ctx, claims.TenantID)
	if err != nil {
		return resp, err
	}
	resp.Hidden, resp.MCPConnected, resp.HasProject = f.Hidden, f.McpConnected, f.HasProject
	resp.TrialAICredit, resp.TrialAICreditTranslationEnded = credit.Offered, credit.Translation.Ended()
	if credit.Offered {
		resp.TrialAICreditCents, resp.TrialAICreditTranslationCents = offeredLimit(credit.Assistant), offeredLimit(credit.Translation)
		resp.TrialAICreditAssistantOn, resp.TrialAICreditTranslationOn = credit.Assistant.On, credit.Translation.On
		resp.TrialAICreditAssistantSpentCents, resp.TrialAICreditTranslationSpentCents = credit.Assistant.SpentCents, credit.Translation.SpentCents
		resp.TrialAICreditAssistantUsedUp, resp.TrialAICreditTranslationUsedUp = credit.Assistant.UsedUp(), credit.Translation.UsedUp()
		resp.TrialAICreditArea = credit.Area
		resp.TrialAICreditPrivacyURL = h.privacyURL(ctx)
	}
	translation, err := aisetup.Translation(ctx, h.q, credit, claims.TenantID)
	if err != nil {
		return resp, err
	}
	resp.TranslationReady, resp.TranslationProvider, resp.TranslationKeyRejected = translation.Ready, translation.Provider, translation.KeyRejected
	resp.TranslationOnCredit, resp.TranslationSkipped = translation.OnCredit, f.TranslationSkipped
	resp.AIReview = aisetup.Reviews()
	working := f.AssistantProvider != "" && !f.AssistantKeyRejected
	setAI := Step{ID: StepAI, State: StateTodo}
	switch {
	case working:
		setAI.State, setAI.Detail = StateDone, f.AssistantProvider
	// The assistant's budget, on, finishes the step; the translation budget
	// does not. On counts also once the credit is no longer offered: a trial
	// that ended does not bring the step back.
	case credit.Assistant.On:
		setAI.State, setAI.Detail = StateDone, DetailTrialAICredit
	// An organization with a project is past its setup: a key that stops
	// working does not bring its admins back there.
	case f.AssistantKeyRejected && f.HasProject:
		setAI.State, setAI.Detail = StateDone, f.AssistantProvider
	}
	resp.AssistantReady, resp.AssistantKeyRejected = working || credit.Assistant.Active(), f.AssistantKeyRejected

	mcp := Step{ID: StepMCP, State: doneOrSkipped(f.McpConnected, f.McpSkipped)}
	// While the assistant works, a project made by hand does not finish the
	// step: the guide goes on until the organization saw AI at work.
	projectDone := f.ProjectDone || (f.HasProject && !resp.AssistantReady)
	if projectDone && !f.ProjectDone && !resp.ViewOnly {
		// Kept, so that an assistant that starts to work later does not open the
		// step again. A view of somebody else's card saves nothing.
		if err := h.q.MarkGetStartedProjectDone(ctx, claims.TenantID); err != nil {
			return resp, err
		}
	}
	// An admin's skip ends a project manager's step too once there is a project.
	project := Step{ID: StepProject, State: doneOrSkipped(projectDone, f.HasProject && f.ProjectSkipped)}
	if resp.Audience == AudienceManager {
		resp.Steps = []Step{mcp, project}
		return resp, nil
	}
	// The owners' and admins' own skip counts without a project.
	project.State = doneOrSkipped(projectDone, f.ProjectSkipped)
	showStore, connected, err := h.storeStep(r)
	if err != nil {
		return resp, err
	}
	if showStore {
		resp.Steps = append(resp.Steps, Step{ID: StepStore, State: doneOrSkipped(connected, f.StoreSkipped)})
	}
	steps := append(resp.Steps, setAI, mcp, project,
		Step{ID: StepInvite, State: doneOrSkipped(f.TeamInvited, f.InviteSkipped)},
		Step{ID: StepIntegrations, State: doneOrSkipped(f.IntegrationsAdded, f.IntegrationsSkipped)})
	// Connect MCP is optional: alone it does not keep an organization that
	// already works in its setup, nor bring an admin who joins it back there.
	if f.HasProject && onlyLeft(steps, StepMCP) {
		steps[slices.IndexFunc(steps, func(s Step) bool { return s.ID == StepMCP })].State = StateSkipped
	}
	resp.Steps = steps
	return resp, nil
}

// privacyURL is the hosted privacy notice of a server the Store shares;
// empty without one. Papers it cannot read cost the link, not the page.
func (h *Handler) privacyURL(ctx context.Context) string {
	if h.store == nil {
		return ""
	}
	papers, _, err := h.store.HostedPapers(ctx)
	if err != nil {
		logging.Warn(ctx, err, "Start: the Store's papers", "get-started-privacy-url-failed")
		return ""
	}
	for _, p := range papers {
		if p.ID == storeapi.PaperHostedPrivacy {
			return p.URL
		}
	}
	return ""
}

// storeStep: the card shows the Store step to the caller, and whether the
// server is connected. Only on a server of the customer's own (not one we
// host), and only to its instance admin, who alone can connect it.
func (h *Handler) storeStep(r *http.Request) (show, connected bool, err error) {
	if h.store == nil {
		return false, false, nil
	}
	ctx := r.Context()
	claims, _ := auth.ClaimsFromContext(ctx)
	user, err := h.q.GetUser(ctx, claims.UserID)
	if err != nil {
		return false, false, err
	}
	if !h.instanceAdmin(ctx, user.Email, claims) {
		return false, false, nil
	}
	st, err := h.store.Status(ctx)
	if err != nil {
		return false, false, err
	}
	return !st.Managed, st.Connected, nil
}

// audience: owners and admins get every step, project managers Connect MCP and
// the first project: the rest is an owner's or admin's to do.
// Nobody else, and nobody in the demo.
func audience(c *auth.Claims) string {
	if c == nil || c.Demo {
		return AudienceNone
	}
	switch c.Role {
	case auth.RoleOwner, auth.RoleAdmin:
		return AudienceAdmin
	case auth.RoleProjectManager:
		return AudienceManager
	}
	return AudienceNone
}

// onlyLeft: the step with this id is to do, and every other one is finished.
func onlyLeft(steps []Step, id string) bool {
	for _, s := range steps {
		if (s.State == StateTodo) != (s.ID == id) {
			return false
		}
	}
	return true
}

func doneOrSkipped(ok, skipped bool) string {
	switch {
	case ok:
		return StateDone
	case skipped:
		return StateSkipped
	}
	return StateTodo
}

// offeredLimit is a budget's limit while it is offered, else 0.
func offeredLimit(b trialcredit.Budget) int64 {
	if !b.Offered {
		return 0
	}
	return b.LimitCents
}
