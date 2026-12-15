package dashboard

// The defaults live in their own package because internal/dashboard imports
// internal/auth, so the signup paths cannot import this one back. That forced
// the chart shapes to be declared twice.
//
// This is the test that makes the duplication safe: it decodes every default
// through the types the RENDERER actually uses and compiles it through the
// metrics layer. A field renamed on one side, or a measure renamed in the
// registry, fails here rather than on some new org's first visit.

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"openloc/internal/dashboarddefaults"
	"openloc/internal/metrics"
)

// asStored marshals a default the way InstallDefaults does, then decodes it the
// way the render path does — the exact round trip a real chart makes.
func asStored(t *testing.T, c dashboarddefaults.DefaultChart) (ChartDefinition, ChartViz) {
	t.Helper()
	defRaw, err := json.Marshal(c.Definition)
	if err != nil {
		t.Fatalf("marshal definition: %v", err)
	}
	vizRaw, err := json.Marshal(c.Viz)
	if err != nil {
		t.Fatalf("marshal viz: %v", err)
	}
	var def ChartDefinition
	if err := json.Unmarshal(defRaw, &def); err != nil {
		t.Fatalf("decode definition: %v", err)
	}
	var viz ChartViz
	if err := json.Unmarshal(vizRaw, &viz); err != nil {
		t.Fatalf("decode viz: %v", err)
	}
	return def, viz
}

func TestDefaultsSurviveTheRoundTripAndCompile(t *testing.T) {
	for _, d := range dashboarddefaults.Defaults {
		for _, c := range d.Charts {
			t.Run(d.Name+"/"+c.Title, func(t *testing.T) {
				def, viz := asStored(t, c)

				// A field that failed to cross the package boundary arrives zero.
				if def.Measure == "" {
					t.Fatal("measure did not survive the round trip — the two shapes have drifted")
				}
				if def.LastDays == 0 {
					t.Error("last_days did not survive the round trip")
				}
				if viz.Type == "" || viz.XKey == "" || len(viz.Series) == 0 {
					t.Fatalf("viz did not survive the round trip: %+v", viz)
				}

				from, to, err := metrics.RangeFromLastDays(def.LastDays, time.Now())
				if err != nil {
					t.Fatalf("range: %v", err)
				}
				if err := metrics.Validate(metrics.Request{
					Measure: def.Measure, Dimensions: def.Dimensions, Filters: def.Filters,
					From: from, To: to,
				}); err != nil {
					t.Errorf("default chart does not compile: %v", err)
				}

				// The axis has to name a column the query produces, or the card
				// draws an empty chart rather than failing visibly.
				if !slices.Contains(def.Dimensions, viz.XKey) {
					t.Errorf("x_key %q is not among dimensions %v", viz.XKey, def.Dimensions)
				}
				if viz.SeriesKey != "" && !slices.Contains(def.Dimensions, viz.SeriesKey) {
					t.Errorf("series_key %q is not among dimensions %v", viz.SeriesKey, def.Dimensions)
				}
			})
		}
	}
}

// A control the filter bar cannot draw is a dropdown that does nothing.
func TestDefaultControlsAreReal(t *testing.T) {
	for _, d := range dashboarddefaults.Defaults {
		if err := (FilterConfig{Controls: d.Controls}).Validate(); err != nil {
			t.Errorf("dashboard %q: %v", d.Name, err)
		}
	}
}

// Shared names are unique per tenant, so a duplicate would fail to install on
// every new organisation.
func TestDefaultNamesAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, d := range dashboarddefaults.Defaults {
		if seen[d.Name] {
			t.Errorf("two default dashboards are both named %q", d.Name)
		}
		seen[d.Name] = true
	}
}

// runStarterMeasures split by person, but the person is whoever started the
// run (the uploader, the Pre-translate click, the step advance), not who got
// the text: no measure of their work.
var runStarterMeasures = map[string]bool{"mt_engine_usage": true, "ai_engine_usage": true, "auto_approved": true, "segments_by_origin": true}

// customerMeasures split by person, but the person asked for the
// translation in the portal; machine translation did the work.
var customerMeasures = map[string]bool{"portal_words_requested": true, "portal_text_words": true}

// personCharts returns the measures a dashboard charts one bar per person,
// failing on a person chart of a measure that counts runs, not work.
func personCharts(t *testing.T, set []dashboarddefaults.DefaultDashboard, name string) map[string]bool {
	t.Helper()
	i := slices.IndexFunc(set, func(d dashboarddefaults.DefaultDashboard) bool { return d.Name == name })
	if i < 0 {
		t.Fatalf("no %s default dashboard", name)
	}
	charted := map[string]bool{}
	for _, c := range set[i].Charts {
		def, viz := asStored(t, c)
		if !slices.Equal(def.Dimensions, []string{"user"}) || viz.XKey != "user" {
			continue // a breakdown by language, step or segment type
		}
		if runStarterMeasures[def.Measure] {
			t.Errorf("chart %q: %s counts runs a person started, not their work", c.Title, def.Measure)
		}
		if customerMeasures[def.Measure] {
			t.Errorf("chart %q: %s counts what a person asked for, not their work", c.Title, def.Measure)
		}
		charted[def.Measure] = true
	}
	return charted
}

// The Productivity dashboard puts one person on each bar for every measure
// whose person did the work. A new measure split by person fails here until it
// is charted or named in runStarterMeasures or customerMeasures.
func TestDefaultProductivityCoversEveryPersonMeasure(t *testing.T) {
	charted := personCharts(t, dashboarddefaults.Defaults, "Productivity")
	for measure := range metrics.Definitions() {
		if slices.Contains(metrics.DimensionsFor(measure), "user") && !charted[measure] && !runStarterMeasures[measure] && !customerMeasures[measure] {
			t.Errorf("measure %q can be split by person but has no Productivity chart of it", measure)
		}
	}
}

// Every default chart plots columns its measure returns, in one unit, the
// rule BuildChart applies to a chart someone makes.
func TestDefaultSeriesAreColumnsOfOneUnit(t *testing.T) {
	for _, d := range dashboarddefaults.Defaults {
		for _, c := range d.Charts {
			def, viz := asStored(t, c)
			cols := metrics.ValueColumnsWithUnits(def.Measure)
			units := map[string]bool{}
			for _, s := range viz.Series {
				i := slices.IndexFunc(cols, func(col metrics.ValueColumn) bool { return col.Name == s })
				if i < 0 {
					t.Errorf("%s / %q: %s returns no column %q", d.Name, c.Title, def.Measure, s)
					continue
				}
				units[cols[i].Unit] = true
			}
			if len(units) > 1 {
				t.Errorf("%s / %q: series in %d units, want one", d.Name, c.Title, len(units))
			}
		}
	}
}

// vendorScope is a vendor org reading its own work in its client's projects.
var vendorScope = metrics.Scope{TenantID: 1, VendorID: 2}

// A vendor's defaults compile in a vendor's scope, and every control on them
// narrows at least one of their charts there.
func TestVendorDefaultsCompileForAVendor(t *testing.T) {
	for _, d := range dashboarddefaults.VendorDefaults {
		defs := make([]ChartDefinition, 0, len(d.Charts))
		for _, c := range d.Charts {
			def, _ := asStored(t, c)
			from, to, err := metrics.RangeFromLastDays(def.LastDays, time.Now())
			if err != nil {
				t.Fatalf("range: %v", err)
			}
			if err := vendorScope.Validate(metrics.Request{
				Measure: def.Measure, Dimensions: def.Dimensions, Filters: def.Filters, From: from, To: to,
			}); err != nil {
				t.Errorf("%s / %q does not compile for a vendor: %v", d.Name, c.Title, err)
			}
			defs = append(defs, def)
		}
		available := AvailableForCharts(vendorScope, defs)
		for _, c := range d.Controls {
			if !slices.Contains(available, c) {
				t.Errorf("%s: control %q narrows none of its charts for a vendor", d.Name, c)
			}
		}
	}
}

// A vendor's Productivity dashboard puts one person on each bar for every
// measure a vendor may split by person.
func TestVendorProductivityCoversEveryVendorPersonMeasure(t *testing.T) {
	charted := personCharts(t, dashboarddefaults.VendorDefaults, "Productivity")
	for _, measure := range vendorScope.Measures() {
		if slices.Contains(vendorScope.DimensionsFor(measure), "user") && !charted[measure] {
			t.Errorf("a vendor may split %q by person, but its Productivity dashboard has no chart of it", measure)
		}
	}
}
