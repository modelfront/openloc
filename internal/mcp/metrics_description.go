package mcp

// The query_metrics tool description is GENERATED from the metrics registry,
// so a measure added there is one the chat can name with no second edit — as
// the suggestion prompt (internal/chat/suggest.go) does for the same reason.
//
// Only the GUIDANCE is hand-written — what the vocabulary means for how the
// model should behave. The vocabulary itself has one source.

import (
	"fmt"
	"sort"
	"strings"

	"openloc/internal/metrics"
)

// queryMetricsDescription builds the tool description from the live registry,
// for the scope a tier reads: a vendor org's own work in its client's
// projects names only the measures and dimensions that scope serves, and no
// labels.
func queryMetricsDescription(vendor bool) string {
	var sc metrics.Scope
	if vendor {
		sc.VendorID = 1
	}
	defs := sc.Definitions()
	names := make([]string, 0, len(defs))
	for name := range defs {
		names = append(names, name)
	}
	sort.Strings(names) // stable text → prompt-cache friendly

	var b strings.Builder
	b.WriteString("Aggregate organization analytics: one measure grouped by up to 3 dimensions " +
		"over a date range. Filters are server-side — use them instead of fetching broad " +
		"results and filtering yourself. Prefer this tool over per-project iteration for ANY " +
		"'how much / how many over time' question.\n\nMeasures:\n")
	for _, name := range names {
		fmt.Fprintf(&b, "- %s: %s Group or split by: %s.\n",
			name, defs[name], strings.Join(sc.DimensionsFor(name), ", "))
	}
	if vendor {
		b.WriteString("\nEvery measure also accepts the time grains day, week and month as dimensions. " +
			"In a vendor organization the numbers are your own people's work in the client's projects.\n\n")
	} else {
		b.WriteString("\nEvery measure also accepts the time grains day, week and month as dimensions, " +
			"and any project label as a dimension or filter: `label:<id>`, with the label id from " +
			"openloc_list_labels (the built-in Domain label, or the organization's own).\n\n")
	}

	// Behaviour the model cannot infer from the vocabulary. Without this it
	// reports a capped or re-bucketed answer as if it were the whole picture —
	// the flags are in the response either way, but nothing tells it they
	// change what the numbers MEAN.
	b.WriteString("Each result carries the measure's exact definition: relay it when describing numbers. " +
		"Three response fields change what an answer means and must be passed on to the user when set: " +
		"`truncated` — rows were dropped, so any 'top' or 'total' you state is INCOMPLETE; " +
		"`folded` — the smallest values were combined into a single 'Other' row, so 'Other' is a sum " +
		"of many things rather than one; " +
		"`grain` — the answer was re-bucketed to a wider interval than requested because the range " +
		"could not carry it, so say which interval the numbers actually cover.")
	return b.String()
}
