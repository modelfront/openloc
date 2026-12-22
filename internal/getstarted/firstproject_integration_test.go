package getstarted_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/aiprompt"
	"openloc/internal/aisetup"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/trialcredit"
)

func firstProject(t *testing.T, router chi.Router, userID, tenantID int64, role string) string {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/get-started/first-project", nil, userID, tenantID, role)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var r struct {
		Data struct {
			Prompt string `json:"prompt"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &r)
	return r.Data.Prompt
}

// The first project's prompt names the one id the project is made from:
// without AI translation the default Translation → Review workflow, also when
// it was deleted; with it, the AI template the server prepares, because a
// project manager may not create engines. A linguist and a customer get nothing.
func TestIntegrationFirstProjectPrompt(t *testing.T) {
	aiprompt.WithStandInDefault(t, aisetup.ReviewPrompt)
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := context.Background()
	acme := testutil.SeedTenant(t, q, "Acme")
	pm := testutil.SeedUserWithRole(t, q, acme.ID, "pm@test.com", "pw", "project_manager")
	for _, role := range []string{"linguist", "customer"} {
		u := testutil.SeedUserWithRole(t, q, acme.ID, role+"@test.com", "pw", role)
		rec := testutil.DoRequestWithRole(t, router, "POST", "/api/get-started/first-project", nil, u.ID, acme.ID, role)
		testutil.AssertStatus(t, rec, http.StatusForbidden)
	}

	for _, when := range []string{"no default workflow", "default workflow there"} {
		prompt := firstProject(t, router, pm.ID, acme.ID, "project_manager")
		wf, err := q.GetWorkflowByName(ctx, db.GetWorkflowByNameParams{TenantID: acme.ID, Name: auth.DefaultWorkflowName})
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		if !strings.Contains(prompt, fmt.Sprintf("workflow_id %d (the workflow \"Default\")", wf.ID)) || !strings.Contains(prompt, "Translation → Review") {
			t.Errorf("%s: prompt = %s", when, prompt)
		}
	}

	testutil.SeedAIVendorToken(t, q, acme.ID, "claude", "Engines", "enc")
	prompt := firstProject(t, router, pm.ID, acme.ID, "project_manager")
	templates, err := q.ListTemplates(ctx, acme.ID)
	if err != nil || len(templates) != 1 {
		t.Fatalf("templates = %+v, %v", templates, err)
	}
	if !strings.Contains(prompt, fmt.Sprintf("template_id %d (the template \"AI translation\")", templates[0].ID)) || !strings.Contains(prompt, "Hybrid") {
		t.Errorf("with AI: prompt = %s", prompt)
	}
	if again := firstProject(t, router, pm.ID, acme.ID, "project_manager"); again != prompt {
		t.Errorf("a second click changed the prompt: %s", again)
	}
}

// An owner or admin asks the assistant to create every part itself, and the
// click makes nothing. Once the server prepared a setup, for a project manager,
// they get its template too.
func TestIntegrationFirstProjectPrompt_FromScratch(t *testing.T) {
	aiprompt.WithStandInDefault(t, aisetup.ReviewPrompt)
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := context.Background()
	acme := testutil.SeedTenant(t, q, "Acme")
	key := testutil.SeedAIVendorToken(t, q, acme.ID, "claude", "Engines", "enc")
	for _, role := range []string{"owner", "admin"} {
		u := testutil.SeedUserWithRole(t, q, acme.ID, role+"@test.com", "pw", role)
		prompt := firstProject(t, router, u.ID, acme.ID, role)
		who := role + "@test.com · "
		for _, want := range []string{fmt.Sprintf("token_id %d and model", key.ID), "openloc_create_template", "Hybrid", fmt.Sprintf("point it at token_id %d and model", key.ID),
			fmt.Sprintf("name %q", who+"AI translation"), fmt.Sprintf("name %q", who+"AI review")} {
			if !strings.Contains(prompt, want) {
				t.Errorf("%s: no %q in %s", role, want, prompt)
			}
		}
		if strings.Contains(prompt, "project name with") {
			t.Errorf("%s: the message names the project for them: %s", role, prompt)
		}
	}
	templates, err := q.ListTemplates(ctx, acme.ID)
	if err != nil {
		t.Fatal(err)
	}
	engines, err := q.ListAIEngines(ctx, acme.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(templates) != 0 || len(engines) != 0 {
		t.Errorf("the click made %d templates and %d engines", len(templates), len(engines))
	}

	pm := testutil.SeedUserWithRole(t, q, acme.ID, "pm@test.com", "pw", "project_manager")
	prepared := firstProject(t, router, pm.ID, acme.ID, "project_manager")
	// The person names the project: no message adds their name to it.
	if strings.Contains(prepared, "pm@test.com") {
		t.Errorf("the project manager's message names the project for them: %s", prepared)
	}
	owner, err := q.GetUserByEmail(ctx, "owner@test.com")
	if err != nil {
		t.Fatal(err)
	}
	if got := firstProject(t, router, owner.ID, acme.ID, "owner"); got != prepared || !strings.Contains(got, "using template_id") {
		t.Errorf("after the server's setup: %s", got)
	}
}

// Inviting is an owner's or admin's optional step: an invite or another
// member finishes it, and a skip holds for the organization.
func TestIntegrationGetStarted_InviteStep(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	get := func(tenantID, userID int64) string {
		t.Helper()
		c := call(t, router, "GET", "/api/get-started", nil, userID, tenantID, "owner", http.StatusOK)
		i := slices.IndexFunc(c.Steps, func(s step) bool { return s.ID == "invite" })
		return "invite:" + c.Steps[i].State
	}
	seed := func(name string) (db.Tenant, db.User) {
		org := testutil.SeedTenant(t, q, name)
		return org, testutil.SeedUserWithRole(t, q, org.ID, strings.ToLower(name)+"@test.com", "pw", "owner")
	}

	alone, owner := seed("Alone")
	if got := get(alone.ID, owner.ID); got != "invite:todo" {
		t.Errorf("alone: %s", got)
	}
	call(t, router, "POST", "/api/get-started/skip", map[string]string{"step": "invite"}, owner.ID, alone.ID, "owner", http.StatusOK)
	if got := get(alone.ID, owner.ID); got != "invite:skipped" {
		t.Errorf("after a skip: %s", got)
	}

	invited, owner := seed("Invited")
	if _, err := pool.Exec(context.Background(), `INSERT INTO invites (tenant_id, email, role, invited_by, token, expires_at)
		VALUES ($1, 'pm@test.com', 'project_manager', $2, 'tok', now() + interval '1 day')`, invited.ID, owner.ID); err != nil {
		t.Fatal(err)
	}
	if got := get(invited.ID, owner.ID); got != "invite:done" {
		t.Errorf("after an invite: %s", got)
	}
	other, owner := seed("Other")
	if got := get(other.ID, owner.ID); got != "invite:todo" {
		t.Errorf("another organization's invite: %s", got)
	}

	team, owner := seed("Team")
	testutil.SeedUserWithRole(t, q, team.ID, "ling@test.com", "pw", "linguist")
	if got := get(team.ID, owner.ID); got != "invite:done" {
		t.Errorf("with a second member: %s", got)
	}
}

// translation_ready follows what can translate: a language model's engine key,
// and an Azure one only with a deployment. Such a key is Set up AI, not an
// integration.
func TestIntegrationGetStarted_TranslationReady(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	for _, c := range []struct {
		name, provider, integrations string
		assistant, ready             bool
	}{
		{"none", "", "integrations:todo", false, false},
		{"assistant", "claude", "integrations:todo", true, false},
		{"deepl", "deepl", "integrations:done", false, false},
		{"claude", "claude", "integrations:todo", false, true},
		{"azure", "azure", "integrations:todo", false, false},
	} {
		org := testutil.SeedTenant(t, q, c.name)
		owner := testutil.SeedUserWithRole(t, q, org.ID, c.name+"@test.com", "pw", "owner")
		switch {
		case c.assistant:
			testutil.SeedAIAssistantToken(t, q, org.ID, c.provider, "Key", "enc", "")
		case c.provider != "":
			testutil.SeedAIVendorToken(t, q, org.ID, c.provider, "Key", "enc")
		}
		got := call(t, router, "GET", "/api/get-started", nil, owner.ID, org.ID, "owner", http.StatusOK)
		if got.TranslationReady != c.ready || !strings.Contains(steps(got), c.integrations) {
			t.Errorf("%s: translation_ready %v, steps %s", c.name, got.TranslationReady, steps(got))
		}
	}
}

// The button and the page agree. A key whose vendor lists no model now is an
// error to try again after, not a project without AI. An Azure key with no
// deployment cannot translate, so the project is for people.
func TestIntegrationFirstProject_KeyWithoutAModel(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	engines := &testutil.FakeEngines{ModelsErr: errors.New("vendor down")}
	router := apptest.NewTestRouterWithCatalog(pool, nil, "", testutil.TestAICatalogWith(pool, engines))
	down := testutil.SeedTenant(t, q, "Down")
	owner := testutil.SeedUserWithRole(t, q, down.ID, "owner@test.com", "pw", "owner")
	testutil.SeedAIVendorToken(t, q, down.ID, "claude", "Engines", "enc")
	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/get-started/first-project", nil, owner.ID, down.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusServiceUnavailable)
	if !strings.Contains(rec.Body.String(), "Try again in a minute") {
		t.Errorf("answer = %s", rec.Body.String())
	}

	azure := testutil.SeedTenant(t, q, "Azure")
	owner = testutil.SeedUserWithRole(t, q, azure.ID, "azure@test.com", "pw", "owner")
	testutil.SeedAIVendorTokenBase(t, q, azure.ID, "azure", "Engines", "enc", "https://acme.openai.azure.com/openai")
	if c := call(t, router, "GET", "/api/get-started", nil, owner.ID, azure.ID, "owner", http.StatusOK); c.TranslationReady || c.TranslationProvider != "azure" {
		t.Errorf("azure without a deployment: %+v", c)
	}
	if prompt := firstProject(t, router, owner.ID, azure.ID, "owner"); !strings.Contains(prompt, "workflow_id") {
		t.Errorf("azure without a deployment: prompt = %s", prompt)
	}
}

// The page and the button agree on every state of the keys. An older key that
// cannot run does not hide a newer one that can; a rejected key, alone, means
// people translate; a setup that runs on the credit goes on beside an Azure
// key with no deployment, and a new one is never made on it beside a key.
func TestIntegrationFirstProject_PageAndButtonAgree(t *testing.T) {
	aiprompt.WithStandInDefault(t, aisetup.ReviewPrompt)
	const azure = "https://acme.openai.azure.com/openai"
	reject := func(t *testing.T, pool *pgxpool.Pool, tokenID int64) {
		t.Helper()
		if _, err := pool.Exec(context.Background(), `UPDATE ai_vendor_tokens SET rejected_at = now() WHERE id = $1`, tokenID); err != nil {
			t.Fatal(err)
		}
	}
	type env struct {
		pool   *pgxpool.Pool
		q      db.Querier
		tenant int64
		ask    func() string
	}
	for _, tc := range []struct {
		name     string
		setup    func(t *testing.T, e env)
		ready    bool
		provider string
		rejected bool
		onCredit bool
	}{
		{"azure without a deployment, then claude", func(t *testing.T, e env) {
			testutil.SeedAIVendorTokenBase(t, e.q, e.tenant, "azure", "Old", "enc", azure)
			testutil.SeedAIVendorToken(t, e.q, e.tenant, "claude", "New", "enc")
		}, true, "claude", false, false},
		{"a rejected key beside the credit", func(t *testing.T, e env) {
			reject(t, e.pool, testutil.SeedAIVendorToken(t, e.q, e.tenant, "claude", "Engines", "enc").ID)
		}, false, "claude", true, false},
		{"a setup whose key was rejected", func(t *testing.T, e env) {
			tok := testutil.SeedAIVendorToken(t, e.q, e.tenant, "claude", "Engines", "enc")
			e.ask()
			reject(t, e.pool, tok.ID)
		}, false, "claude", true, false},
		{"a setup on the credit, then azure without a deployment", func(t *testing.T, e env) {
			e.ask()
			testutil.SeedAIVendorTokenBase(t, e.q, e.tenant, "azure", "Engines", "enc", azure)
		}, true, "azure", false, true},
		{"a setup on the credit, then a rejected key", func(t *testing.T, e env) {
			e.ask()
			reject(t, e.pool, testutil.SeedAIVendorToken(t, e.q, e.tenant, "claude", "Engines", "enc").ID)
		}, true, "claude", true, true},
		{"a setup on an azure key that lost its deployment", func(t *testing.T, e env) {
			tok := testutil.SeedAIVendorTokenBase(t, e.q, e.tenant, "azure", "Engines", "enc", azure)
			if err := e.q.InsertAIDeployment(context.Background(), db.InsertAIDeploymentParams{ConnectionID: tok.ConnectionID, Name: "prod", BaseModel: "gpt-5"}); err != nil {
				t.Fatal(err)
			}
			e.ask()
			testutil.Exec(t, e.pool, `DELETE FROM ai_deployments WHERE connection_id = $1`, tok.ConnectionID)
		}, false, "azure", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool, q, cleanup := testutil.SetupTestDB(t)
			defer cleanup()
			credit := testutil.TestTrialCredit(t, q)
			router := apptest.NewTestRouterWithTrialCredit(pool, testutil.TestAICatalog(pool), credit)
			acme := testutil.SeedTenant(t, q, "Acme")
			owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
			testutil.SeedSharedTrial(t, q, acme.ID, 1000)
			if _, err := credit.SetOn(context.Background(), acme.ID, owner.ID, trialcredit.Translation, true); err != nil {
				t.Fatal(err)
			}
			pm := testutil.SeedUserWithRole(t, q, acme.ID, "pm@test.com", "pw", "project_manager")
			tc.setup(t, env{pool, q, acme.ID, func() string { return firstProject(t, router, pm.ID, acme.ID, "project_manager") }})
			c := call(t, router, "GET", "/api/get-started", nil, owner.ID, acme.ID, "owner", http.StatusOK)
			if c.TranslationReady != tc.ready || c.TranslationProvider != tc.provider || c.TranslationKeyRejected != tc.rejected || c.TranslationOnCredit != tc.onCredit {
				t.Errorf("page: ready %v, provider %q, rejected %v, on the credit %v", c.TranslationReady, c.TranslationProvider, c.TranslationKeyRejected, c.TranslationOnCredit)
			}
			if !c.AIReview {
				t.Error("page: ai_review false, but this build has the review prompt")
			}
			for _, u := range []db.User{owner, pm} {
				role := map[int64]string{owner.ID: "owner", pm.ID: "project_manager"}[u.ID]
				if withAI := strings.Contains(firstProject(t, router, u.ID, acme.ID, role), "(QE + APE)"); withAI != tc.ready {
					t.Errorf("%s's button: a project with AI = %v, want %v", role, withAI, tc.ready)
				}
			}
		})
	}
}
