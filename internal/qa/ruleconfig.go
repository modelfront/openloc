package qa

import (
	"bytes"
	"context"
	"encoding/json"

	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// validateRuleConfig checks a built-in rule's config for saving and returns
// it with every field spelled out: a field the client leaves out keeps its
// default. Unknown fields are a client error.
func validateRuleConfig[T any](checkType string, raw []byte, cfg T) ([]byte, error) {
	if len(bytes.TrimSpace(raw)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&cfg); err != nil {
			return nil, httputil.NewClientError(checkType + " config: " + err.Error())
		}
	}
	return json.Marshal(cfg)
}

// readRuleConfig reads a built-in rule's stored config over its defaults. A
// config that does not parse means the defaults, logged under action.
func readRuleConfig[T any](ctx context.Context, checkType string, raw []byte, defaults T, action string) T {
	if len(bytes.TrimSpace(raw)) == 0 {
		return defaults
	}
	cfg := defaults
	if err := json.Unmarshal(raw, &cfg); err != nil {
		logging.Warn(ctx, err, checkType+" config malformed; using defaults", action)
		return defaults
	}
	return cfg
}
