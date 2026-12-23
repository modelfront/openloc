package aisetup_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	promtest "github.com/prometheus/client_golang/prometheus/testutil"

	"openloc/internal/aiprompt"
	"openloc/internal/aisetup"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/trialcredit"
)

func templates(t *testing.T, q db.Querier, tenantID int64) int {
	t.Helper()
	tmpls, err := q.ListTemplates(context.Background(), tenantID)
	if err != nil {
		t.Fatal(err)
	}
	return len(tmpls)
}

// The first key of a language model brings the whole setup. A key that cannot
// translate with AI brings none, a second key makes no second setup, and an
// organization with an engine of its own keeps only that.
func TestIntegrationSourceAdded(t *testing.T) {
	aiprompt.WithStandInDefault(t, aisetup.ReviewPrompt)
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	svc := newService(t, pool, q, nil)
	acme := testutil.SeedTenant(t, q, "Acme")
	own := testutil.SeedTenant(t, q, "Own engine")
	added := func(tenantID int64) {
		t.Helper()
		if err := svc.SourceAdded(ctx, tenantID); err != nil {
			t.Fatal(err)
		}
	}

	testutil.SeedAIVendorToken(t, q, acme.ID, "deepl", "MT", "enc")
	added(acme.ID)
	if n := len(rows(t, q, acme.ID)); n != 0 {
		t.Fatalf("a DeepL key made %d AI engines", n)
	}
	testutil.SeedAIVendorToken(t, q, acme.ID, "openai", "Engines", "enc")
	added(acme.ID)
	wantRows(t, q, acme.ID, "after the first key", "openai/gpt-5/key")
	testutil.SeedAIVendorToken(t, q, acme.ID, "claude", "Second", "enc")
	added(acme.ID)
	wantRows(t, q, acme.ID, "after a second key", "openai/gpt-5/key")
	if n := templates(t, q, acme.ID); n != 1 {
		t.Errorf("%d templates, want 1", n)
	}

	if _, err := q.CreateAIEngine(ctx, db.CreateAIEngineParams{TenantID: own.ID, Name: "Mine", Purpose: "mt"}); err != nil {
		t.Fatal(err)
	}
	testutil.SeedAIVendorToken(t, q, own.ID, "openai", "Engines", "enc")
	added(own.ID)
	if n := templates(t, q, own.ID); n != 0 {
		t.Errorf("an organization with an engine of its own got %d templates", n)
	}
}

// Turning the credit on for translation makes the setup at once; turning it on
// for the assistant does not, nor for another organization.
func TestIntegrationCreditOnMakesTheSetup(t *testing.T) {
	aiprompt.WithStandInDefault(t, aisetup.ReviewPrompt)
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme := testutil.SeedTenant(t, q, "Acme")
	other := testutil.SeedTenant(t, q, "Other")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	testutil.SeedSharedTrial(t, q, acme.ID, 1000)
	testutil.SeedSharedTrial(t, q, other.ID, 1000)
	credit := testutil.TestTrialCredit(t, q)
	router := apptest.NewTestRouterWithTrialCredit(pool, testutil.TestAICatalog(pool), credit)
	turnOn := func(use trialcredit.Use) {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, router, "PUT", "/api/trial-ai-credit", map[string]any{"use": use, "on": true}, owner.ID, acme.ID, "owner")
		testutil.AssertStatus(t, rec, http.StatusOK)
	}

	turnOn(trialcredit.Assistant)
	if n := templates(t, q, acme.ID); n != 0 {
		t.Fatalf("the assistant's credit made %d templates", n)
	}
	turnOn(trialcredit.Translation)
	wantRows(t, q, acme.ID, "credit on for translation", "trial-ai-credit/trial-ai-credit")
	if n := templates(t, q, acme.ID); n != 1 {
		t.Errorf("%d templates, want 1", n)
	}
	if n := templates(t, q, other.ID); n != 0 {
		t.Errorf("another organization got %d templates", n)
	}
}

// Saving the first engine key over the API makes the setup; an Azure key does
// it once its deployments are saved.
func TestIntegrationFirstKeyMakesTheSetup(t *testing.T) {
	aiprompt.WithStandInDefault(t, aisetup.ReviewPrompt)
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithTrialCredit(pool, testutil.TestAICatalog(pool), nil)
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	azure := testutil.SeedTenant(t, q, "Azure")
	azureOwner := testutil.SeedUserWithRole(t, q, azure.ID, "azure@test.com", "pw", "owner")

	openai := create(t, router, owner, acme, "POST", "/api/ai/vendors/openai/connections", map[string]any{"name": "OpenAI"})
	create(t, router, owner, acme, "POST", "/api/ai/vendors/openai/tokens", map[string]any{"name": "Engines", "api_key": "sk-engines", "connection_id": openai})
	wantRows(t, q, acme.ID, "after the first key", "openai/gpt-5/key")
	if n := templates(t, q, acme.ID); n != 1 {
		t.Errorf("%d templates, want 1", n)
	}

	const base = "https://acme.openai.azure.com"
	conn := create(t, router, azureOwner, azure, "POST", "/api/ai/vendors/azure/connections", map[string]any{"name": "Acme", "base_url": base})
	create(t, router, azureOwner, azure, "POST", "/api/ai/vendors/azure/tokens", map[string]any{"name": "Engines", "api_key": "k", "connection_id": conn})
	if n := len(rows(t, q, azure.ID)); n != 0 {
		t.Fatalf("an Azure key with no deployment made %d engines", n)
	}
	create(t, router, azureOwner, azure, "PATCH", fmt.Sprintf("/api/ai/vendors/azure/connections/%d", conn),
		map[string]any{"name": "Acme", "base_url": base, "deployments": []map[string]string{{"name": "prod", "base_model": "gpt-5"}}})
	wantRows(t, q, azure.ID, "after its deployment", "azure/prod/key")
	if n := templates(t, q, azure.ID); n != 1 {
		t.Errorf("Azure: %d templates, want 1", n)
	}
}

// A setup whose vendor did not answer is made by a later sweep, once, and the
// gauge counts it until then. One organization's setup leaves another's owed.
// A setup or an engine a person deletes afterwards does not bring a new one.
func TestIntegrationSweepMakesAnOwedSetup(t *testing.T) {
	aiprompt.WithStandInDefault(t, aisetup.ReviewPrompt)
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	up, down := newService(t, pool, q, nil), withClaudeDown(q, pool, nil)
	org := func(name string) int64 {
		id := testutil.SeedTenant(t, q, name).ID
		testutil.SeedAIVendorToken(t, q, id, "claude", "Engines", "enc")
		return id
	}
	acme, silent, byHand, notOwed := org("Acme"), org("Silent"), org("By hand"), org("Not owed")
	sweep := func(svc *aisetup.Service, wantWaiting float64) {
		t.Helper()
		if err := svc.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		if got := promtest.ToFloat64(aisetup.NewCollector(q)); got != wantWaiting {
			t.Errorf("%v organizations wait, want %v", got, wantWaiting)
		}
	}
	has := func(when string, id int64, engines bool, wantTemplates int) {
		t.Helper()
		if n := len(rows(t, q, id)); (n > 0) != engines {
			t.Errorf("%s: %d engines, want some: %v", when, n, engines)
		}
		if n := templates(t, q, id); n != wantTemplates {
			t.Errorf("%s: %d templates, want %d", when, n, wantTemplates)
		}
	}
	remove := func(id int64) {
		t.Helper()
		for _, sql := range []string{`UPDATE ai_engines SET deleted_at = now() WHERE tenant_id = $1`, `UPDATE get_started_org SET ai_template_id = NULL WHERE tenant_id = $1`} {
			if _, err := pool.Exec(ctx, sql, id); err != nil {
				t.Fatal(err)
			}
		}
	}

	for _, id := range []int64{acme, silent, byHand} {
		if err := down.SourceAdded(ctx, id); !errors.Is(err, aisetup.ErrNoModel) {
			t.Fatalf("SourceAdded with the vendor down: err = %v, want ErrNoModel", err)
		}
	}
	sweep(down, 3)
	testutil.SeedAIVendorToken(t, q, acme, "openai", "Second", "enc")
	if _, err := q.CreateAIEngine(ctx, db.CreateAIEngineParams{TenantID: byHand, Name: "Mine", Purpose: "mt"}); err != nil {
		t.Fatal(err)
	}
	sweep(down, 1)
	wantRows(t, q, acme, "its second vendor answers", "openai/gpt-5/key")
	has("its vendor is down", silent, false, 0)

	remove(byHand)
	sweep(up, 0)
	has("vendor back", silent, true, 1)
	has("made and deleted an engine by hand", byHand, false, 0)
	has("owed nothing", notOwed, false, 0)

	remove(silent)
	sweep(up, 0)
	if n := len(rows(t, q, silent)); n != 0 {
		t.Errorf("the sweep made a deleted setup again: %d engines", n)
	}
}
