package analysisbands

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"openloc/internal/httputil"
)

// FuzzyWeight is one fuzzy band of a Setup: where it starts and its weight.
type FuzzyWeight struct {
	Min       int32 `json:"min"`
	WeightPct int32 `json:"weight_pct"`
}

// Setup is an organization's analysis bands with the weight of each, in
// percent: how much of a band's words count as weighted words. Stored in
// tenants.analysis_bands, in settings_profiles.analysis_bands for a project
// or template with its own, and on each analysis as the setup it ran with.
// QE is the QE approved weight. It is kept with the bands, and analyses do
// not apply it.
type Setup struct {
	Repetitions int32         `json:"repetitions"`
	TM101       int32         `json:"tm_101"`
	TM100       int32         `json:"tm_100"`
	Fuzzy       []FuzzyWeight `json:"fuzzy"`
	New         int32         `json:"new"`
	QE          int32         `json:"qe"`
}

// DefaultSetup is the setup of an organization that never set its own. It
// matches the column default of tenants.analysis_bands.
var DefaultSetup = Setup{
	Repetitions: 0, TM101: 0, TM100: 0,
	Fuzzy: []FuzzyWeight{{Min: 85, WeightPct: 50}, {Min: 65, WeightPct: 100}},
	New:   100, QE: 0,
}

// Cuts is where the fuzzy bands start, highest first.
func (s Setup) Cuts() []int32 {
	out := make([]int32, len(s.Fuzzy))
	for i, f := range s.Fuzzy {
		out[i] = f.Min
	}
	return out
}

// Validate checks the fuzzy starts (Validate) and that every weight is a
// whole percent from 0 to 100. The error is a client error.
func (s Setup) Validate() error {
	if err := Validate(s.Cuts()); err != nil {
		return err
	}
	weights := []int32{s.Repetitions, s.TM101, s.TM100, s.New, s.QE}
	for _, f := range s.Fuzzy {
		weights = append(weights, f.WeightPct)
	}
	for _, w := range weights {
		if w < 0 || w > 100 {
			return httputil.NewClientError("a weight must be from 0% to 100%")
		}
	}
	return nil
}

// Parse reads a stored setup.
func Parse(raw json.RawMessage) (Setup, error) {
	var s Setup
	if err := json.Unmarshal(raw, &s); err != nil {
		return Setup{}, fmt.Errorf("decode analysis bands: %w", err)
	}
	return s, nil
}

// ParseOwn reads a project's or template's stored setup; NULL (nil) is none.
func ParseOwn(raw json.RawMessage) (*Setup, error) {
	if raw == nil {
		return nil, nil
	}
	s, err := Parse(raw)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// Describe writes the weights for people, in the order of the analysis
// tables: "Repetitions 0%, New 100%, QE approved 0%, 65–84% 100%, …, 101% 0%".
func (s Setup) Describe() string { return s.describe(true) }

// DescribeApplied is Describe without QE approved: the weights an analysis
// applies.
func (s Setup) DescribeApplied() string { return s.describe(false) }

func (s Setup) describe(withQE bool) string {
	pct := func(label string, w int32) string { return label + " " + strconv.Itoa(int(w)) + "%" }
	parts := []string{pct("Repetitions", s.Repetitions), pct("New", s.New)}
	if withQE {
		parts = append(parts, pct("QE approved", s.QE))
	}
	bands := Empty(s.Cuts())
	for i := len(bands) - 1; i >= 0; i-- {
		parts = append(parts, pct(bands[i].Label(), s.Fuzzy[i].WeightPct))
	}
	return strings.Join(append(parts, pct("100%", s.TM100), pct("101%", s.TM101)), ", ")
}

// Weighted is words at weight pct, rounded to the nearest whole word.
func Weighted(words, pct int32) int32 {
	return int32((int64(words)*int64(pct) + 50) / 100)
}
