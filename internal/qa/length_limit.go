package qa

import (
	"context"
	"encoding/json"
	"fmt"
	"math"

	"openloc/internal/httputil"
	"openloc/internal/inlinetag"
)

// LengthLimitCheckType is the rule that reports a target longer than its
// segment's limit: the limit the file gives the segment, else the rule's own
// fixed limit. A segment with neither is not checked.
const LengthLimitCheckType = "length_limit"

// LengthLimitConfig is the length_limit rule's config.
type LengthLimitConfig struct {
	// MaxLength is the limit, in characters, of a segment whose file gives
	// none; 0 leaves such a segment unchecked.
	MaxLength int `json:"max_length"`
}

// ValidateLengthLimitConfig checks a length_limit config for saving and
// returns it with its limit spelled out. Unknown fields and a limit below 0
// are a client error.
func ValidateLengthLimitConfig(raw []byte) ([]byte, error) {
	out, err := validateRuleConfig(LengthLimitCheckType, raw, LengthLimitConfig{})
	if err != nil {
		return nil, err
	}
	var cfg LengthLimitConfig
	if err := json.Unmarshal(out, &cfg); err != nil {
		return nil, fmt.Errorf("%s config: %w", LengthLimitCheckType, err)
	}
	if cfg.MaxLength < 0 || cfg.MaxLength > math.MaxInt32 {
		return nil, httputil.NewClientError(fmt.Sprintf("%s config: max_length must be a whole number from 0 (no fixed limit) to %d", LengthLimitCheckType, math.MaxInt32))
	}
	return out, nil
}

// checkLengthLimit reports a target with more characters (inlinetag.Length)
// than its limit: the segment's own from the file when it has one, else the
// rule's fixed limit.
func checkLengthLimit(ctx context.Context, p CheckAllParams, severity string) *Issue {
	limit := p.MaxLength
	if limit <= 0 {
		limit = readRuleConfig(ctx, LengthLimitCheckType, p.RuleConfigs[LengthLimitCheckType], LengthLimitConfig{}, "qa.length_limit_config_malformed").MaxLength
	}
	if limit <= 0 {
		return nil
	}
	length := inlinetag.Length(p.Target, p.TargetRichText)
	if length <= limit {
		return nil
	}
	return &Issue{
		CheckType: LengthLimitCheckType,
		Severity:  severity,
		Message:   fmt.Sprintf("Target has %d characters; the limit is %d", length, limit),
	}
}
