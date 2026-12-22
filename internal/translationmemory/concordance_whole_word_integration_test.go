package translationmemory_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"sort"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/translationmemory"
)

// wholeWordCase is one row of testdata/whole_word_cases.json, which
// web/src/lib/regex.test.ts runs against wholeWordRegex too: the server
// filter and the browser highlight must agree on every case.
type wholeWordCase struct {
	Name  string `json:"name"`
	Text  string `json:"text"`
	Query string `json:"query"`
	Match bool   `json:"match"`
}

// WholeWordPattern runs through Postgres ~*, as the concordance queries use
// it, so the database's own idea of a letter is what is tested.
func TestIntegrationWholeWordPatternSharedCases(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	raw, err := os.ReadFile("testdata/whole_word_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []wholeWordCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("no cases in testdata/whole_word_cases.json")
	}
	for _, c := range cases {
		var got bool
		if err := pool.QueryRow(context.Background(), `SELECT $1::text ~* $2::text`, c.Text, translationmemory.WholeWordPattern(c.Query)).Scan(&got); err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		if got != c.Match {
			t.Errorf("%s: %q in %q matched=%v, want %v", c.Name, c.Query, c.Text, got, c.Match)
		}
	}
}

type concordanceHits struct {
	TM    []string
	Terms []string
}

// runConcordance searches a template's en→es assets; opts are extra query
// parameters.
func runConcordance(t *testing.T, router http.Handler, userID, tenantID, templateID int64, query string, opts map[string]string) concordanceHits {
	t.Helper()
	v := url.Values{}
	v.Set("template_id", fmt.Sprint(templateID))
	v.Set("source_language", "en")
	v.Set("target_language", "es")
	v.Set("q", query)
	for k, o := range opts {
		v.Set(k, o)
	}
	rec := testutil.DoRequest(t, router, "GET", "/api/tms/concordance?"+v.Encode(), nil, userID, tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct {
		TMMatches []struct {
			SourceText string `json:"source_text"`
		} `json:"tm_matches"`
		TermMatches []struct {
			SourceTerm string `json:"source_term"`
		} `json:"term_matches"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	var out concordanceHits
	for _, m := range resp.TMMatches {
		out.TM = append(out.TM, m.SourceText)
	}
	for _, m := range resp.TermMatches {
		out.Terms = append(out.Terms, m.SourceTerm)
	}
	sort.Strings(out.TM)
	sort.Strings(out.Terms)
	return out
}

// seedAssignedTerms puts en→es terms in a term base assigned to the profile.
func seedAssignedTerms(t *testing.T, q db.Querier, tenantID, profileID int64, terms [][2]string) {
	t.Helper()
	ctx := context.Background()
	base, err := q.CreateTermBase(ctx, db.CreateTermBaseParams{TenantID: tenantID, Name: "Words", SourceLanguage: "en"})
	if err != nil {
		t.Fatal(err)
	}
	for _, term := range terms {
		concept, err := q.CreateTermConcept(ctx, db.CreateTermConceptParams{TermBaseID: base.ID})
		if err != nil {
			t.Fatal(err)
		}
		for _, lt := range [][2]string{{"en", term[0]}, {"es", term[1]}} {
			if _, err := q.CreateTerm(ctx, db.CreateTermParams{ConceptID: concept.ID, Language: lt[0], Text: lt[1], Status: "approved"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := q.CreateSettingsTermAssignment(ctx, db.CreateSettingsTermAssignmentParams{
		SettingsProfileID: profileID, TermBaseID: base.ID,
		SourceLanguage: "en", TargetLanguage: "es", Mode: "read", Priority: 1,
	}); err != nil {
		t.Fatal(err)
	}
}

func assertHits(t *testing.T, label string, got, want []string) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%s: got %q, want %q", label, got, want)
	}
}

// With whole_word, concordance search returns only entries and terms where
// the query stands as a word of its own, in the TM and in the term bases.
func TestIntegrationConcordanceWholeWord(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "WholeWordCorp")
	user := testutil.SeedUser(t, q, tenant.ID, "wholeword@test.com", "pass")
	tmpl := testutil.SeedTemplate(t, q, tenant.ID, "Whole Word Template")

	tm := testutil.SeedTM(t, q, tenant.ID, "Whole Word TM")
	for _, e := range [][2]string{
		{"Continue watching", "Seguir viendo"},
		{"Keep your chin up", "Ánimo"},
		{"Chin, then nose", "Barbilla y nariz"},
		{"The machine stops", "La máquina se para"},
		{"Written in C++ today", "Escrito en C++ hoy"},
		{"Written in C++", "Escrito en C++"},
		{"C++x is not it", "C++x no es"},
	} {
		testutil.SeedTMEntry(t, q, tm.ID, "en", "es", e[0], e[1])
	}
	testutil.SeedTMAssignment(t, q, tmpl.SettingsProfileID, tm.ID, "read_write", 1)

	seedAssignedTerms(t, q, tenant.ID, tmpl.SettingsProfileID, [][2]string{{"chin", "barbilla"}, {"machine", "máquina"}})

	// Off (the default): plain substring matching.
	sub := runConcordance(t, router, user.ID, tenant.ID, tmpl.ID, "chin", nil)
	assertHits(t, "substring TM", sub.TM, []string{"Chin, then nose", "Continue watching", "Keep your chin up", "The machine stops"})
	assertHits(t, "substring terms", sub.Terms, []string{"chin", "machine"})

	// On: only "chin" as a word of its own, any case.
	whole := runConcordance(t, router, user.ID, tenant.ID, tmpl.ID, "chin", map[string]string{"whole_word": "true"})
	assertHits(t, "whole-word TM", whole.TM, []string{"Chin, then nose", "Keep your chin up"})
	assertHits(t, "whole-word terms", whole.Terms, []string{"chin"})

	// A query that ends in punctuation still works, and its regex characters
	// are taken literally.
	cpp := runConcordance(t, router, user.ID, tenant.ID, tmpl.ID, "C++", map[string]string{"whole_word": "true"})
	assertHits(t, "whole-word C++", cpp.TM, []string{"Written in C++", "Written in C++ today"})
}
