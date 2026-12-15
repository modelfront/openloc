package trialcredit

import (
	"context"
	"testing"

	"openloc/internal/config"
)

// A server offers the credit only with all four settings, prices above 0
// and a model id of its own geography; anything else turns it off and the
// server runs on.
func TestParse(t *testing.T) {
	full := config.TrialAICredit{Model: "eu.anthropic.claude-sonnet", Region: "eu-central-1", InputPrice: "3", OutputPrice: "15"}
	cases := []struct {
		name string
		edit func(*config.TrialAICredit)
		ok   bool
	}{
		{"all set", func(*config.TrialAICredit) {}, true},
		{"none set", func(c *config.TrialAICredit) { *c = config.TrialAICredit{} }, false},
		{"half set", func(c *config.TrialAICredit) { c.Region = "" }, false},
		{"global model", func(c *config.TrialAICredit) { c.Model = "global.anthropic.claude-sonnet" }, false},
		{"price not a number", func(c *config.TrialAICredit) { c.InputPrice = "three" }, false},
		{"price 0", func(c *config.TrialAICredit) { c.OutputPrice = "0" }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := full
			tc.edit(&c)
			s, ok := Parse(context.Background(), c)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
			if ok && (s.Model != c.Model || s.InputPrice != 3 || s.OutputPrice != 15) {
				t.Errorf("settings = %+v", s)
			}
		})
	}
}
