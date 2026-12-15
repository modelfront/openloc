package vendorwork_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// A vendor org's dashboards read its own work in its client's projects and
// name its people; the client's own work and the client's labels stay out,
// and the client still sees the vendor as one org.
func TestIntegrationVendorDashboardsNameItsOwnPeople(t *testing.T) {
	f := newVendorFixture(t)
	ctx := context.Background()
	// The vendor's linguist did Translation; the client's linguist does Review.
	if _, err := f.pool.Exec(ctx, `UPDATE job_step_assignments
		SET vendor_tenant_id = $2, assigned_to = $3, status = 'completed',
		    started_at = now() - interval '2 hours', completed_at = now() - interval '1 hour'
		WHERE id = $1`, f.translation, f.vendor.ID, f.vLing.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE job_step_assignments SET assigned_to = $2, status = 'in_progress' WHERE id = $1`,
		f.review, f.inLinguist.ID); err != nil {
		t.Fatal(err)
	}
	edit(t, f, 1, f.vLing.ID, f.translation)
	edit(t, f, 2, f.inLinguist.ID, f.review)

	// A vendor's reset installs the vendor's set.
	want(t, "vendor reset", f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/dashboards/reset-defaults", nil), http.StatusNoContent)
	people := dashboardNamed(t, f, f.vPM, f.vendor, "project_manager", "Productivity")
	if got := dashboardNames(t, f, f.vPM, f.vendor, "project_manager"); !slices.Equal(got, []string{"Productivity"}) {
		t.Errorf("vendor dashboards = %v, want Productivity", got)
	}
	// It also carries the breakdowns that are not a person's bars.
	chartNamed(t, f, f.vPM, f.vendor, "project_manager", people, "Edit rate by segment type")

	volume := chartNamed(t, f, f.vPM, f.vendor, "project_manager", people, "Post-editing volume")
	if got := usersIn(t, f, f.vPM, f.vendor, "project_manager", volume, ""); !slices.Equal(got, []string{f.vLing.Name}) {
		t.Errorf("vendor's post-editing volume by person = %v, want only %q", got, f.vLing.Name)
	}
	turnaround := chartNamed(t, f, f.vPM, f.vendor, "project_manager", people, "Step turnaround")
	if got := usersIn(t, f, f.vPM, f.vendor, "project_manager", turnaround, ""); !slices.Equal(got, []string{f.vLing.Name}) {
		t.Errorf("vendor's step turnaround by person = %v, want only %q", got, f.vLing.Name)
	}
	// A label in the query string is the client's: it is dropped, not read.
	if got := usersIn(t, f, f.vPM, f.vendor, "project_manager", volume, "?label:1=x&customer=Acme"); !slices.Equal(got, []string{f.vLing.Name}) {
		t.Errorf("with a label and a customer selected = %v, want them ignored", got)
	}
	var options struct {
		Data map[string][]string `json:"data"`
	}
	r := f.as(t, f.vPM, f.vendor, "project_manager", "GET", fmt.Sprintf("/api/dashboards/%d/filter-options", people), nil)
	want(t, "vendor filter options", r, http.StatusOK)
	decode(t, r, &options)
	if got := options.Data["user"]; !slices.Equal(got, []string{f.vLing.Name}) {
		t.Errorf("vendor's person dropdown = %v, want only %q", got, f.vLing.Name)
	}

	// The chart builder offers only the measures about people's work, no labels.
	var catalog struct {
		Data struct {
			Measures []struct {
				Name string `json:"name"`
			} `json:"measures"`
			Labels []any `json:"labels"`
		} `json:"data"`
	}
	r = f.as(t, f.vPM, f.vendor, "project_manager", "GET", "/api/dashboards/metrics-catalog", nil)
	want(t, "vendor catalog", r, http.StatusOK)
	decode(t, r, &catalog)
	var measures []string
	for _, m := range catalog.Data.Measures {
		measures = append(measures, m.Name)
	}
	if want := []string{"editing_time", "post_edit_effort", "step_turnaround", "words_per_hour", "words_processed"}; !slices.Equal(measures, want) || len(catalog.Data.Labels) != 0 {
		t.Errorf("vendor catalog = %v with labels %v, want %v and none", measures, catalog.Data.Labels, want)
	}
	// A chart on a client-only measure is refused.
	r = f.as(t, f.vAdmin, f.vendor, "admin", "POST", fmt.Sprintf("/api/dashboards/%d/charts", people), map[string]any{
		"title": "MT", "measure": "mt_engine_usage", "dimensions": []string{"week"}, "x_key": "week",
		"series": []string{"words"}, "chart_type": "bar",
	})
	want(t, "a client measure on a vendor dashboard", r, http.StatusUnprocessableEntity)

	// A vendor's linguist does not browse dashboards.
	want(t, "vendor linguist", f.as(t, f.vLing, f.vendor, "linguist", "GET", "/api/dashboards/", nil), http.StatusForbidden)

	// The client sees its own person and the vendor as one org.
	want(t, "client reset", f.as(t, f.owner, f.client, "owner", "POST", "/api/dashboards/reset-defaults", nil), http.StatusNoContent)
	clientPeople := dashboardNamed(t, f, f.owner, f.client, "owner", "Productivity")
	clientVolume := chartNamed(t, f, f.owner, f.client, "owner", clientPeople, "Post-editing volume")
	got := usersIn(t, f, f.owner, f.client, "owner", clientVolume, "")
	if !slices.Contains(got, f.vendor.Name) || !slices.Contains(got, f.inLinguist.Name) || slices.Contains(got, f.vLing.Name) {
		t.Errorf("client's post-editing volume by person = %v, want %q and %q, never %q", got, f.vendor.Name, f.inLinguist.Name, f.vLing.Name)
	}
}

// edit writes a timed human edit of a new two-word segment by user on a step.
func edit(t *testing.T, f vendorFixture, pos int32, by, step int64) {
	t.Helper()
	seg := testutil.SeedSegment(t, f.q, f.job.FileID, fmt.Sprintf("two words %d", pos), pos)
	tr := testutil.SeedTranslation(t, f.q, seg.ID, "de", "needs_review")
	ms, dist, text := int64(60000), int32(2), "Hallo"
	if _, err := f.q.InsertTranslationHistory(context.Background(), db.InsertTranslationHistoryParams{
		TranslationID: tr.ID, Kind: "human", Text: &text, CreatedBy: &by,
		EditingTimeMs: &ms, EditDistance: &dist, JobStepAssignmentID: &step, Details: []byte("{}"),
	}); err != nil {
		t.Fatal(err)
	}
}

func decode(t *testing.T, r *testRec, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(r.body), v); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
}

type dashboardRow struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func dashboardNames(t *testing.T, f vendorFixture, u db.User, tenant db.Tenant, role string) []string {
	t.Helper()
	var out struct {
		Data []dashboardRow `json:"data"`
	}
	r := f.as(t, u, tenant, role, "GET", "/api/dashboards/", nil)
	want(t, "list dashboards", r, http.StatusOK)
	decode(t, r, &out)
	names := make([]string, 0, len(out.Data))
	for _, d := range out.Data {
		names = append(names, d.Name)
	}
	return names
}

func dashboardNamed(t *testing.T, f vendorFixture, u db.User, tenant db.Tenant, role, name string) int64 {
	t.Helper()
	var out struct {
		Data []dashboardRow `json:"data"`
	}
	r := f.as(t, u, tenant, role, "GET", "/api/dashboards/", nil)
	want(t, "list dashboards", r, http.StatusOK)
	decode(t, r, &out)
	for _, d := range out.Data {
		if d.Name == name {
			return d.ID
		}
	}
	t.Fatalf("no dashboard %q in %s", name, r.body)
	return 0
}

func chartNamed(t *testing.T, f vendorFixture, u db.User, tenant db.Tenant, role string, dashboardID int64, title string) int64 {
	t.Helper()
	var out struct {
		Data struct {
			Charts []struct {
				ID    int64  `json:"id"`
				Title string `json:"title"`
			} `json:"charts"`
		} `json:"data"`
	}
	r := f.as(t, u, tenant, role, "GET", fmt.Sprintf("/api/dashboards/%d", dashboardID), nil)
	want(t, "get dashboard", r, http.StatusOK)
	decode(t, r, &out)
	for _, c := range out.Data.Charts {
		if c.Title == title {
			return c.ID
		}
	}
	t.Fatalf("no chart %q in %s", title, r.body)
	return 0
}

// usersIn lists the person column of a chart's data, sorted.
func usersIn(t *testing.T, f vendorFixture, u db.User, tenant db.Tenant, role string, chartID int64, query string) []string {
	t.Helper()
	var out struct {
		Data struct {
			Rows []map[string]any `json:"rows"`
		} `json:"data"`
	}
	r := f.as(t, u, tenant, role, "GET", fmt.Sprintf("/api/dashboards/charts/%d/data%s", chartID, query), nil)
	want(t, "chart data", r, http.StatusOK)
	decode(t, r, &out)
	var names []string
	for _, row := range out.Data.Rows {
		if name, _ := row["user"].(string); name != "" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}
