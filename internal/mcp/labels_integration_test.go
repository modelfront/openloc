package mcp_test

import (
	"context"
	"testing"

	"openloc/internal/metrics"
)

// The MCP chart tools refuse a label that is not the caller's organization's,
// as the REST routes do, and store nothing when they refuse.
func TestIntegrationMCPChartToolsRefuseAForeignLabel(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))

	domain := func(tenantID int64) string {
		t.Helper()
		var id int64
		if err := f.pool.QueryRow(ctx, `SELECT id FROM label_definitions WHERE tenant_id = $1 AND system_key = 'domain'`,
			tenantID).Scan(&id); err != nil {
			t.Fatalf("domain label: %v", err)
		}
		return metrics.LabelDimKey(id)
	}
	own, foreign := domain(f.tenantA.ID), domain(f.tenantB.ID)

	chart := func(dim string, filters map[string]string) map[string]any {
		args := map[string]any{
			"dashboard": "Ops", "title": "Words by " + dim,
			"measure": "source_volume", "dimensions": []string{dim},
			"last_days": 30, "chart_type": "bar", "x_key": dim, "series": []string{"words"},
		}
		if filters != nil {
			args["filters"] = filters
		}
		return args
	}
	if isErr, text := callTool(t, s, "openloc_create_chart", chart(own, nil), nil); isErr {
		t.Fatalf("create_chart on own label: %s", text)
	}
	count := func() int {
		t.Helper()
		var n int
		if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM dashboard_charts WHERE tenant_id = $1`, f.tenantA.ID).Scan(&n); err != nil {
			t.Fatalf("count charts: %v", err)
		}
		return n
	}
	before := count()
	if isErr, _ := callTool(t, s, "openloc_create_chart", chart(foreign, nil), nil); !isErr {
		t.Error("create_chart grouped by another organization's label should fail")
	}
	var deleted int64
	if err := f.pool.QueryRow(ctx, `INSERT INTO label_definitions (tenant_id, name, deleted_at) VALUES ($1, 'Gone', now()) RETURNING id`,
		f.tenantA.ID).Scan(&deleted); err != nil {
		t.Fatalf("seed deleted label: %v", err)
	}
	if isErr, _ := callTool(t, s, "openloc_create_chart", chart(metrics.LabelDimKey(deleted), nil), nil); !isErr {
		t.Error("create_chart grouped by a deleted label should fail")
	}
	if isErr, _ := callTool(t, s, "openloc_create_chart", chart("target_language", map[string]string{foreign: "Secret"}), nil); !isErr {
		t.Error("create_chart filtered by another organization's label should fail")
	}
	if n := count(); n != before {
		t.Errorf("refused create_chart calls stored charts: %d → %d", before, n)
	}

	filters := func() string {
		t.Helper()
		var raw string
		if err := f.pool.QueryRow(ctx, `SELECT filters::text FROM dashboards WHERE tenant_id = $1 AND name = 'Ops'`, f.tenantA.ID).Scan(&raw); err != nil {
			t.Fatalf("read filters: %v", err)
		}
		return raw
	}
	dashBefore := filters()
	if isErr, _ := callTool(t, s, "openloc_set_dashboard_filters", map[string]any{
		"dashboard": "Ops", "controls": []string{foreign},
	}, nil); !isErr {
		t.Error("set_dashboard_filters with another organization's label should fail")
	}
	if isErr, _ := callTool(t, s, "openloc_set_chart_filters", map[string]any{
		"dashboard": "Ops", "chart": "Words by " + own, "controls": []string{foreign},
	}, nil); !isErr {
		t.Error("set_chart_filters with another organization's label should fail")
	}
	if after := filters(); after != dashBefore {
		t.Errorf("refused set_dashboard_filters changed the row: %s → %s", dashBefore, after)
	}
	var controls string
	if err := f.pool.QueryRow(ctx, `SELECT coalesce(controls::text, '') FROM dashboard_charts WHERE tenant_id = $1 AND title = $2`,
		f.tenantA.ID, "Words by "+own).Scan(&controls); err != nil {
		t.Fatalf("read chart controls: %v", err)
	}
	if controls != "" && controls != `{"controls": []}` {
		t.Errorf("refused set_chart_filters stored controls %s", controls)
	}

	if isErr, text := callTool(t, s, "openloc_set_dashboard_filters", map[string]any{
		"dashboard": "Ops", "controls": []string{own},
	}, nil); isErr {
		t.Errorf("set_dashboard_filters with own label: %s", text)
	}
}
