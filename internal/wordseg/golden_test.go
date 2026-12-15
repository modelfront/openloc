package wordseg

import (
	"testing"
)

// goldenSets are the approved linguistic sets: a term in a sentence, and
// whether a careful native reader sees it as a whole word there (golden.json:
// ja, zh, th and Latin mixed in; golden-zh-2.json: Chinese technical, legal and
// medical text). golden-known-misses.json lists the cases the segmenter gets
// wrong today.
// Every other case must be right, and every listed case must still be wrong,
// so the list changes only on purpose, together with wordseg.wasm.
var goldenSets = []string{"testdata/golden.json", "testdata/golden-zh-2.json"}

type goldenCase struct {
	ID       string `json:"id"`
	Sentence string `json:"sentence"`
	Term     string `json:"term"`
	Expected string `json:"expected"`
	Required bool   `json:"required"`
}

func TestGolden(t *testing.T) {
	var golden struct {
		Cases []goldenCase `json:"cases"`
	}
	for _, path := range goldenSets {
		var set struct {
			Cases []goldenCase `json:"cases"`
		}
		readJSON(t, path, &set)
		if len(set.Cases) == 0 {
			t.Fatalf("%s has no cases", path)
		}
		golden.Cases = append(golden.Cases, set.Cases...)
	}
	var known struct {
		Misses []struct {
			ID     string `json:"id"`
			Reason string `json:"reason"`
		} `json:"misses"`
	}
	readJSON(t, "testdata/golden-known-misses.json", &known)

	misses := make(map[string]string, len(known.Misses))
	for _, m := range known.Misses {
		misses[m.ID] = m.Reason
	}
	seen := make(map[string]bool, len(golden.Cases))
	right := 0
	for _, c := range golden.Cases {
		seen[c.ID] = true
		if c.Expected != "match" && c.Expected != "no_match" {
			t.Fatalf("%s: expected is %q, want match or no_match", c.ID, c.Expected)
		}
		got := "no_match"
		if CountWordOccurrences(t.Context(), c.Sentence, c.Term) > 0 {
			got = "match"
		}
		reason, listed := misses[c.ID]
		switch {
		case listed && c.Required:
			t.Errorf("%s is required but listed as a known miss (%s)", c.ID, reason)
		case listed && got == c.Expected:
			t.Errorf("%s is right now (%s for %q in %q): remove it from golden-known-misses.json", c.ID, got, c.Term, c.Sentence)
		case !listed && got != c.Expected:
			t.Errorf("%s: %s for %q in %q, want %s", c.ID, got, c.Term, c.Sentence, c.Expected)
		}
		if got == c.Expected {
			right++
		}
	}
	for id := range misses {
		if !seen[id] {
			t.Errorf("known miss %s is not a case of any golden set", id)
		}
	}
	t.Logf("golden: %d/%d right, %d known misses", right, len(golden.Cases), len(misses))
}
