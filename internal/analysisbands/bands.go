// Package analysisbands holds the rules of the bands of a saved analysis and
// their weights. An organization sets where its fuzzy bands start (its cuts)
// and the weight of every band (Setup); a project or template follows them or
// keeps a Setup of its own. Repetitions, 101%, 100%, New and QE approved are
// fixed bands: only their weights are set.
package analysisbands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"

	"openloc/internal/httputil"
)

// MaxBands is the most fuzzy bands a setup may have.
const MaxBands = 6

// Validate checks cuts: 1 to MaxBands whole percents from 1 to 99, highest
// first, no two the same. The error is a client error.
func Validate(cuts []int32) error {
	if len(cuts) == 0 || len(cuts) > MaxBands {
		return httputil.NewClientError(fmt.Sprintf("analysis bands need 1 to %d fuzzy bands", MaxBands))
	}
	for i, c := range cuts {
		if c < 1 || c > 99 {
			return httputil.NewClientError("a fuzzy band must start between 1% and 99%")
		}
		if i > 0 && c >= cuts[i-1] {
			return httputil.NewClientError("fuzzy bands must be listed from the highest to the lowest, each start different")
		}
	}
	return nil
}

// Patch is a tri-state edit of a project's or template's own bands: Set
// false keeps the stored value; Set with a nil Setup follows the
// organization again.
type Patch struct {
	Set   bool
	Setup *Setup
}

// ParsePatch reads an analysis_bands request field: absent keeps, null
// follows the organization, a setup sets own bands and weights (validated).
func ParsePatch(raw json.RawMessage) (Patch, error) {
	if len(raw) == 0 {
		return Patch{}, nil
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return Patch{Set: true}, nil
	}
	var s Setup
	if err := json.Unmarshal(raw, &s); err != nil {
		return Patch{}, httputil.NewClientError("invalid analysis_bands (must be null or a list of bands with weights)")
	}
	if err := s.Validate(); err != nil {
		return Patch{}, err
	}
	return Patch{Set: true, Setup: &s}, nil
}

// Band is one fuzzy band of a breakdown row: the match percents it covers and
// its numbers. Stored in job_analysis.fuzzy_bands.
type Band struct {
	Min                    int32 `json:"min"`
	Max                    int32 `json:"max"`
	Segments               int32 `json:"segments"`
	Words                  int32 `json:"words"`
	Characters             int32 `json:"characters"`
	SegmentsAutoApproved   int32 `json:"segments_auto_approved"`
	WordsAutoApproved      int32 `json:"words_auto_approved"`
	CharactersAutoApproved int32 `json:"characters_auto_approved"`
	// The band's weight and weighted words; zero in an analysis run before
	// weights applied (its analysis_bands is NULL).
	WeightPct                 int32 `json:"weight_pct"`
	WeightedWords             int32 `json:"weighted_words"`
	WeightedWordsAutoApproved int32 `json:"weighted_words_auto_approved"`
}

// Label is the band's name in tables and exports, such as "85–99%".
func (b Band) Label() string {
	return strconv.Itoa(int(b.Min)) + "–" + strconv.Itoa(int(b.Max)) + "%"
}

// Empty is the bands of cuts, highest first, with zero numbers: each band
// runs from its cut to one below the cut above it (99 for the first).
func Empty(cuts []int32) []Band {
	out := make([]Band, len(cuts))
	upper := int32(99)
	for i, c := range cuts {
		out[i] = Band{Min: c, Max: upper}
		upper = c - 1
	}
	return out
}

// Find is the index of the band starting at min, or -1.
func Find(bands []Band, min int32) int {
	for i, b := range bands {
		if b.Min == min {
			return i
		}
	}
	return -1
}
