package aisetup_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/aiengine"
	"openloc/internal/aiprompt"
	"openloc/internal/aisetup"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/trialcredit"
)

func newService(t *testing.T, pool *pgxpool.Pool, q db.Querier, credit *trialcredit.Service) *aisetup.Service {
	t.Helper()
	return aisetup.NewService(q, pool, testutil.TestAICatalog(pool), credit)
}

// rows is what each live AI engine of the tenant runs on, by purpose:
// "provider/model", with "/key" when it has one.
func rows(t *testing.T, q db.Querier, tenantID int64) map[string]string {
	t.Helper()
	ctx := context.Background()
	engines, err := q.ListAIEngines(ctx, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range engines {
		rs, err := q.ListAIEngineRows(ctx, e.ID)
		if err != nil || len(rs) != 1 || rs[0].Provider == nil {
			t.Fatalf("engine %q rows = %+v, %v", e.Name, rs, err)
		}
		v := *rs[0].Provider + "/" + rs[0].Model
		if rs[0].TokenID != nil {
			v += "/key"
		}
		out[e.Purpose] = v
	}
	return out
}

func wantRows(t *testing.T, q db.Querier, tenantID int64, who, want string) {
	t.Helper()
	got := rows(t, q, tenantID)
	if len(got) != 2 || got[aiengine.PurposeMT] != want || got[aiengine.PurposeQEAPE] != want {
		t.Errorf("%s: engines run on %v, want both on %s", who, got, want)
	}
}

// The setup is one template that brings everything a project needs: AI
// pre-translation on upload, and one Hybrid step whose router reaches the
// QE+APE engine. Asking again, also at once, makes no second one, and names a
// person already took are left alone.
func TestIntegrationEnsure(t *testing.T) {
	aiprompt.WithStandInDefault(t, aisetup.ReviewPrompt)
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	acme := testutil.SeedTenant(t, q, "Acme")
	other := testutil.SeedTenant(t, q, "Other")
	testutil.SeedAIVendorToken(t, q, other.ID, "claude", "Theirs", "enc")
	testutil.SeedAIAssistantToken(t, q, acme.ID, "claude", "Chat", "enc", "")
	testutil.SeedAIVendorToken(t, q, acme.ID, "deepl", "MT", "enc")
	svc := newService(t, pool, q, nil)

	if _, err := svc.Ensure(ctx, acme.ID); !errors.Is(err, aisetup.ErrNoAI) {
		t.Fatalf("an assistant key, a DeepL key and another organization's key: err = %v, want ErrNoAI", err)
	}
	if n := len(rows(t, q, acme.ID)); n != 0 {
		t.Fatalf("%d engines made without AI", n)
	}

	testutil.SeedAIVendorToken(t, q, acme.ID, "claude", "Engines", "enc")
	testutil.SeedMTRouter(t, q, acme.ID, "ai TRANSLATION", nil, nil)
	var wg sync.WaitGroup
	ids := make([]int64, 3)
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tmpl, err := svc.Ensure(ctx, acme.ID)
			if err != nil {
				t.Errorf("Ensure: %v", err)
			}
			ids[i] = tmpl.ID
		}()
	}
	wg.Wait()
	if ids[0] == 0 || ids[0] != ids[1] || ids[1] != ids[2] {
		t.Fatalf("templates %v, want one", ids)
	}
	if n := len(rows(t, q, other.ID)); n != 0 {
		t.Errorf("another organization got %d engines", n)
	}

	tmpl, err := q.GetTemplate(ctx, db.GetTemplateParams{ID: ids[0], TenantID: acme.ID})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := q.GetSettingsProfile(ctx, tmpl.SettingsProfileID)
	if err != nil {
		t.Fatal(err)
	}
	if !profile.MtOnUpload || profile.MtRouterID == nil {
		t.Fatalf("template: mt_on_upload %v, router %v", profile.MtOnUpload, profile.MtRouterID)
	}
	router, err := q.GetMTRouter(ctx, db.GetMTRouterParams{ID: *profile.MtRouterID, TenantID: acme.ID})
	if err != nil || router.DefaultAiEngineID == nil {
		t.Fatalf("MT router: %+v, %v", router, err)
	}
	if router.Name != "AI translation 2" {
		t.Errorf("MT router name = %q", router.Name)
	}
	var stepTypes, purpose string
	if err := pool.QueryRow(ctx, `SELECT string_agg(ws.step_type, ','), max(e.purpose)
		FROM workflow_steps ws JOIN ai_routers r ON r.id = ws.ai_router_id JOIN ai_engines e ON e.id = r.default_engine_id
		WHERE ws.settings_profile_id = $1`, profile.ID).Scan(&stepTypes, &purpose); err != nil {
		t.Fatal(err)
	}
	if stepTypes != "hybrid" || purpose != aiengine.PurposeQEAPE {
		t.Errorf("workflow steps %q on a %q engine, want one hybrid step on qe_ape", stepTypes, purpose)
	}
	if got := rows(t, q, acme.ID)[aiengine.PurposeMT]; !strings.HasPrefix(got, "claude/claude-sonnet") || !strings.HasSuffix(got, "/key") {
		t.Errorf("engine runs on %s, want the organization's Claude key on a Sonnet", got)
	}
}

// On the trial AI credit the engines have no key. The first key of the
// organization's own takes them over, also after the credit ended, and a key
// for the assistant does not. Another organization's engines stay.
func TestIntegrationKeyTakesOverFromTheCredit(t *testing.T) {
	aiprompt.WithStandInDefault(t, aisetup.ReviewPrompt)
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	credit := testutil.TestTrialCredit(t, q)
	svc := newService(t, pool, q, credit)
	var orgs []db.Tenant
	for _, name := range []string{"Acme", "Other"} {
		org := testutil.SeedTenant(t, q, name)
		owner := testutil.SeedUserWithRole(t, q, org.ID, name+"@test.com", "pw", "owner")
		testutil.SeedSharedTrial(t, q, org.ID, 1000)
		if _, err := svc.Ensure(ctx, org.ID); !errors.Is(err, aisetup.ErrNoAI) {
			t.Fatalf("credit offered but off: err = %v, want ErrNoAI", err)
		}
		if _, err := credit.SetOn(ctx, org.ID, owner.ID, trialcredit.Translation, true); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Ensure(ctx, org.ID); err != nil {
			t.Fatal(err)
		}
		wantRows(t, q, org.ID, name+" on the credit", "trial-ai-credit/trial-ai-credit")
		orgs = append(orgs, org)
	}
	acme := orgs[0]

	testutil.SeedAIAssistantToken(t, q, acme.ID, "claude", "Chat", "enc", "")
	if err := svc.KeyAdded(ctx, acme.ID); err != nil {
		t.Fatal(err)
	}
	wantRows(t, q, acme.ID, "after an assistant key", "trial-ai-credit/trial-ai-credit")

	credit.Count(ctx, acme.ID, trialcredit.Translation, 4_000_000, 0)
	if _, err := svc.Ensure(ctx, acme.ID); !errors.Is(err, aisetup.ErrNoAI) {
		t.Errorf("credit used up: err = %v, want ErrNoAI", err)
	}
	tok := testutil.SeedAIVendorToken(t, q, acme.ID, "openai", "Engines", "enc")
	if err := svc.KeyAdded(ctx, acme.ID); err != nil {
		t.Fatal(err)
	}
	wantRows(t, q, acme.ID, "after an own key", "openai/gpt-5/key")
	wantRows(t, q, orgs[1].ID, "the other organization", "trial-ai-credit/trial-ai-credit")

	// The key is deleted and a new one is there: asking again repairs the
	// setup instead of making a second one.
	if _, err := pool.Exec(ctx, `DELETE FROM ai_vendor_tokens WHERE id = $1`, tok.ID); err != nil {
		t.Fatal(err)
	}
	testutil.SeedAIVendorToken(t, q, acme.ID, "gemini", "New", "enc")
	if _, err := svc.Ensure(ctx, acme.ID); err != nil {
		t.Fatal(err)
	}
	if got := rows(t, q, acme.ID); len(got) != 2 || !strings.HasPrefix(got[aiengine.PurposeMT], "gemini/") || !strings.HasSuffix(got[aiengine.PurposeQEAPE], "/key") {
		t.Errorf("after a new key: %v", got)
	}
}

// An edit that names no key keeps an engine on the credit there. An engine
// that lost its key is refused without a new one: the credit is never a way
// around the key.
func TestIntegrationEditKeepsTheCredit(t *testing.T) {
	aiprompt.WithStandInDefault(t, aisetup.ReviewPrompt)
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	testutil.SeedSharedTrial(t, q, acme.ID, 1000)
	credit := testutil.TestTrialCredit(t, q)
	if _, err := credit.SetOn(ctx, acme.ID, owner.ID, trialcredit.Translation, true); err != nil {
		t.Fatal(err)
	}
	if _, err := newService(t, pool, q, credit).Ensure(ctx, acme.ID); err != nil {
		t.Fatal(err)
	}
	engines, err := q.ListAIEngines(ctx, acme.ID)
	if err != nil || len(engines) != 2 {
		t.Fatalf("engines = %+v, %v", engines, err)
	}
	e := engines[0]
	before, err := q.ListAIEngineRows(ctx, e.ID)
	if err != nil || len(before) != 1 {
		t.Fatalf("rows = %+v, %v", before, err)
	}
	edit := func(name string) error {
		_, _, err := aiengine.Update(ctx, q, pool, testutil.TestAICatalog(pool), acme.ID, e.ID, aiengine.UpdateInput{
			Name: name, Row: aiengine.RowInput{SystemPromptID: before[0].SystemPromptID},
		})
		return err
	}
	if err := edit("Renamed"); err != nil {
		t.Fatalf("rename: %v", err)
	}
	wantRows(t, q, acme.ID, "after a rename", "trial-ai-credit/trial-ai-credit")

	if _, err := pool.Exec(ctx, `UPDATE ai_engine_rows SET provider = 'claude', model = 'claude-sonnet-5-5' WHERE engine_id = $1`, e.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := aiengine.AsValidation(edit("Again")); !ok {
		t.Error("an engine that lost its key was saved without one")
	}
}
