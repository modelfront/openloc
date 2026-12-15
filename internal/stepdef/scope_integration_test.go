package stepdef_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/stepdef"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// A step's scope is set in the library and copied into a project when the
// step is added there; a later library edit leaves the project alone.
func TestIntegrationStepDefinitionScope(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	tenant := testutil.SeedTenant(t, q, "A")
	pm := testutil.SeedUserWithRole(t, q, tenant.ID, "pm@a.com", "pass", "project_manager")
	engine := seedAIEngine(t, q, tenant.ID, "QE engine", "qe_ape")
	aiRouter := testutil.SeedAIRouter(t, q, tenant.ID, "QE reviewer", &engine).ID

	type scopeResp struct {
		Data struct {
			ID    int64           `json:"id"`
			Scope json.RawMessage `json:"scope"`
		} `json:"data"`
	}
	do := func(method, path string, body map[string]any, want int) *scopeResp {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, router, method, path, body, pm.ID, tenant.ID, "project_manager")
		testutil.AssertStatus(t, rec, want)
		if want >= 300 || !strings.HasPrefix(path, "/api/step-definitions") {
			return nil
		}
		var out scopeResp
		testutil.DecodeJSON(t, rec, &out)
		return &out
	}
	scopeOf := func(raw json.RawMessage) stepdef.Scope {
		t.Helper()
		sc, err := stepdef.ParseScope(raw)
		if err != nil {
			t.Fatal(err)
		}
		return sc
	}

	// An AI step created without a scope leaves out people's text.
	ai := do("POST", "/api/step-definitions", map[string]any{"name": "Fuzzy repair", "step_type": "ai", "ai_router_id": aiRouter}, http.StatusCreated)
	if got := scopeOf(ai.Data.Scope).ExcludeTypes; strings.Join(got, ",") != "human" {
		t.Errorf("default AI scope leaves out %v, want human", got)
	}

	// A sent scope is normalized and stored.
	review := do("POST", "/api/step-definitions", map[string]any{
		"name": "Review", "step_type": "human",
		"scope": map[string]any{"lock_types": []string{"ice"}, "approve_types": []string{"ice", "exact_tm"}},
	}, http.StatusCreated)
	if sc := scopeOf(review.Data.Scope); strings.Join(sc.ApproveTypes, ",") != "exact_tm,ice" || strings.Join(sc.LockTypes, ",") != "ice" {
		t.Errorf("stored scope = %+v", sc)
	}

	// An edit that changes the type and sends no scope keeps the stored
	// lists, and fits the type: a human step leaves nothing out, an AI step
	// leaves out people's text.
	typeChange := do("POST", "/api/step-definitions", map[string]any{
		"name": "Check", "step_type": "ai", "ai_router_id": aiRouter,
		"scope": map[string]any{"exclude_types": []string{"mt"}, "lock_types": []string{"ice"}, "confirmed": "score"},
	}, http.StatusCreated)
	if got := scopeOf(typeChange.Data.Scope).Confirmed; got != stepdef.ConfirmedScore {
		t.Errorf("stored confirmed = %q, want score", got)
	}
	path := fmt.Sprintf("/api/step-definitions/%d", typeChange.Data.ID)
	toHuman := scopeOf(do("PUT", path, map[string]any{"name": "Check", "step_type": "human"}, http.StatusOK).Data.Scope)
	if len(toHuman.ExcludeTypes) != 0 || toHuman.Confirmed != stepdef.ConfirmedSkip || strings.Join(toHuman.LockTypes, ",") != "ice" {
		t.Errorf("AI → human scope = %+v, want nothing left out or confirmed sent, and ICE still locked", toHuman)
	}
	toAI := scopeOf(do("PUT", path, map[string]any{"name": "Check", "step_type": "ai", "ai_router_id": aiRouter}, http.StatusOK).Data.Scope)
	if strings.Join(toAI.ExcludeTypes, ",") != "human" || strings.Join(toAI.LockTypes, ",") != "ice" {
		t.Errorf("human → AI scope = %+v, want human left out and ICE still locked", toAI)
	}

	// The server refuses what the dialog never sends.
	do("POST", "/api/step-definitions", map[string]any{"name": "X", "step_type": "human", "scope": map[string]any{"exclude_types": []string{"mt"}}}, http.StatusBadRequest)
	do("POST", "/api/step-definitions", map[string]any{"name": "Y", "step_type": "human", "scope": map[string]any{"lock_types": []string{"untranslated"}}}, http.StatusBadRequest)
	do("POST", "/api/step-definitions", map[string]any{"name": "Z", "step_type": "human", "scope": map[string]any{"confirmed": "score"}}, http.StatusBadRequest)
	do("POST", "/api/step-definitions", map[string]any{"name": "W", "step_type": "ai", "ai_router_id": aiRouter, "scope": map[string]any{"confirmed": "always"}}, http.StatusBadRequest)

	// A project step copies the library scope...
	proj := testutil.SeedProject(t, q, tenant.ID, "P", "en", []string{"de"})
	do("PUT", fmt.Sprintf("/api/projects/%d/workflow-steps", proj.ID), map[string]any{"steps": []map[string]any{{"step_definition_id": review.Data.ID}}}, http.StatusOK)
	projectScope := func() stepdef.Scope {
		t.Helper()
		steps, err := q.ListSettingsWorkflowSteps(t.Context(), proj.SettingsProfileID)
		if err != nil || len(steps) != 1 {
			t.Fatalf("project steps: %v (%d)", err, len(steps))
		}
		return scopeOf(steps[0].Scope)
	}
	if got := projectScope(); strings.Join(got.LockTypes, ",") != "ice" {
		t.Fatalf("project step scope = %+v, want the library's", got)
	}

	// ...and keeps it when the library step changes later.
	do("PUT", fmt.Sprintf("/api/step-definitions/%d", review.Data.ID), map[string]any{
		"name": "Review", "step_type": "human", "scope": map[string]any{"lock_types": []string{"mt"}},
	}, http.StatusOK)
	do("PUT", fmt.Sprintf("/api/projects/%d/workflow-steps", proj.ID), map[string]any{"steps": []map[string]any{{"step_definition_id": review.Data.ID}}}, http.StatusOK)
	if got := projectScope(); strings.Join(got.LockTypes, ",") != "ice" {
		t.Errorf("project step scope after a library edit = %+v, want its copy kept", got)
	}
}
