// Package promexport exposes the service's operational numbers to Prometheus:
// counts and states with no tenant data, for the operators' alerts. Alert
// rules and notifications live in the Prometheus stack; this package only
// exposes numbers.
//
// Adding a metric is one line at the place that knows the number:
//
//	var tmSearchFailures = promexport.NewCounter("tm_search_failures_total", "Fuzzy TM searches that failed.")
//
// Labels must have a small, fixed set of values (a queue name, a route
// pattern): never an id, a tenant, a user or any text a customer typed.
package promexport

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Namespace prefixes every metric registered here: openloc_<name>.
const Namespace = "openloc"

// registry holds every metric the process serves. Not the client library's
// global one, so a dependency that registers its own metrics there cannot
// add to what is served without a line here.
var registry = newRegistry()

func newRegistry() *prometheus.Registry {
	r := prometheus.NewRegistry()
	r.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)
	return r
}

// NewCounter registers a counter named openloc_<name>. Counter names end in
// _total.
func NewCounter(name, help string) prometheus.Counter {
	return promauto.With(registry).NewCounter(prometheus.CounterOpts{Namespace: Namespace, Name: name, Help: help})
}

// NewCounterVec registers a counter named openloc_<name> with labels.
func NewCounterVec(name, help string, labels ...string) *prometheus.CounterVec {
	return promauto.With(registry).NewCounterVec(prometheus.CounterOpts{Namespace: Namespace, Name: name, Help: help}, labels)
}

// NewGauge registers a gauge named openloc_<name>.
func NewGauge(name, help string) prometheus.Gauge {
	return promauto.With(registry).NewGauge(prometheus.GaugeOpts{Namespace: Namespace, Name: name, Help: help})
}

// NewGaugeVec registers a gauge named openloc_<name> with labels.
func NewGaugeVec(name, help string, labels ...string) *prometheus.GaugeVec {
	return promauto.With(registry).NewGaugeVec(prometheus.GaugeOpts{Namespace: Namespace, Name: name, Help: help}, labels)
}

// Register adds a collector that reads its numbers at scrape time, such as
// the one NewStateCollector returns. It panics on a name already registered,
// so a clash shows at startup.
func Register(c prometheus.Collector) {
	registry.MustRegister(c)
}

// Registry is the registry Serve exposes, for client-library helpers that
// take one (promauto.With). Prefer the New* functions, which add the prefix.
func Registry() *prometheus.Registry {
	return registry
}

// NewHistogram registers a histogram named openloc_<name>, with the client
// library's default buckets (5 ms to 10 s) when buckets is nil.
func NewHistogram(name, help string, buckets []float64) prometheus.Histogram {
	return promauto.With(registry).NewHistogram(prometheus.HistogramOpts{Namespace: Namespace, Name: name, Help: help, Buckets: buckets})
}

// NewHistogramVec registers a histogram named openloc_<name> with labels.
func NewHistogramVec(name, help string, buckets []float64, labels ...string) *prometheus.HistogramVec {
	return promauto.With(registry).NewHistogramVec(prometheus.HistogramOpts{Namespace: Namespace, Name: name, Help: help, Buckets: buckets}, labels)
}
