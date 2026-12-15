package metrics

import (
	"context"
	"slices"
	"sort"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Scope is whose numbers a query reads. TenantID is the org whose projects it
// reads; it comes from auth, never from the request, and binds as $1.
//
// VendorID, when set, is a vendor org of that client reading its own work: the
// query reads only the rows marked as the vendor's (vendorGraph.pin), names the
// vendor's own people, and offers only the measures and dimensions about
// people's work. The client's customers, labels and engines stay out.
type Scope struct {
	TenantID int64
	VendorID int64
}

func (s Scope) vendor() bool { return s.VendorID != 0 }

// vendorMeasures are the measures a vendor org may read: the work of people.
var vendorMeasures = []string{"words_processed", "editing_time", "words_per_hour", "post_edit_effort", "step_turnaround"}

// vendorDims are the dimensions a vendor org may group and filter by.
var vendorDims = []string{"user", "target_language", "source_language", "project", "project_id", "workflow_step", "segment_type"}

// vendorGraph is a measure's join graph as a vendor org reads it, and pin the
// column that marks a row as the vendor's work.
type vendorGraph struct {
	from string
	pin  string
}

var vendorGraphs = map[string]vendorGraph{
	historyGraph: {from: vendorHistoryGraph, pin: "th.vendor_tenant_id"},
	stepGraph:    {from: vendorStepGraph, pin: "jsa.vendor_tenant_id"},
}

// measure resolves a measure name in the scope. A vendor gets its graph and
// pin, and only the vendor dimensions the measure declares.
func (s Scope) measure(name string) (measure, bool) {
	m, ok := measures[name]
	if !ok || !s.vendor() {
		return m, ok
	}
	g, ok := vendorGraphs[m.from]
	if !ok || !slices.Contains(vendorMeasures, name) {
		return measure{}, false
	}
	m.from, m.vendorPin = g.from, g.pin
	m.dims = slices.DeleteFunc(slices.Clone(m.dims), func(d string) bool { return !slices.Contains(vendorDims, d) })
	return m, true
}

// Measures lists the measure names the scope may read, sorted.
func (s Scope) Measures() []string {
	names := make([]string, 0, len(measures))
	for name := range measures {
		if _, ok := s.measure(name); ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// Definitions returns measure name → definition for the scope's measures.
func (s Scope) Definitions() map[string]string {
	out := map[string]string{}
	for _, name := range s.Measures() {
		out[name] = measures[name].definition
	}
	return out
}

// DimensionsFor returns the dimension keys (time grains included) a measure
// supports in the scope, or nil if the scope cannot read the measure.
func (s Scope) DimensionsFor(name string) []string {
	m, ok := s.measure(name)
	if !ok {
		return nil
	}
	return append(slices.Clone(m.dims), "day", "week", "month")
}

// CategoricalDimensionsFor is DimensionsFor without the time grains.
func (s Scope) CategoricalDimensionsFor(name string) []string {
	m, ok := s.measure(name)
	if !ok {
		return nil
	}
	return slices.Clone(m.dims)
}

// Supports reports whether a measure accepts key as a dimension in the scope:
// one it declares, a time grain, or (not for a vendor) a label.
func (s Scope) Supports(name, key string) bool {
	m, ok := s.measure(name)
	if !ok {
		return false
	}
	if timeGrains[key] || contains(m.dims, key) {
		return true
	}
	_, label := ParseLabelDim(key)
	return label && !s.vendor()
}

// Run compiles and executes a request in the scope (see Run).
func (s Scope) Run(ctx context.Context, pool *pgxpool.Pool, req Request) (*Result, error) {
	return run(ctx, pool, s, req)
}

// Validate dry-compiles a request in the scope without executing it.
func (s Scope) Validate(req Request) error {
	_, err := compile(s, req)
	return err
}
