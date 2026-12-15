package stepdef

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Scope is what a step does with each segment type: the types its AI run
// leaves out (AI and hybrid steps only), and the types it approves or locks
// when it starts. The zero Scope takes every type and approves or locks
// nothing. The types are the values step_scope_type returns. Confirmed says
// what the AI run does with confirmed segments (AI and hybrid steps only).
type Scope struct {
	ExcludeTypes []string `json:"exclude_types,omitempty"`
	ApproveTypes []string `json:"approve_types,omitempty"`
	LockTypes    []string `json:"lock_types,omitempty"`
	Confirmed    string   `json:"confirmed,omitempty"`
}

// What an AI run does with a confirmed (approved or auto-approved) segment
// of a type in scope. Empty (ConfirmedSkip) leaves it out. Score sends it
// and keeps its text and status: the score and the AI's comment, with any
// text the AI suggests, are all it gets. Rewrite treats it like a segment
// waiting for review. A locked segment is never sent, and a step's task
// sends a confirmed segment once.
const (
	ConfirmedSkip    = ""
	ConfirmedScore   = "score"
	ConfirmedRewrite = "rewrite"
)

// ScopeTypes are the segment types, in display order.
var ScopeTypes = []string{"untranslated", "mt", "fuzzy_tm", "exact_tm", "ice", "file_import", "human"}

// TypeUntranslated has no text, so it cannot be approved or locked.
const TypeUntranslated = "untranslated"

// ScopeHuman is the segment type of text a person wrote, edited or
// confirmed. A new AI step leaves it out.
const ScopeHuman = "human"

// DefaultScope is the scope of a new library step of stepType: an AI step
// leaves out people's text; nothing is approved or locked.
func DefaultScope(stepType string) Scope {
	if RunsAI(stepType) {
		return Scope{ExcludeTypes: []string{ScopeHuman}}
	}
	return Scope{}
}

// Normalize checks the scope against a step of stepType and returns it with
// its lists deduplicated and in display order. It refuses an unknown type or
// confirmed value, approving or locking untranslated segments, leaving types
// out of or sending confirmed segments from a step that runs no AI, and an AI
// scope that leaves out every type.
func (sc Scope) Normalize(stepType string) (Scope, string) {
	var out Scope
	var msg string
	if out.ExcludeTypes, msg = normalizeTypes("exclude_types", sc.ExcludeTypes); msg != "" {
		return Scope{}, msg
	}
	if out.ApproveTypes, msg = normalizeTypes("approve_types", sc.ApproveTypes); msg != "" {
		return Scope{}, msg
	}
	if out.LockTypes, msg = normalizeTypes("lock_types", sc.LockTypes); msg != "" {
		return Scope{}, msg
	}
	out.Confirmed = sc.Confirmed
	switch {
	case sc.Confirmed != ConfirmedSkip && sc.Confirmed != ConfirmedScore && sc.Confirmed != ConfirmedRewrite:
		return Scope{}, fmt.Sprintf("scope: confirmed: unknown value %q (allowed: %s, %s)", sc.Confirmed, ConfirmedScore, ConfirmedRewrite)
	case sc.Confirmed != ConfirmedSkip && !RunsAI(stepType):
		return Scope{}, "scope: only an AI step can send confirmed segments"
	case slices.Contains(out.ApproveTypes, TypeUntranslated), slices.Contains(out.LockTypes, TypeUntranslated):
		return Scope{}, "scope: an untranslated segment has no text to approve or lock"
	case len(out.ExcludeTypes) > 0 && !RunsAI(stepType):
		return Scope{}, "scope: only an AI step can leave segment types out"
	case len(out.ExcludeTypes) == len(ScopeTypes):
		return Scope{}, "scope: leaving out every segment type would send nothing to the AI"
	}
	return out, ""
}

func normalizeTypes(field string, in []string) ([]string, string) {
	for _, v := range in {
		if !slices.Contains(ScopeTypes, v) {
			return nil, fmt.Sprintf("scope: %s: unknown type %q (allowed: %s)", field, v, strings.Join(ScopeTypes, ", "))
		}
	}
	var out []string
	for _, t := range ScopeTypes {
		if slices.Contains(in, t) {
			out = append(out, t)
		}
	}
	return out, ""
}

// JSON is the scope as it is stored.
func (sc Scope) JSON() []byte {
	b, _ := json.Marshal(sc) // string slices always marshal
	return b
}

// ParseScope reads a stored scope. Empty input is the zero Scope.
func ParseScope(raw []byte) (Scope, error) {
	var sc Scope
	if len(bytes.TrimSpace(raw)) == 0 {
		return sc, nil
	}
	if err := json.Unmarshal(raw, &sc); err != nil {
		return Scope{}, fmt.Errorf("parse step scope: %w", err)
	}
	return sc, nil
}
