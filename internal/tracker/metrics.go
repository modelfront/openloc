package tracker

import (
	"context"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/promexport"
)

// metricsTimeout bounds one scrape's read of the outbox.
const metricsTimeout = 3 * time.Second

var parkedDesc = prometheus.NewDesc(promexport.Namespace+"_tracker_outbox_parked",
	"Removals and org deletes the issue tracker refused 5 times; they wait for a person.", nil, nil)

// collector reads the parked count at scrape time; when the outbox cannot be
// read, the number is left out of the scrape.
type collector struct{ q db.Querier }

// NewCollector exposes the outbox's parked count to Prometheus.
func NewCollector(q db.Querier) prometheus.Collector { return collector{q: q} }

func (c collector) Describe(ch chan<- *prometheus.Desc) { ch <- parkedDesc }

func (c collector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), metricsTimeout)
	defer cancel()
	n, err := c.q.CountTrackerOutboxParked(ctx, maxOutboxAttempts)
	if err != nil {
		logging.Warn(ctx, err, "tracker metrics: the outbox is unreadable", "tracker-metrics-failed")
		return
	}
	ch <- prometheus.MustNewConstMetric(parkedDesc, prometheus.GaugeValue, float64(n))
}
