package main

import (
	"errors"
	"testing"
)

// rules builds a rule set map the way CLDR's JSON gives it.
func rules(sets map[string][][2]string) map[string]any {
	out := map[string]any{}
	for name, list := range sets {
		var items []any
		for _, r := range list {
			items = append(items, []any{r[0], r[1]})
		}
		out[name] = items
	}
	return out
}

func mustRBNF(t *testing.T, sets map[string][][2]string, cardinal pluralRules) *rbnf {
	t.Helper()
	r, err := parseRBNF(rules(sets), cardinal, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The English cardinal rules, as CLDR writes them.
var english = map[string][][2]string{
	"%spellout-cardinal": {
		{"-x", "minus →→;"}, {"x.x", "←← point →→;"}, {"Inf", "infinite;"},
		{"0", "zero;"}, {"1", "one;"}, {"2", "two;"}, {"3", "three;"}, {"10", "ten;"}, {"12", "twelve;"},
		{"20", "twenty[-→→];"}, {"30", "thirty[-→→];"},
		{"100", "←← hundred[ →→];"}, {"1000", "←← thousand[ →→];"},
		{"1000000000000000000", "=#,##0=;"},
	},
	"%spellout-numbering": {{"0", "=%spellout-cardinal=;"}},
	"%%lenient-parse":     {{"0", "&[last primary ignorable ] ←← ' ';"}},
}

func TestRBNF_Format(t *testing.T) {
	r := mustRBNF(t, english, nil)
	cases := []struct {
		set  string
		n    int64
		want string
	}{
		{"%spellout-cardinal", 12, "twelve"},
		{"%spellout-cardinal", 20, "twenty"},         // [ ] left out: remainder 0
		{"%spellout-cardinal", 21, "twenty-one"},     // [ ] kept
		{"%spellout-cardinal", 300, "three hundred"}, // ←← is the quotient
		{"%spellout-cardinal", 3012, "three thousand twelve"},
		{"%spellout-numbering", 2, "two"}, // =%set= formats the same number
		{"%spellout-cardinal", 1000000000000000000, "1000000000000000000"},
	}
	for _, tc := range cases {
		got, err := r.format(tc.set, tc.n)
		if err != nil || got != tc.want {
			t.Errorf("%s %d: got %q, %v; want %q", tc.set, tc.n, got, err, tc.want)
		}
	}
}

func TestRBNF_Features(t *testing.T) {
	// Russian cardinal plural categories, from CLDR's plurals.json.
	ru, err := parsePluralRules(map[string]any{
		"pluralRule-count-one":   "v = 0 and i % 10 = 1 and i % 100 != 11 @integer 1, 21",
		"pluralRule-count-few":   "v = 0 and i % 10 = 2..4 and i % 100 != 12..14 @integer 2~4",
		"pluralRule-count-many":  "v = 0 and i % 10 = 0 or v = 0 and i % 10 = 5..9 or v = 0 and i % 100 = 11..14",
		"pluralRule-count-other": " @decimal 0.0~1.5",
	})
	if err != nil {
		t.Fatal(err)
	}
	r := mustRBNF(t, map[string][][2]string{
		"%cardinal": {
			{"1", "один;"}, {"2", "два;"}, {"5", "пять;"},
			{"1000", "←%%feminine← $(cardinal,one{тысяча}few{тысячи}other{тысяч})$[ →→];"},
		},
		"%%feminine": {{"1", "одна;"}, {"2", "две;"}, {"5", "пять;"}},
		// [a|b]: a when the remainder is not 0, b when it is.
		"%ordinal": {{"0", "nothing;"}, {"1", "first;"}, {"100", "[sto →→|setny];"}},
		// A base value with a radix: 100000/1000 divides by 1000, not 100000.
		"%radix": {{"0", "=#,##0=;"}, {"100000/1000", "←← k[ →→];"}},
		// →→→ formats the remainder with the rule before this one.
		"%prev": {{"0", "zero;"}, {"1", "unit;"}, {"10", "ten→→→;"}},
		// A leading apostrophe keeps a leading space.
		"%%space": {{"0", "' and;"}},
		"%space":  {{"0", "x→%%space→;"}},
	}, ru)
	cases := []struct {
		set  string
		n    int64
		want string
	}{
		{"%cardinal", 1000, "одна тысяча"},
		{"%cardinal", 2000, "две тысячи"},
		{"%cardinal", 5000, "пять тысяч"},
		{"%cardinal", 2001, "две тысячи один"},
		{"%ordinal", 100, "setny"},
		{"%ordinal", 101, "sto first"},
		{"%radix", 200000, "200 k"},
		{"%radix", 200005, "200 k 5"},
		{"%prev", 13, "tenunit"},
		{"%space", 0, "x and"},
	}
	for _, tc := range cases {
		got, err := r.format(tc.set, tc.n)
		if err != nil || got != tc.want {
			t.Errorf("%s %d: got %q, %v; want %q", tc.set, tc.n, got, err, tc.want)
		}
	}
}

// A rule whose number is a multiple of its divisor, while its own base
// value is not, yields to the rule before it.
func TestRBNF_RollBack(t *testing.T) {
	r := mustRBNF(t, map[string][][2]string{
		"%s": {{"0", "=#,##0=;"}, {"100", "hundred;"}, {"110", "a hundred and →→;"}},
	}, nil)
	for n, want := range map[int64]string{100: "hundred", 200: "hundred", 115: "a hundred and 15"} {
		if got, err := r.format("%s", n); err != nil || got != want {
			t.Errorf("%d: got %q, %v; want %q", n, got, err, want)
		}
	}
}

func TestRBNF_Errors(t *testing.T) {
	r := mustRBNF(t, map[string][][2]string{
		"%from-one": {{"1", "one;"}},
		"%bad":      {{"0", "→%%missing→;"}},
		"%loop":     {{"0", "=%loop=;"}},
	}, nil)
	if _, err := r.format("%from-one", 0); !errors.Is(err, errNoRule) {
		t.Errorf("below the first rule: got %v, want errNoRule", err)
	}
	for _, set := range []string{"%bad", "%loop", "%unknown"} {
		if _, err := r.format(set, 3); err == nil || errors.Is(err, errNoRule) {
			t.Errorf("%s: want an error, got %v", set, err)
		}
	}
	if _, err := parseRBNF(rules(map[string][][2]string{"%s": {{"1/x", "one;"}}}), nil, nil); err == nil {
		t.Error("bad radix: want an error")
	}
}

func TestPluralRules_Category(t *testing.T) {
	p, err := parsePluralRules(map[string]any{
		"pluralRule-count-one":   "n = 1",
		"pluralRule-count-few":   "n % 10 = 2..4 and n % 100 != 12..14",
		"pluralRule-count-other": "",
	})
	if err != nil {
		t.Fatal(err)
	}
	for n, want := range map[int64]string{1: "one", 2: "few", 22: "few", 12: "other", 5: "other", 104: "few", 114: "other"} {
		if got := p.category(n); got != want {
			t.Errorf("%d: got %s, want %s", n, got, want)
		}
	}
	if _, err := parsePluralRules(map[string]any{"pluralRule-count-one": "q = 1"}); err == nil {
		t.Error("unknown operand: want an error")
	}
}
