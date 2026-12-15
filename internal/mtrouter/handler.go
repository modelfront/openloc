package mtrouter

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/enginehealth"
	"openloc/internal/engineproviders"
	"openloc/internal/httputil"
	"openloc/internal/mtengine"
)

type Handler struct {
	queries db.Querier
	pool    *pgxpool.Pool
	// langs reads an engine's language list, which Validate checks a rule's
	// target against.
	langs mtengine.Languages
}

func NewHandler(q db.Querier, pool *pgxpool.Pool, langs mtengine.Languages) *Handler {
	return &Handler{queries: q, pool: pool, langs: langs}
}

// Rule is one target language → engine mapping as the API returns it.
type Rule struct {
	ID         int64  `json:"id"`
	TargetLang string `json:"target_lang"`
	EngineRef
}

// Response is a router with its rules.
type Response struct {
	db.MtRouter
	Rules []Rule `json:"rules"`
	// Why this router cannot fully translate, or "" when every engine it routes
	// to can. Computed here rather than client-side so every
	// picker that offers a router — a project's settings, a template's — shows
	// the warning without fetching the engine lists to work it out.
	Unusable string `json:"unusable"`
	// The providers of the engines it routes to, once each, for their logos.
	Engines []engineproviders.Engine `json:"engines"`
}

// engineFacts is what a router's response says about its engines: whether
// they can run, and whose they are.
type engineFacts struct {
	health    enginehealth.Lookup
	providers engineproviders.Index
}

func response(r db.MtRouter, rules []db.MtRouterRule, facts engineFacts) Response {
	health := facts.health
	out := Response{MtRouter: r, Rules: make([]Rule, 0, len(rules))}
	var mtIDs, aiIDs []int64
	reasons := make([]enginehealth.Reason, 0, len(rules)+1)
	// The DEFAULT engine counts: it is what every unlisted language uses, so a
	// broken default is the widest breakage a router can have.
	if r.DefaultMtEngineID != nil {
		reasons = append(reasons, health.MT(*r.DefaultMtEngineID))
		mtIDs = append(mtIDs, *r.DefaultMtEngineID)
	}
	if r.DefaultAiEngineID != nil {
		reasons = append(reasons, health.AI(*r.DefaultAiEngineID))
		aiIDs = append(aiIDs, *r.DefaultAiEngineID)
	}
	for _, rr := range rules {
		out.Rules = append(out.Rules, Rule{ID: rr.ID, TargetLang: rr.TargetLang, EngineRef: EngineRef{MTEngineID: rr.MtEngineID, AIEngineID: rr.AiEngineID}})
		if rr.MtEngineID != nil {
			reasons = append(reasons, health.MT(*rr.MtEngineID))
			mtIDs = append(mtIDs, *rr.MtEngineID)
		}
		if rr.AiEngineID != nil {
			reasons = append(reasons, health.AI(*rr.AiEngineID))
			aiIDs = append(aiIDs, *rr.AiEngineID)
		}
	}
	out.Unusable = string(enginehealth.Worst(reasons...))
	out.Engines = facts.providers.Of(mtIDs, aiIDs)
	return out
}

// engineHealth loads the tenant's engines once, for stamping routers.
func (h *Handler) engineHealth(ctx context.Context, tenantID int64) (engineFacts, error) {
	mtEngines, err := h.queries.ListMTEngines(ctx, tenantID)
	if err != nil {
		return engineFacts{}, err
	}
	aiEngines, err := h.queries.ListAIEngines(ctx, tenantID)
	if err != nil {
		return engineFacts{}, err
	}
	aiRows, err := h.queries.ListAIEngineRowsForTenant(ctx, tenantID)
	if err != nil {
		return engineFacts{}, err
	}
	return engineFacts{
		health:    enginehealth.NewLookup(mtEngines, aiEngines, aiRows, mtengine.NeedsKey).Shown(auth.IsDemo(ctx)),
		providers: engineproviders.New(mtEngines, aiEngines, aiRows),
	}, nil
}

// HandleList returns the tenant's live routers with their rules.
func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	tenantID := auth.TenantIDFromContext(r.Context())
	routers, err := h.queries.ListMTRouters(r.Context(), tenantID)
	if err != nil {
		httputil.ServerError(w, "list", "MT routers")
		return
	}
	rules, err := h.queries.ListMTRouterRulesForTenant(r.Context(), tenantID)
	if err != nil {
		httputil.ServerError(w, "list", "MT router rules")
		return
	}
	byRouter := make(map[int64][]db.MtRouterRule, len(routers))
	for _, rr := range rules {
		byRouter[rr.RouterID] = append(byRouter[rr.RouterID], rr)
	}
	health, err := h.engineHealth(r.Context(), tenantID)
	if err != nil {
		httputil.ServerError(w, "list", "MT engines")
		return
	}
	out := make([]Response, 0, len(routers))
	for _, rt := range routers {
		out = append(out, response(rt, byRouter[rt.ID], health))
	}
	httputil.Data(w, out)
}

// HandleGet returns one live router with its rules.
func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "routerID")
	if err != nil {
		httputil.BadRequest(w, "invalid MT router ID")
		return
	}
	tenantID := auth.TenantIDFromContext(r.Context())
	rt, err := h.queries.GetMTRouter(r.Context(), db.GetMTRouterParams{ID: id, TenantID: tenantID})
	if httputil.DBError(w, err, "MT router") {
		return
	}
	rules, err := h.queries.ListMTRouterRules(r.Context(), rt.ID)
	if err != nil {
		httputil.ServerError(w, "list", "MT router rules")
		return
	}
	health, err := h.engineHealth(r.Context(), tenantID)
	if err != nil {
		httputil.ServerError(w, "list", "MT engines")
		return
	}
	httputil.Data(w, response(rt, rules, health))
}

// HandleCreate inserts a router and its rules in one transaction. 409 on a
// case-insensitive duplicate name.
func (h *Handler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	var in Input
	if err := httputil.Decode(r, &in); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	tenantID := auth.TenantIDFromContext(r.Context())
	if msg := Validate(r.Context(), h.queries, h.langs, tenantID, &in); msg != "" {
		httputil.BadRequest(w, msg)
		return
	}
	tx, err := h.pool.Begin(r.Context())
	if err != nil {
		httputil.ServerError(w, "start", "transaction")
		return
	}
	defer tx.Rollback(r.Context())
	txq := db.New(tx)

	rt, rules, err := Create(r.Context(), txq, tenantID, in)
	if err != nil {
		if httputil.IsUniqueViolation(err) {
			httputil.Error(w, http.StatusConflict, "an MT router with this name already exists")
			return
		}
		httputil.ServerError(w, "create", "MT router")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httputil.ServerError(w, "commit", "transaction")
		return
	}
	health, err := h.engineHealth(r.Context(), tenantID)
	if err != nil {
		httputil.ServerError(w, "list", "MT engines")
		return
	}
	httputil.Created(w, response(rt, rules, health))
}

// HandleUpdate replaces a router's name, default and rules (see Update).
func (h *Handler) HandleUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "routerID")
	if err != nil {
		httputil.BadRequest(w, "invalid MT router ID")
		return
	}
	var in Input
	if err := httputil.Decode(r, &in); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	tenantID := auth.TenantIDFromContext(r.Context())
	rt, rules, err := Update(r.Context(), h.queries, h.pool, h.langs, tenantID, id, in)
	if err != nil {
		httputil.ServiceError(w, err, "update", "MT router")
		return
	}
	health, err := h.engineHealth(r.Context(), tenantID)
	if err != nil {
		httputil.ServerError(w, "list", "MT engines")
		return
	}
	httputil.Data(w, response(rt, rules, health))
}

// HandleDelete soft-deletes a router; 409 while any project or template still
// points at it (see Delete).
func (h *Handler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "routerID")
	if err != nil {
		httputil.BadRequest(w, "invalid MT router ID")
		return
	}
	tenantID := auth.TenantIDFromContext(r.Context())
	if err := Delete(r.Context(), h.queries, tenantID, id); err != nil {
		httputil.ServiceError(w, err, "delete", "MT router")
		return
	}
	httputil.NoContent(w)
}

func writeRules(ctx context.Context, q db.Querier, routerID int64, in []RuleInput) ([]db.MtRouterRule, error) {
	out := make([]db.MtRouterRule, 0, len(in))
	for i, r := range in {
		row, err := q.CreateMTRouterRule(ctx, db.CreateMTRouterRuleParams{
			RouterID: routerID, TargetLang: r.TargetLang, MtEngineID: r.MTEngineID, AiEngineID: r.AIEngineID, SortOrder: int32(i),
		})
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, nil
}
