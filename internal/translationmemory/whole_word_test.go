package translationmemory

import "testing"

func TestWholeWordPatternEscapesTheQuery(t *testing.T) {
	cases := map[string]string{
		"chin":    `(?<![[:alnum:]_])chin(?![[:alnum:]_])`,
		"C++":     `(?<![[:alnum:]_])C\+\+(?![[:alnum:]_])`,
		"a.b (c)": `(?<![[:alnum:]_])a\.b \(c\)(?![[:alnum:]_])`,
	}
	for q, want := range cases {
		if got := WholeWordPattern(q); got != want {
			t.Errorf("WholeWordPattern(%q) = %q, want %q", q, got, want)
		}
	}
}
