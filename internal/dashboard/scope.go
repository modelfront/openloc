package dashboard

import (
	"context"

	"openloc/internal/auth"
	"openloc/internal/dashboarddefaults"
	"openloc/internal/metrics"
)

// ReadScope is whose work the caller's charts and metric queries read: the
// org's own projects or, in a vendor org, the vendor's own work in its
// client's projects. The dashboards themselves stay rows of the caller's org
// either way.
func ReadScope(ctx context.Context) metrics.Scope {
	return readScope(ctx)
}

func readScope(ctx context.Context) metrics.Scope {
	if v, ok := auth.VendorOrgFromContext(ctx); ok {
		return metrics.Scope{TenantID: v.ClientTenantID, VendorID: v.VendorTenantID}
	}
	return metrics.Scope{TenantID: auth.TenantIDFromContext(ctx)}
}

// defaultsFor is the set of default dashboards the scope's org gets.
func defaultsFor(sc metrics.Scope) []dashboarddefaults.DefaultDashboard {
	if sc.VendorID != 0 {
		return dashboarddefaults.VendorDefaults
	}
	return dashboarddefaults.Defaults
}
