package ai

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/sliceutil"
)

// AI connections — WHERE we talk to a vendor, separate from
// WHAT authenticates. A connection is {vendor, name, endpoint}; tokens belong to
// one, so two keys for the same Azure resource share one URL and a key
// rotation cannot lose it.
//
// A connection may exist with NO tokens: configure the endpoint now, add the key
// later. `token_count` is what lets the UI say "configured, not authenticated".

type connectionStatus struct {
	ID       int64  `json:"id"`
	Provider string `json:"provider"`
	Name     string `json:"name"`
	BaseURL  string `json:"base_url"`
	// A connection is "live" when TokenCount > 0 — there is no separate switch.
	// Nothing can call an endpoint it has no credential for, so a second flag
	// would only ever be a way for the two to disagree.
	TokenCount int32  `json:"token_count"`
	CreatedAt  string `json:"created_at"`
	// Deployments are the model deployments an Azure connection serves, as the
	// admin typed them; Models is the same list as selectable models. Both are
	// empty for every other vendor, whose models come from the vendor's API.
	Deployments []Deployment `json:"deployments"`
	Models      []Model      `json:"models"`
}

// connectionFor resolves a connection id for a write, enforcing both guards a
// caller could otherwise skip: it must belong to THIS tenant, and it must be a
// connection for the vendor whose route we're on — otherwise a token could be
// attached to another vendor's endpoint and every call would 404 at runtime.
func (h *Handler) connectionFor(r *http.Request, tenantID, id int64, provider string) (db.GetAIConnectionRow, error) {
	if id <= 0 {
		return db.GetAIConnectionRow{}, fmt.Errorf("connection_id is required — create a connection first")
	}
	conn, err := h.queries.GetAIConnection(r.Context(), db.GetAIConnectionParams{ID: id, TenantID: tenantID})
	if err != nil {
		return db.GetAIConnectionRow{}, fmt.Errorf("connection not found")
	}
	if conn.Provider != provider {
		return db.GetAIConnectionRow{}, fmt.Errorf("connection %q belongs to %s, not %s", conn.Name, conn.Provider, provider)
	}
	return conn, nil
}

// connectionStatusFrom builds the wire DTO from a list row.
//
// It exists because this DTO is assembled from the SAME query in two places —
// the standalone connections endpoint below and the vendor-status roll-up in
// handler.go — and a field added to only one of them half-lands silently.
// One constructor makes that structural.
func connectionStatusFrom(c db.ListAIConnectionsRow, deps []Deployment, models []Model) connectionStatus {
	return connectionStatus{
		ID: c.ID, Provider: c.Provider, Name: c.Name, BaseURL: c.BaseUrl,
		TokenCount: c.TokenCount, CreatedAt: c.CreatedAt.Time.Format(time.RFC3339),
		Deployments: sliceutil.NonNil(deps), Models: models,
	}
}

// deploymentModels is a deployment list as selectable models; never nil. An
// integration that cannot answer leaves the list empty: the page still shows
// the connection and its deployments.
func (h *Handler) deploymentModels(ctx context.Context, tenantID int64, deps []Deployment) []Model {
	if len(deps) == 0 {
		return []Model{}
	}
	ms, err := h.catalog.Deployments(ctx, tenantID, deps)
	if err != nil {
		logging.Warn(ctx, err, "listing a connection's deployments failed", "ai-deployments-list-failed",
			logging.Provider(ProviderAzure))
		return []Model{}
	}
	return ms
}

// connectionStatuses is every connection of the tenant with its deployments.
func (h *Handler) connectionStatuses(ctx context.Context, tenantID int64) ([]connectionStatus, error) {
	rows, err := h.queries.ListAIConnections(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	depRows, err := h.queries.ListAIDeployments(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	byConn := make(map[int64][]Deployment)
	for _, d := range depRows {
		byConn[d.ConnectionID] = append(byConn[d.ConnectionID], Deployment{Name: d.Name, BaseModel: d.BaseModel})
	}
	out := make([]connectionStatus, 0, len(rows))
	for _, c := range rows {
		if !providerOpen(ctx, c.Provider) {
			continue
		}
		deps := byConn[c.ID]
		out = append(out, connectionStatusFrom(c, deps, h.deploymentModels(ctx, tenantID, deps)))
	}
	return out, nil
}

func (h *Handler) HandleListConnections(w http.ResponseWriter, r *http.Request) {
	tenantID := auth.TenantIDFromContext(r.Context())
	out, err := h.connectionStatuses(r.Context(), tenantID)
	if err != nil {
		httputil.ServerError(w, "list", "connections")
		return
	}
	httputil.Data(w, out)
}

// HandleCreateConnection is POST /api/ai/vendors/{provider}/connections.
// Body: { name, base_url (optional — blank = the vendor's public API) }.
//
// Deliberately does NOT test the endpoint: there is no key to test with yet,
// and requiring one would defeat the point of standalone connections. The live
// test happens when a token is added to it.
func (h *Handler) HandleCreateConnection(w http.ResponseWriter, r *http.Request) {
	provider := chi.URLParam(r, "provider")
	if !h.requireProvider(w, r, provider) {
		return
	}
	var req struct {
		Name        string       `json:"name"`
		BaseURL     string       `json:"base_url"`
		Deployments []Deployment `json:"deployments"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = h.displayName(r, provider)
	}
	baseURL := NormalizeBaseURL(provider, req.BaseURL)
	if msg := validateConnectionURL(provider, baseURL); msg != "" {
		httputil.BadRequest(w, msg)
		return
	}
	tenantID := auth.TenantIDFromContext(r.Context())
	deps, ok := h.deploymentsFor(w, r, tenantID, provider, req.Deployments)
	if !ok {
		return
	}
	var conn db.AiConnection
	err := database.InTx(r.Context(), h.pool, func(_ pgx.Tx, q db.Querier) error {
		vendor, err := q.UpsertAIVendor(r.Context(), db.UpsertAIVendorParams{TenantID: tenantID, Provider: provider})
		if err != nil {
			return err
		}
		conn, err = q.CreateAIConnection(r.Context(), db.CreateAIConnectionParams{
			VendorID: vendor.ID, Name: name, BaseUrl: baseURL,
		})
		if err != nil {
			return err
		}
		return replaceDeployments(r.Context(), q, conn.ID, deps)
	})
	if err != nil {
		logging.Error(r.Context(), err, "creating an AI connection failed", "ai-connection-create-failed", logging.Provider(provider))
		httputil.ServerError(w, "save", "connection")
		return
	}
	// TokenCount is 0 by construction: a connection is created empty and the key
	// is attached afterwards.
	httputil.Created(w, connectionStatus{
		ID: conn.ID, Provider: provider, Name: conn.Name, BaseURL: conn.BaseUrl,
		TokenCount:  0,
		CreatedAt:   conn.CreatedAt.Time.Format(time.RFC3339),
		Deployments: deps, Models: h.deploymentModels(r.Context(), tenantID, deps),
	})
}

// HandleUpdateConnection edits a connection's name/endpoint. Changing the
// endpoint repoints every token on it at once — which is the reason the concept
// exists.
func (h *Handler) HandleUpdateConnection(w http.ResponseWriter, r *http.Request) {
	provider := chi.URLParam(r, "provider")
	if !h.requireProvider(w, r, provider) {
		return
	}
	id, err := httputil.ParseID(r, "connectionID")
	if err != nil {
		httputil.BadRequest(w, "invalid connection ID")
		return
	}
	tenantID := auth.TenantIDFromContext(r.Context())
	cur, err := h.connectionFor(r, tenantID, id, provider)
	if err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	var req struct {
		Name string `json:"name"`
		// Pointer: an absent base_url keeps the stored endpoint, an explicit ""
		// clears it back to the vendor's public API.
		BaseURL *string `json:"base_url"`
		// Pointer: absent keeps the stored deployments, a list replaces them.
		Deployments *[]Deployment `json:"deployments"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = cur.Name
	}
	baseURL := cur.BaseUrl
	if req.BaseURL != nil {
		baseURL = NormalizeBaseURL(provider, *req.BaseURL)
	}
	if msg := validateConnectionURL(provider, baseURL); msg != "" {
		httputil.BadRequest(w, msg)
		return
	}
	var deps []Deployment
	if req.Deployments != nil {
		var ok bool
		if deps, ok = h.deploymentsFor(w, r, tenantID, provider, *req.Deployments); !ok {
			return
		}
	}
	// Only an Azure connection has deployments; for any other vendor the
	// (empty) list changes nothing.
	replace := req.Deployments != nil && provider == ProviderAzure
	if replace {
		inUse, err := h.queries.ListDeploymentsInUse(r.Context(), db.ListDeploymentsInUseParams{ConnectionID: id, TenantID: tenantID})
		if err != nil {
			httputil.ServerError(w, "check", "deployments in use")
			return
		}
		if gone := removedInUse(inUse, deps); gone != "" {
			httputil.FieldError(w, http.StatusConflict, "deployments",
				fmt.Sprintf("Deployment %q is used by an AI engine. Change the engine's model first.", gone))
			return
		}
	}
	if provider == ProviderLangdock && baseURL != cur.BaseUrl && !langdockHasVendorRoutes(baseURL) {
		// The models live engines run on this connection's keys.
		inUse, err := h.queries.ListDeploymentsInUse(r.Context(), db.ListDeploymentsInUseParams{ConnectionID: id, TenantID: tenantID})
		if err != nil {
			httputil.ServerError(w, "check", "models in use")
			return
		}
		if model := langdockVendorRouteModel(inUse); model != "" {
			httputil.FieldError(w, http.StatusConflict, "base_url",
				fmt.Sprintf("Model %q is used by an AI engine, and Langdock serves it in the EU and US regions only. Change the engine's model first.", model))
			return
		}
	}
	var conn db.AiConnection
	err = database.InTx(r.Context(), h.pool, func(_ pgx.Tx, q db.Querier) error {
		var err error
		conn, err = q.UpdateAIConnection(r.Context(), db.UpdateAIConnectionParams{
			ID: id, VendorID: cur.VendorID, Name: name, BaseUrl: baseURL,
		})
		if err != nil {
			return err
		}
		if baseURL != cur.BaseUrl {
			if err := q.ClearConnectionTokensRejected(r.Context(), db.ClearConnectionTokensRejectedParams{
				ConnectionID: id, TenantID: tenantID,
			}); err != nil {
				return err
			}
		}
		if !replace {
			return nil
		}
		return replaceDeployments(r.Context(), q, id, deps)
	})
	if err != nil {
		logging.Error(r.Context(), err, "updating an AI connection failed", "ai-connection-update-failed", logging.Provider(provider))
		httputil.ServerError(w, "update", "connection")
		return
	}
	if !replace {
		if deps, err = h.connectionDeployments(r.Context(), tenantID, id); err != nil {
			httputil.ServerError(w, "list", "deployments")
			return
		}
	}
	h.catalog.Forget(tenantID, provider)
	if replace {
		h.runEngineKeyAdded(r.Context(), tenantID, provider)
	}
	// token_count is what tells a caller whether this connection is live,
	// so it has to be the real number here — a hardcoded
	// zero would report an endpoint with keys as unusable.
	count, err := h.queries.CountTokensForConnection(r.Context(), id)
	if err != nil {
		httputil.ServerError(w, "count keys for", "connection")
		return
	}
	httputil.Data(w, connectionStatus{
		ID: conn.ID, Provider: provider, Name: conn.Name, BaseURL: conn.BaseUrl,
		TokenCount:  count,
		CreatedAt:   conn.CreatedAt.Time.Format(time.RFC3339),
		Deployments: sliceutil.NonNil(deps), Models: h.deploymentModels(r.Context(), tenantID, deps),
	})
}

// HandleDeleteConnection removes a connection, 409ing while tokens still hang
// off it (the FK refuses the delete too, so this is a clean message instead of a
// constraint violation).
func (h *Handler) HandleDeleteConnection(w http.ResponseWriter, r *http.Request) {
	provider := chi.URLParam(r, "provider")
	if !h.requireProvider(w, r, provider) {
		return
	}
	id, err := httputil.ParseID(r, "connectionID")
	if err != nil {
		httputil.BadRequest(w, "invalid connection ID")
		return
	}
	tenantID := auth.TenantIDFromContext(r.Context())
	cur, err := h.connectionFor(r, tenantID, id, provider)
	if err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	refs, err := h.queries.CountTokensForConnection(r.Context(), id)
	if err != nil {
		httputil.ServerError(w, "check references", "connection")
		return
	}
	if refs > 0 {
		httputil.Error(w, http.StatusConflict,
			fmt.Sprintf("cannot delete: %d API token(s) still use this connection", refs))
		return
	}
	if err := h.queries.DeleteAIConnection(r.Context(), db.DeleteAIConnectionParams{ID: id, VendorID: cur.VendorID}); err != nil {
		httputil.ServerError(w, "delete", "connection")
		return
	}
	httputil.NoContent(w)
}

// validateConnectionURL is ValidateBaseURL plus the Azure rule: an Azure
// connection has no public default, so it needs its resource's endpoint.
func validateConnectionURL(provider, baseURL string) string {
	if provider == ProviderAzure && !IsAzureEndpoint(baseURL) {
		return "Enter your Azure resource's endpoint, e.g. https://your-resource.openai.azure.com"
	}
	if provider == ProviderLangdock {
		return validateLangdockURL(baseURL)
	}
	return ValidateBaseURL(baseURL)
}

// deploymentsFor validates a deployment list for provider, answering the
// request when it fails. Only Azure lists deployments; for any other vendor a
// non-empty list is refused.
func (h *Handler) deploymentsFor(w http.ResponseWriter, r *http.Request, tenantID int64, provider string, in []Deployment) ([]Deployment, bool) {
	if provider != ProviderAzure {
		if len(in) > 0 {
			httputil.FieldError(w, http.StatusBadRequest, "deployments", "Only Azure connections list deployments.")
			return nil, false
		}
		return []Deployment{}, true
	}
	deps, msg, err := h.catalog.ValidateDeployments(r.Context(), tenantID, in)
	if err != nil {
		logging.Error(r.Context(), err, "checking deployments failed", "ai-deployments-check-failed",
			logging.Provider(provider))
		httputil.ServerError(w, "check", "deployments")
		return nil, false
	}
	if msg != "" {
		httputil.FieldError(w, http.StatusBadRequest, "deployments", msg)
		return nil, false
	}
	return deps, true
}

// removedInUse returns a deployment an AI engine runs that the new list drops,
// or "" when none.
func removedInUse(inUse []string, next []Deployment) string {
	keep := make(map[string]bool, len(next))
	for _, d := range next {
		keep[d.Name] = true
	}
	for _, name := range inUse {
		if !keep[name] {
			return name
		}
	}
	return ""
}

// replaceDeployments writes a connection's deployment list as a set, in the
// order given. The caller has checked the connection belongs to the tenant.
func replaceDeployments(ctx context.Context, q db.Querier, connectionID int64, deps []Deployment) error {
	if err := q.DeleteAIDeploymentsForConnection(ctx, connectionID); err != nil {
		return err
	}
	for i, d := range deps {
		if err := q.InsertAIDeployment(ctx, db.InsertAIDeploymentParams{
			ConnectionID: connectionID, Name: d.Name, BaseModel: d.BaseModel, SortOrder: int32(i),
		}); err != nil {
			return err
		}
	}
	return nil
}

// connectionDeployments is one connection's stored deployment list.
func (h *Handler) connectionDeployments(ctx context.Context, tenantID, connectionID int64) ([]Deployment, error) {
	rows, err := h.queries.ListAIDeployments(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	var out []Deployment
	for _, d := range rows {
		if d.ConnectionID == connectionID {
			out = append(out, Deployment{Name: d.Name, BaseModel: d.BaseModel})
		}
	}
	return out, nil
}

// engineDeploymentMissingOn returns a deployment a live AI engine runs on the
// key that the connection does not list, or "" when it lists them all.
func (h *Handler) engineDeploymentMissingOn(ctx context.Context, tenantID, tokenID, connectionID int64) (string, error) {
	models, err := h.queries.ListEngineModelsForToken(ctx, db.ListEngineModelsForTokenParams{TokenID: &tokenID, TenantID: tenantID})
	if err != nil {
		return "", err
	}
	deps, err := h.connectionDeployments(ctx, tenantID, connectionID)
	if err != nil {
		return "", err
	}
	return removedInUse(models, deps), nil
}
