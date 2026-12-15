package extension

import (
	"fmt"
	"math"
	"slices"
	"sort"

	"openloc/pkg/extsdk"
)

// CheckParams checks saved values against their definitions: every key is
// defined and every value has its type and range. A null value is not set.
func CheckParams(defs []extsdk.ParamDef, values map[string]any) error {
	byKey := make(map[string]extsdk.ParamDef, len(defs))
	for _, d := range defs {
		byKey[d.Key] = d
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := values[k]
		if v == nil {
			continue
		}
		d, ok := byKey[k]
		if !ok {
			return fmt.Errorf("option %q is not defined", k)
		}
		if err := checkParam(d, v); err != nil {
			return fmt.Errorf("option %q %w", k, err)
		}
	}
	return nil
}

func checkParam(d extsdk.ParamDef, v any) error {
	switch d.Type {
	case extsdk.ParamBoolean:
		if _, ok := v.(bool); !ok {
			return fmt.Errorf("must be true or false")
		}
	case extsdk.ParamString:
		if _, ok := v.(string); !ok {
			return fmt.Errorf("must be text")
		}
	case extsdk.ParamEnum:
		s, ok := v.(string)
		if !ok || !slices.ContainsFunc(d.Options, func(o extsdk.ParamOption) bool { return o.Value == s }) {
			return fmt.Errorf("must be one of its options")
		}
	case extsdk.ParamNumber, extsdk.ParamInteger:
		n, ok := number(v)
		if !ok {
			return fmt.Errorf("must be a number")
		}
		if d.Type == extsdk.ParamInteger && n != math.Trunc(n) {
			return fmt.Errorf("must be a whole number")
		}
		if (d.Min != nil && n < *d.Min) || (d.Max != nil && n > *d.Max) {
			return fmt.Errorf("is out of range")
		}
	default:
		return fmt.Errorf("has unknown type %q", d.Type)
	}
	return nil
}

// number reads a JSON number, as encoding/json or a Go caller gives it.
func number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, !math.IsNaN(n) && !math.IsInf(n, 0)
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}
