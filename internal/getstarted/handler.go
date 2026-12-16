// Package getstarted serves the Start page (/start): the
// steps a new organization takes before its first project, which of them the
// caller may see and do, and how far the organization got. A step ticks
// itself from real data; clicks are remembered: a skipped step per
// organization, a skipped Connect MCP and a guide put away per person.
package getstarted

import (
	"context"
	"net/http"

	"openloc/internal/appstore"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/trialcredit"
)

// Steps, in the order the card shows them.
const (
	StepAI           = "ai"
	StepMCP          = "mcp"
	StepStore        = "store"
	StepIntegrations = "integrations"
)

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
	// MCPConnected: the person has a live connection on MCP settings.
	MCPConnected bool `json:"mcp_connected"`
	// AssistantReady: the organization's assistant has a key, or runs on
	// the trial AI credit.
	AssistantReady bool `json:"assistant_ready"`
	// TrialAICredit: the trial AI credit is offered to this organization,
	// with a limit of TrialAICreditCents.
	TrialAICredit      bool  `json:"trial_ai_credit"`
	TrialAICreditCents int64 `json:"trial_ai_credit_cents,omitempty"`
	// TrialAICreditOn: the credit is offered and turned on.
	TrialAICreditOn bool `json:"trial_ai_credit_on,omitempty"`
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
}

// NewHandler returns a Handler. store may be nil: the server has no Store,
// and the card has no Store step. credit may be nil: no trial AI credit.
func NewHandler(q db.Querier, store Store, credit *trialcredit.Service, instanceAdmin func(ctx context.Context, email string, claims *auth.Claims) bool) *Handler {
	return &Handler{q: q, store: store, credit: credit, instanceAdmin: instanceAdmin}
}

// HandleGet is GET /api/get-started.
func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	h.answer(w, r)
}

type skipRequest struct {
	Step string `json:"step"`
}

// HandleSkip is POST /api/get-started/skip, owner/admin: "Skip for now" on
// the Store step, "Nothing to install" on the integrations step. The
// Store step only for whom the card shows it.
func (h *Handler) HandleSkip(w http.ResponseWriter, r *http.Request) {
	if !h.mayWrite(w, r) {
		return
	}
	var req skipRequest
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	switch req.Step {
	case StepIntegrations:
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
		httputil.BadRequest(w, "step must be 'store' or 'integrations'")
		return
	}
	claims, _ := auth.ClaimsFromContext(r.Context())
	if err := h.q.SkipGetStartedStep(r.Context(), db.SkipGetStartedStepParams{TenantID: claims.TenantID, Step: req.Step}); err != nil {
		logging.Error(r.Context(), err, "Start: skip a step", "get-started-skip-failed")
		httputil.ServerError(w, "save", "the step")
		return
	}
	h.answer(w, r)
}

// HandleSkipMCP is POST /api/get-started/mcp-skip: the person's "Skip for now"
// on Connect MCP, an optional step of an owner's or admin's and a project
// manager's only one.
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

// mayWrite refuses a write from whom the card is not shown: the demo and an
// operator viewing the organization.
func (h *Handler) mayWrite(w http.ResponseWriter, r *http.Request) bool {
	claims, _ := auth.ClaimsFromContext(r.Context())
	if audience(claims) == AudienceNone {
		httputil.Error(w, http.StatusForbidden, "Start is not shown here.")
		return false
	}
	return true
}

func (h *Handler) answer(w http.ResponseWriter, r *http.Request) {
	resp, err := h.status(r)
	if err != nil {
		logging.Error(r.Context(), err, "Start: load", "get-started-load-failed")
		httputil.ServerError(w, "load", "the steps of the Start page")
		return
	}
	httputil.Data(w, resp)
}

// status builds the card for the caller.
func (h *Handler) status(r *http.Request) (Response, error) {
	ctx := r.Context()
	claims, _ := auth.ClaimsFromContext(ctx)
	resp := Response{Audience: audience(claims), Steps: []Step{}}
	if resp.Audience == AudienceNone {
		return resp, nil
	}
	f, err := h.q.GetStartedFacts(ctx, db.GetStartedFactsParams{TenantID: claims.TenantID, UserID: claims.UserID})
	if err != nil {
		return resp, err
	}
	credit, err := h.credit.Status(ctx, claims.TenantID)
	if err != nil {
		return resp, err
	}
	resp.Hidden, resp.MCPConnected, resp.HasProject = f.Hidden, f.McpConnected, f.HasProject
	resp.TrialAICredit = credit.Offered
	if credit.Offered {
		resp.TrialAICreditCents, resp.TrialAICreditOn = credit.LimitCents, credit.On
	}
	ai := Step{ID: StepAI, State: StateTodo}
	switch {
	case f.AssistantProvider != "":
		ai.State, ai.Detail = StateDone, f.AssistantProvider
	// On counts also once the credit is no longer offered: a trial that ended
	// does not bring the step back.
	case credit.On:
		ai.State, ai.Detail = StateDone, DetailTrialAICredit
	}
	resp.AssistantReady = f.AssistantProvider != "" || credit.Active()

	if resp.Audience == AudienceManager {
		resp.Steps = []Step{{ID: StepMCP, State: doneOrSkipped(f.McpConnected, f.McpSkipped)}}
		return resp, nil
	}
	mcp := Step{ID: StepMCP, State: doneOrSkipped(f.McpConnected, f.McpSkipped)}
	resp.Steps = append(resp.Steps, ai, mcp)
	showStore, connected, err := h.storeStep(r)
	if err != nil {
		return resp, err
	}
	if showStore {
		resp.Steps = append(resp.Steps, Step{ID: StepStore, State: doneOrSkipped(connected, f.StoreSkipped)})
	}
	resp.Steps = append(resp.Steps, Step{ID: StepIntegrations, State: doneOrSkipped(f.IntegrationsAdded, f.IntegrationsSkipped)})
	// Connect MCP is optional: alone it does not keep an organization that
	// already works in its setup, nor bring an admin who joins it back there.
	if f.HasProject && onlyLeft(resp.Steps, StepMCP) {
		resp.Steps[1].State = StateSkipped
	}
	return resp, nil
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

// audience: owners and admins get every step, project managers only MCP.
// Nobody else, and nobody in the demo or while an operator
// views the organization.
func audience(c *auth.Claims) string {
	if c == nil || c.Demo || c.Impersonated {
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
