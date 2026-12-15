package dashboard

import (
	"slices"
	"testing"
)

// Removing the unit control freezes the unit only into charts that plot a
// unit. Every other chart on the dashboard keeps its series as they are.
func TestBakeControl_UnitLeavesNonUnitChartsAlone(t *testing.T) {
	for _, tc := range []struct {
		name  string
		def   ChartDefinition
		viz   ChartViz
		value string
	}{
		{
			// The default "AI" dashboard's token-cost chart sits next to a unit control.
			name:  "token cost chart",
			def:   ChartDefinition{Measure: "ai_token_usage", Dimensions: []string{"week", "ai_engine"}, LastDays: 90},
			viz:   ChartViz{Type: "bar", XKey: "week", Series: []string{"total_tokens"}, SeriesKey: "ai_engine"},
			value: "words",
		},
		{
			name:  "measure does not return the unit",
			def:   ChartDefinition{Measure: "ai_token_usage", Dimensions: []string{"week"}, LastDays: 90},
			viz:   ChartViz{Type: "bar", XKey: "week", Series: []string{"words"}},
			value: "characters",
		},
		{
			name:  "value is not a unit",
			def:   ChartDefinition{Measure: "words_processed", Dimensions: []string{"week"}, LastDays: 90},
			viz:   ChartViz{Type: "area", XKey: "week", Series: []string{"words"}},
			value: "week",
		},
		{
			name:  "series mixes a unit with another column",
			def:   ChartDefinition{Measure: "words_processed", Dimensions: []string{"week"}, LastDays: 90},
			viz:   ChartViz{Type: "area", XKey: "week", Series: []string{"words", "week"}},
			value: "characters",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := slices.Clone(tc.viz.Series)
			_, viz, ok := bakeControl(client, tc.def, tc.viz, ControlUnit, tc.value)
			if ok {
				t.Error("reported a change for a chart the unit never reached")
			}
			if !slices.Equal(viz.Series, want) {
				t.Errorf("series = %v, want %v unchanged", viz.Series, want)
			}
		})
	}
}
