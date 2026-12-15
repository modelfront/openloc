package project_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// The project settings write routes resolve the project by id and tenant, so a
// manager of another tenant gets a 404 and nothing changes: not the project's
// settings, its TM and term base rows, nor the tm_profiles table. The attacker
// sends ids of resources the attacker owns, so each request is valid for the
// attacker's own tenant. The owner's manager, on the same routes, is the
// control: the request succeeds and the stored state differs.
func TestIntegrationProjectSettingsRoutesCrossTenant(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)

	owner := testutil.SeedTenant(t, q, "OwnerCorp")
	attacker := testutil.SeedTenant(t, q, "AttackerCorp")
	ownerPM := testutil.SeedUserWithRole(t, q, owner.ID, "owner-pm@test.com", "pass", "project_manager")
	attackerPM := testutil.SeedUserWithRole(t, q, attacker.ID, "attacker-pm@test.com", "pass", "project_manager")

	// plain follows no TM profile; linked follows one, so detach has work to do.
	plain := testutil.SeedProject(t, q, owner.ID, "Plain", "en", []string{"fr"})
	linked := testutil.SeedProject(t, q, owner.ID, "Linked", "en", []string{"fr"})
	ownerTM := testutil.SeedTMWithLangs(t, q, owner.ID, "Owner TM", "en", []string{"fr"})
	ownerTB := testutil.SeedTermBase(t, q, owner.ID, "Owner TB", "en", "fr")
	profile := testutil.SeedTMProfile(t, q, owner.ID, "Owner profile", 0.6)
	testutil.LinkTMProfile(t, q, linked.SettingsProfileID, profile.ID)
	testutil.SeedTMAssignment(t, q, plain.SettingsProfileID, ownerTM.ID, "read", 1)

	attackerTM := testutil.SeedTMWithLangs(t, q, attacker.ID, "Attacker TM", "en", []string{"fr"})
	attackerTB := testutil.SeedTermBase(t, q, attacker.ID, "Attacker TB", "en", "fr")
	attackerQA, err := q.CreateQAProfile(ctx, db.CreateQAProfileParams{TenantID: attacker.ID, Name: "Attacker QA"})
	if err != nil {
		t.Fatalf("seed QA profile: %v", err)
	}

	// state is every row the routes can touch, read straight from the tables.
	state := func() string {
		t.Helper()
		out := map[string]any{}
		for name, p := range map[string]db.Project{"plain": plain, "linked": linked} {
			sp, err := q.GetSettingsProfile(ctx, p.SettingsProfileID)
			if err != nil {
				t.Fatalf("GetSettingsProfile: %v", err)
			}
			tms, err := q.ListSettingsTMAssignments(ctx, p.SettingsProfileID)
			if err != nil {
				t.Fatalf("ListSettingsTMAssignments: %v", err)
			}
			terms, err := q.ListSettingsTermAssignments(ctx, p.SettingsProfileID)
			if err != nil {
				t.Fatalf("ListSettingsTermAssignments: %v", err)
			}
			out[name] = map[string]any{"settings": sp, "tms": tms, "terms": terms}
		}
		out["tm_profiles"] = testutil.CountRows(t, pool, `SELECT count(*) FROM tm_profiles`)
		b, err := json.Marshal(out)
		if err != nil {
			t.Fatalf("marshal state: %v", err)
		}
		return string(b)
	}
	profilesOf := func(tenantID int64) int64 {
		t.Helper()
		return testutil.CountRows(t, pool, `SELECT count(*) FROM tm_profiles WHERE tenant_id = $1`, tenantID)
	}
	call := func(method, path string, body any, as db.User, tenantID int64) int {
		t.Helper()
		return testutil.DoRequestWithRole(t, router, method, path, body, as.ID, tenantID, "project_manager").Code
	}

	cases := []struct {
		name         string
		method, path string
		project      db.Project
		body         func(tmID, tbID, qaID int64) any
		ownerStatus  int
	}{
		{"PATCH settings", http.MethodPatch, "/api/projects/%d/settings", plain,
			func(_, _, qaID int64) any { return map[string]any{"fuzzy_threshold": 0.9, "qa_profile_id": qaID} }, http.StatusOK},
		{"PUT tms", http.MethodPut, "/api/projects/%d/tms", plain,
			func(tmID, _, _ int64) any {
				return map[string]any{"assignments": []map[string]any{{"tm_id": tmID, "mode": "read_write", "priority": 1}}}
			}, http.StatusOK},
		{"PUT terminology", http.MethodPut, "/api/projects/%d/terminology", plain,
			func(_, tbID, _ int64) any {
				return map[string]any{"assignments": []map[string]any{{"term_base_id": tbID, "source_language": "en", "target_language": "fr", "mode": "read", "priority": 1}}}
			}, http.StatusOK},
		{"POST tms/detach", http.MethodPost, "/api/projects/%d/tms/detach", linked,
			func(_, _, _ int64) any { return nil }, http.StatusOK},
		{"POST save-tm-profile", http.MethodPost, "/api/projects/%d/save-tm-profile", plain,
			func(_, _, _ int64) any { return map[string]any{"name": "Saved", "link": false} }, http.StatusCreated},
	}
	// The owner's TM and term base id sit on the control calls; the
	// attacker's sit on the attack calls.
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := fmt.Sprintf(tc.path, tc.project.ID)
			before, attackerProfiles := state(), profilesOf(attacker.ID)

			status := call(tc.method, path, tc.body(attackerTM.ID, attackerTB.ID, attackerQA.ID), attackerPM, attacker.ID)
			if after := state(); after != before {
				t.Errorf("attacker %s changed the owner's rows:\nbefore %s\nafter  %s", tc.name, before, after)
			}
			if n := profilesOf(attacker.ID); n != attackerProfiles {
				t.Errorf("attacker %s created %d tm_profile(s) in the attacker tenant", tc.name, n-attackerProfiles)
			}
			if status != http.StatusNotFound {
				t.Errorf("attacker %s = %d, want 404", tc.name, status)
			}

			status = call(tc.method, path, tc.body(ownerTM.ID, ownerTB.ID, 0), ownerPM, owner.ID)
			if status != tc.ownerStatus {
				t.Fatalf("owner %s = %d, want %d", tc.name, status, tc.ownerStatus)
			}
			if after := state(); after == before {
				t.Errorf("owner %s changed nothing, so the unchanged check above proves nothing", tc.name)
			}
		})
	}
}
