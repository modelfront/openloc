package template_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// The per-template routes resolve the template by id and tenant before they
// read or write, so another tenant's template id is a 404 that changes
// nothing. Each route also runs for the template's own tenant, so the 404
// comes from the tenant check and not from the request.
func TestIntegrationTemplateRoutesCrossTenant(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := context.Background()

	victimUser, victim := testutil.RegisterUser(t, q, "victim")
	attackerUser, attacker := testutil.RegisterUser(t, q, "attacker")

	// The victim's template follows a TM profile, so detach and save-tm-profile
	// have something to change.
	tmpl := testutil.SeedTemplate(t, q, victim, "Victim template")
	profileTM := testutil.SeedTM(t, q, victim, "Victim TM")
	tp := testutil.SeedTMProfile(t, q, victim, "Victim profile", 0.8)
	if _, err := q.CreateSettingsTMAssignment(ctx, db.CreateSettingsTMAssignmentParams{
		SettingsProfileID: tp.SettingsProfileID, TmID: profileTM.ID, Mode: "read_write", Priority: 1,
	}); err != nil {
		t.Fatalf("assign profile TM: %v", err)
	}
	testutil.LinkTMProfile(t, q, tmpl.SettingsProfileID, tp.ID)
	path := fmt.Sprintf("/api/templates/%d", tmpl.ID)

	linkedProfile := func() *int64 {
		t.Helper()
		sp, err := q.GetSettingsProfile(ctx, tmpl.SettingsProfileID)
		if err != nil {
			t.Fatalf("GetSettingsProfile: %v", err)
		}
		return sp.TmProfileID
	}

	t.Run("GET reads only the own tenant's template", func(t *testing.T) {
		rec := testutil.DoRequest(t, router, http.MethodGet, path, nil, attackerUser, attacker)
		if strings.Contains(rec.Body.String(), "Victim") {
			t.Errorf("attacker GET leaked the template: %s", rec.Body.String())
		}
		testutil.AssertStatus(t, rec, http.StatusNotFound)

		rec = testutil.DoRequest(t, router, http.MethodGet, path, nil, victimUser, victim)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var got struct {
			Data struct {
				Template struct {
					Name string `json:"name"`
				} `json:"template"`
				TMProfile *struct {
					ID int64 `json:"id"`
				} `json:"tm_profile"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &got)
		if got.Data.Template.Name != "Victim template" || got.Data.TMProfile == nil || got.Data.TMProfile.ID != tp.ID {
			t.Fatalf("owner GET = %+v", got.Data)
		}
	})

	t.Run("tms/detach changes only the own tenant's template", func(t *testing.T) {
		rec := testutil.DoRequest(t, router, http.MethodPost, path+"/tms/detach", nil, attackerUser, attacker)
		if got := linkedProfile(); got == nil || *got != tp.ID {
			t.Errorf("attacker detach moved the link to %s, want %d", testutil.Show(got), tp.ID)
		}
		testutil.AssertStatus(t, rec, http.StatusNotFound)

		rec = testutil.DoRequest(t, router, http.MethodPost, path+"/tms/detach", nil, victimUser, victim)
		testutil.AssertStatus(t, rec, http.StatusOK)
		if got := linkedProfile(); got != nil {
			t.Fatalf("owner detach left the link at %d", *got)
		}
	})

	t.Run("save-tm-profile reads and links only the own tenant's template", func(t *testing.T) {
		before := testutil.Show(linkedProfile())
		rec := testutil.DoRequest(t, router, http.MethodPost, path+"/save-tm-profile",
			map[string]any{"name": "Stolen", "link": true}, attackerUser, attacker)
		if n := testutil.CountRows(t, pool, `SELECT count(*) FROM tm_profiles WHERE name = 'Stolen'`); n != 0 {
			t.Errorf("attacker save-tm-profile created %d profile(s) from the victim's template", n)
		}
		if after := testutil.Show(linkedProfile()); after != before {
			t.Errorf("attacker save-tm-profile moved the victim's link from %s to %s", before, after)
		}
		testutil.AssertStatus(t, rec, http.StatusNotFound)

		rec = testutil.DoRequest(t, router, http.MethodPost, path+"/save-tm-profile",
			map[string]any{"name": "Mine", "link": true}, victimUser, victim)
		testutil.AssertStatus(t, rec, http.StatusCreated)
		got := linkedProfile()
		if got == nil {
			t.Fatal("owner save-tm-profile with link left the template unlinked")
		}
		saved, err := q.GetTMProfile(ctx, db.GetTMProfileParams{ID: *got, TenantID: victim})
		if err != nil || saved.Name != "Mine" {
			t.Fatalf("template links profile %d (%q, err %v), want the new profile Mine in the victim tenant", *got, saved.Name, err)
		}
	})
}

// A template may only follow a TM profile of its own tenant: create and update
// refuse another tenant's tm_profile_id and store nothing. The attacker's own
// profile, on the same routes, is the positive control.
func TestIntegrationTemplateForeignTMProfileID(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := context.Background()

	_, victim := testutil.RegisterUser(t, q, "victim")
	victimProfile := testutil.SeedTMProfile(t, q, victim, "Victim profile", 0.8)
	attackerUser, attacker := testutil.RegisterUser(t, q, "attacker")
	ownProfile := testutil.SeedTMProfile(t, q, attacker, "Own profile", 0.7)
	standard := testutil.LibraryWorkflow(t, q, attacker)

	// followers counts the attacker's settings rows that follow the victim's profile.
	followers := func() int64 {
		t.Helper()
		return testutil.CountRows(t, pool,
			`SELECT count(*) FROM settings_profiles WHERE tm_profile_id = $1 AND tenant_id = $2`,
			victimProfile.ID, attacker)
	}
	linkOf := func(templateID int64) *int64 {
		t.Helper()
		tmpl, err := q.GetTemplate(ctx, db.GetTemplateParams{ID: templateID, TenantID: attacker})
		if err != nil {
			t.Fatalf("GetTemplate: %v", err)
		}
		sp, err := q.GetSettingsProfile(ctx, tmpl.SettingsProfileID)
		if err != nil {
			t.Fatalf("GetSettingsProfile: %v", err)
		}
		return sp.TmProfileID
	}

	t.Run("create", func(t *testing.T) {
		rec := testutil.DoRequest(t, router, http.MethodPost, "/api/templates", map[string]any{
			"name": "Leak", "workflow_id": standard, "settings": map[string]any{"tm_profile_id": victimProfile.ID},
		}, attackerUser, attacker)
		if n := testutil.CountRows(t, pool, `SELECT count(*) FROM templates WHERE name = 'Leak'`); n != 0 {
			t.Errorf("a template was created with a foreign TM profile (%d rows)", n)
		}
		if n := followers(); n != 0 {
			t.Errorf("%d attacker settings row(s) follow the victim's TM profile", n)
		}
		testutil.AssertStatus(t, rec, http.StatusBadRequest)

		rec = testutil.DoRequest(t, router, http.MethodPost, "/api/templates", map[string]any{
			"name": "Own", "workflow_id": standard, "settings": map[string]any{"tm_profile_id": ownProfile.ID},
		}, attackerUser, attacker)
		testutil.AssertStatus(t, rec, http.StatusCreated)
		var resp struct {
			Data struct {
				ID int64 `json:"id"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &resp)
		if got := linkOf(resp.Data.ID); got == nil || *got != ownProfile.ID {
			t.Fatalf("own-profile create links %s, want %d", testutil.Show(got), ownProfile.ID)
		}
	})

	t.Run("update", func(t *testing.T) {
		tmpl := testutil.SeedTemplate(t, q, attacker, "Attacker template")
		path := fmt.Sprintf("/api/templates/%d", tmpl.ID)

		rec := testutil.DoRequest(t, router, http.MethodPatch, path,
			map[string]any{"tm_profile_id": victimProfile.ID}, attackerUser, attacker)
		if got := linkOf(tmpl.ID); got != nil {
			t.Errorf("PATCH linked the template to %d", *got)
		}
		if n := followers(); n != 0 {
			t.Errorf("%d attacker settings row(s) follow the victim's TM profile", n)
		}
		testutil.AssertStatus(t, rec, http.StatusBadRequest)

		rec = testutil.DoRequest(t, router, http.MethodPatch, path,
			map[string]any{"tm_profile_id": ownProfile.ID}, attackerUser, attacker)
		testutil.AssertStatus(t, rec, http.StatusOK)
		if got := linkOf(tmpl.ID); got == nil || *got != ownProfile.ID {
			t.Fatalf("own-profile PATCH links %s, want %d", testutil.Show(got), ownProfile.ID)
		}
	})
}

// A template may point only at a QA profile of its own tenant: PATCH with
// another tenant's profile id is refused and leaves the template's profile
// unchanged, the same answer as for an id that does not exist.
func TestIntegrationTemplateUpdateRefusesCrossTenantQAProfile(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := context.Background()

	_, victim := testutil.RegisterUser(t, q, "qa-victim")
	attackerUser, attacker := testutil.RegisterUser(t, q, "qa-attacker")
	victimQA, err := q.CreateQAProfile(ctx, db.CreateQAProfileParams{TenantID: victim, Name: "Victim QA"})
	if err != nil {
		t.Fatalf("seed QA profile: %v", err)
	}
	tmpl := testutil.SeedTemplate(t, q, attacker, "Attacker template")
	path := fmt.Sprintf("/api/templates/%d", tmpl.ID)

	for _, id := range []int64{victimQA.ID, victimQA.ID + 1000} {
		rec := testutil.DoRequest(t, router, http.MethodPatch, path, map[string]any{"qa_profile_id": id}, attackerUser, attacker)
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
		if !strings.Contains(rec.Body.String(), "QA profile not found in this tenant") {
			t.Errorf("qa_profile_id %d: body = %s", id, rec.Body.String())
		}
	}
	sp, err := q.GetSettingsProfile(ctx, tmpl.SettingsProfileID)
	if err != nil {
		t.Fatalf("GetSettingsProfile: %v", err)
	}
	if sp.QaProfileID != nil {
		t.Errorf("template QA profile = %d, want none", *sp.QaProfileID)
	}
}

// The template write routes resolve the template by id and tenant, so another
// tenant's manager gets a 404 and nothing changes: not the name, the row, the
// TM rows nor the workflow steps. The attacker's request is valid for the
// attacker's own tenant (its own TM and step definition). The owner, on the
// same routes, is the control: the call succeeds and the stored state differs.
func TestIntegrationTemplateWriteRoutesCrossTenant(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := context.Background()

	victimUser, victim := testutil.RegisterUser(t, q, "victim")
	attackerUser, attacker := testutil.RegisterUser(t, q, "attacker")
	victimTM := testutil.SeedTM(t, q, victim, "Victim TM")
	attackerTM := testutil.SeedTM(t, q, attacker, "Attacker TM")

	tmpl := testutil.SeedTemplate(t, q, victim, "Victim template")
	testutil.SeedTMAssignment(t, q, tmpl.SettingsProfileID, victimTM.ID, "read", 1)
	if _, err := q.CreateSettingsWorkflowStep(ctx, db.CreateSettingsWorkflowStepParams{
		SettingsProfileID: tmpl.SettingsProfileID, Name: "Victim step", StepOrder: 0, RoleRequired: "linguist",
	}); err != nil {
		t.Fatalf("seed step: %v", err)
	}
	path := fmt.Sprintf("/api/templates/%d", tmpl.ID)

	// state is every row the routes can touch, read straight from the tables.
	state := func() string {
		t.Helper()
		rows := testutil.CountRows(t, pool, `SELECT count(*) FROM templates WHERE id = $1`, tmpl.ID)
		var name string
		if rows == 1 {
			if err := pool.QueryRow(ctx, `SELECT name FROM templates WHERE id = $1`, tmpl.ID).Scan(&name); err != nil {
				t.Fatalf("read template: %v", err)
			}
		}
		tms, err := q.ListSettingsTMAssignments(ctx, tmpl.SettingsProfileID)
		if err != nil {
			t.Fatalf("ListSettingsTMAssignments: %v", err)
		}
		steps, err := q.ListSettingsWorkflowSteps(ctx, tmpl.SettingsProfileID)
		if err != nil {
			t.Fatalf("ListSettingsWorkflowSteps: %v", err)
		}
		b, err := json.Marshal(map[string]any{"rows": rows, "name": name, "tms": tms, "steps": steps})
		if err != nil {
			t.Fatalf("marshal state: %v", err)
		}
		return string(b)
	}

	cases := []struct {
		name         string
		method, path string
		body         func(userID, tenantID, tmID int64) any
		ownerStatus  int
	}{
		{"PATCH name", http.MethodPatch, path,
			func(_, _, _ int64) any { return map[string]any{"name": "Renamed"} }, http.StatusOK},
		{"PUT tms", http.MethodPut, path + "/tms",
			func(_, _, tmID int64) any {
				return map[string]any{"assignments": []map[string]any{{"tm_id": tmID, "mode": "read_write", "priority": 1}}}
			}, http.StatusOK},
		{"PUT workflow-steps", http.MethodPut, path + "/workflow-steps",
			func(_, tenantID, _ int64) any {
				return map[string]any{"steps": []map[string]any{testutil.LibraryStep(t, q, tenantID, "Translation")}}
			}, http.StatusOK},
		{"DELETE", http.MethodDelete, path,
			func(_, _, _ int64) any { return nil }, http.StatusNoContent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := state()
			rec := testutil.DoRequest(t, router, tc.method, tc.path, tc.body(attackerUser, attacker, attackerTM.ID), attackerUser, attacker)
			if after := state(); after != before {
				t.Errorf("attacker %s changed the victim's rows:\nbefore %s\nafter  %s", tc.name, before, after)
			}
			testutil.AssertStatus(t, rec, http.StatusNotFound)

			rec = testutil.DoRequest(t, router, tc.method, tc.path, tc.body(victimUser, victim, victimTM.ID), victimUser, victim)
			testutil.AssertStatus(t, rec, tc.ownerStatus)
			if after := state(); after == before {
				t.Errorf("owner %s changed nothing, so the unchanged check above proves nothing", tc.name)
			}
		})
	}

	t.Run("GET workflow-steps", func(t *testing.T) {
		// The delete case above removed the template, so read a fresh one.
		fresh := testutil.SeedTemplate(t, q, victim, "Fresh template")
		if _, err := q.CreateSettingsWorkflowStep(ctx, db.CreateSettingsWorkflowStepParams{
			SettingsProfileID: fresh.SettingsProfileID, Name: "Fresh victim step", StepOrder: 0, RoleRequired: "linguist",
		}); err != nil {
			t.Fatalf("seed step: %v", err)
		}
		stepsPath := fmt.Sprintf("/api/templates/%d/workflow-steps", fresh.ID)

		rec := testutil.DoRequest(t, router, http.MethodGet, stepsPath, nil, attackerUser, attacker)
		if strings.Contains(rec.Body.String(), "Fresh victim step") {
			t.Errorf("attacker GET leaked the steps: %s", rec.Body.String())
		}
		testutil.AssertStatus(t, rec, http.StatusNotFound)

		rec = testutil.DoRequest(t, router, http.MethodGet, stepsPath, nil, victimUser, victim)
		testutil.AssertStatus(t, rec, http.StatusOK)
		if !strings.Contains(rec.Body.String(), "Fresh victim step") {
			t.Errorf("owner GET lacks the step: %s", rec.Body.String())
		}
	})
}
