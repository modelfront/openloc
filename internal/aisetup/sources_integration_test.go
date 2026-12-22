package aisetup_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	promtest "github.com/prometheus/client_golang/prometheus/testutil"

	"openloc/internal/aiengine"
	"openloc/internal/aiprompt"
	"openloc/internal/aisetup"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/trialcredit"
	"openloc/pkg/extsdk"
)

const onCredit = "trial-ai-credit/trial-ai-credit"

// onTheCredit is an organization whose setup runs on the trial AI credit.
func onTheCredit(t *testing.T, q db.Querier, svc *aisetup.Service, credit *trialcredit.Service, name string) (db.Tenant, db.User) {
	t.Helper()
	ctx := context.Background()
	org := testutil.SeedTenant(t, q, name)
	owner := testutil.SeedUserWithRole(t, q, org.ID, strings.ToLower(name)+"@test.com", "pw", "owner")
	testutil.SeedSharedTrial(t, q, org.ID, 1000)
	if _, err := credit.SetOn(ctx, org.ID, owner.ID, trialcredit.Translation, true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Ensure(ctx, org.ID); err != nil {
		t.Fatal(err)
	}
	wantRows(t, q, org.ID, name, onCredit)
	return org, owner
}

// reject marks the organization's keys of one vendor as refused by it.
func reject(t *testing.T, pool *pgxpool.Pool, tenantID int64, provider string) {
	t.Helper()
	tag, err := pool.Exec(context.Background(), `UPDATE ai_vendor_tokens t SET rejected_at = now()
		FROM ai_vendors v WHERE v.id = t.vendor_id AND v.tenant_id = $1 AND v.provider = $2`, tenantID, provider)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("reject the %s key: %v, %v", provider, tag, err)
	}
}

// claudeDown is FakeEngines whose Claude lists no model.
type claudeDown struct{ *testutil.FakeEngines }

func (c claudeDown) Models(ctx context.Context, tenantID int64, provider string, key extension.EngineKey, deployments []extsdk.Deployment) ([]extsdk.Model, error) {
	if provider == "claude" {
		return nil, errors.New("vendor down")
	}
	return c.FakeEngines.Models(ctx, tenantID, provider, key, deployments)
}

func withClaudeDown(q db.Querier, pool *pgxpool.Pool, credit *trialcredit.Service) *aisetup.Service {
	return aisetup.NewService(q, pool, testutil.TestAICatalogWith(pool, claudeDown{&testutil.FakeEngines{}}), credit)
}

func deploy(t *testing.T, q db.Querier, connectionID int64, name, base string) {
	t.Helper()
	if err := q.InsertAIDeployment(context.Background(), db.InsertAIDeploymentParams{ConnectionID: connectionID, Name: name, BaseModel: base}); err != nil {
		t.Fatal(err)
	}
}

// Which key the setup runs on: the oldest the vendor did not reject, with a
// model of that key's own connection; and the organization's own language
// model counts as a key.
func TestIntegrationEnsure_PicksTheKey(t *testing.T) {
	aiprompt.WithStandInDefault(t, aisetup.ReviewPrompt)
	const azure = "https://acme.openai.azure.com/openai"
	for _, tc := range []struct {
		name string
		seed func(t *testing.T, pool *pgxpool.Pool, q db.Querier, tenantID int64)
		want string
		err  error
	}{
		{"a rejected older key is left out", func(t *testing.T, pool *pgxpool.Pool, q db.Querier, id int64) {
			testutil.SeedAIVendorToken(t, q, id, "claude", "Old", "enc")
			reject(t, pool, id, "claude")
			testutil.SeedAIVendorToken(t, q, id, "openai", "Good", "enc")
		}, "openai/gpt-5/key", nil},
		{"a key whose vendor lists no model gives way to another", func(t *testing.T, _ *pgxpool.Pool, q db.Querier, id int64) {
			testutil.SeedAIVendorToken(t, q, id, "claude", "Silent", "enc")
			testutil.SeedAIVendorToken(t, q, id, "openai", "Good", "enc")
		}, "openai/gpt-5/key", nil},
		{"azure runs a deployment of its own connection", func(t *testing.T, _ *pgxpool.Pool, q db.Querier, id int64) {
			tok := testutil.SeedAIVendorTokenBase(t, q, id, "azure", "Ours", "enc", azure)
			later := testutil.SeedAIVendorTokenBase(t, q, id, "azure", "Later", "enc", azure)
			deploy(t, q, later.ConnectionID, "elsewhere", "gpt-5")
			deploy(t, q, tok.ConnectionID, "prod", "gpt-5")
		}, "azure/prod/key", nil},
		{"azure without a deployment gives way to another key", func(t *testing.T, _ *pgxpool.Pool, q db.Querier, id int64) {
			testutil.SeedAIVendorTokenBase(t, q, id, "azure", "Empty", "enc", azure)
			testutil.SeedAIVendorToken(t, q, id, "openai", "Good", "enc")
		}, "openai/gpt-5/key", nil},
		{"azure without a deployment alone", func(t *testing.T, _ *pgxpool.Pool, q db.Querier, id int64) {
			testutil.SeedAIVendorTokenBase(t, q, id, "azure", "Empty", "enc", azure)
		}, "", aisetup.ErrNoAI},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool, q, cleanup := testutil.SetupTestDB(t)
			defer cleanup()
			org := testutil.SeedTenant(t, q, "Acme")
			tc.seed(t, pool, q, org.ID)
			_, err := withClaudeDown(q, pool, nil).Ensure(context.Background(), org.ID)
			if !errors.Is(err, tc.err) {
				t.Fatalf("err = %v, want %v", err, tc.err)
			}
			if tc.err == nil {
				wantRows(t, q, org.ID, tc.name, tc.want)
			}
		})
	}
}

// Only an extension with the ai_engine capability is a language model of the
// organization's own, and only while it is installed there.
func TestIntegrationSources_OwnLanguageModel(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	acme := testutil.SeedTenant(t, q, "Acme")
	other := testutil.SeedTenant(t, q, "Other")
	for _, org := range []db.Tenant{acme, other} {
		for _, ext := range []string{"acme-llm", "acme-qe"} {
			testutil.SeedAIVendorToken(t, q, org.ID, "ext:"+ext, ext, "enc")
		}
	}
	// Acme has both installed; the other organization removed its model.
	if _, err := pool.Exec(ctx, `
		INSERT INTO extensions (tenant_id, ext_id, name, version, api_version, capabilities, manifest, storage_key, sha256, deleted_at)
		VALUES ($1, 'acme-llm', 'LLM', '1.0.0', 1, '{ai_engine}', '{}', 'a', 'a', NULL),
		       ($1, 'acme-qe', 'QE', '1.0.0', 1, '{qe}', '{}', 'b', 'b', NULL),
		       ($2, 'acme-llm', 'LLM', '1.0.0', 1, '{ai_engine}', '{}', 'c', 'c', now())`, acme.ID, other.ID); err != nil {
		t.Fatal(err)
	}
	got, err := aisetup.Sources(ctx, q, trialcredit.Status{}, acme.ID)
	if err != nil || len(got) != 1 || got[0].Provider != "ext:acme-llm" || !got[0].Ready {
		t.Errorf("sources = %+v, %v, want the language model alone", got, err)
	}
	if got, err := aisetup.Sources(ctx, q, trialcredit.Status{}, other.ID); err != nil || len(got) != 0 {
		t.Errorf("another organization's sources = %+v, %v", got, err)
	}
}

// With a key of its own, an organization's files never go to the credit's
// model, also while the vendor lists no model or rejected the key. A setup that
// runs is answered without asking the vendor.
func TestIntegrationOwnKeyRulesTheCreditOut(t *testing.T) {
	aiprompt.WithStandInDefault(t, aisetup.ReviewPrompt)
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	credit := testutil.TestTrialCredit(t, q)
	down := &testutil.FakeEngines{ModelsErr: errors.New("vendor down")}
	svc := aisetup.NewService(q, pool, testutil.TestAICatalogWith(pool, down), credit)
	running, _ := onTheCredit(t, q, svc, credit, "Running")
	testutil.SeedAIVendorToken(t, q, running.ID, "claude", "Engines", "enc")
	if _, err := svc.Ensure(ctx, running.ID); err != nil {
		t.Errorf("a setup that runs: %v", err)
	}

	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	testutil.SeedSharedTrial(t, q, acme.ID, 1000)
	if _, err := credit.SetOn(ctx, acme.ID, owner.ID, trialcredit.Translation, true); err != nil {
		t.Fatal(err)
	}
	testutil.SeedAIVendorToken(t, q, acme.ID, "claude", "Engines", "enc")
	if _, err := svc.Ensure(ctx, acme.ID); !errors.Is(err, aisetup.ErrNoModel) {
		t.Errorf("err = %v, want ErrNoModel", err)
	}
	reject(t, pool, acme.ID, "claude")
	if _, err := svc.Ensure(ctx, acme.ID); !errors.Is(err, aisetup.ErrNoAI) {
		t.Errorf("rejected key: err = %v, want ErrNoAI", err)
	}
	if n := len(rows(t, q, acme.ID)); n != 0 {
		t.Errorf("%d engines made", n)
	}
}

// A setup whose key cannot run (rejected, deleted, or an Azure key that lost
// its deployment) does not count as running, and moves to another key only when
// a person asks for it again: the sweep leaves it.
func TestIntegrationStoppedSetupWaitsForAPerson(t *testing.T) {
	aiprompt.WithStandInDefault(t, aisetup.ReviewPrompt)
	openai := func(t *testing.T, q db.Querier, tenantID int64) {
		testutil.SeedAIVendorToken(t, q, tenantID, "openai", "Engines", "enc")
	}
	for _, tc := range []struct {
		name    string
		seed    func(t *testing.T, q db.Querier, tenantID int64)
		stop    func(t *testing.T, pool *pgxpool.Pool, tenantID int64)
		stopped string
	}{
		{"rejected", openai, func(t *testing.T, pool *pgxpool.Pool, tenantID int64) {
			reject(t, pool, tenantID, "openai")
		}, "openai/gpt-5/key"},
		{"deleted", openai, func(t *testing.T, pool *pgxpool.Pool, tenantID int64) {
			testutil.Exec(t, pool, `DELETE FROM ai_vendor_tokens t USING ai_vendors v WHERE v.id = t.vendor_id AND v.tenant_id = $1`, tenantID)
		}, "openai/gpt-5"},
		{"azure without its deployment", func(t *testing.T, q db.Querier, tenantID int64) {
			tok := testutil.SeedAIVendorTokenBase(t, q, tenantID, "azure", "Engines", "enc", "https://acme.openai.azure.com/openai")
			deploy(t, q, tok.ConnectionID, "prod", "gpt-5")
		}, func(t *testing.T, pool *pgxpool.Pool, tenantID int64) {
			testutil.Exec(t, pool, `DELETE FROM ai_deployments d USING ai_vendor_tokens t, ai_vendors v
				WHERE d.connection_id = t.connection_id AND v.id = t.vendor_id AND v.tenant_id = $1`, tenantID)
		}, "azure/prod/key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool, q, cleanup := testutil.SetupTestDB(t)
			defer cleanup()
			ctx := context.Background()
			svc := newService(t, pool, q, nil)
			acme := testutil.SeedTenant(t, q, "Acme")
			tc.seed(t, q, acme.ID)
			first, err := svc.Ensure(ctx, acme.ID)
			if err != nil {
				t.Fatal(err)
			}
			tc.stop(t, pool, acme.ID)
			if _, err := svc.Ensure(ctx, acme.ID); !errors.Is(err, aisetup.ErrNoAI) {
				t.Errorf("no other key: err = %v, want ErrNoAI", err)
			}

			testutil.SeedAIVendorToken(t, q, acme.ID, "gemini", "New", "enc")
			if err := svc.KeyAdded(ctx, acme.ID); err != nil {
				t.Fatal(err)
			}
			if err := svc.Sweep(ctx); err != nil {
				t.Fatal(err)
			}
			wantRows(t, q, acme.ID, "after the sweep", tc.stopped)

			again, err := svc.Ensure(ctx, acme.ID)
			if err != nil || again.ID != first.ID {
				t.Fatalf("asked again: template %d, %v, want %d", again.ID, err, first.ID)
			}
			for purpose, on := range rows(t, q, acme.ID) {
				if !strings.HasPrefix(on, "gemini/") || !strings.HasSuffix(on, "/key") {
					t.Errorf("%s engine runs on %s, want the new key", purpose, on)
				}
			}
		})
	}
}

// An organization whose own prompts took the built-in names gets copies of the
// built-in ones, and its own stay as they are.
func TestIntegrationEnsure_PromptNamesTaken(t *testing.T) {
	aiprompt.WithStandInDefault(t, aisetup.ReviewPrompt)
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	acme := testutil.SeedTenant(t, q, "Acme")
	for _, name := range []string{"Default", "Default QE+APE"} {
		if _, err := q.CreateAIPrompt(ctx, db.CreateAIPromptParams{TenantID: acme.ID, Name: name, PromptText: "Mine.", OutComments: true}); err != nil {
			t.Fatal(err)
		}
	}
	testutil.SeedAIVendorToken(t, q, acme.ID, "openai", "Engines", "enc")
	if _, err := newService(t, pool, q, nil).Ensure(ctx, acme.ID); err != nil {
		t.Fatal(err)
	}
	var used string
	if err := pool.QueryRow(ctx, `SELECT string_agg(p.name || ':' || (p.prompt_text <> 'Mine.')::text, ',' ORDER BY p.name)
		FROM ai_engine_rows r JOIN ai_engines e ON e.id = r.engine_id JOIN ai_prompts p ON p.id = r.system_prompt_id
		WHERE e.tenant_id = $1`, acme.ID).Scan(&used); err != nil {
		t.Fatal(err)
	}
	if used != "Default 2:true,Default QE+APE 2:true" {
		t.Errorf("engines use %s", used)
	}
}

func create(t *testing.T, router chi.Router, owner db.User, org db.Tenant, method, path string, body any) int64 {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, router, method, path, body, owner.ID, org.ID, "owner")
	if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body.String())
	}
	var r struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &r)
	return r.Data.ID
}

// Saving the organization's own engine key moves its engines off the credit;
// an Azure key does it once its deployments are saved. An assistant key and
// another organization's key do not.
func TestIntegrationSavedKeyTakesOverFromTheCredit(t *testing.T) {
	aiprompt.WithStandInDefault(t, aisetup.ReviewPrompt)
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	credit := testutil.TestTrialCredit(t, q)
	svc := newService(t, pool, q, credit)
	router := apptest.NewTestRouterWithTrialCredit(pool, testutil.TestAICatalog(pool), credit)
	acme, owner := onTheCredit(t, q, svc, credit, "Acme")
	azure, azureOwner := onTheCredit(t, q, svc, credit, "Azure")
	other, _ := onTheCredit(t, q, svc, credit, "Other")

	// The engines list says what they run on, with nothing wrong.
	rec := testutil.DoRequestWithRole(t, router, "GET", "/api/ai/engines", nil, owner.ID, acme.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if body := rec.Body.String(); strings.Count(body, `"trial_credit":true`) != 2 || strings.Count(body, `"unusable":""`) != 2 {
		t.Errorf("engines on the credit = %s", body)
	}

	openai := create(t, router, owner, acme, "POST", "/api/ai/vendors/openai/connections", map[string]any{"name": "OpenAI"})
	create(t, router, owner, acme, "POST", "/api/ai/vendors/openai/tokens", map[string]any{"name": "Chat", "api_key": "sk-chat", "connection_id": openai, "purpose": "assistant"})
	wantRows(t, q, acme.ID, "after an assistant key", onCredit)
	create(t, router, owner, acme, "POST", "/api/ai/vendors/openai/tokens", map[string]any{"name": "Engines", "api_key": "sk-engines", "connection_id": openai})
	wantRows(t, q, acme.ID, "after an engine key", "openai/gpt-5/key")

	const base = "https://acme.openai.azure.com"
	conn := create(t, router, azureOwner, azure, "POST", "/api/ai/vendors/azure/connections", map[string]any{"name": "Acme", "base_url": base})
	create(t, router, azureOwner, azure, "POST", "/api/ai/vendors/azure/tokens", map[string]any{"name": "Engines", "api_key": "k", "connection_id": conn})
	wantRows(t, q, azure.ID, "an Azure key with no deployment", onCredit)
	create(t, router, azureOwner, azure, "PATCH", fmt.Sprintf("/api/ai/vendors/azure/connections/%d", conn),
		map[string]any{"name": "Acme", "base_url": base, "deployments": []map[string]string{{"name": "prod", "base_model": "gpt-5"}}})
	wantRows(t, q, azure.ID, "after its deployment", "azure/prod/key")
	wantRows(t, q, other.ID, "another organization", onCredit)
}

// A vendor that did not answer when the key was saved is asked again by the
// sweep, and one organization's silent vendor does not hold up another's. The
// gauge counts the organizations that still wait, not the one without a key.
func TestIntegrationSweepRepeatsTheTakeover(t *testing.T) {
	aiprompt.WithStandInDefault(t, aisetup.ReviewPrompt)
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	credit := testutil.TestTrialCredit(t, q)
	up := newService(t, pool, q, credit)
	silent, _ := onTheCredit(t, q, up, credit, "Silent")
	answers, _ := onTheCredit(t, q, up, credit, "Answers")
	noKey, _ := onTheCredit(t, q, up, credit, "Nokey")
	wantWaiting := func(when string, want float64) {
		t.Helper()
		if got := promtest.ToFloat64(aisetup.NewCollector(q)); got != want {
			t.Errorf("%s: %v organizations wait, want %v", when, got, want)
		}
	}
	wantWaiting("no keys", 0)
	// Keys that cannot take over: rejected, with no model, or not a language model.
	for name, provider := range map[string]string{"Rejected": "claude", "Empty": "azure", "Machine": "deepl"} {
		org, _ := onTheCredit(t, q, up, credit, name)
		testutil.SeedAIVendorTokenBase(t, q, org.ID, provider, "Engines", "enc", "https://acme.openai.azure.com/openai")
		if name == "Rejected" {
			reject(t, pool, org.ID, provider)
		}
		wantWaiting(name, 0)
	}
	testutil.SeedAIVendorToken(t, q, silent.ID, "claude", "Engines", "enc")
	testutil.SeedAIVendorToken(t, q, answers.ID, "openai", "Engines", "enc")
	wantWaiting("two keys", 2)

	down := withClaudeDown(q, pool, credit)
	if err := down.KeyAdded(ctx, silent.ID); !errors.Is(err, aisetup.ErrNoModel) {
		t.Errorf("KeyAdded with the vendor down: err = %v, want ErrNoModel", err)
	}
	if err := down.Sweep(ctx); err != nil {
		t.Errorf("sweep with one vendor down: %v", err)
	}
	wantRows(t, q, silent.ID, "its vendor is down", onCredit)
	wantRows(t, q, answers.ID, "its vendor answers", "openai/gpt-5/key")
	wantWaiting("one vendor down", 1)
	if err := up.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	wantWaiting("vendor back", 0)
	if got := rows(t, q, silent.ID)[aiengine.PurposeMT]; !strings.HasPrefix(got, "claude/") || !strings.HasSuffix(got, "/key") {
		t.Errorf("vendor back: runs on %s", got)
	}
	wantRows(t, q, noKey.ID, "no key", onCredit)
}
