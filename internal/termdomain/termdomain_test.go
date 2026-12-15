package termdomain

import (
	"context"
	"testing"
)

func TestScope(t *testing.T) {
	// One project domain ("Finance"): DomainMatch is what the SQL function
	// term_domain_match returns for each concept.
	finance := Row{ConceptID: 1, SourceTerm: "bank", Domain: "Finance", DomainMatch: true}
	river := Row{ConceptID: 2, SourceTerm: "bank", Domain: "Geography"}
	untagged := Row{ConceptID: 3, SourceTerm: "bank"}
	cases := []struct {
		name string
		rows []Row
		want []Mark
	}{
		{"a matching concept pushes the other domain out", []Row{finance, river},
			[]Mark{{Preferred: true}, {Off: true}}},
		{"order does not matter", []Row{river, finance},
			[]Mark{{Off: true}, {Preferred: true}}},
		{"no concept matches: all stay", []Row{river, {ConceptID: 4, SourceTerm: "bank", Domain: "Law"}},
			[]Mark{{}, {}}},
		{"a concept with no domain stays", []Row{finance, untagged},
			[]Mark{{}, {}}},
		{"untagged stays while the other domain goes", []Row{finance, river, untagged},
			[]Mark{{Preferred: true}, {Off: true}, {}}},
		{"no project domain: nothing matches, all stay", []Row{
			{ConceptID: 1, SourceTerm: "bank", Domain: "Finance"}, river},
			[]Mark{{}, {}}},
		{"source terms compare ignoring case", []Row{finance, {ConceptID: 2, SourceTerm: "Bank", Domain: "Geography"}},
			[]Mark{{Preferred: true}, {Off: true}}},
		{"a source term only one concept has is untouched", []Row{finance, {ConceptID: 5, SourceTerm: "shore", Domain: "Geography"}},
			[]Mark{{}, {}}},
		{"several target rows of one concept share its verdict", []Row{finance, finance, river, river},
			[]Mark{{Preferred: true}, {Preferred: true}, {Off: true}, {Off: true}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Scope(c.rows)
			if len(got) != len(c.want) {
				t.Fatalf("got %d marks, want %d", len(got), len(c.want))
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Errorf("row %d (%+v): got %+v, want %+v", i, c.rows[i], got[i], c.want[i])
				}
			}
		})
	}
}

func TestParseConfig(t *testing.T) {
	ctx := context.Background()
	for raw, want := range map[string]bool{
		``:                      false,
		`{}`:                    false,
		`{"match_domain":true}`: true,
		`{"match_domain":`:      false, // malformed → default
	} {
		if got := ParseConfig(ctx, []byte(raw)).MatchDomain; got != want {
			t.Errorf("%q: got %v, want %v", raw, got, want)
		}
	}
}
