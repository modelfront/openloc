package dashboard_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/metrics"
)

// A chart whose query finds every metric-query slot taken answers 503 with
// a message to try again, on the dashboard and through a share link alike.
func TestIntegrationDashboardChartDataBusyIs503(t *testing.T) {
	f := newFixture(t)
	token := f.share(t, f.userA.ID)

	release := metrics.HoldSlotsForTesting(f.pool, 50*time.Millisecond)
	defer release()
	for _, path := range []string{
		"/api/dashboards/charts/" + itoa(f.chartID) + "/data",
		"/api/shared/charts/" + token + "/data",
	} {
		rec := f.do(t, "GET", path, f.tenantA.ID)
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "Too many charts are loading") {
			t.Errorf("GET %s = %d %s, want 503 with the busy message", path, rec.Code, rec.Body.String())
		}
	}

	release()
	if rec := f.do(t, "GET", "/api/dashboards/charts/"+itoa(f.chartID)+"/data", f.tenantA.ID); rec.Code != http.StatusOK {
		t.Errorf("after the slots free up = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
}
