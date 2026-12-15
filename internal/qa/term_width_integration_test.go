package qa_test

import (
	"context"
	"strings"
	"testing"
)

// A source in full-width Latin finds the glossary term written normally, in a
// one-segment run (the per-segment SQL) and in a job run (the term index)
// alike: the approved term is enforced and the forbidden one flagged.
func TestIntegrationQA_FullWidthSourceFindsTheTerm(t *testing.T) {
	f := newQAScale(t, "terminology", "forbidden_terms")
	f.addTerms(t, map[string]string{"server": "Server"})
	if _, err := f.pool.Exec(context.Background(), `
		INSERT INTO term (concept_id, language, text, status)
		SELECT concept_id, 'de', 'Rechner', 'forbidden' FROM term WHERE text = 'server'`); err != nil {
		t.Fatal(err)
	}
	id := f.addSegment(t, 1, "Restart the ｓｅｒｖｅｒ.", "Starten Sie den Rechner neu.")

	want := []string{
		`|forbidden_terms|Forbidden term(s) used: "Rechner"`,
		`|terminology|Term(s) not used: "server" (no approved term used)`,
	}
	assertFindings := func(run string) {
		t.Helper()
		got := strings.Join(f.findings(t), "\n")
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: no finding %q in:\n%s", run, w, got)
			}
		}
	}
	f.runOne(t, id)
	assertFindings("one-segment run")
	if _, err := f.pool.Exec(context.Background(), `DELETE FROM qa_results`); err != nil {
		t.Fatal(err)
	}
	f.runJob(t)
	assertFindings("job run")
}
