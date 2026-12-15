package mtengine

import (
	"context"
	"fmt"

	"openloc/internal/ai"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/mtdefaults"
	"openloc/pkg/extsdk"
)

// Type is one MT engine type an organization can build: an installed
// integration with the mt_engine capability, described by its manifest.
// The options are the manifest's mt.options, stored on mt_engines.settings
// and passed to the integration as the call's options.
type Type struct {
	EngineType string `json:"engine_type"`
	Name       string `json:"name"`
	// NeedsToken: the manifest declares a token, a key from Integrations.
	NeedsToken bool          `json:"needs_token"`
	Params     []ai.ParamDef `json:"params"`
	// deployment: the integration's base_url is the deployment's.
	deployment bool
	// supplied: this deployment supplies the type now, at url.
	supplied bool
	url      *string
}

// Types are the MT engine types installed for an organization.
type Types []Type

// LoadTypes reads the MT engine types installed for tenantID. A type whose
// base_url the deployment sets is buildable only while mtdefaults supplies
// it: a production server supplies no mock.
func LoadTypes(ctx context.Context, q db.Querier, tenantID int64) (Types, error) {
	installed, err := extension.MTTypes(ctx, q, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list MT integrations: %w", err)
	}
	supplied := map[string]*string{}
	for _, s := range mtdefaults.Available() {
		supplied[s.EngineType] = s.ApiUrl
	}
	out := make(Types, 0, len(installed))
	for _, i := range installed {
		var options []extsdk.ParamDef
		if i.Manifest.MT != nil {
			options = i.Manifest.MT.Options
		}
		t := Type{
			EngineType: i.EngineType, Name: i.Manifest.Name,
			NeedsToken: extension.HasSetting(i.Manifest, extsdk.SettingToken),
			Params:     ai.ParamsFrom(options),
			deployment: extension.DeploymentAddress(i.Manifest),
		}
		if t.deployment {
			t.url, t.supplied = supplied[t.EngineType]
		}
		out = append(out, t)
	}
	return out, nil
}

// Buildable is what a user may build here: every installed type but a
// deployment one this deployment does not supply.
func (ts Types) Buildable() []Type {
	out := []Type{}
	for _, t := range ts {
		if !t.deployment || t.supplied {
			out = append(out, t)
		}
	}
	return out
}

// Find returns the installed type engineType.
func (ts Types) Find(engineType string) (Type, bool) {
	for _, t := range ts {
		if t.EngineType == engineType {
			return t, true
		}
	}
	return Type{}, false
}

// Name names an engine type in the user's vocabulary: its integration's
// name, or the raw type when no integration of that id is installed.
func (ts Types) Name(engineType string) string {
	if t, ok := ts.Find(engineType); ok && t.Name != "" {
		return t.Name
	}
	return engineType
}

// installed returns the installed type, or a client-safe refusal.
func (ts Types) installed(engineType string) (Type, string) {
	t, ok := ts.Find(engineType)
	if !ok {
		return Type{}, fmt.Sprintf("no installed integration provides the MT engine type %q", engineType)
	}
	return t, ""
}

// buildable returns the type when a user may build it here, or a
// client-safe refusal.
func (ts Types) buildable(engineType string) (Type, string) {
	t, msg := ts.installed(engineType)
	if msg == "" && t.deployment && !t.supplied {
		msg = t.Name + " is not available on this deployment"
	}
	return t, msg
}

// validateSettings checks an engine's stored options against the type's.
// Returns a client-safe message; "" means valid.
func (t Type) validateSettings(cfg map[string]any) string {
	return ai.ValidateParams(t.Params, cfg, t.Name+" engine")
}

// NeedsKey reports whether an engine row of this type is broken without a
// key: a pre-installed integration's type, except the ones a deployment
// supplies with their endpoint and credential. It reads no manifest, so the
// list, the routers and the pipeline judge a row alike. An organization's
// own integration is left out: its keys go when it is removed, and the run
// then names the missing integration, which is the thing to fix.
func NeedsKey(engineType string) bool {
	_, own := extension.IDFromProvider(engineType)
	return !own && !mtdefaults.Supplies(engineType)
}
