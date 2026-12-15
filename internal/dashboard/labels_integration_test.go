// Project labels as chart dimensions and dashboard controls: the catalog
// offers the tenant's own labels, writes refuse another tenant's, and a label
// control narrows the cards.
package dashboard_test

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"openloc/internal/metrics"
	"openloc/internal/testutil"
)

// labelFixture labels tenant A's project Domain=Legal, gives it one history
// event so the options query has data, and labels a tenant B project too.
type labelFixture struct {
	*fixture
	domainA, domainB, customerA string
}

func newLabelFixture(t *testing.T) *labelFixture {
	t.Helper()
	f := &labelFixture{fixture: newFixture(t)}
	ctx := context.Background()
	var projectA, translationA int64
	if err := f.pool.QueryRow(ctx, `
		SELECT p.id, t.id FROM projects p JOIN files fl ON fl.project_id = p.id
		JOIN segments s ON s.file_id = fl.id JOIN translations t ON t.segment_id = s.id
		WHERE p.tenant_id = $1 AND p.name = 'Dash Alpha'`, f.tenantA.ID).Scan(&projectA, &translationA); err != nil {
		t.Fatalf("fixture project: %v", err)
	}
	if _, err := f.pool.Exec(ctx,
		`INSERT INTO translation_history (translation_id, kind, text) VALUES ($1, 'mt', 'x')`, translationA); err != nil {
		t.Fatalf("seed history: %v", err)
	}
	f.domainA = metrics.LabelDimKey(testutil.SeedProjectSystemLabel(t, f.q, f.tenantA.ID, projectA, "domain", "Legal").LabelDefinitionID)
	f.customerA = metrics.LabelDimKey(testutil.SeedProjectSystemLabel(t, f.q, f.tenantA.ID, projectA, "customer", "Acme").LabelDefinitionID)

	projectB := testutil.SeedProject(t, f.q, f.tenantB.ID, "Dash Beta", "en", []string{"de"})
	f.domainB = metrics.LabelDimKey(testutil.SeedProjectSystemLabel(t, f.q, f.tenantB.ID, projectB.ID, "domain", "Secret").LabelDefinitionID)
	return f
}

func TestIntegrationMetricsCatalogOffersTheTenantsLabels(t *testing.T) {
	f := newLabelFixture(t)

	rec := f.do(t, http.MethodGet, "/api/dashboards/metrics-catalog", f.tenantA.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("catalog: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Data struct {
			Measures []struct {
				Name       string   `json:"name"`
				Dimensions []string `json:"dimensions"`
				Filters    []string `json:"filters"`
			} `json:"measures"`
			Labels []struct {
				Key  string `json:"key"`
				Name string `json:"name"`
			} `json:"labels"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	var keys []string
	for _, l := range out.Data.Labels {
		keys = append(keys, l.Key)
		if l.Key == f.domainA && l.Name != "Domain" {
			t.Errorf("domain label named %q, want Domain", l.Name)
		}
	}
	if !slices.Contains(keys, f.domainA) {
		t.Errorf("labels %v miss the tenant's Domain %s", keys, f.domainA)
	}
	if slices.Contains(keys, f.domainB) {
		t.Errorf("labels %v include another tenant's label %s", keys, f.domainB)
	}
	// Customer is already the `customer` dimension; offering it twice would
	// put two identical choices in the picker.
	if slices.Contains(keys, f.customerA) {
		t.Errorf("labels %v include the Customer label", keys)
	}
	for _, m := range out.Data.Measures {
		if !slices.Contains(m.Dimensions, f.domainA) || !slices.Contains(m.Filters, f.domainA) {
			t.Errorf("%s: dimensions %v / filters %v miss %s", m.Name, m.Dimensions, m.Filters, f.domainA)
		}
	}
}

func TestIntegrationChartWritesRefuseAForeignLabel(t *testing.T) {
	f := newLabelFixture(t)
	chart := func(label string) string {
		return `{"title":"By domain","measure":"qa_issues","dimensions":["` + label + `"],` +
			`"chart_type":"bar","x_key":"` + label + `","series":["issues"],"controls":["` + label + `"]}`
	}
	charts := "/api/dashboards/" + itoa(f.dashID) + "/charts"

	if rec := f.doBody(t, http.MethodPost, charts, f.tenantA.ID, chart(f.domainB)); rec.Code != http.StatusBadRequest {
		t.Errorf("chart on tenant B's label: want 400, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.doBody(t, http.MethodPost, charts, f.tenantA.ID, chart("label:999999999")); rec.Code != http.StatusBadRequest {
		t.Errorf("chart on a missing label: want 400, got %d %s", rec.Code, rec.Body.String())
	}
	rec := f.doBody(t, http.MethodPost, charts, f.tenantA.ID, chart(f.domainA))
	if rec.Code != http.StatusCreated {
		t.Fatalf("chart on own label: want 201, got %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	var controls []byte
	if err := f.pool.QueryRow(context.Background(), `SELECT controls FROM dashboard_charts WHERE id = $1`, created.Data.ID).Scan(&controls); err != nil {
		t.Fatalf("read controls: %v", err)
	}
	if want := `{"controls": ["` + f.domainA + `"]}`; string(controls) != want {
		t.Errorf("stored controls = %s, want %s", controls, want)
	}

	filters := "/api/dashboards/" + itoa(f.dashID) + "/filters"
	if rec := f.doBody(t, http.MethodPut, filters, f.tenantA.ID, `{"controls":["`+f.domainB+`"]}`); rec.Code != http.StatusBadRequest {
		t.Errorf("dashboard control on tenant B's label: want 400, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.doBody(t, http.MethodPut, filters, f.tenantA.ID, `{"controls":["label:abc"]}`); rec.Code != http.StatusBadRequest {
		t.Errorf("malformed label control: want 400, got %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.doBody(t, http.MethodPut, filters, f.tenantA.ID, `{"controls":["`+f.domainA+`"]}`); rec.Code != http.StatusNoContent {
		t.Errorf("dashboard control on own label: want 204, got %d %s", rec.Code, rec.Body.String())
	}
	chartFilters := "/api/dashboards/charts/" + itoa(f.chartID) + "/filters"
	if rec := f.doBody(t, http.MethodPut, chartFilters, f.tenantA.ID, `{"controls":["`+f.domainB+`"]}`); rec.Code != http.StatusBadRequest {
		t.Errorf("chart control on tenant B's label: want 400, got %d %s", rec.Code, rec.Body.String())
	}
}

// A label control narrows a chart that never mentions labels, and its options
// list the values the window has data for.
func TestIntegrationLabelControlNarrowsAndLists(t *testing.T) {
	f := newLabelFixture(t)
	if rec := f.doBody(t, http.MethodPut, "/api/dashboards/"+itoa(f.dashID)+"/filters",
		f.tenantA.ID, `{"controls":["`+f.domainA+`"]}`); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT filters: %d %s", rec.Code, rec.Body.String())
	}

	rows := func(domain string) int {
		t.Helper()
		path := "/api/dashboards/charts/" + itoa(f.chartID) + "/data?" + url.Values{f.domainA: {domain}}.Encode()
		rec := f.do(t, http.MethodGet, path, f.tenantA.ID)
		if rec.Code != http.StatusOK {
			t.Fatalf("data: %d %s", rec.Code, rec.Body.String())
		}
		var env struct {
			Data struct {
				Rows []map[string]any `json:"rows"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return len(env.Data.Rows)
	}
	if n := rows("Legal"); n != 1 {
		t.Errorf("domain=Legal: %d rows, want the one QA issue", n)
	}
	if n := rows("Medical"); n != 0 {
		t.Errorf("domain=Medical: %d rows, want none", n)
	}

	rec := f.do(t, http.MethodGet, "/api/dashboards/"+itoa(f.dashID)+"/filter-options", f.tenantA.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("filter-options: %d %s", rec.Code, rec.Body.String())
	}
	var opts struct {
		Data map[string][]string `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &opts); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got := opts.Data[f.domainA]; !slices.Equal(got, []string{"Legal"}) {
		t.Errorf("domain options = %v, want [Legal]", got)
	}
}

// Every chart takes a label, so the "add filter" menus offer the tenant's
// labels, and a shared chart names the labels it uses.
func TestIntegrationLabelControlsAreOfferedAndNamed(t *testing.T) {
	f := newLabelFixture(t)

	rec := f.do(t, http.MethodGet, "/api/dashboards/"+itoa(f.dashID), f.tenantA.ID)
	if rec.Code != http.StatusOK {
		t.Fatalf("get: %d %s", rec.Code, rec.Body.String())
	}
	var detail struct {
		Data struct {
			Available []string `json:"available_controls"`
			Charts    []struct {
				Available []string `json:"available_controls"`
			} `json:"charts"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !slices.Contains(detail.Data.Available, f.domainA) || slices.Contains(detail.Data.Available, f.domainB) {
		t.Errorf("dashboard menu %v: want %s, not %s", detail.Data.Available, f.domainA, f.domainB)
	}
	if len(detail.Data.Charts) != 1 || !slices.Contains(detail.Data.Charts[0].Available, f.domainA) {
		t.Errorf("chart menu %+v: want %s", detail.Data.Charts, f.domainA)
	}

	if rec := f.doBody(t, http.MethodPut, "/api/dashboards/"+itoa(f.dashID)+"/filters",
		f.tenantA.ID, `{"controls":["`+f.domainA+`"]}`); rec.Code != http.StatusNoContent {
		t.Fatalf("PUT filters: %d %s", rec.Code, rec.Body.String())
	}
	share := f.do(t, http.MethodPost, "/api/dashboards/charts/"+itoa(f.chartID)+"/share", f.tenantA.ID)
	var token struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(share.Body.Bytes(), &token); err != nil || token.Data.Token == "" {
		t.Fatalf("share: %d %s", share.Code, share.Body.String())
	}
	rec = f.do(t, http.MethodGet, "/api/shared/charts/"+token.Data.Token, f.tenantA.ID)
	var shared struct {
		Data struct {
			LabelNames map[string]string `json:"label_names"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &shared); err != nil {
		t.Fatalf("decode shared: %v — %s", err, rec.Body.String())
	}
	if want := map[string]string{f.domainA: "Domain"}; !maps.Equal(shared.Data.LabelNames, want) {
		t.Errorf("shared label names = %v, want %v", shared.Data.LabelNames, want)
	}
}

func TestIntegrationPinnedFiltersRefuseAForeignLabel(t *testing.T) {
	f := newLabelFixture(t)
	f.call(t, "POST", "/api/dashboards/"+itoa(f.dashID)+"/pin", "", 204)
	list := f.pinnedList(t)
	if len(list) != 1 {
		t.Fatalf("pinned list = %+v, want one", list)
	}
	path := "/api/dashboards/pinned/" + itoa(list[0].ID) + "/filters"
	stored := func() string {
		t.Helper()
		var raw []byte
		if err := f.pool.QueryRow(context.Background(), `SELECT filters FROM pinned_dashboards WHERE id = $1`, list[0].ID).Scan(&raw); err != nil {
			t.Fatalf("read pinned filters: %v", err)
		}
		return string(raw)
	}
	before := stored()
	f.call(t, "PUT", path, `{"controls":["`+f.domainB+`"]}`, 400)
	if after := stored(); after != before {
		t.Errorf("refused write changed the pinned filters: %s → %s", before, after)
	}
	f.call(t, "PUT", path, `{"controls":["`+f.domainA+`"]}`, 204)
}

// A label deleted while a control or a chart uses it never blocks a later
// write: a control list sheds it, and a chart grouped by it stays editable.
func TestIntegrationDeletedLabelNeverBlocksAWrite(t *testing.T) {
	f := newLabelFixture(t)
	ctx := context.Background()
	var id int64
	if err := f.pool.QueryRow(ctx, `INSERT INTO label_definitions (tenant_id, name) VALUES ($1, 'Region') RETURNING id`,
		f.tenantA.ID).Scan(&id); err != nil {
		t.Fatalf("seed label: %v", err)
	}
	region := metrics.LabelDimKey(id)

	filters := "/api/dashboards/" + itoa(f.dashID) + "/filters"
	f.call(t, "PUT", filters, `{"controls":["date_range","`+region+`"]}`, 204)
	chart := func(chartType string) string {
		return `{"title":"By region","measure":"qa_issues","dimensions":["` + region + `"],` +
			`"chart_type":"` + chartType + `","x_key":"` + region + `","series":["issues"],"controls":["` + region + `","date_range"]}`
	}
	rec := f.call(t, "POST", "/api/dashboards/"+itoa(f.dashID)+"/charts", chart("bar"), 201)
	var created struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if _, err := f.pool.Exec(ctx, `UPDATE label_definitions SET deleted_at = now() WHERE id = $1`, id); err != nil {
		t.Fatalf("delete label: %v", err)
	}

	f.call(t, "PUT", filters, `{"controls":["date_range","`+region+`","customer"]}`, 204)
	var dash []byte
	if err := f.pool.QueryRow(ctx, `SELECT filters FROM dashboards WHERE id = $1`, f.dashID).Scan(&dash); err != nil {
		t.Fatalf("read filters: %v", err)
	}
	if want := `{"controls": ["date_range", "customer"]}`; string(dash) != want {
		t.Errorf("dashboard controls = %s, want %s", dash, want)
	}

	f.call(t, "PUT", "/api/dashboards/charts/"+itoa(created.Data.ID), chart("pie"), 204)
	var def, controls []byte
	if err := f.pool.QueryRow(ctx, `SELECT definition, controls FROM dashboard_charts WHERE id = $1`, created.Data.ID).Scan(&def, &controls); err != nil {
		t.Fatalf("read chart: %v", err)
	}
	var d struct {
		Dimensions []string `json:"dimensions"`
	}
	if err := json.Unmarshal(def, &d); err != nil || !slices.Equal(d.Dimensions, []string{region}) {
		t.Errorf("chart dimensions = %s, want [%s]", def, region)
	}
	if want := `{"controls": ["date_range"]}`; string(controls) != want {
		t.Errorf("chart controls = %s, want %s", controls, want)
	}
}

// A new chart on a deleted label would show nothing, so it is refused; and a
// control on a deleted label is removed without freezing its value, which
// would empty every chart for good.
func TestIntegrationDeletedLabelIsNeitherChartedNorFrozen(t *testing.T) {
	f := newLabelFixture(t)
	ctx := context.Background()
	var id int64
	if err := f.pool.QueryRow(ctx, `INSERT INTO label_definitions (tenant_id, name) VALUES ($1, 'Region') RETURNING id`,
		f.tenantA.ID).Scan(&id); err != nil {
		t.Fatalf("seed label: %v", err)
	}
	region := metrics.LabelDimKey(id)
	f.call(t, "PUT", "/api/dashboards/"+itoa(f.dashID)+"/filters", `{"controls":["`+region+`"]}`, 204)
	if _, err := f.pool.Exec(ctx, `UPDATE label_definitions SET deleted_at = now() WHERE id = $1`, id); err != nil {
		t.Fatalf("delete label: %v", err)
	}

	f.call(t, "POST", "/api/dashboards/"+itoa(f.dashID)+"/charts",
		`{"title":"By region","measure":"qa_issues","dimensions":["`+region+`"],"chart_type":"bar","x_key":"`+region+`","series":["issues"]}`, 400)

	var before []byte
	if err := f.pool.QueryRow(ctx, `SELECT definition FROM dashboard_charts WHERE id = $1`, f.chartID).Scan(&before); err != nil {
		t.Fatalf("read chart: %v", err)
	}
	rec := f.call(t, "POST", "/api/dashboards/"+itoa(f.dashID)+"/filters/remove", `{"control":"`+region+`","value":"EMEA"}`, 200)
	var out struct {
		Data struct {
			Frozen int `json:"charts_frozen"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	var after []byte
	if err := f.pool.QueryRow(ctx, `SELECT definition FROM dashboard_charts WHERE id = $1`, f.chartID).Scan(&after); err != nil {
		t.Fatalf("read chart: %v", err)
	}
	if out.Data.Frozen != 0 || string(after) != string(before) {
		t.Errorf("removing a deleted label's control froze it: %d charts, %s → %s", out.Data.Frozen, before, after)
	}
}
