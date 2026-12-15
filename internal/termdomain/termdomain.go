// Package termdomain holds the "Match term domain" option of the QA
// terminology check: which glossary rows stay in scope when one source term
// has concepts in several domains. QA and the CAT editor both read it, so the
// two give the same answer.
package termdomain

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
)

// CheckType is the QA rule that carries the option.
const CheckType = "terminology"

// Config is the terminology rule's config. MatchDomain off (the default)
// keeps every concept in scope.
type Config struct {
	MatchDomain bool `json:"match_domain"`
}

// ParseConfig reads a stored terminology config. An empty or malformed config
// is the default; a malformed one is logged.
func ParseConfig(ctx context.Context, raw []byte) Config {
	var cfg Config
	if len(bytes.TrimSpace(raw)) == 0 {
		return cfg
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		logging.Warn(ctx, err, "terminology config malformed; using defaults", "qa.terminology_config_malformed")
		return Config{}
	}
	return cfg
}

// Row is what the scope rule reads from one term lookup row. DomainMatch is
// the lookup's domain_match column (the SQL function term_domain_match), the
// only definition of a matching domain.
type Row struct {
	ConceptID   int64
	SourceTerm  string
	Domain      string
	DomainMatch bool
}

// Mark is the scope rule's verdict on one row.
type Mark struct {
	// Off: the row is out of scope. Its concept has a domain that does not
	// match the project's, and another concept with the same source term
	// matches it.
	Off bool
	// Preferred: the row's concept matches the project's domain and pushed
	// another concept with the same source term out of scope.
	Preferred bool
}

// Scope marks each row. Source terms compare ignoring case. A concept with no
// domain is never out of scope; with no project domain nothing matches, so
// nothing is out of scope.
func Scope(rows []Row) []Mark {
	type termState struct{ matched, offered bool }
	byTerm := make(map[string]*termState)
	key := func(r Row) string { return strings.ToLower(r.SourceTerm) }
	for _, r := range rows {
		st := byTerm[key(r)]
		if st == nil {
			st = &termState{}
			byTerm[key(r)] = st
		}
		if r.DomainMatch {
			st.matched = true
		} else if r.Domain != "" {
			st.offered = true
		}
	}
	marks := make([]Mark, len(rows))
	for i, r := range rows {
		st := byTerm[key(r)]
		if !st.matched || !st.offered {
			continue
		}
		switch {
		case r.DomainMatch:
			marks[i].Preferred = true
		case r.Domain != "":
			marks[i].Off = true
		}
	}
	return marks
}

// Enabled reports whether the settings profile's QA profile has the
// terminology check on with MatchDomain set. The settings profile id must
// come from a tenant-scoped lookup.
func Enabled(ctx context.Context, q db.Querier, settingsProfileID int64) (bool, error) {
	// safe: settingsProfileID is FK-bound through the caller's tenant-scoped project.
	sp, err := q.GetSettingsProfile(ctx, settingsProfileID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get settings profile: %w", err)
	}
	if sp.QaProfileID == nil {
		return false, nil
	}
	rules, err := q.ListQARules(ctx, *sp.QaProfileID)
	if err != nil {
		return false, fmt.Errorf("list QA rules: %w", err)
	}
	for _, r := range rules {
		if r.CheckType == CheckType && r.Enabled {
			return ParseConfig(ctx, r.Config).MatchDomain, nil
		}
	}
	return false, nil
}
