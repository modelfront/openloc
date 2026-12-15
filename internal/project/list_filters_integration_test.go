package project_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// The project list keeps every project by default, portal requests included,
// and filters on where a project was made (?created_via), who made it
// (?creator=team|customers), its workflow (?workflow=ai|human, ?workflow_id)
// and its label picks (?labels). No filter reaches another tenant's projects.
func TestIntegrationProjectListFilters(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "TestCorp")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@test.com", "pass", "owner")
	requester := testutil.SeedUserWithRole(t, q, tenant.ID, "requester@test.com", "pass", "requester")
	other := testutil.SeedTenant(t, q, "OtherCorp")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "other@test.com", "pass", "owner")

	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	workflow := func(tenantID int64, name string) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO workflows (tenant_id, name) VALUES ($1, $2) RETURNING id`, tenantID, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	rawMT, review := workflow(tenant.ID, "Raw MT"), workflow(tenant.ID, "Review")
	otherRawMT := workflow(other.ID, "Raw MT")

	// project makes a draft and sets where it came from, who made it, and
	// its steps (step types) copied from a library workflow.
	project := func(name, via string, by, tenantID, workflowID int64, steps ...string) int64 {
		t.Helper()
		id, _ := createProject(t, q, router, map[string]any{
			"name": name, "source_language": "en", "target_languages": []string{"de"}, "status": "draft",
		}, owner.ID, tenant.ID)
		exec(`UPDATE projects SET created_via = $2, created_by = $3, tenant_id = $4 WHERE id = $1`, id, via, by, tenantID)
		exec(`UPDATE settings_profiles SET workflow_id = $2, tenant_id = $3
		      WHERE id = (SELECT settings_profile_id FROM projects WHERE id = $1)`, id, workflowID, tenantID)
		for i, s := range steps {
			exec(`INSERT INTO workflow_steps (settings_profile_id, name, step_order, step_type)
			      SELECT settings_profile_id, $2, $3, $4 FROM projects WHERE id = $1`, id, fmt.Sprintf("Step %d", i), i, s)
		}
		return id
	}
	appAI := project("App AI", "app", owner.ID, tenant.ID, rawMT, "ai")
	project("App human", "app", owner.ID, tenant.ID, review, "ai", "human")
	portal := project("Portal AI", "portal", requester.ID, tenant.ID, rawMT, "ai")
	apiHybrid := project("API hybrid", "api", owner.ID, tenant.ID, review, "hybrid")
	project("MCP raw MT", "mcp", owner.ID, tenant.ID, rawMT, "pretranslate")
	project("Integration human", "integration", owner.ID, tenant.ID, review, "human")
	otherAI := project("Other tenant AI", "portal", otherOwner.ID, other.ID, otherRawMT, "ai")

	domain := testutil.SeedProjectSystemLabel(t, q, tenant.ID, appAI, "domain", "Legal")
	testutil.SeedProjectSystemLabel(t, q, tenant.ID, portal, "domain", "Medical")
	customer := testutil.SeedProjectSystemLabel(t, q, tenant.ID, appAI, "customer", "Acme")
	otherDomain := testutil.SeedProjectSystemLabel(t, q, other.ID, otherAI, "domain", "Legal")
	// A second Legal project without the Acme customer: two picks must both match.
	if err := q.SetProjectLabel(ctx, db.SetProjectLabelParams{
		ProjectID: apiHybrid, LabelDefinitionID: domain.LabelDefinitionID, LabelValueID: domain.ID,
	}); err != nil {
		t.Fatal(err)
	}

	names := func(query string) []string {
		t.Helper()
		rec := testutil.DoRequest(t, router, "GET", "/api/projects"+query, nil, owner.ID, tenant.ID)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var page listResp
		testutil.DecodeJSON(t, rec, &page)
		out := make([]string, 0, len(page.Data))
		for _, p := range page.Data {
			out = append(out, p.Name)
		}
		slices.Sort(out)
		return out
	}
	all := []string{"API hybrid", "App AI", "App human", "Integration human", "MCP raw MT", "Portal AI"}

	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"", all},
		{"?created_via=all", all},
		{"?created_via=app", []string{"App AI", "App human"}},
		{"?created_via=portal", []string{"Portal AI"}},
		{"?created_via=api", []string{"API hybrid"}},
		{"?created_via=mcp", []string{"MCP raw MT"}},
		{"?created_via=integration", []string{"Integration human"}},
		{"?creator=customers", []string{"Portal AI"}},
		{"?creator=team", []string{"API hybrid", "App AI", "App human", "Integration human", "MCP raw MT"}},
		{"?workflow=ai", []string{"App AI", "MCP raw MT", "Portal AI"}},
		{"?workflow=human", []string{"API hybrid", "App human", "Integration human"}},
		{fmt.Sprintf("?workflow_id=%d", review), []string{"API hybrid", "App human", "Integration human"}},
		{fmt.Sprintf("?workflow_id=%d", otherRawMT), []string{}},
		{fmt.Sprintf("?labels=%d", domain.ID), []string{"API hybrid", "App AI"}},
		{fmt.Sprintf("?labels=%d,%d", domain.ID, customer.ID), []string{"App AI"}},
		{fmt.Sprintf("?labels=%d", otherDomain.ID), []string{}},
		{"?workflow=ai&creator=team&created_via=mcp", []string{"MCP raw MT"}},
	} {
		if got := names(tc.query); !slices.Equal(got, tc.want) {
			t.Errorf("GET /api/projects%s: got %v, want %v", tc.query, got, tc.want)
		}
	}

	for _, bad := range []string{"?created_via=fax", "?creator=me", "?workflow=robot", "?workflow_id=x", "?labels=1,x", "?labels=0"} {
		rec := testutil.DoRequest(t, router, "GET", "/api/projects"+bad, nil, owner.ID, tenant.ID)
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
	}
}
