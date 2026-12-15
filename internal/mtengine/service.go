package mtengine

import (
	"context"
	"fmt"
	"strings"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/mtdefaults"
)

// Transport-free create, update and delete, shared by the REST handler and the
// MCP tools. Caller mistakes come back as httputil.ClientError, an in-use
// refusal as httputil.ConflictError, and an id outside the tenant as
// pgx.ErrNoRows.

// CreateInput is a new engine. Enabled nil means true: creating an engine
// implies you want to use it.
type CreateInput struct {
	Name       string
	EngineType string
	Enabled    *bool
	// TokenID is the provider key the engine spends. Required for a provider
	// type, refused for a deployment-supplied one.
	TokenID  *int64
	Settings map[string]any
}

// Create validates and inserts an engine.
//
// The type must be an installed MT integration, and its manifest decides the
// rest: whether a key is needed and which options are valid. The endpoint is
// never an input. A key-backed type reaches its provider through the key's
// connection, so its own column stays nil. A deployment-supplied type takes
// the endpoint this deployment supplies, and a type the deployment does not
// supply cannot be built at all.
func Create(ctx context.Context, q db.Querier, tenantID int64, in CreateInput) (db.MtEngine, error) {
	name := strings.TrimSpace(in.Name)
	engineType := strings.TrimSpace(in.EngineType)
	if name == "" || engineType == "" {
		return db.MtEngine{}, httputil.NewClientError("name and engine_type are required")
	}
	types, err := LoadTypes(ctx, q, tenantID)
	if err != nil {
		return db.MtEngine{}, err
	}
	typ, msg := types.buildable(engineType)
	if msg != "" {
		return db.MtEngine{}, httputil.NewClientError(msg)
	}
	if msg := checkToken(ctx, q, tenantID, types, typ, in.TokenID); msg != "" {
		return db.MtEngine{}, httputil.NewClientError(msg)
	}
	if msg := typ.validateSettings(in.Settings); msg != "" {
		return db.MtEngine{}, httputil.NewClientError(msg)
	}
	settings, err := encodeSettings(in.Settings)
	if err != nil {
		return db.MtEngine{}, httputil.NewClientError("settings must be a JSON object")
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	// No api_key: a provider engine authenticates with the key it names. The
	// column is only set on deployment rows.
	return q.CreateMTEngine(ctx, db.CreateMTEngineParams{
		Name:       name,
		EngineType: engineType,
		ApiKey:     nil,
		ApiUrl:     typ.url,
		Enabled:    enabled,
		TenantID:   tenantID,
		TokenID:    in.TokenID,
		Settings:   settings,
	})
}

// UpdateInput is a partial edit: a nil field keeps the stored value. Settings,
// when non-nil, replaces the stored options wholesale.
type UpdateInput struct {
	Name       *string
	EngineType *string
	Enabled    *bool
	TokenID    *int64
	Settings   map[string]any
}

// Update applies a partial edit.
//
// The endpoint follows the TYPE and changes only on a type change, to the one
// this deployment supplies for the new type: a token-less
// engine is where the pipeline posts the tenant's segments, so it can never
// come from the caller. Key and options are checked against the type the row
// will have after the edit.
func Update(ctx context.Context, q db.Querier, tenantID, id int64, in UpdateInput) (db.MtEngine, error) {
	params, err := PrepareUpdate(ctx, q, tenantID, id, in)
	if err != nil {
		return db.MtEngine{}, err
	}
	return q.UpdateMTEngine(ctx, params)
}

// PrepareUpdate validates an edit and returns the row it would write, without
// writing it.
func PrepareUpdate(ctx context.Context, q db.Querier, tenantID, id int64, in UpdateInput) (db.UpdateMTEngineParams, error) {
	fail := func(msg string) (db.UpdateMTEngineParams, error) {
		return db.UpdateMTEngineParams{}, httputil.NewClientError(msg)
	}
	current, err := q.GetMTEngine(ctx, db.GetMTEngineParams{ID: id, TenantID: tenantID})
	if err != nil {
		return db.UpdateMTEngineParams{}, err
	}

	name := current.Name
	if in.Name != nil {
		trimmed := strings.TrimSpace(*in.Name)
		if trimmed == "" {
			return fail("name must not be empty")
		}
		name = trimmed
	}
	types, err := LoadTypes(ctx, q, tenantID)
	if err != nil {
		return db.UpdateMTEngineParams{}, err
	}
	// A row keeps the endpoint it was created with while its type stands, so a
	// later change of the deployment's address neither heals nor moves it. A new type must be
	// one a user may build now, and takes its endpoint.
	typ, msg := types.installed(current.EngineType)
	apiURL := current.ApiUrl
	changesType := in.EngineType != nil && *in.EngineType != current.EngineType
	if changesType {
		typ, msg = types.buildable(*in.EngineType)
		apiURL = typ.url
	}
	// A type with no integration in OpenLoc cannot run, and off is the state
	// its routers warn about. Checked first, so the editor's whole form gets
	// this answer too.
	switchesOn := in.Enabled != nil && *in.Enabled && !current.Enabled
	if switchesOn && !changesType && mtdefaults.NoIntegration(current.EngineType) {
		return fail("OpenLoc has no integration for this engine's provider, so it cannot be switched on. Choose another engine in the MT routers that use it.")
	}
	// An engine whose integration is gone can still be renamed or switched
	// off; its key and options need the integration's manifest.
	keepsRest := !changesType && in.TokenID == nil && in.Settings == nil
	if msg != "" && !keepsRest {
		return fail(msg)
	}
	if msg != "" {
		typ.EngineType = current.EngineType
	}

	tokenID := current.TokenID
	if in.TokenID != nil {
		tokenID = in.TokenID
	}
	settingsMap := DecodeSettings(current.Settings)
	if in.Settings != nil {
		settingsMap = in.Settings
	}
	if msg == "" {
		if msg := checkToken(ctx, q, tenantID, types, typ, tokenID); msg != "" {
			return fail(msg)
		}
		if msg := typ.validateSettings(settingsMap); msg != "" {
			return fail(msg)
		}
	}
	settings, err := encodeSettings(settingsMap)
	if err != nil {
		return fail("settings must be a JSON object")
	}
	enabled := current.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}

	return db.UpdateMTEngineParams{
		ID:         id,
		Name:       name,
		EngineType: typ.EngineType,
		ApiKey:     current.ApiKey,
		ApiUrl:     apiURL,
		Enabled:    enabled,
		TenantID:   tenantID,
		TokenID:    tokenID,
		Settings:   settings,
	}, nil
}

// CheckDelete returns the engine when it may be deleted: refused with
// httputil.ConflictError while any live MT router still routes to it, since
// the router FKs cascade and deleting anyway would silently drop routes.
func CheckDelete(ctx context.Context, q db.Querier, tenantID, id int64) (db.MtEngine, error) {
	engine, err := q.GetMTEngine(ctx, db.GetMTEngineParams{ID: id, TenantID: tenantID})
	if err != nil {
		return db.MtEngine{}, err
	}
	refs, err := q.CountMTEngineReferences(ctx, id)
	if err != nil {
		return db.MtEngine{}, fmt.Errorf("count MT engine references: %w", err)
	}
	if refs > 0 {
		return db.MtEngine{}, httputil.NewConflictError(fmt.Sprintf("cannot delete: %d MT router(s) still use this MT engine", refs))
	}
	return engine, nil
}

// Delete soft-deletes an engine after CheckDelete.
func Delete(ctx context.Context, q db.Querier, tenantID, id int64) error {
	if _, err := CheckDelete(ctx, q, tenantID, id); err != nil {
		return err
	}
	return q.SoftDeleteMTEngine(ctx, db.SoftDeleteMTEngineParams{ID: id, TenantID: tenantID})
}

// checkToken validates the key an engine wants to spend: present when the type
// needs one, absent when it does not, owned by this tenant, and issued by the
// provider the engine calls. A key from the wrong provider would pass every
// other check and then fail every translation. Returns a client-safe message,
// "" when fine.
func checkToken(ctx context.Context, q db.Querier, tenantID int64, types Types, typ Type, tokenID *int64) string {
	if !typ.NeedsToken {
		if tokenID != nil {
			return typ.Name + " is provided by this deployment and takes no key"
		}
		return ""
	}
	if tokenID == nil {
		return "choose the " + typ.Name + " key this engine should use"
	}
	tok, err := q.GetEngineVendorToken(ctx, db.GetEngineVendorTokenParams{ID: *tokenID, TenantID: tenantID})
	if err != nil {
		return "that key does not exist"
	}
	if tok.Provider != typ.EngineType {
		return "that key is for " + types.Name(tok.Provider) + ", not " + typ.Name
	}
	return ""
}
