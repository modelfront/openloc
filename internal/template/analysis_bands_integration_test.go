package template_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"openloc/internal/analysisbands"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// A template's own analysis bands go wherever its settings go: stored on
// create, kept by an unrelated PATCH, copied by Duplicate and into a project
// made from it. A project form that sends null follows the organization
// instead, and a template PATCH with null follows it again. A project manager
// does all of this; a wrong list is refused.
func TestIntegrationTemplate_AnalysisBandsTravel(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "BandsTemplateCo")
	pm := testutil.SeedUserWithRole(t, q, tenant.ID, "pm@bandstemplate.test", "pass", "project_manager")
	standard := testutil.LibraryWorkflow(t, q, tenant.ID)
	do := func(method, path string, body any, want int) *httptest.ResponseRecorder {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, router, method, path, body, pm.ID, tenant.ID, "project_manager")
		testutil.AssertStatus(t, rec, want)
		return rec
	}
	type cutsOnly struct {
		Bands *analysisbands.Setup `json:"analysis_bands"`
	}
	own := analysisbands.Setup{Repetitions: 0, TM101: 5, TM100: 10,
		Fuzzy: []analysisbands.FuzzyWeight{{Min: 92, WeightPct: 35}, {Min: 72, WeightPct: 65}}, New: 100, QE: 10}
	is := func(got *analysisbands.Setup) bool { return got != nil && reflect.DeepEqual(*got, own) }

	rec := do("POST", "/api/templates", map[string]any{
		"name": "Bands template", "workflow_id": standard,
		"settings": map[string]any{"analysis_bands": own},
	}, http.StatusCreated)
	var created struct {
		Data struct {
			ID int64 `json:"id"`
			cutsOnly
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &created)
	if !is(created.Data.Bands) {
		t.Fatalf("create: analysis_bands = %+v, want %+v", created.Data.Bands, own)
	}
	path := fmt.Sprintf("/api/templates/%d", created.Data.ID)

	wrong := own
	wrong.Fuzzy = []analysisbands.FuzzyWeight{{Min: 72, WeightPct: 65}, {Min: 92, WeightPct: 35}}
	do("PATCH", path, map[string]any{"analysis_bands": wrong}, http.StatusBadRequest)
	rec = do("PATCH", path, map[string]any{"tm_on_upload": true}, http.StatusOK)
	var patched struct{ Data cutsOnly }
	testutil.DecodeJSON(t, rec, &patched)
	if !is(patched.Data.Bands) {
		t.Errorf("after an unrelated or refused PATCH: %+v, want %+v", patched.Data.Bands, own)
	}

	rec = do("POST", path+"/duplicate", nil, http.StatusCreated)
	var dup struct{ Data cutsOnly }
	testutil.DecodeJSON(t, rec, &dup)
	if !is(dup.Data.Bands) {
		t.Errorf("duplicate: %+v, want the source's %+v", dup.Data.Bands, own)
	}

	projectCuts := func(body map[string]any) *analysisbands.Setup {
		t.Helper()
		rec := do("POST", "/api/projects", body, http.StatusCreated)
		var proj struct {
			Data struct{ ID int64 } `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &proj)
		project, err := q.GetProject(ctx, db.GetProjectParams{ID: proj.Data.ID, TenantID: tenant.ID})
		if err != nil {
			t.Fatalf("get project: %v", err)
		}
		profile, err := q.GetSettingsProfile(ctx, project.SettingsProfileID)
		if err != nil {
			t.Fatalf("get project settings: %v", err)
		}
		bands, err := analysisbands.ParseOwn(profile.AnalysisBands)
		if err != nil {
			t.Fatal(err)
		}
		return bands
	}
	if got := projectCuts(map[string]any{
		"name": "From bands template", "source_language": "en", "target_languages": []string{"de"},
		"template_id": created.Data.ID,
	}); !is(got) {
		t.Errorf("project from template: %+v, want the template's %+v", got, own)
	}
	if got := projectCuts(map[string]any{
		"name": "From bands template, org bands", "source_language": "en", "target_languages": []string{"de"},
		"template_id": created.Data.ID, "settings": map[string]any{"analysis_bands": nil},
	}); got != nil {
		t.Errorf("project from template with null: %+v, want nil (follows the organization)", got)
	}

	rec = do("PATCH", path, map[string]any{"analysis_bands": nil}, http.StatusOK)
	patched.Data.Bands = nil
	testutil.DecodeJSON(t, rec, &patched)
	if patched.Data.Bands != nil {
		t.Errorf("PATCH null: %+v, want nil (follows the organization)", patched.Data.Bands)
	}
}
