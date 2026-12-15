package tmsearch

import (
	"context"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"openloc/internal/logging"
	"openloc/internal/promexport"
)

// metricsTimeout bounds one scrape's reads of the outbox and Elasticsearch.
const metricsTimeout = 3 * time.Second

var (
	reachableDesc = prometheus.NewDesc(promexport.Namespace+"_elasticsearch_reachable",
		"1 when this replica reaches Elasticsearch and the TM search index is ready, 0 when fuzzy TM lookups fail.",
		nil, nil)
	pendingDesc = prometheus.NewDesc(promexport.Namespace+"_tm_index_outbox_pending",
		"TM changes queued for the search index and not yet in it. The same on every replica.",
		nil, nil)
	oldestDesc = prometheus.NewDesc(promexport.Namespace+"_tm_index_outbox_oldest_seconds",
		"Age of the oldest TM change not yet in the search index; 0 when none is queued.",
		nil, nil)
	parkedDesc = prometheus.NewDesc(promexport.Namespace+"_tm_index_outbox_parked",
		"TM changes the search index rejected 5 times; they wait for `server tm-index-check --repair`.",
		nil, nil)
)

// collector reads the index's numbers at scrape time. When the outbox cannot
// be read, its three numbers are left out of the scrape (an alert on their
// absence catches that); reachability is always there.
type collector struct{ ix *Indexer }

// NewCollector exposes the TM search index's health to Prometheus.
func NewCollector(ix *Indexer) prometheus.Collector { return collector{ix: ix} }

func (c collector) Describe(ch chan<- *prometheus.Desc) {
	ch <- reachableDesc
	ch <- pendingDesc
	ch <- oldestDesc
	ch <- parkedDesc
}

func (c collector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), metricsTimeout)
	defer cancel()
	s, err := c.ix.Status(ctx)
	reachable := 0.0
	if s.Reachable && s.Ready {
		reachable = 1
	}
	ch <- prometheus.MustNewConstMetric(reachableDesc, prometheus.GaugeValue, reachable)
	if err != nil {
		logging.Warn(ctx, err, "TM index metrics: the outbox is unreadable", "tm-index-metrics-failed")
		return
	}
	ch <- prometheus.MustNewConstMetric(pendingDesc, prometheus.GaugeValue, float64(s.OutboxPending))
	ch <- prometheus.MustNewConstMetric(oldestDesc, prometheus.GaugeValue, s.OutboxOldest)
	ch <- prometheus.MustNewConstMetric(parkedDesc, prometheus.GaugeValue, float64(s.OutboxParked))
}
