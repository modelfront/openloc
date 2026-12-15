package qa

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"openloc/internal/httputil"
)

// ScopeOrigins are the origins a scope can leave out, in display order, with
// their labels. They are the values qa_scope_origin returns.
var ScopeOrigins = []scopeValue{
	{"ice", "ICE"},
	{"exact_tm", "100% TM"},
	{"fuzzy_tm", "fuzzy TM"},
	{"mt", "MT"},
	{"human", "human"},
	{"file_import", "file import"},
}

// ScopeStatuses are the statuses a scope can leave out, in display order,
// with their labels. They are the values qa_scope_status returns.
var ScopeStatuses = []scopeValue{
	{"untranslated", "untranslated"},
	{"draft", "draft"},
	{"confirmed", "confirmed"},
}

type scopeValue struct{ key, label string }

func scopeKeys(vs []scopeValue) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = v.key
	}
	return out
}

// normalized checks the scope and returns it with its lists deduplicated and
// in display order. A scope that leaves out every origin or every status would
// check nothing, so it is refused.
func (sc Scope) normalized() (Scope, error) {
	origins, err := normalizeScopeList("exclude_origins", sc.ExcludeOrigins, ScopeOrigins)
	if err != nil {
		return Scope{}, err
	}
	statuses, err := normalizeScopeList("exclude_statuses", sc.ExcludeStatuses, ScopeStatuses)
	if err != nil {
		return Scope{}, err
	}
	return Scope{ExcludeLocked: sc.ExcludeLocked, ExcludeOrigins: origins, ExcludeStatuses: statuses}, nil
}

func normalizeScopeList(field string, in []string, allowed []scopeValue) ([]string, error) {
	seen := make(map[string]bool, len(in))
	for _, v := range in {
		if !slices.Contains(scopeKeys(allowed), v) {
			return nil, httputil.NewClientError(fmt.Sprintf("%s: unknown value %q (allowed: %s)",
				field, v, strings.Join(scopeKeys(allowed), ", ")))
		}
		seen[v] = true
	}
	if len(seen) == len(allowed) {
		return nil, httputil.NewClientError(fmt.Sprintf("%s: leaving out every value would check no segment", field))
	}
	out := []string{}
	for _, v := range allowed {
		if seen[v.key] {
			out = append(out, v.key)
		}
	}
	return out, nil
}

// ParseScope reads and checks a stored or sent scope. Empty input is the
// default scope.
func ParseScope(raw []byte) (Scope, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return Scope{}.normalized()
	}
	var sc Scope
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&sc); err != nil {
		return Scope{}, httputil.NewClientError("scope: must be an object with exclude_locked, exclude_origins and exclude_statuses")
	}
	return sc.normalized()
}

// JSON is the scope as it is stored and sent to qa_in_scope.
func (sc Scope) JSON() []byte {
	n, err := sc.normalized()
	if err != nil {
		// Only a checked scope reaches the database; fall back to everything.
		n = Scope{ExcludeOrigins: []string{}, ExcludeStatuses: []string{}}
	}
	b, _ := json.Marshal(n) // a struct of bools and strings always marshals
	return b
}

// IsDefault reports whether the scope leaves out nothing.
func (sc Scope) IsDefault() bool {
	return !sc.ExcludeLocked && len(sc.ExcludeOrigins) == 0 && len(sc.ExcludeStatuses) == 0
}

// Label names what the scope leaves out, for a report: "locked, ICE, draft".
// The default scope has no label.
func (sc Scope) Label() string {
	var parts []string
	if sc.ExcludeLocked {
		parts = append(parts, "locked")
	}
	for _, list := range []struct {
		keys []string
		vals []scopeValue
	}{{sc.ExcludeOrigins, ScopeOrigins}, {sc.ExcludeStatuses, ScopeStatuses}} {
		for _, v := range list.vals {
			if slices.Contains(list.keys, v.key) {
				parts = append(parts, v.label)
			}
		}
	}
	return strings.Join(parts, ", ")
}
