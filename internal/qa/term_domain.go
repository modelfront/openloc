package qa

import (
	"context"
	"fmt"
	"slices"
	"strings"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/label"
	"openloc/internal/termdomain"
	"openloc/internal/wordseg"
)

// ValidateTerminologyConfig checks a terminology config for saving and
// returns it with every field spelled out. Unknown fields are a client error.
func ValidateTerminologyConfig(raw []byte) ([]byte, error) {
	return validateRuleConfig(termdomain.CheckType, raw, termdomain.Config{})
}

// usesTerms reports whether a rule that reads the glossary is on.
func (rs ruleSet) usesTerms() bool {
	return rs.enabled("terminology") || rs.enabled("forbidden_terms")
}

// termProjectDomain is the project's Domain label value when a rule reads the
// glossary, else "" without a query. The project must be the caller's
// tenant's.
func (s *Service) termProjectDomain(ctx context.Context, rs ruleSet, tenantID, projectID int64) (string, error) {
	if !rs.usesTerms() {
		return "", nil
	}
	d, err := label.ProjectDomain(ctx, s.queries, tenantID, projectID)
	if err != nil {
		return "", fmt.Errorf("project domain: %w", err)
	}
	return d, nil
}

// scopeTermRows marks the rows termdomain.Scope puts out of scope
// (OffDomain), when the terminology rule's Match term domain option is on. It
// returns a copy and leaves rows as they are. The terminology and forbidden
// terms checks both read the result: GroupConcepts builds no concept from a
// marked row, so a concept from another domain is out of scope for both, and
// its approved target only names the other domain in a terminology finding.
func scopeTermRows(rows []TermRow, matchDomain bool) []TermRow {
	if !matchDomain {
		return rows
	}
	in := make([]termdomain.Row, len(rows))
	for i, r := range rows {
		in[i] = termdomain.Row{ConceptID: r.ConceptID, SourceTerm: r.SourceTerm, Domain: r.Domain, DomainMatch: r.DomainMatch}
	}
	marks := termdomain.Scope(in)
	out := slices.Clone(rows)
	for i := range out {
		out[i].OffDomain = marks[i].Off
	}
	return out
}

// OtherDomainTerm is an approved target term of a concept from another domain.
type OtherDomainTerm struct {
	Domain string
	Target string
}

// attachOtherDomain gives each concept the approved targets of the OffDomain
// rows that share one of its source terms, ignoring case, once each, in row
// order.
func attachOtherDomain(concepts []ConceptForQA, rows []TermRow) {
	for _, r := range rows {
		if !r.OffDomain || r.Status != "approved" || r.TargetTerm == "" {
			continue
		}
		hint := OtherDomainTerm{Domain: r.Domain, Target: r.TargetTerm}
		for i := range concepts {
			c := &concepts[i]
			if containsFold(c.SourceTerms, r.SourceTerm) && !slices.Contains(c.OtherDomain, hint) {
				c.OtherDomain = append(c.OtherDomain, hint)
			}
		}
	}
}

// otherDomainHint names the concept's OtherDomain terms the target uses as
// whole words, the project's domain and the approved targets to use instead,
// or is "" when the target uses none. A term that is also one of the
// concept's approved targets is no hint.
func otherDomainHint(c ConceptForQA, tgt *wordseg.Text, projectDomain string) string {
	var found []string
	for _, o := range c.OtherDomain {
		if containsFold(c.ApprovedTargets, o.Target) || tgt.Count(o.Target) == 0 {
			continue
		}
		found = append(found, fmt.Sprintf("%q from the domain %q", o.Target, o.Domain))
	}
	if len(found) == 0 {
		return ""
	}
	use := make([]string, len(c.ApprovedTargets))
	for i, at := range c.ApprovedTargets {
		use[i] = fmt.Sprintf("%q", at)
	}
	return fmt.Sprintf("found %s; this project's domain is %q: use %s",
		strings.Join(found, " and "), projectDomain, strings.Join(use, " or "))
}

func containsFold(list []string, s string) bool {
	return slices.ContainsFunc(list, func(x string) bool { return strings.EqualFold(x, s) })
}

// termRowFromLookup is one LookupSettingsTerms row as a TermRow.
func termRowFromLookup(r db.LookupSettingsTermsRow) TermRow {
	return TermRow{
		ConceptID:    r.ConceptID,
		Domain:       r.Domain,
		DomainMatch:  r.DomainMatch,
		SourceTerm:   r.SourceTerm,
		TargetTerm:   r.TargetTerm,
		Status:       r.Status,
		SourceStatus: r.SourceStatus,
	}
}
