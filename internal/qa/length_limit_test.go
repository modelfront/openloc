package qa

import (
	"encoding/json"
	"testing"
)

// lengthParams is a check of target against a segment limit and the rule's
// fixed limit, with only the length rule on, at warning severity.
func lengthParams(t *testing.T, target, rich string, limit, fixed int) CheckAllParams {
	t.Helper()
	config, err := json.Marshal(LengthLimitConfig{MaxLength: fixed})
	if err != nil {
		t.Fatal(err)
	}
	return CheckAllParams{
		Source: "source", Target: target, TargetRichText: rich, MaxLength: limit,
		Rules:       map[string]string{LengthLimitCheckType: "warning"},
		RuleConfigs: map[string][]byte{LengthLimitCheckType: config},
	}
}

func lengthIssue(issues []Issue) *Issue {
	for i := range issues {
		if issues[i].CheckType == LengthLimitCheckType {
			return &issues[i]
		}
	}
	return nil
}

func TestCheckAll_LengthLimit(t *testing.T) {
	for name, tc := range map[string]struct {
		target, rich string
		limit, fixed int
		want         string
	}{
		"one over":               {target: "abcdef", limit: 5, want: "Target has 6 characters; the limit is 5"},
		"exactly the limit":      {target: "abcde", limit: 5},
		"no limit":               {target: "abcdef"},
		"fixed limit":            {target: "abcdef", fixed: 5, want: "Target has 6 characters; the limit is 5"},
		"segment limit wins":     {target: "abcdef", limit: 6, fixed: 5},
		"segment limit is lower": {target: "abcdef", limit: 4, fixed: 10, want: "Target has 6 characters; the limit is 4"},
		"code points, not bytes": {target: "ééééé", limit: 5},
		"variable as written":    {target: "Hi {name}", limit: 8, want: "Target has 9 characters; the limit is 8"},
		"format tags count 0":    {target: "abcde", rich: `<g id="1">abcde</g>`, limit: 5},
		"tag pattern chip counts its code": {
			target: "Hi", rich: `Hi <x id="1" ctype="x-pattern" original_markup="{{name}}"/>`, limit: 10,
			want: "Target has 11 characters; the limit is 10",
		},
		"placeholder variable counts as written": {
			target: "Order  sent", rich: `Order <ph id="2">{orderNumber}</ph> sent`, limit: 23,
			want: "Target has 24 characters; the limit is 23",
		},
		"placeholder markup counts 0": {target: "ab", rich: `a<ph id="1">&lt;br/&gt;</ph>b`, limit: 2},
		"empty target": {target: "", limit: 5},
	} {
		t.Run(name, func(t *testing.T) {
			got := lengthIssue(CheckAllWithParams(t.Context(), lengthParams(t, tc.target, tc.rich, tc.limit, tc.fixed)))
			switch {
			case tc.want == "" && got != nil:
				t.Errorf("finding %q, want none", got.Message)
			case tc.want != "" && got == nil:
				t.Errorf("no finding, want %q", tc.want)
			case tc.want != "" && (got.Message != tc.want || got.Severity != "warning"):
				t.Errorf("finding %+v, want a warning saying %q", *got, tc.want)
			}
		})
	}
}

// A rule that is absent from the profile never flags.
func TestCheckAll_LengthLimit_RuleOff(t *testing.T) {
	p := lengthParams(t, "abcdef", "", 5, 0)
	p.Rules = map[string]string{}
	if got := lengthIssue(CheckAllWithParams(t.Context(), p)); got != nil {
		t.Errorf("finding %q with the rule off, want none", got.Message)
	}
}

func TestValidateLengthLimitConfig(t *testing.T) {
	for raw, ok := range map[string]bool{
		`{"max_length":30}`: true, `{"max_length":0}`: true, `{}`: true, `{"max_length":2147483647}`: true,
		`{"max_length":-1}`: false, `{"max_length":"30"}`: false, `{"max_length":1.5}`: false,
		`{"max_length":2147483648}`: false, `{"max_length":30,"unit":"px"}`: false, `[]`: false,
	} {
		if _, err := ValidateLengthLimitConfig([]byte(raw)); (err == nil) != ok {
			t.Errorf("ValidateLengthLimitConfig(%s) = %v, want ok=%v", raw, err, ok)
		}
	}
}
