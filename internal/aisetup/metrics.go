package aisetup

import (
	"context"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/promexport"
)

// metricsTimeout bounds one scrape's read.
const metricsTimeout = 3 * time.Second

var waitingDesc = prometheus.NewDesc(promexport.Namespace+"_ai_setup_waiting",
	"Organizations whose AI engines still run on the trial AI credit although a key of their own could run them, or whose AI translation setup is still to be made.", nil, nil)

type collector struct{ q db.Querier }

// NewCollector exposes the organizations Sweep has work left for to
// Prometheus. When they cannot be read, the number is left out of the scrape.
func NewCollector(q db.Querier) prometheus.Collector { return collector{q: q} }

func (c collector) Describe(ch chan<- *prometheus.Desc) { ch <- waitingDesc }

func (c collector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), metricsTimeout)
	defer cancel()
	pending, err := pendingTenants(ctx, c.q)
	if err != nil {
		logging.Warn(ctx, err, "AI setup metrics: the organizations are unreadable", "ai-setup-metrics-failed")
		return
	}
	ch <- prometheus.MustNewConstMetric(waitingDesc, prometheus.GaugeValue, float64(len(pending)))
}
