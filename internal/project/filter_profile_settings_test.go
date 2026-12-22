// A project's file configuration per format through GET and PATCH
// /api/projects/{id}/settings and POST /api/projects. The choice comes from
// the template or the organization's defaults and is read, never set, here: a
// file gets another configuration when it is uploaded. A pick that slipped
// through would change how every later file of the format is read.
//
// Skipped with -short.
package project_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/filterprofile"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

func TestIntegrationProjectSettings_FilterProfiles(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "FilterSettings")
	user := testutil.SeedUser(t, q, tenant.ID, "u@filter-settings.test", "pass")
	project := testutil.SeedProject(t, q, tenant.ID, "Filter Project", "en", []string{"fr"})
	settingsPath := fmt.Sprintf("/api/projects/%d/settings", project.ID)
	plainJSON := testutil.BuiltinFilterProfile(t, q, "builtin:json_i18n-plain@1")
	plainPO := testutil.BuiltinFilterProfile(t, q, "builtin:po-plain@1")
	// What the project got from its template or the organization.
	if err := filterprofile.SetChoices(testutil.Ctx(), q, tenant.ID, project.SettingsProfileID, map[string]*int64{"json_i18n": &plainJSON}); err != nil {
		t.Fatal(err)
	}

	t.Run("get_returns_the_inherited_choice", func(t *testing.T) {
		rec := testutil.DoRequest(t, router, "GET", settingsPath, nil, user.ID, tenant.ID)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var resp struct {
			Data struct {
				Project struct {
					FilterProfiles []filterprofile.Choice `json:"filter_profiles"`
				} `json:"project"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &resp)
		if got := testutil.ChoiceIDs(resp.Data.Project.FilterProfiles); fmt.Sprint(got) != fmt.Sprint(map[string]int64{"json_i18n": plainJSON}) {
			t.Errorf("GET returned %v, want json_i18n %d", got, plainJSON)
		}
	})

	// A pick is refused on its field, and nothing of the request is saved.
	t.Run("refuses_a_pick", func(t *testing.T) {
		before, err := q.GetSettingsProfile(testutil.Ctx(), project.SettingsProfileID)
		if err != nil {
			t.Fatal(err)
		}
		for name, picks := range map[string]map[string]any{
			"pick":    {"po": plainPO},
			"default": {"json_i18n": nil},
			"empty":   {},
		} {
			rec := testutil.DoRequest(t, router, "PATCH", settingsPath, map[string]any{"fuzzy_threshold": 0.91, "filter_profile_ids": picks}, user.ID, tenant.ID)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"field":"filter_profile_ids"`) {
				t.Errorf("%s: %d %s, want 400 on filter_profile_ids", name, rec.Code, rec.Body.String())
			}
		}
		if got := testutil.FilterChoices(t, q, project.SettingsProfileID); fmt.Sprint(got) != fmt.Sprint(map[string]int64{"json_i18n": plainJSON}) {
			t.Errorf("stored = %v after refused PATCHes, want json_i18n %d only", got, plainJSON)
		}
		after, err := q.GetSettingsProfile(testutil.Ctx(), project.SettingsProfileID)
		if err != nil {
			t.Fatal(err)
		}
		if after.FuzzyThreshold != before.FuzzyThreshold {
			t.Errorf("fuzzy_threshold %v → %v with a refused PATCH", before.FuzzyThreshold, after.FuzzyThreshold)
		}
	})

	// An unrelated save keeps the inherited choice.
	t.Run("unrelated_save_keeps_it", func(t *testing.T) {
		testutil.AssertStatus(t, testutil.DoRequest(t, router, "PATCH", settingsPath, map[string]any{"fuzzy_threshold": 0.8}, user.ID, tenant.ID), http.StatusOK)
		if got := testutil.FilterChoices(t, q, project.SettingsProfileID)["json_i18n"]; got != plainJSON {
			t.Errorf("an unrelated save changed json_i18n to %d", got)
		}
	})
}

// POST /api/projects takes the choice from the template, else from the
// organization's defaults, and refuses one in the request without creating
// anything.
func TestIntegrationProjectCreate_FilterProfiles(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "FilterCreate")
	user := testutil.SeedUser(t, q, tenant.ID, "u@filter-create.test", "pass")
	plainPO := testutil.BuiltinFilterProfile(t, q, "builtin:po-plain@1")

	tmpl := testutil.SeedTemplate(t, q, tenant.ID, "Plain PO")
	if err := filterprofile.SetChoices(testutil.Ctx(), q, tenant.ID, tmpl.SettingsProfileID, map[string]*int64{"po": &plainPO}); err != nil {
		t.Fatal(err)
	}
	newBody := func(name string, extra map[string]any) map[string]any {
		body := map[string]any{
			"name": name, "source_language": "en", "target_languages": []string{"fr"},
			"workflow_id": testutil.LibraryWorkflow(t, q, tenant.ID),
		}
		for k, v := range extra {
			body[k] = v
		}
		return body
	}

	for _, c := range []struct {
		name string
		body map[string]any
		want map[string]int64
	}{
		{"omitted", map[string]any{"settings": map[string]any{"mt_on_upload": false}}, map[string]int64{}},
		{"from_template", map[string]any{"template_id": tmpl.ID}, map[string]int64{"po": plainPO}},
	} {
		t.Run(c.name, func(t *testing.T) {
			rec := testutil.DoRequest(t, router, "POST", "/api/projects", newBody("Create "+c.name, c.body), user.ID, tenant.ID)
			testutil.AssertStatus(t, rec, http.StatusCreated)
			var resp struct {
				Data struct {
					ID int64 `json:"id"`
				} `json:"data"`
			}
			testutil.DecodeJSON(t, rec, &resp)
			project, err := q.GetProject(testutil.Ctx(), db.GetProjectParams{ID: resp.Data.ID, TenantID: tenant.ID})
			if err != nil {
				t.Fatal(err)
			}
			if got := testutil.FilterChoices(t, q, project.SettingsProfileID); fmt.Sprint(got) != fmt.Sprint(c.want) {
				t.Errorf("stored = %v, want %v", got, c.want)
			}
		})
	}

	t.Run("refuses_a_pick", func(t *testing.T) {
		for name, extra := range map[string]map[string]any{
			"pick":          {"settings": map[string]any{"filter_profile_ids": map[string]any{"po": plainPO}}},
			"template_pick": {"template_id": tmpl.ID, "settings": map[string]any{"filter_profile_ids": map[string]any{"po": nil}}},
		} {
			projects := testutil.CountRows(t, pool, `SELECT count(*) FROM projects WHERE tenant_id = $1`, tenant.ID)
			rec := testutil.DoRequest(t, router, "POST", "/api/projects", newBody("Refused "+name, extra), user.ID, tenant.ID)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"field":"filter_profile_ids"`) {
				t.Errorf("%s: %d %s, want 400 on filter_profile_ids", name, rec.Code, rec.Body.String())
			}
			if after := testutil.CountRows(t, pool, `SELECT count(*) FROM projects WHERE tenant_id = $1`, tenant.ID); after != projects {
				t.Errorf("%s: projects %d → %d after a refused create", name, projects, after)
			}
		}
	})
}
