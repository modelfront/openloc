package dashboard

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/metrics"
)

// Project labels ("label:<id>") are dimensions on every measure, so a label is
// a dashboard control on every chart. They are tenant data: the fixed lists
// here (filterableDims, AvailableControls) leave them out, and the client adds
// the tenant's labels from the metrics catalog.

// isDimControl reports whether a control filters by a dimension: one of the
// fixed filterable dimensions, or a label.
func isDimControl(name string) bool {
	if slices.Contains(filterableDims, name) {
		return true
	}
	_, ok := metrics.ParseLabelDim(name)
	return ok
}

// deadLabels refuses a "label:<id>" key that was never a label of the tenant,
// and reports which of the keys name a label the tenant has since deleted.
// Other keys pass; the metrics compiler judges those. Another tenant's label
// would only ever read as empty, but storing it would leave a chart that
// silently shows nothing.
func deadLabels(ctx context.Context, q db.Querier, tenantID int64, keys []string) (map[string]bool, error) {
	dead := map[string]bool{}
	checked := map[int64]bool{}
	for _, key := range keys {
		id, ok := metrics.ParseLabelDim(key)
		if !ok || checked[id] {
			continue
		}
		checked[id] = true
		st, err := q.GetLabelDefinitionState(ctx, db.GetLabelDefinitionStateParams{ID: id, TenantID: tenantID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, httputil.NewClientError(fmt.Sprintf("unknown label %q", key))
		}
		if err != nil {
			return nil, fmt.Errorf("check label %d: %w", id, err)
		}
		if st.Deleted {
			dead[key] = true
		}
	}
	return dead, nil
}

// CheckLabelKeys refuses a "label:<id>" key that is not a live label of the
// tenant. A deleted one passes only when it is in known, the keys the chart
// being edited already uses: that chart keeps rendering, as one empty bucket,
// and stays editable, while a new chart on a deleted label would show nothing.
func CheckLabelKeys(ctx context.Context, q db.Querier, tenantID int64, known []string, keys ...string) error {
	dead, err := deadLabels(ctx, q, tenantID, keys)
	if err != nil {
		return err
	}
	for key := range dead {
		if !slices.Contains(known, key) {
			return httputil.NewClientError(fmt.Sprintf("label %q has been deleted", key))
		}
	}
	return nil
}

// liveControls is CheckLabelKeys for a control list, which it returns without
// the controls on deleted labels: a dropdown for a label that is gone filters
// nothing, and dropping it on the next write is how the list sheds it.
func liveControls(ctx context.Context, q db.Querier, tenantID int64, controls []string) ([]string, error) {
	dead, err := deadLabels(ctx, q, tenantID, controls)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(controls), func(c string) bool { return dead[c] }), nil
}

// ValidateFor is Validate plus the tenant check on label controls. It returns
// the config to store, without controls on deleted labels.
func (c FilterConfig) ValidateFor(ctx context.Context, q db.Querier, tenantID int64) (FilterConfig, error) {
	if err := c.Validate(); err != nil {
		return FilterConfig{}, httputil.NewClientError(err.Error())
	}
	controls, err := liveControls(ctx, q, tenantID, c.Controls)
	if err != nil {
		return FilterConfig{}, err
	}
	return FilterConfig{Controls: controls}, nil
}

// validControls checks a control list for a handler and returns the config to
// store; when the list is refused it writes the error response itself.
func (h *Handler) validControls(w http.ResponseWriter, r *http.Request, cfg FilterConfig) (FilterConfig, bool) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	stored, err := cfg.ValidateFor(r.Context(), h.q, claims.TenantID)
	if err == nil {
		return stored, true
	}
	if msg, ok := httputil.AsClientError(err); ok {
		httputil.BadRequest(w, msg)
	} else {
		logging.Error(r.Context(), err, "checking dashboard controls failed", "dashboard-controls-check-failed")
		httputil.ServerError(w, "save", "filters")
	}
	return FilterConfig{}, false
}

// CatalogLabel is a label as a chart dimension: its key and its name.
type CatalogLabel struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// tenantLabels lists the tenant's live labels as dimensions, built-ins first,
// and names every one of them by key. The Customer label is named but not
// offered: it is the `customer` dimension already. A vendor org's charts read
// its client's projects, whose labels are the client's, so it gets none.
func tenantLabels(ctx context.Context, q db.Querier, tenantID int64) (offered []CatalogLabel, names map[string]string, err error) {
	if readScope(ctx).VendorID != 0 {
		return []CatalogLabel{}, map[string]string{}, nil
	}
	defs, err := q.ListLabelDefinitions(ctx, tenantID)
	if err != nil {
		return nil, nil, fmt.Errorf("list labels: %w", err)
	}
	offered = make([]CatalogLabel, 0, len(defs))
	names = make(map[string]string, len(defs))
	for _, d := range defs {
		key := metrics.LabelDimKey(d.ID)
		names[key] = d.Name
		if d.SystemKey == nil || *d.SystemKey != "customer" {
			offered = append(offered, CatalogLabel{Key: key, Name: d.Name})
		}
	}
	return offered, names, nil
}

// labelControls is the label keys a dashboard's "add filter" menus offer.
func labelControls(offered []CatalogLabel) []string {
	keys := make([]string, len(offered))
	for i, l := range offered {
		keys[i] = l.Key
	}
	return keys
}

// availableForCharts is AvailableForCharts plus the labels, which every chart
// takes; an empty dashboard offers nothing.
func availableForCharts(sc metrics.Scope, defs []ChartDefinition, labels []string) []string {
	out := AvailableForCharts(sc, defs)
	if len(defs) > 0 {
		out = append(out, labels...)
	}
	return out
}
