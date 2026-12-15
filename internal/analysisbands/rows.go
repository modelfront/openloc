package analysisbands

import (
	"encoding/json"
	"fmt"

	db "openloc/internal/database/sqlcgen"
)

// Of is the fuzzy bands of a breakdown row. A row written before the bands
// could be set has none stored; its bands are the fixed 85–99% and 65–84%
// from their own columns, with no weight.
func Of(r db.JobAnalysis) ([]Band, error) {
	var bands []Band
	if len(r.FuzzyBands) > 0 {
		if err := json.Unmarshal(r.FuzzyBands, &bands); err != nil {
			return nil, fmt.Errorf("decode fuzzy bands of breakdown %d: %w", r.ID, err)
		}
	}
	if len(bands) > 0 {
		return bands, nil
	}
	return []Band{
		{Min: 85, Max: 99, Segments: r.Tm8599Segments, Words: r.Tm8599Words, Characters: r.Tm8599Characters,
			SegmentsAutoApproved: r.Tm8599SegmentsAutoApproved, WordsAutoApproved: r.Tm8599WordsAutoApproved, CharactersAutoApproved: r.Tm8599CharactersAutoApproved,
			WeightedWords: r.Tm8599WeightedWords, WeightedWordsAutoApproved: r.Tm8599WeightedWordsAutoApproved},
		{Min: 65, Max: 84, Segments: r.Tm6584Segments, Words: r.Tm6584Words, Characters: r.Tm6584Characters,
			SegmentsAutoApproved: r.Tm6584SegmentsAutoApproved, WordsAutoApproved: r.Tm6584WordsAutoApproved, CharactersAutoApproved: r.Tm6584CharactersAutoApproved,
			WeightedWords: r.Tm6584WeightedWords, WeightedWordsAutoApproved: r.Tm6584WeightedWordsAutoApproved},
	}, nil
}

// Fill stores in each row's FuzzyBands the bands Of reads, so a client reads
// fuzzy_bands alone, whichever way the row was written.
func Fill(rows []db.JobAnalysis) error {
	for i := range rows {
		bands, err := Of(rows[i])
		if err != nil {
			return err
		}
		raw, err := json.Marshal(bands)
		if err != nil {
			return fmt.Errorf("encode fuzzy bands: %w", err)
		}
		rows[i].FuzzyBands = raw
	}
	return nil
}

// StripWeights clears the weighted words and band weights of rows the caller
// has filled (Fill): a vendor reads the counts of a client's analysis, never
// the client's weights.
func StripWeights(rows []db.JobAnalysis) error {
	for i := range rows {
		r := &rows[i]
		bands, err := Of(*r)
		if err != nil {
			return err
		}
		for j := range bands {
			bands[j].WeightPct, bands[j].WeightedWords, bands[j].WeightedWordsAutoApproved = 0, 0, 0
		}
		if r.FuzzyBands, err = json.Marshal(bands); err != nil {
			return fmt.Errorf("encode fuzzy bands: %w", err)
		}
		r.Tm101WeightedWords, r.Tm101WeightedWordsAutoApproved = 0, 0
		r.Tm100WeightedWords, r.Tm100WeightedWordsAutoApproved = 0, 0
		r.Tm8599WeightedWords, r.Tm8599WeightedWordsAutoApproved = 0, 0
		r.Tm6584WeightedWords, r.Tm6584WeightedWordsAutoApproved = 0, 0
		r.NewWeightedWords, r.NewWeightedWordsAutoApproved = 0, 0
		r.RepetitionsWeightedWords, r.RepetitionsWeightedWordsAutoApproved = 0, 0
	}
	return nil
}
