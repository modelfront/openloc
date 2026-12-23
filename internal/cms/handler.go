package cms

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/sliceutil"
)

// Handler serves /api/integrations. Reading and Sync now are for managers;
// creating, editing and removing a connection is owner/admin, since it
// holds an access token (gated in api.go).
type Handler struct{ svc *Service }

// NewHandler returns the HTTP handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// connectionResponse is a connection as the client sees it: never the
// token or the license key, only whether there is one, and the token's last
// four characters.
type connectionResponse struct {
	ID                  int64             `json:"id"`
	ExtID               string            `json:"ext_id"`
	Name                string            `json:"name"`
	HasToken            bool              `json:"has_token"`
	KeyLast4            string            `json:"key_last4"`
	HasLicenseKey       bool              `json:"has_license_key"`
	BaseURL             string            `json:"base_url"`
	Config              map[string]string `json:"config"`
	TemplateID          *int64            `json:"template_id"`
	SourceLanguage      string            `json:"source_language"`
	TargetLanguages     []string          `json:"target_languages"`
	SyncIntervalMinutes int32             `json:"sync_interval_minutes"`
	NextSyncAt          *string           `json:"next_sync_at"`
	LastSyncAt          *string           `json:"last_sync_at"`
	LastError           string            `json:"last_error"`
	// AuthKind is "key" (a pasted secret) or "sign_in"; SignInLost says the
	// vendor no longer accepts the sign-in, so it must be made again.
	AuthKind   string `json:"auth_kind"`
	SignInLost bool   `json:"sign_in_lost"`
	// Available is false when the connection's connector is not installed;
	// it then neither syncs nor delivers.
	Available bool   `json:"available"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type runResponse struct {
	ID             int64     `json:"id"`
	Kind           string    `json:"kind"`
	Status         string    `json:"status"`
	ItemsSeen      int32     `json:"items_seen"`
	ItemsChanged   int32     `json:"items_changed"`
	Skipped        []Skipped `json:"skipped"`
	ProjectID      *int64    `json:"project_id"`
	TargetLanguage string    `json:"target_language"`
	ExternalURL    string    `json:"external_url"`
	Error          string    `json:"error"`
	StartedAt      string    `json:"started_at"`
	FinishedAt     *string   `json:"finished_at"`
}

type itemResponse struct {
	ID       int64  `json:"id"`
	Path     string `json:"path"`
	Version  string `json:"version"`
	FileID   *int64 `json:"file_id"`
	SyncedAt string `json:"synced_at"`
}

func connectionOf(c db.CmsConnection, available bool) (connectionResponse, error) {
	config := map[string]string{}
	if err := json.Unmarshal(c.Config, &config); err != nil {
		return connectionResponse{}, err
	}
	return connectionResponse{
		ID: c.ID, ExtID: c.ExtID, Name: c.Name, HasToken: c.TokenEncrypted != "", KeyLast4: c.KeyLast4,
		HasLicenseKey: c.LicenseKeyEncrypted != nil, BaseURL: c.BaseUrl, Config: config, TemplateID: c.TemplateID, SourceLanguage: c.SourceLanguage,
		TargetLanguages: c.TargetLanguages, SyncIntervalMinutes: c.SyncIntervalMinutes,
		NextSyncAt: timeOrNil(c.NextSyncAt), LastSyncAt: timeOrNil(c.LastSyncAt), LastError: c.LastError,
		AuthKind: c.AuthKind, SignInLost: c.SignInLostAt.Valid, Available: available, CreatedAt: c.CreatedAt.Time.Format(time.RFC3339), UpdatedAt: c.UpdatedAt.Time.Format(time.RFC3339),
	}, nil
}

func runOf(r db.CmsRun) runResponse {
	var skipped []Skipped
	if err := json.Unmarshal(r.Skipped, &skipped); err != nil {
		skipped = nil
	}
	return runResponse{
		ID: r.ID, Kind: r.Kind, Status: r.Status, ItemsSeen: r.ItemsSeen, ItemsChanged: r.ItemsChanged,
		Skipped: sliceutil.NonNil(skipped), ProjectID: r.ProjectID, TargetLanguage: r.TargetLanguage,
		ExternalURL: r.ExternalUrl, Error: r.Error, StartedAt: r.StartedAt.Time.Format(time.RFC3339),
		FinishedAt: timeOrNil(r.FinishedAt),
	}
}

func timeOrNil(t pgtype.Timestamptz) *string {
	if !t.Valid {
		return nil
	}
	s := t.Time.Format(time.RFC3339)
	return &s
}

// connectorResponse is an installed connector as the connection form needs
// it.
type connectorResponse struct {
	extension.Response
	// NeedsBaseURL: a key connection must set the address.
	NeedsBaseURL bool `json:"needs_base_url"`
	// SignIn is absent when this server offers no sign-in for the connector.
	SignIn *SignInOffer `json:"sign_in,omitempty"`
}

// HandleConnectors is GET /api/integrations/connectors: the installed
// content connectors, with the fields a connection needs.
func (h *Handler) HandleConnectors(w http.ResponseWriter, r *http.Request) {
	tenantID := auth.TenantIDFromContext(r.Context())
	list, err := h.svc.Connectors(r.Context(), tenantID)
	var resps []extension.Response
	if err == nil {
		resps, err = h.svc.ext.Responses(r.Context(), tenantID, list)
	}
	if h.failed(w, r, err, "list", "connectors") {
		return
	}
	out := make([]connectorResponse, len(resps))
	for i, resp := range resps {
		out[i] = connectorResponse{Response: resp, NeedsBaseURL: needsBaseURL(list[i].Manifest), SignIn: h.svc.SignInOffer(list[i])}
	}
	httputil.Data(w, out)
}

// HandleList is GET /api/integrations/connections.
func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	tenantID := auth.TenantIDFromContext(r.Context())
	conns, err := h.svc.q.ListCMSConnections(r.Context(), tenantID)
	if h.failed(w, r, err, "list", "connections") {
		return
	}
	installed, err := h.installed(r)
	if h.failed(w, r, err, "list", "connections") {
		return
	}
	out := make([]connectionResponse, 0, len(conns))
	for _, c := range conns {
		resp, err := connectionOf(c, installed[c.ExtID])
		if h.failed(w, r, err, "list", "connections") {
			return
		}
		out = append(out, resp)
	}
	httputil.Data(w, out)
}

// HandleGet is GET /api/integrations/connections/{id}.
func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	c, ok := h.connection(w, r)
	if !ok {
		return
	}
	h.writeConnection(w, r, c, http.StatusOK)
}

// HandleCreate is POST /api/integrations/connections.
func (h *Handler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	var in ConnectionInput
	if err := httputil.Decode(r, &in); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	ctx := r.Context()
	c, err := h.svc.Create(ctx, auth.TenantIDFromContext(ctx), auth.UserIDFromContext(ctx), in)
	if h.failed(w, r, err, "create", "connection") {
		return
	}
	h.writeConnection(w, r, c, http.StatusCreated)
}

// HandleUpdate is PATCH /api/integrations/connections/{id}. The body is the
// whole connection; an empty token keeps the saved one.
func (h *Handler) HandleUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "connectionID")
	if err != nil {
		httputil.BadRequest(w, "invalid connection id")
		return
	}
	var in ConnectionInput
	if err := httputil.Decode(r, &in); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	ctx := r.Context()
	c, err := h.svc.Update(ctx, auth.TenantIDFromContext(ctx), auth.UserIDFromContext(ctx), id, in)
	if h.failed(w, r, err, "update", "connection") {
		return
	}
	h.writeConnection(w, r, c, http.StatusOK)
}

// HandleDelete is DELETE /api/integrations/connections/{id}.
func (h *Handler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "connectionID")
	if err != nil {
		httputil.BadRequest(w, "invalid connection id")
		return
	}
	if h.failed(w, r, h.svc.Delete(r.Context(), auth.TenantIDFromContext(r.Context()), id), "delete", "connection") {
		return
	}
	httputil.NoContent(w)
}

// HandleSync is POST /api/integrations/connections/{id}/sync: Sync now. An
// optional body {"all": true} is Sync all files again.
func (h *Handler) HandleSync(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "connectionID")
	if err != nil {
		httputil.BadRequest(w, "invalid connection id")
		return
	}
	var req struct {
		All bool `json:"all"`
	}
	if err := httputil.Decode(r, &req); err != nil && !errors.Is(err, io.EOF) {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	ctx := r.Context()
	err = h.svc.RequestSync(ctx, auth.TenantIDFromContext(ctx), id, auth.UserIDFromContext(ctx), req.All)
	if errors.Is(err, ErrSyncQueued) {
		httputil.Error(w, http.StatusConflict, "A sync of this connection is already running.")
		return
	}
	if h.failed(w, r, err, "sync", "connection") {
		return
	}
	httputil.JSON(w, http.StatusAccepted, map[string]any{"data": map[string]string{"status": "queued"}})
}

// HandleItems is GET /api/integrations/connections/{id}/items, a page of
// the items taken in so far.
func (h *Handler) HandleItems(w http.ResponseWriter, r *http.Request) {
	c, ok := h.connection(w, r)
	if !ok {
		return
	}
	page := httputil.ParseCursor(r, 200)
	rows, err := h.svc.q.ListCMSItems(r.Context(), db.ListCMSItemsParams{
		TenantID: c.TenantID, ConnectionID: c.ID, Cursor: page.Cursor, MaxRows: page.Limit + 1,
	})
	if h.failed(w, r, err, "list", "items") {
		return
	}
	hasMore := len(rows) > int(page.Limit)
	if hasMore {
		rows = rows[:page.Limit]
	}
	out := make([]itemResponse, 0, len(rows))
	var next int64
	for _, it := range rows {
		out = append(out, itemResponse{ID: it.ID, Path: it.Path, Version: it.Version, FileID: it.FileID,
			SyncedAt: it.SyncedAt.Time.Format(time.RFC3339)})
		next = it.ID
	}
	httputil.Paginated(w, out, next, hasMore, -1)
}

// HandleRuns is GET /api/integrations/connections/{id}/runs, newest first.
func (h *Handler) HandleRuns(w http.ResponseWriter, r *http.Request) {
	c, ok := h.connection(w, r)
	if !ok {
		return
	}
	page := httputil.ParseCursor(r, 100)
	rows, err := h.svc.q.ListCMSRuns(r.Context(), db.ListCMSRunsParams{
		TenantID: c.TenantID, ConnectionID: c.ID, Cursor: page.Cursor, MaxRows: page.Limit + 1,
	})
	if h.failed(w, r, err, "list", "runs") {
		return
	}
	hasMore := len(rows) > int(page.Limit)
	if hasMore {
		rows = rows[:page.Limit]
	}
	out := make([]runResponse, 0, len(rows))
	var next int64
	for _, run := range rows {
		out = append(out, runOf(run))
		next = run.ID
	}
	httputil.Paginated(w, out, next, hasMore, -1)
}

// connection loads the {connectionID} connection of the caller's tenant;
// another tenant's id is a 404.
func (h *Handler) connection(w http.ResponseWriter, r *http.Request) (db.CmsConnection, bool) {
	id, err := httputil.ParseID(r, "connectionID")
	if err != nil {
		httputil.BadRequest(w, "invalid connection id")
		return db.CmsConnection{}, false
	}
	c, err := h.svc.Get(r.Context(), auth.TenantIDFromContext(r.Context()), id)
	if h.failed(w, r, err, "get", "connection") {
		return db.CmsConnection{}, false
	}
	return c, true
}

func (h *Handler) writeConnection(w http.ResponseWriter, r *http.Request, c db.CmsConnection, status int) {
	installed, err := h.installed(r)
	if h.failed(w, r, err, "get", "connection") {
		return
	}
	resp, err := connectionOf(c, installed[c.ExtID])
	if h.failed(w, r, err, "get", "connection") {
		return
	}
	httputil.JSON(w, status, map[string]any{"data": resp})
}

// installed is the set of installed connector ids.
func (h *Handler) installed(r *http.Request) (map[string]bool, error) {
	list, err := h.svc.Connectors(r.Context(), auth.TenantIDFromContext(r.Context()))
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(list))
	for _, i := range list {
		out[i.Row.ExtID] = true
	}
	return out, nil
}

// failed answers err and reports whether there was one: the admin's own
// mistake as 400 on its field, a missing connection as 404, anything else
// logged and 500.
func (h *Handler) failed(w http.ResponseWriter, r *http.Request, err error, verb, resource string) bool {
	if err == nil {
		return false
	}
	var ie *InputError
	switch {
	case errors.As(err, &ie):
		httputil.FieldError(w, http.StatusBadRequest, ie.Field, ie.Msg)
	case errors.Is(err, ErrNotFound):
		httputil.NotFound(w, "connection")
	default:
		logging.Error(r.Context(), err, "content connection request failed", "cms-request-failed",
			logging.Label("verb", verb), logging.Label("resource", resource))
		httputil.ServerError(w, verb, resource)
	}
	return true
}
