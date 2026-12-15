package ai

import (
	"context"
	"encoding/json"

	"openloc/internal/logging"
)

// An engine row's stored settings. The batch limits are the host's; every
// other key is a model parameter, which the integration checks against the
// model and maps onto the vendor's request.

// Settings is a provider config's validated tunable parameters
// (ai_engine_rows.settings). Nil is the common case and means "provider defaults".
type Settings map[string]any

// ParseSettings decodes a settings jsonb column. Unparseable JSON yields nil
// rather than an error: a corrupt settings blob must not stop a file from being
// translated, and the request is still valid without it.
func ParseSettings(ctx context.Context, raw []byte) Settings {
	if len(raw) == 0 {
		return nil
	}
	var s Settings
	if err := json.Unmarshal(raw, &s); err != nil {
		logging.Warn(ctx, err, "ignoring unparseable provider settings", "ai-settings-unparseable")
		return nil
	}
	return s
}

// batchOnly is the host's batch limits of the settings.
func (s Settings) batchOnly() map[string]any {
	out := map[string]any{}
	for _, k := range []string{ParamKeyBatchSegments, ParamKeyBatchChars} {
		if v, ok := s[k]; ok {
			out[k] = v
		}
	}
	return out
}

// wire is the settings without the host's batch limits: the model
// parameters the integration gets. Nil when none is left.
func (s Settings) wire() map[string]any {
	var out map[string]any
	for k, v := range s {
		if k == ParamKeyBatchSegments || k == ParamKeyBatchChars {
			continue
		}
		if out == nil {
			out = make(map[string]any, len(s))
		}
		out[k] = v
	}
	return out
}
