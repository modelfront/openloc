package aiengine_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/trialcredit"
)

// An engine is saved on the trial AI credit only while the organization's own
// credit is on for translation and not used up. Once there, it stays there on
// a save that names no key.
func TestIntegrationAIEngines_OnTrialCredit(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	credit := testutil.TestTrialCredit(t, q)
	router := apptest.NewTestRouterWithTrialCredit(pool, testutil.TestAICatalog(pool), credit)
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	pm := testutil.SeedUserWithRole(t, q, acme.ID, "pm@test.com", "pw", "project_manager")
	other := testutil.SeedTenant(t, q, "Other")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "owner@other.test", "pw", "owner")
	prompt := func(tenantID int64) int64 {
		p, err := q.CreateAIPrompt(ctx, db.CreateAIPromptParams{TenantID: tenantID, Name: "MT", PromptText: "translate", OutText: true})
		if err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	acmePrompt, otherPrompt := prompt(acme.ID), prompt(other.ID)
	for _, id := range []int64{acme.ID, other.ID} {
		testutil.SeedSharedTrial(t, q, id, 1000)
	}
	type engine struct {
		Data struct {
			ID   int64 `json:"id"`
			Rows []struct {
				TokenID     *int64 `json:"token_id"`
				TrialCredit bool   `json:"trial_credit"`
			} `json:"rows"`
		} `json:"data"`
	}
	save := func(method, path string, promptID, userID, tenantID int64, role string, onCredit bool, want int) engine {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, router, method, path, map[string]any{"name": "On credit", "purpose": "mt",
			"rows": []map[string]any{{"system_prompt_id": promptID, "trial_credit": onCredit}}}, userID, tenantID, role)
		testutil.AssertStatus(t, rec, want)
		var e engine
		if want < 300 {
			testutil.DecodeJSON(t, rec, &e)
			if len(e.Data.Rows) != 1 || e.Data.Rows[0].TokenID != nil || !e.Data.Rows[0].TrialCredit {
				t.Errorf("rows = %+v, want one on the credit with no key", e.Data.Rows)
			}
		}
		return e
	}
	const engines = "/api/ai/engines"

	save("POST", engines, acmePrompt, owner.ID, acme.ID, "owner", true, http.StatusBadRequest) // off
	if _, err := credit.SetOn(ctx, acme.ID, owner.ID, trialcredit.Assistant, true); err != nil {
		t.Fatal(err)
	}
	save("POST", engines, acmePrompt, owner.ID, acme.ID, "owner", true, http.StatusBadRequest) // the assistant's only
	if _, err := credit.SetOn(ctx, acme.ID, owner.ID, trialcredit.Translation, true); err != nil {
		t.Fatal(err)
	}
	save("POST", engines, acmePrompt, owner.ID, acme.ID, "owner", false, http.StatusBadRequest) // not asked for
	save("POST", engines, acmePrompt, pm.ID, acme.ID, "project_manager", true, http.StatusForbidden)
	save("POST", engines, otherPrompt, otherOwner.ID, other.ID, "owner", true, http.StatusBadRequest)
	e := save("POST", engines, acmePrompt, owner.ID, acme.ID, "owner", true, http.StatusCreated)
	one := fmt.Sprintf("%s/%d", engines, e.Data.ID)

	// An engine that lost its key may be put on the credit by choice.
	if _, err := pool.Exec(ctx, `UPDATE ai_engine_rows SET provider = 'claude', model = 'claude-sonnet-5-5' WHERE engine_id = $1`, e.Data.ID); err != nil {
		t.Fatal(err)
	}
	save("PATCH", one, acmePrompt, owner.ID, acme.ID, "owner", false, http.StatusBadRequest)
	save("PATCH", one, acmePrompt, owner.ID, acme.ID, "owner", true, http.StatusOK)

	credit.Count(ctx, acme.ID, trialcredit.Translation, 4_000_000, 0)
	save("POST", engines, acmePrompt, owner.ID, acme.ID, "owner", true, http.StatusBadRequest) // used up
	save("PATCH", one, acmePrompt, owner.ID, acme.ID, "owner", true, http.StatusOK)            // stays there
}
