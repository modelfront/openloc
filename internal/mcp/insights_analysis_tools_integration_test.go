package mcp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/analysis"
	"openloc/internal/analysisbands"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// execSQL runs fixture set-up SQL that has no sqlc query (timestamps, counts).
func execSQL(t *testing.T, f *fixture, sql string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("exec %q: %v", sql, err)
	}
}

// seedWeightedJobA gives job A's three segments 10 words each, makes the first
// an exact TM match, sets the org's New weight to 50% and runs a saved
// analysis of job A. Expected: 10 exact words × 0% + 20 new words × 50% = 10
// weighted words.
func seedWeightedJobA(t *testing.T, f *fixture) {
	t.Helper()
	execSQL(t, f, `UPDATE segments SET word_count = 10 WHERE file_id = $1`, f.jobA.FileID)
	execSQL(t, f, `UPDATE translations SET origin = 'tm', tm_match_percent = 100
		WHERE id = (SELECT t.id FROM translations t JOIN segments s ON s.id = t.segment_id
		            WHERE s.file_id = $1 AND s.position = 0)`, f.jobA.FileID)
	bands := analysisbands.DefaultSetup
	bands.New = 50
	raw, err := json.Marshal(bands)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.q.UpdateTenantSettings(context.Background(), db.UpdateTenantSettingsParams{ID: f.tenantA.ID, AnalysisBands: raw}); err != nil {
		t.Fatal(err)
	}
	runSavedAnalysis(t, f, f.tenantA.ID, f.projectA.ID, f.jobA.ID)
}

// runSavedAnalysis runs a saved analysis of the jobs to completion.
func runSavedAnalysis(t *testing.T, f *fixture, tenantID, projectID int64, jobIDs ...int64) int64 {
	t.Helper()
	var id int64
	if err := f.pool.QueryRow(context.Background(), `INSERT INTO analyses (tenant_id, project_id, name, source_language, job_ids)
		VALUES ($1, $2, 'mcp', 'en', $3) RETURNING id`, tenantID, projectID, jobIDs).Scan(&id); err != nil {
		t.Fatalf("seed analysis: %v", err)
	}
	if err := analysis.NewService(f.q, pipeline.NewPgxTxRunner(f.pool)).Run(context.Background(), id, tenantID); err != nil {
		t.Fatalf("run analysis: %v", err)
	}
	return id
}

// The analysis tools read the newest completed saved analysis, with its
// weighted words.
func TestIntegrationMCPInsightsProjectAnalysisWeightsBands(t *testing.T) {
	f := newFixture(t)
	pm := testutil.SeedUserWithRole(t, f.q, f.tenantA.ID, "pm-analysis@test.com", "pass", "project_manager")
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, pm.ID))

	// No saved analysis yet: the tool says how to start one.
	if isErr, text := callTool(t, s, "openloc_get_project_analysis", map[string]any{"project_id": f.projectA.ID}, nil); !isErr || !strings.Contains(text, "openloc_save_analysis") {
		t.Fatalf("no analysis yet: want an error naming openloc_save_analysis, got %v %q", isErr, text)
	}
	seedWeightedJobA(t, f)

	type weighted struct {
		Tm100 int32 `json:"tm_100"`
		New   int32 `json:"new"`
		Total int32 `json:"total"`
	}
	var analysis struct {
		ID      int64 `json:"id"`
		Weights struct {
			New int32 `json:"new"`
		} `json:"weights"`
		Breakdowns []struct {
			Tm100Words int32     `json:"tm_100_words"`
			NewWords   int32     `json:"new_words"`
			Weighted   *weighted `json:"weighted_words"`
		} `json:"breakdowns"`
	}
	if isErr, text := callTool(t, s, "openloc_get_project_analysis", map[string]any{"project_id": f.projectA.ID}, &analysis); isErr {
		t.Fatalf("get_project_analysis: %s", text)
	}
	if analysis.Weights.New != 50 || len(analysis.Breakdowns) != 1 {
		t.Fatalf("want the New weight 50 and one breakdown, got %+v", analysis)
	}
	b := analysis.Breakdowns[0]
	if b.Tm100Words != 10 || b.NewWords != 20 || b.Weighted == nil || *b.Weighted != (weighted{0, 10, 10}) {
		t.Errorf("words 100%%/new = %d/%d, weighted = %+v; want 10/20 and {0 10 10}", b.Tm100Words, b.NewWords, b.Weighted)
	}

	// The job tool reads only the job's row, from the newest analysis that
	// counts the job: a newer analysis of another job of the project is not
	// it, and the other job's row is never shown.
	firstID := analysis.ID
	other := testutil.SeedJob(t, f.q, testutil.SeedFile(t, f.q, f.projectA.ID, "other.txt", db.FileFormatTxt).ID, f.jobA.TargetLanguage)
	pairID := runSavedAnalysis(t, f, f.tenantA.ID, f.projectA.ID, f.jobA.ID, other.ID)
	otherOnlyID := runSavedAnalysis(t, f, f.tenantA.ID, f.projectA.ID, other.ID)
	var job struct {
		AnalysisID int64 `json:"analysis_id"`
		Breakdown  *struct {
			JobID    int64     `json:"job_id"`
			Weighted *weighted `json:"weighted_words"`
		} `json:"breakdown"`
	}
	if isErr, text := callTool(t, s, "openloc_get_job_analysis", map[string]any{"job_id": f.jobA.ID}, &job); isErr {
		t.Fatalf("get_job_analysis: %s", text)
	}
	if job.AnalysisID != pairID || job.Breakdown == nil || job.Breakdown.JobID != f.jobA.ID || job.Breakdown.Weighted.Total != 10 {
		t.Errorf("job analysis: want analysis %d (not %d or %d) with job %d's row at 10 weighted words, got %+v",
			pairID, firstID, otherOnlyID, f.jobA.ID, job)
	}

	// A vendor's run is named for the vendor.
	if _, err := f.pool.Exec(context.Background(), `UPDATE analyses SET vendor_tenant_id = $2 WHERE id = $1`, otherOnlyID, f.tenantB.ID); err != nil {
		t.Fatal(err)
	}
	var latest struct {
		ID         int64  `json:"id"`
		VendorName string `json:"vendor_name"`
	}
	if isErr, text := callTool(t, s, "openloc_get_project_analysis", map[string]any{"project_id": f.projectA.ID}, &latest); isErr {
		t.Fatalf("get_project_analysis: %s", text)
	}
	if latest.ID != otherOnlyID || latest.VendorName != f.tenantB.Name {
		t.Errorf("newest analysis: want %d named %q, got %+v", otherOnlyID, f.tenantB.Name, latest)
	}

	// Another tenant's analysis is never read: tenant B's project and job
	// are not found, and a newer analysis of tenant B's, even one naming
	// tenant A's project and job, does not reach tenant A.
	runSavedAnalysis(t, f, f.tenantB.ID, f.projectB.ID, f.jobB.ID)
	var foreignID int64
	if err := f.pool.QueryRow(context.Background(), `INSERT INTO analyses (tenant_id, project_id, name, source_language, job_ids, status, completed_at)
		VALUES ($1, $2, 'foreign', 'en', ARRAY[$3::bigint], 'completed', now() + interval '1 hour') RETURNING id`,
		f.tenantB.ID, f.projectA.ID, f.jobA.ID).Scan(&foreignID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(context.Background(), `INSERT INTO job_analysis (analysis_id, job_id, target_language, job_name_snapshot)
		VALUES ($1, $2, $3, 'foreign')`, foreignID, f.jobA.ID, f.jobA.TargetLanguage); err != nil {
		t.Fatal(err)
	}
	isErr, text := callTool(t, s, "openloc_get_project_analysis", map[string]any{"project_id": f.projectB.ID}, nil)
	if !isErr {
		t.Fatal("get_project_analysis returned tenant B's project")
	}
	assertOpaqueNotFound(t, text)
	if isErr, text := callTool(t, s, "openloc_get_job_analysis", map[string]any{"job_id": f.jobB.ID}, nil); !isErr {
		t.Error("get_job_analysis returned tenant B's job")
	} else {
		assertOpaqueNotFound(t, text)
	}
	if isErr, text := callTool(t, s, "openloc_get_project_analysis", map[string]any{"project_id": f.projectA.ID}, &latest); isErr || latest.ID != otherOnlyID {
		t.Errorf("tenant A's newest analysis after tenant B's: want %d, got %v %s %+v", otherOnlyID, isErr, text, latest)
	}
	if isErr, text := callTool(t, s, "openloc_get_job_analysis", map[string]any{"job_id": f.jobA.ID}, &job); isErr || job.AnalysisID != pairID {
		t.Errorf("job A's analysis after tenant B's: want %d, got %v %s %+v", pairID, isErr, text, job)
	}
}

func TestIntegrationMCPInsightsSavedAnalysisLifecycle(t *testing.T) {
	f := newFixture(t)
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))

	var saved struct {
		ID     int64   `json:"id"`
		Status string  `json:"status"`
		JobIDs []int64 `json:"job_ids"`
	}
	if isErr, text := callTool(t, s, "openloc_save_analysis", map[string]any{
		"project_id": f.projectA.ID, "job_ids": []int64{f.jobA.ID}, "name": "Weekly check",
	}, &saved); isErr {
		t.Fatalf("save_analysis: %s", text)
	}
	row, err := f.q.GetAnalysis(context.Background(), db.GetAnalysisParams{ID: saved.ID, TenantID: f.tenantA.ID})
	if err != nil {
		t.Fatalf("saved analysis not in DB: %v", err)
	}
	if row.Name != "Weekly check" || len(row.JobIds) != 1 || row.JobIds[0] != f.jobA.ID || saved.Status != "pending" {
		t.Errorf("stored analysis = %+v (tool status %q)", row, saved.Status)
	}

	// A job of another tenant's project is a caller mistake, not a save.
	if isErr, text := callTool(t, s, "openloc_save_analysis", map[string]any{
		"project_id": f.projectA.ID, "job_ids": []int64{f.jobB.ID},
	}, nil); !isErr || !strings.Contains(text, "do not belong to this project") {
		t.Fatalf("foreign job accepted: %v %s", isErr, text)
	}

	var list struct {
		Count    int `json:"count"`
		Analyses []struct {
			ID int64 `json:"id"`
		} `json:"analyses"`
	}
	if isErr, text := callTool(t, s, "openloc_list_saved_analyses", map[string]any{"project_id": f.projectA.ID}, &list); isErr || list.Count != 1 {
		t.Fatalf("list_saved_analyses: %v %s %+v", isErr, text, list)
	}
	byID := map[string]any{"project_id": f.projectA.ID, "analysis_id": saved.ID}
	if isErr, text := callTool(t, s, "openloc_list_saved_analyses", byID, &list); isErr || list.Count != 1 || list.Analyses[0].ID != saved.ID {
		t.Fatalf("list_saved_analyses by id: %v %s %+v", isErr, text, list)
	}

	// Tenant B gets not-found, not an empty list, for the same calls, and
	// cannot reach the delete preview while the analysis is live.
	sB := connect(t, f.url, writeToken(t, f, f.tenantB.ID, f.ownerB.ID))
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"openloc_list_saved_analyses", map[string]any{"project_id": f.projectA.ID}},
		{"openloc_list_saved_analyses", byID},
		{"openloc_delete_saved_analysis", map[string]any{"analysis_id": saved.ID}},
	} {
		isErr, text := callTool(t, sB, c.tool, c.args, nil)
		if !isErr {
			t.Errorf("%s %v: tenant B reached tenant A's analysis", c.tool, c.args)
			continue
		}
		assertOpaqueNotFound(t, text)
	}

	// Preview changes nothing and names the effect.
	var g guardedOut
	if isErr, text := callTool(t, s, "openloc_delete_saved_analysis", map[string]any{"analysis_id": saved.ID}, &g); isErr {
		t.Fatalf("preview: %s", text)
	}
	if g.Status != "needs_confirmation" || !strings.Contains(g.Preview.Summary, "Weekly check") {
		t.Fatalf("preview = %+v", g)
	}
	if _, err := f.q.GetAnalysis(context.Background(), db.GetAnalysisParams{ID: saved.ID, TenantID: f.tenantA.ID}); err != nil {
		t.Fatalf("preview deleted the analysis: %v", err)
	}

	if isErr, text := confirmedCall(t, s, "openloc_delete_saved_analysis", map[string]any{"analysis_id": saved.ID}, nil); isErr {
		t.Fatalf("confirm delete: %s", text)
	}
	// Soft delete: the row stays with deleted_at, and every read hides it.
	var deleted bool
	if err := f.pool.QueryRow(context.Background(),
		`SELECT deleted_at IS NOT NULL FROM analyses WHERE id = $1`, saved.ID).Scan(&deleted); err != nil || !deleted {
		t.Fatalf("analysis row after delete: deleted=%v err=%v", deleted, err)
	}
	if isErr, _ := callTool(t, s, "openloc_list_saved_analyses", map[string]any{"project_id": f.projectA.ID}, &list); isErr || list.Count != 0 {
		t.Errorf("deleted analysis still listed: %+v", list)
	}
	rec := testutil.DoRequest(t, apptest.NewTestRouter(f.pool), http.MethodGet, "/api/analyses/"+itoa(saved.ID), nil, f.ownerA.ID, f.tenantA.ID)
	if rec.Code != http.StatusNotFound {
		t.Errorf("REST GET of a deleted analysis = %d, want 404", rec.Code)
	}
}

func TestIntegrationMCPInsightsProductivity(t *testing.T) {
	f := newFixture(t)
	seedWeightedJobA(t, f)
	execSQL(t, f, `UPDATE translations SET edited_by = $1, editing_time_ms = 60000, status = 'approved'
		WHERE segment_id IN (SELECT id FROM segments WHERE file_id = $2)`, f.linguistA.ID, f.jobA.FileID)
	pm := testutil.SeedUserWithRole(t, f.q, f.tenantA.ID, "pm-prod@test.com", "pass", "project_manager")
	pmSession := connect(t, f.url, testutil.SeedAPIToken(t, f.q, f.tenantA.ID, pm.ID, auth.CapabilityRead, time.Hour))

	var report struct {
		Rows []struct {
			UserID      *int64 `json:"user_id"`
			WordsEdited int32  `json:"words_edited"`
		} `json:"rows"`
	}
	args := map[string]any{"scope": "project", "project_id": f.projectA.ID}
	if isErr, text := callTool(t, pmSession, "openloc_get_productivity", args, &report); isErr {
		t.Fatalf("pm productivity: %s", text)
	}
	if len(report.Rows) != 1 || report.Rows[0].WordsEdited != 30 || report.Rows[0].UserID == nil || *report.Rows[0].UserID != f.linguistA.ID {
		t.Fatalf("rows = %+v", report.Rows)
	}

	// Foreign project and bad scope.
	if isErr, text := callTool(t, pmSession, "openloc_get_productivity", map[string]any{"scope": "project", "project_id": f.projectB.ID}, nil); !isErr {
		t.Error("productivity of tenant B's project returned")
	} else {
		assertOpaqueNotFound(t, text)
	}
	if isErr, text := callTool(t, pmSession, "openloc_get_productivity", map[string]any{"scope": "galaxy"}, nil); !isErr || !strings.Contains(text, "scope must be") {
		t.Errorf("bad scope: %v %s", isErr, text)
	}
}

func TestIntegrationMCPInsightsAnalysisToolsHiddenFromLinguists(t *testing.T) {
	f := newFixture(t)
	names := listToolNames(t, connect(t, f.url, f.tokenLingA))
	for _, hidden := range []string{
		"openloc_get_project_analysis", "openloc_save_analysis",
		"openloc_get_productivity", "openloc_get_attention_summary", "openloc_get_progress",
		"openloc_list_invites", "openloc_change_member_role", "openloc_list_dashboards",
	} {
		for _, n := range names {
			if n == hidden {
				t.Errorf("linguist sees manager tool %s", hidden)
			}
		}
	}
}

// The saved-analysis list includes a vendor org's analysis of the project and
// names the vendor, as the web Analyses tab does.
func TestIntegrationMCPSavedAnalysesNameTheVendor(t *testing.T) {
	f := newFixture(t)
	pm := testutil.SeedUserWithRole(t, f.q, f.tenantA.ID, "pm-vendor-analysis@test.com", "pass", "project_manager")
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, pm.ID))
	vendor := testutil.SeedVendorTenant(t, f.q, f.tenantA.ID, "Vendor One")
	var vendorRunID int64
	if err := f.pool.QueryRow(context.Background(),
		`INSERT INTO analyses (tenant_id, project_id, name, source_language, vendor_tenant_id) VALUES ($1, $2, 'Vendor run', 'en', $3) RETURNING id`,
		f.tenantA.ID, f.projectA.ID, vendor.ID).Scan(&vendorRunID); err != nil {
		t.Fatal(err)
	}
	execSQL(t, f, `INSERT INTO analyses (tenant_id, project_id, name, source_language) VALUES ($1, $2, 'Client run', 'en')`,
		f.tenantA.ID, f.projectA.ID)

	var list struct {
		Analyses []struct {
			Name       string `json:"name"`
			VendorName string `json:"vendor_name"`
		} `json:"analyses"`
	}
	if isErr, text := callTool(t, s, "openloc_list_saved_analyses", map[string]any{"project_id": f.projectA.ID}, &list); isErr {
		t.Fatalf("list_saved_analyses: %s", text)
	}
	got := map[string]string{}
	for _, a := range list.Analyses {
		got[a.Name] = a.VendorName
	}
	if len(got) != 2 || got["Vendor run"] != "Vendor One" || got["Client run"] != "" {
		t.Errorf("saved analyses by vendor = %v, want the vendor's named and the client's not", got)
	}
	byID := map[string]any{"project_id": f.projectA.ID, "analysis_id": vendorRunID}
	if isErr, text := callTool(t, s, "openloc_list_saved_analyses", byID, &list); isErr || len(list.Analyses) != 1 || list.Analyses[0].VendorName != "Vendor One" {
		t.Errorf("the vendor's analysis by id: want it named for the vendor: %v %s", isErr, text)
	}
}
