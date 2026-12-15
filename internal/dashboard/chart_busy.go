package dashboard

import (
	"net/http"

	"openloc/internal/httputil"
	"openloc/internal/metrics"
)

// writeChartBusy answers a chart whose query found every metric-query slot
// taken: the server is busy, and loading the chart again can work.
func writeChartBusy(w http.ResponseWriter) {
	httputil.Error(w, http.StatusServiceUnavailable, metrics.BusyMessage)
}
