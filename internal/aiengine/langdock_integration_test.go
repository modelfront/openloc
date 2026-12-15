package aiengine_test

import (
	"context"
	"net/http"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// An AI engine may run on any text model a Langdock key lists, of any vendor,
// with the settings the integration lists for that model.
func TestIntegrationAIEngineOnLangdockModel(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "TenantA")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@test.com", "pass", "owner")
	prompt, err := q.CreateAIPrompt(context.Background(), db.CreateAIPromptParams{
		TenantID: tenant.ID, Name: "sys", PromptText: "translate", OutStatus: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	tok := testutil.SeedAIVendorToken(t, q, tenant.ID, "langdock", "Default", "enc")

	create := func(model string, settings map[string]any) int {
		row := map[string]any{"system_prompt_id": prompt.ID, "token_id": tok.ID, "model": model, "settings": settings}
		rec := testutil.DoRequestWithRole(t, router, "POST", "/api/ai/engines",
			map[string]any{"name": "Langdock " + model, "rows": []map[string]any{row}}, owner.ID, tenant.ID, "owner")
		return rec.Code
	}

	for _, tc := range []struct {
		model    string
		settings map[string]any
		want     int
	}{
		{"mistral-large-latest", map[string]any{"temperature": 0.3, "max_tokens": 500}, http.StatusCreated},
		{"claude-sonnet-4-6-default", nil, http.StatusCreated},
		{"gpt-5-mini", map[string]any{"effort": "low"}, http.StatusCreated},
		// A setting the model does not list is refused.
		{"mistral-large-latest", map[string]any{"seed": 1}, http.StatusBadRequest},
		{"mistral-large-latest", map[string]any{"effort": "low"}, http.StatusBadRequest},
		{"text-embedding-3-large", nil, http.StatusBadRequest},
		{"not-in-the-workspace", nil, http.StatusBadRequest},
	} {
		if got := create(tc.model, tc.settings); got != tc.want {
			t.Errorf("%s %v: status %d, want %d", tc.model, tc.settings, got, tc.want)
		}
	}
}
