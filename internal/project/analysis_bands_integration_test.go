// The analysis bands: an owner or admin sets the organization's on
// /api/org/settings, a project follows them until a project manager gives it
// its own, and a project's settings history records the change.
//
// Skipped with -short.
package project_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"

	"openloc/internal/analysisbands"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

func TestIntegrationAnalysisBands_OrgDefaultAndProjectOverride(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "BandsProjectCo")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@bandsproject.test", "pass", "owner")
	pm := testutil.SeedUserWithRole(t, q, tenant.ID, "pm@bandsproject.test", "pass", "project_manager")
	linguist := testutil.SeedUserWithRole(t, q, tenant.ID, "ling@bandsproject.test", "pass", "linguist")
	as := func(userID int64, role, method, path string, body any, want int) *httptest.ResponseRecorder {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, router, method, path, body, userID, tenant.ID, role)
		testutil.AssertStatus(t, rec, want)
		return rec
	}
	var org struct {
		Bands analysisbands.Setup `json:"analysis_bands"`
	}
	put := func(cuts ...int32) map[string]any {
		s := analysisbands.DefaultSetup
		s.Fuzzy = nil
		for _, c := range cuts {
			s.Fuzzy = append(s.Fuzzy, analysisbands.FuzzyWeight{Min: c, WeightPct: 40})
		}
		return map[string]any{"analysis_bands": s}
	}

	// Every organization starts with the default bands and weights.
	testutil.DecodeJSON(t, as(pm.ID, "project_manager", "GET", "/api/org/settings", nil, http.StatusOK), &org)
	if !reflect.DeepEqual(org.Bands, analysisbands.DefaultSetup) {
		t.Fatalf("default org bands: %+v, want %+v", org.Bands, analysisbands.DefaultSetup)
	}
	// Only an owner or admin changes them, and only to a valid list.
	as(pm.ID, "project_manager", "PUT", "/api/org/settings", put(90), http.StatusForbidden)
	for _, bad := range [][]int32{{}, {65, 85}, {100}, {90, 90}, {95, 90, 80, 70, 60, 50, 40}} {
		as(owner.ID, "owner", "PUT", "/api/org/settings", put(bad...), http.StatusBadRequest)
	}
	badWeight := analysisbands.DefaultSetup
	badWeight.QE = 101
	as(owner.ID, "owner", "PUT", "/api/org/settings", map[string]any{"analysis_bands": badWeight}, http.StatusBadRequest)
	testutil.DecodeJSON(t, as(owner.ID, "owner", "PUT", "/api/org/settings", put(95, 75, 50), http.StatusOK), &org)
	if !slices.Equal(org.Bands.Cuts(), []int32{95, 75, 50}) || org.Bands.Fuzzy[1].WeightPct != 40 {
		t.Fatalf("org bands after PUT: %+v, want starts [95 75 50] at 40%%", org.Bands)
	}
	// tenants.analysis_fuzzy_cuts mirrors the band starts, so a code rollback still reads them.
	var mirrored []int32
	if err := pool.QueryRow(testutil.Ctx(), `SELECT analysis_fuzzy_cuts FROM tenants WHERE id = $1`, tenant.ID).Scan(&mirrored); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(mirrored, []int32{95, 75, 50}) {
		t.Errorf("tenants.analysis_fuzzy_cuts: %v, want [95 75 50]", mirrored)
	}
	// Another org setting leaves them as they are.
	testutil.DecodeJSON(t, as(owner.ID, "owner", "PUT", "/api/org/settings", map[string]any{"open_registration": false}, http.StatusOK), &org)
	if !slices.Equal(org.Bands.Cuts(), []int32{95, 75, 50}) {
		t.Errorf("org bands after another setting: %v, want [95 75 50]", org.Bands.Cuts())
	}
	// Another organization's owner reads and writes only their own bands.
	other := testutil.SeedTenant(t, q, "BandsOtherCo")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "owner@bandsother.test", "pass", "owner")
	rec := testutil.DoRequestWithRole(t, router, "PUT", "/api/org/settings", put(60), otherOwner.ID, other.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	testutil.DecodeJSON(t, as(pm.ID, "project_manager", "GET", "/api/org/settings", nil, http.StatusOK), &org)
	if !slices.Equal(org.Bands.Cuts(), []int32{95, 75, 50}) {
		t.Errorf("after another organization's PUT: %v, want [95 75 50]", org.Bands.Cuts())
	}

	project := testutil.SeedProject(t, q, tenant.ID, "Bands project", "en", []string{"de"})
	path := fmt.Sprintf("/api/projects/%d/settings", project.ID)
	var settings struct {
		Data struct {
			Bands *analysisbands.Setup `json:"analysis_bands"`
		} `json:"data"`
	}
	read := func() *analysisbands.Setup {
		t.Helper()
		var detail struct {
			Data struct {
				Project struct {
					Bands *analysisbands.Setup `json:"analysis_bands"`
				} `json:"project"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, as(pm.ID, "project_manager", "GET", path, nil, http.StatusOK), &detail)
		return detail.Data.Project.Bands
	}
	if got := read(); got != nil {
		t.Fatalf("new project: %+v, want nil (follows the organization)", got)
	}

	// A project manager sets the project's own bands and weights; a linguist
	// cannot, and a list that breaks the rules is refused.
	own := analysisbands.Setup{Repetitions: 5, TM101: 10, TM100: 15,
		Fuzzy: []analysisbands.FuzzyWeight{{Min: 90, WeightPct: 30}, {Min: 70, WeightPct: 60}}, New: 95, QE: 20}
	as(linguist.ID, "linguist", "PATCH", path, map[string]any{"analysis_bands": own}, http.StatusForbidden)
	as(pm.ID, "project_manager", "PATCH", path, put(60, 90), http.StatusBadRequest)
	badOwn := own
	badOwn.New = 101
	as(pm.ID, "project_manager", "PATCH", path, map[string]any{"analysis_bands": badOwn}, http.StatusBadRequest)
	testutil.DecodeJSON(t, as(pm.ID, "project_manager", "PATCH", path, map[string]any{"analysis_bands": own}, http.StatusOK), &settings)
	if settings.Data.Bands == nil || !reflect.DeepEqual(*settings.Data.Bands, own) {
		t.Fatalf("PATCH response: %+v, want %+v", settings.Data.Bands, own)
	}
	// The project's settings row keeps the starts in the old column, for a rollback.
	var mirroredOwn []int32
	if err := pool.QueryRow(testutil.Ctx(), `SELECT sp.analysis_fuzzy_cuts FROM settings_profiles sp
		JOIN projects p ON p.settings_profile_id = sp.id WHERE p.id = $1`, project.ID).Scan(&mirroredOwn); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(mirroredOwn, []int32{90, 70}) {
		t.Errorf("settings_profiles.analysis_fuzzy_cuts: %v, want [90 70]", mirroredOwn)
	}
	// An unrelated PATCH and a change of the organization's bands keep them.
	as(pm.ID, "project_manager", "PATCH", path, map[string]any{"tm_on_upload": true}, http.StatusOK)
	as(owner.ID, "owner", "PUT", "/api/org/settings", put(80), http.StatusOK)
	if got := read(); got == nil || !reflect.DeepEqual(*got, own) {
		t.Errorf("after an unrelated PATCH and an org change: %+v, want %+v", got, own)
	}

	// Another organization's manager cannot read or change them.
	otherPM := testutil.SeedUserWithRole(t, q, other.ID, "pm@bandsother.test", "pass", "project_manager")
	for _, method := range []string{"GET", "PATCH"} {
		rec := testutil.DoRequestWithRole(t, router, method, path, map[string]any{"analysis_bands": nil}, otherPM.ID, other.ID, "project_manager")
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s by another organization: %d, want 404", method, rec.Code)
		}
	}

	// null follows the organization again.
	testutil.DecodeJSON(t, as(pm.ID, "project_manager", "PATCH", path, map[string]any{"analysis_bands": nil}, http.StatusOK), &settings)
	if settings.Data.Bands != nil {
		t.Errorf("PATCH null: %+v, want nil", settings.Data.Bands)
	}

	// The project's History records both changes.
	var n int
	if err := pool.QueryRow(testutil.Ctx(), `SELECT count(*) FROM project_events
		WHERE project_id = $1 AND event_type = 'project.settings_updated' AND details->'changes' ? 'analysis_bands'`, project.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("settings events with analysis_bands: %d, want 2", n)
	}
}
