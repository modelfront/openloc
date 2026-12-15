package qa

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/termdomain"
)

// bankGlossary is one source term in two concepts: "Bank" (Finance) and
// "Ufer" (Geography), plus an untagged concept for "account". domainMatch is
// what the lookup's term_domain_match column says for the project's domain.
func bankGlossary(financeMatches, geographyMatches bool) []db.ListSettingsTermsForQARow {
	return []db.ListSettingsTermsForQARow{
		{ID: 1, ConceptID: 10, SourceTerm: "bank", TargetTerm: "Bank", Status: "approved", SourceStatus: "approved", Domain: "Finance", DomainMatch: financeMatches},
		{ID: 2, ConceptID: 10, SourceTerm: "bank", TargetTerm: "Geldinstitut", Status: "forbidden", SourceStatus: "approved", Domain: "Finance", DomainMatch: financeMatches},
		{ID: 3, ConceptID: 20, SourceTerm: "bank", TargetTerm: "Ufer", Status: "approved", SourceStatus: "approved", Domain: "Geography", DomainMatch: geographyMatches},
		{ID: 4, ConceptID: 20, SourceTerm: "bank", TargetTerm: "Bank", Status: "forbidden", SourceStatus: "approved", Domain: "Geography", DomainMatch: geographyMatches},
		{ID: 5, ConceptID: 30, SourceTerm: "account", TargetTerm: "Konto", Status: "approved", SourceStatus: "approved"},
	}
}

// withGlossary adds rows to bankGlossary: concepts for "bank" in other
// domains, or untagged.
func withGlossary(financeMatches bool, extra ...db.ListSettingsTermsForQARow) []db.ListSettingsTermsForQARow {
	return append(bankGlossary(financeMatches, false), extra...)
}

var (
	furnitureBank = db.ListSettingsTermsForQARow{ID: 6, ConceptID: 40, SourceTerm: "bank", TargetTerm: "Sitzbank", Status: "approved", SourceStatus: "approved", Domain: "Furniture"}
	untaggedBank  = db.ListSettingsTermsForQARow{ID: 7, ConceptID: 50, SourceTerm: "bank", TargetTerm: "Kreditinstitut", Status: "approved", SourceStatus: "approved"}
)

func checkTerms(t *testing.T, rows []db.ListSettingsTermsForQARow, matchDomain bool, source, target string) []Issue {
	t.Helper()
	rs := ruleSet{
		severity:    map[string]string{"terminology": "error", "forbidden_terms": "error"},
		matchDomain: matchDomain,
	}
	return (&Service{}).checkSegment(context.Background(), rs, segmentScope{matchDomain: matchDomain, projectDomain: "Finance"},
		batchLookups{terms: newTermIndex(rows, matchDomain)}, qaRow{id: 1, source: source, target: target})
}

func issueMessages(issues []Issue) string {
	var out []string
	for _, i := range issues {
		out = append(out, i.CheckType+": "+i.Message)
	}
	return strings.Join(out, " | ")
}

func TestMatchTermDomain(t *testing.T) {
	const source = "Open a bank account."
	const financeTarget = "Eröffnen Sie ein Bank Konto."
	cases := []struct {
		name             string
		finance, geo, on bool
		target           string
		want             string
	}{
		{"off: both concepts enforced (today's behaviour)", true, false, false, financeTarget,
			`terminology: Term(s) not used: "bank" (no approved term used) | forbidden_terms: Forbidden term(s) used: "Bank"`},
		{"on, project domain matches Finance: Geography out", true, false, true, financeTarget, ``},
		{"on, project domain matches Finance: Finance still enforced", true, false, true, "Eröffnen Sie ein Geld Konto.",
			`terminology: Term(s) not used: "bank" (no approved term used)`},
		{"on, other-domain term used: named with both domains and the term to use", true, false, true, "Eröffnen Sie ein Ufer Konto.",
			`terminology: Term(s) not used: "bank" (found "Ufer" from the domain "Geography"; this project's domain is "Finance": use "Bank")`},
		{"on, Finance forbidden term still checked next to the hint", true, false, true, "Eröffnen Sie ein Ufer Konto beim Geldinstitut.",
			`terminology: Term(s) not used: "bank" (found "Ufer" from the domain "Geography"; this project's domain is "Finance": use "Bank") | forbidden_terms: Forbidden term(s) used: "Geldinstitut"`},
		{"off, other-domain term used: generic message", true, false, false, "Eröffnen Sie ein Ufer Konto.",
			`terminology: Term(s) not used: "bank" (no approved term used)`},
		{"on, no concept matches: all stay", false, false, true, financeTarget,
			`terminology: Term(s) not used: "bank" (no approved term used) | forbidden_terms: Forbidden term(s) used: "Bank"`},
		{"on, untagged concept stays enforced", true, false, true, "Eröffnen Sie ein Bank.",
			`terminology: Term(s) not used: "account" (no approved term used)`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := issueMessages(checkTerms(t, bankGlossary(c.finance, c.geo), c.on, source, c.target))
			if got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}

func TestMatchTermDomain_OtherDomainMessage(t *testing.T) {
	cases := []struct {
		name           string
		rows           []db.ListSettingsTermsForQARow
		source, target string
		want           string
	}{
		{"partial: one of two uses the approved term", withGlossary(true),
			"The bank is next to the bank.", "Die Bank ist neben dem Ufer.",
			`terminology: Term(s) not used: "bank" (approved term used 1 of 2; found "Ufer" from the domain "Geography"; this project's domain is "Finance": use "Bank")`},
		{"terms from two other domains", withGlossary(true, furnitureBank),
			"Sit on the bank by the bank.", "Setzen Sie sich auf die Sitzbank am Ufer.",
			`terminology: Term(s) not used: "bank" (found "Ufer" from the domain "Geography" and "Sitzbank" from the domain "Furniture"; this project's domain is "Finance": use "Bank")`},
		{"untagged concept in scope: hinted too", withGlossary(true, untaggedBank),
			"Go to the bank.", "Gehen Sie zum Ufer.",
			`terminology: Term(s) not used: "bank" (found "Ufer" from the domain "Geography"; this project's domain is "Finance": use "Bank"), "bank" (found "Ufer" from the domain "Geography"; this project's domain is "Finance": use "Kreditinstitut")`},
		{"other-domain term that the concept also approves: no hint", []db.ListSettingsTermsForQARow{
			{ID: 1, ConceptID: 10, SourceTerm: "bank", TargetTerm: "Bank", Status: "approved", SourceStatus: "approved", Domain: "Finance", DomainMatch: true},
			{ID: 2, ConceptID: 20, SourceTerm: "bank", TargetTerm: "Bank", Status: "approved", SourceStatus: "approved", Domain: "Geography"},
		}, "The bank is next to the bank.", "Die Bank ist neben dem Geld.",
			`terminology: Term(s) not used: "bank" (approved term used 1 of 2)`},
		{"other-domain term inside a longer word: no hint", withGlossary(true),
			"Go to the bank.", "Gehen Sie zum Uferweg.",
			`terminology: Term(s) not used: "bank" (no approved term used)`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := issueMessages(checkTerms(t, c.rows, true, c.source, c.target))
			if got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
}

// scopeTermRows marks a copy; the caller's rows keep OffDomain unset.
func TestScopeTermRows_LeavesInputAlone(t *testing.T) {
	rows := []TermRow{
		{ConceptID: 1, SourceTerm: "bank", Domain: "Finance", DomainMatch: true},
		{ConceptID: 2, SourceTerm: "bank", Domain: "Geography"},
	}
	out := scopeTermRows(rows, true)
	if rows[1].OffDomain || !out[1].OffDomain || out[0].OffDomain {
		t.Errorf("input %+v, output %+v", rows, out)
	}
}

// The per-segment lookup (LookupSettingsTerms rows) and the run's term index
// give the same concepts.
func TestMatchTermDomain_LookupRowsAgreeWithIndex(t *testing.T) {
	for _, on := range []bool{false, true} {
		rows := bankGlossary(true, false)
		lookup := make([]db.LookupSettingsTermsRow, len(rows))
		for i, r := range rows {
			lookup[i] = db.LookupSettingsTermsRow{ID: r.ID, ConceptID: r.ConceptID, SourceTerm: r.SourceTerm, TargetTerm: r.TargetTerm,
				Status: r.Status, SourceStatus: r.SourceStatus, Domain: r.Domain, DomainMatch: r.DomainMatch}
		}
		fromLookup := ConceptsFromLookupRows(lookup, on)
		fromIndex := newTermIndex(rows, on).concepts("Open a bank account.")
		a, _ := json.Marshal(fromLookup)
		b, _ := json.Marshal(fromIndex)
		if string(a) != string(b) {
			t.Errorf("matchDomain=%v: lookup %s, index %s", on, a, b)
		}
	}
}

func TestValidateTerminologyConfig(t *testing.T) {
	for raw, want := range map[string]bool{``: false, `{}`: false, `{"match_domain":true}`: true} {
		out, err := ValidateTerminologyConfig([]byte(raw))
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		var got termdomain.Config
		if err := json.Unmarshal(out, &got); err != nil || got.MatchDomain != want {
			t.Errorf("%s: saved %s, want match_domain=%v", raw, out, want)
		}
	}
	for _, raw := range []string{`{"domain":true}`, `{"match_domain":"yes"}`, `[`} {
		_, err := ValidateTerminologyConfig([]byte(raw))
		var ce *httputil.ClientError
		if !errors.As(err, &ce) {
			t.Errorf("%s: got %v, want a client error", raw, err)
		}
	}
	if _, ok := configValidators["terminology"]; !ok {
		t.Error("terminology config is not validated on save")
	}
}
