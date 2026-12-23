// The Start card: who sees which step, steps that tick from the
// organization's data, what is remembered per organization and per person,
// and the gates on every write.
package getstarted_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/aisetup"
	"openloc/internal/appstore"
	"openloc/internal/auth"
	"openloc/internal/getstarted"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/trialcredit"
	"openloc/pkg/storeapi"
)

type step struct {
	ID     string `json:"id"`
	State  string `json:"state"`
	Detail string `json:"detail"`
}

type card struct {
	Audience                      string `json:"audience"`
	Hidden                        bool   `json:"hidden"`
	ViewOnly                      bool   `json:"view_only"`
	TranslationSkipped            bool   `json:"translation_skipped"`
	Steps                         []step `json:"steps"`
	MCPConnected                  bool   `json:"mcp_connected"`
	AssistantReady                bool   `json:"assistant_ready"`
	AssistantKeyRejected          bool   `json:"assistant_key_rejected"`
	TrialAICredit                 bool   `json:"trial_ai_credit"`
	TrialAICreditAssistantOn      bool   `json:"trial_ai_credit_assistant_on"`
	TrialAICreditCents            int64  `json:"trial_ai_credit_cents"`
	TrialAICreditTranslationCents int64  `json:"trial_ai_credit_translation_cents"`
	HasProject                    bool   `json:"has_project"`
	TranslationReady              bool   `json:"translation_ready"`
	AIReview                      bool   `json:"ai_review"`

	TranslationProvider                string `json:"translation_provider"`
	TranslationKeyRejected             bool   `json:"translation_key_rejected"`
	TranslationOnCredit                bool   `json:"translation_on_credit"`
	TrialAICreditTranslationOn         bool   `json:"trial_ai_credit_translation_on"`
	TrialAICreditTranslationEnded      bool   `json:"trial_ai_credit_translation_ended"`
	TrialAICreditAssistantSpentCents   int64  `json:"trial_ai_credit_assistant_spent_cents"`
	TrialAICreditTranslationSpentCents int64  `json:"trial_ai_credit_translation_spent_cents"`
	TrialAICreditAssistantUsedUp       bool   `json:"trial_ai_credit_assistant_used_up"`
	TrialAICreditTranslationUsedUp     bool   `json:"trial_ai_credit_translation_used_up"`
	TrialAICreditArea                  string `json:"trial_ai_credit_area"`
	TrialAICreditPrivacyURL            string `json:"trial_ai_credit_privacy_url"`
}

func call(t *testing.T, router http.Handler, method, path string, body any, userID, tenantID int64, role string, want int) card {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, router, method, path, body, userID, tenantID, role)
	testutil.AssertStatus(t, rec, want)
	var r struct {
		Data card `json:"data"`
	}
	if want == http.StatusOK {
		testutil.DecodeJSON(t, rec, &r)
	}
	return r.Data
}

// steps writes the card as "id:state" pairs, a done step's detail after a slash.
func steps(c card) string {
	var parts []string
	for _, s := range c.Steps {
		p := s.ID + ":" + s.State
		if s.Detail != "" {
			p += "/" + s.Detail
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, " ")
}

func wantSteps(t *testing.T, who string, c card, want string) {
	t.Helper()
	if got := steps(c); got != want {
		t.Errorf("%s: steps = %q, want %q", who, got, want)
	}
}

// spend uses up the assistant's trial AI credit.
func spend(t *testing.T, pool *pgxpool.Pool, tenantID int64) {
	t.Helper()
	tag, err := pool.Exec(context.Background(), `UPDATE shared_org_access SET ai_credit_spent_micros = ai_credit_cents * 10000 WHERE tenant_id = $1`, tenantID)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("spend the credit: %v, %v", tag, err)
	}
}

// byAssistant marks a project as made by the assistant.
func byAssistant(t *testing.T, pool *pgxpool.Pool, projectID int64) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `UPDATE projects SET created_via = 'mcp' WHERE id = $1`, projectID); err != nil {
		t.Fatal(err)
	}
}

// A server of the customer's own with no platform admins: an organization's
// owner is the server's instance admin.
func TestIntegrationGetStarted_OwnServer(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, _ := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: "http://localhost:8080"}, nil)
	ctx := context.Background()

	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	admin := testutil.SeedUserWithRole(t, q, acme.ID, "admin@test.com", "pw", "admin")
	pm := testutil.SeedUserWithRole(t, q, acme.ID, "pm@test.com", "pw", "project_manager")
	linguist := testutil.SeedUserWithRole(t, q, acme.ID, "ling@test.com", "pw", "linguist")
	customer := testutil.SeedUserWithRole(t, q, acme.ID, "customer@test.com", "pw", "customer")
	other := testutil.SeedTenant(t, q, "Other")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "owner@other.test", "pw", "owner")
	vendor := testutil.SeedVendorTenant(t, q, acme.ID, "Acme Vendor")
	vendorOwner := testutil.SeedUserWithRole(t, q, vendor.ID, "owner@vendor.test", "pw", "owner")

	// A new organization: every step to do. Only the owner, the server's
	// instance admin, gets the Store step; a manager gets MCP.
	c := call(t, router, "GET", "/api/get-started", nil, owner.ID, acme.ID, "owner", http.StatusOK)
	if c.Audience != getstarted.AudienceAdmin || c.Hidden || c.MCPConnected || c.AssistantReady || c.TrialAICredit {
		t.Errorf("owner of a new organization: %+v", c)
	}
	wantSteps(t, "owner", c, "store:todo ai:todo mcp:todo project:todo invite:done integrations:todo")
	wantSteps(t, "admin", call(t, router, "GET", "/api/get-started", nil, admin.ID, acme.ID, "admin", http.StatusOK),
		"ai:todo mcp:todo project:todo invite:done integrations:todo")
	c = call(t, router, "GET", "/api/get-started", nil, pm.ID, acme.ID, "project_manager", http.StatusOK)
	if c.Audience != getstarted.AudienceManager {
		t.Errorf("manager audience = %q", c.Audience)
	}
	wantSteps(t, "manager", c, "mcp:todo project:todo")

	// Linguists, customers and vendor organizations get no card.
	call(t, router, "GET", "/api/get-started", nil, linguist.ID, acme.ID, "linguist", http.StatusForbidden)
	call(t, router, "GET", "/api/get-started", nil, customer.ID, acme.ID, "customer", http.StatusForbidden)
	call(t, router, "GET", "/api/get-started", nil, vendorOwner.ID, vendor.ID, "owner", http.StatusForbidden)

	// Steps tick themselves from the organization's data.
	testutil.SeedAIAssistantToken(t, q, acme.ID, "claude", "Chat", "sk-test", "")
	testutil.SeedAIVendorToken(t, q, acme.ID, "deepl", "MT", "key")
	byAssistant(t, pool, testutil.SeedProject(t, q, acme.ID, "First", "en", []string{"de"}).ID)
	if _, err := pool.Exec(ctx, `INSERT INTO app_store_connection (instance_id, secret_encrypted, plan, instance_key, key_expires_at, company, admin_email)
		VALUES ('iid-1', 'x', 'own_content', 'key', now() + interval '1 day', 'Acme', 'owner@test.com')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO app_store_access_history (instance_id, state, reason) VALUES ('iid-1', 'active', 'own')`); err != nil {
		t.Fatal(err)
	}
	c = call(t, router, "GET", "/api/get-started", nil, owner.ID, acme.ID, "owner", http.StatusOK)
	wantSteps(t, "owner after setup", c, "store:done ai:done/claude mcp:skipped project:done invite:done integrations:done")
	if !c.AssistantReady {
		t.Error("owner after setup: assistant_ready = false")
	}
	wantSteps(t, "manager after setup", call(t, router, "GET", "/api/get-started", nil, pm.ID, acme.ID, "project_manager", http.StatusOK),
		"mcp:todo project:done")

	// Another organization's data does not tick its steps; the server's one
	// Store connection does.
	wantSteps(t, "other organization", call(t, router, "GET", "/api/get-started", nil, otherOwner.ID, other.ID, "owner", http.StatusOK),
		"store:done ai:todo mcp:todo project:todo invite:todo integrations:todo")
}

func TestIntegrationGetStarted_RememberedClicks(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, _ := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: "http://localhost:8080"}, nil)

	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	admin := testutil.SeedUserWithRole(t, q, acme.ID, "admin@test.com", "pw", "admin")
	pm := testutil.SeedUserWithRole(t, q, acme.ID, "pm@test.com", "pw", "project_manager")
	other := testutil.SeedTenant(t, q, "Other")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "owner@other.test", "pw", "owner")

	// A skip is an owner's or admin's, and holds for the whole organization.
	call(t, router, "POST", "/api/get-started/skip", map[string]string{"step": "integrations"}, pm.ID, acme.ID, "project_manager", http.StatusForbidden)
	// The AI step has no skip: it stays to do until the assistant has a key or the trial AI credit.
	call(t, router, "POST", "/api/get-started/skip", map[string]string{"step": "ai"}, admin.ID, acme.ID, "admin", http.StatusBadRequest)
	// Only the server's instance admin may skip the Store step.
	call(t, router, "POST", "/api/get-started/skip", map[string]string{"step": "store"}, admin.ID, acme.ID, "admin", http.StatusForbidden)
	call(t, router, "POST", "/api/get-started/skip", map[string]string{"step": "store"}, owner.ID, acme.ID, "owner", http.StatusOK)
	c := call(t, router, "POST", "/api/get-started/skip", map[string]string{"step": "integrations"}, owner.ID, acme.ID, "owner", http.StatusOK)
	wantSteps(t, "owner after skips", c, "store:skipped ai:todo mcp:todo project:todo invite:done integrations:skipped")
	wantSteps(t, "admin after the owner's skips", call(t, router, "GET", "/api/get-started", nil, admin.ID, acme.ID, "admin", http.StatusOK),
		"ai:todo mcp:todo project:todo invite:done integrations:skipped")
	wantSteps(t, "other organization", call(t, router, "GET", "/api/get-started", nil, otherOwner.ID, other.ID, "owner", http.StatusOK),
		"store:todo ai:todo mcp:todo project:todo invite:todo integrations:todo")

	// A key ticks the AI step.
	testutil.SeedAIAssistantToken(t, q, acme.ID, "openai", "Chat", "sk-test", "")
	wantSteps(t, "owner after a key", call(t, router, "GET", "/api/get-started", nil, owner.ID, acme.ID, "owner", http.StatusOK),
		"store:skipped ai:done/openai mcp:todo project:todo invite:done integrations:skipped")

	// The first project is skipped for the owners and admins; a project
	// manager's guide still asks for it.
	call(t, router, "POST", "/api/get-started/skip", map[string]string{"step": "project"}, pm.ID, acme.ID, "project_manager", http.StatusForbidden)
	wantSteps(t, "owner after the project skip", call(t, router, "POST", "/api/get-started/skip", map[string]string{"step": "project"}, admin.ID, acme.ID, "admin", http.StatusOK),
		"ai:done/openai mcp:todo project:skipped invite:done integrations:skipped")
	wantSteps(t, "project manager after the project skip", call(t, router, "GET", "/api/get-started", nil, pm.ID, acme.ID, "project_manager", http.StatusOK),
		"mcp:todo project:todo")
	wantSteps(t, "other organization after the project skip", call(t, router, "GET", "/api/get-started", nil, otherOwner.ID, other.ID, "owner", http.StatusOK),
		"store:todo ai:todo mcp:todo project:todo invite:todo integrations:todo")

	// Hide is each person's own.
	if c := call(t, router, "PUT", "/api/get-started/hidden", map[string]bool{"hidden": true}, owner.ID, acme.ID, "owner", http.StatusOK); !c.Hidden {
		t.Error("owner after Hide: hidden = false")
	}
	if c := call(t, router, "GET", "/api/get-started", nil, admin.ID, acme.ID, "admin", http.StatusOK); c.Hidden {
		t.Error("the owner's Hide hid the admin's card")
	}
	if c := call(t, router, "PUT", "/api/get-started/hidden", map[string]bool{"hidden": false}, owner.ID, acme.ID, "owner", http.StatusOK); c.Hidden {
		t.Error("owner after Start: hidden = true")
	}

}

// Connect MCP says "done" only while the person has a live connection, the
// ones MCP settings lists under Connections. A skip is not a connection, and
// both are each person's own.
func TestIntegrationGetStarted_MCPConnectedOnlyWithALiveConnection(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, _ := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: "http://localhost:8080"}, nil)
	ctx := context.Background()

	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	pm := testutil.SeedUserWithRole(t, q, acme.ID, "pm@test.com", "pw", "project_manager")
	otherPM := testutil.SeedUserWithRole(t, q, acme.ID, "pm2@test.com", "pw", "project_manager")
	want := func(who string, userID int64, role, wantStep string, connected bool) {
		t.Helper()
		c := call(t, router, "GET", "/api/get-started", nil, userID, acme.ID, role, http.StatusOK)
		if c.MCPConnected != connected {
			t.Errorf("%s: mcp_connected = %v, want %v", who, c.MCPConnected, connected)
		}
		if wantStep != "" {
			wantSteps(t, who, c, wantStep)
		}
	}

	c := call(t, router, "POST", "/api/get-started/mcp-skip", nil, pm.ID, acme.ID, "project_manager", http.StatusOK)
	wantSteps(t, "manager after a skip", c, "mcp:skipped project:todo")
	if c.MCPConnected {
		t.Error("manager after a skip: mcp_connected = true with no connection")
	}
	want("another manager after the skip", otherPM.ID, "project_manager", "mcp:todo project:todo", false)

	testutil.SeedOAuthToken(t, q, acme.ID, pm.ID, "read")
	testutil.SeedOAuthToken(t, q, acme.ID, otherPM.ID, "read")
	want("manager connected after a skip", pm.ID, "project_manager", "mcp:done project:todo", true)
	want("another manager connected", otherPM.ID, "project_manager", "mcp:done project:todo", true)
	want("owner, with only the managers connected", owner.ID, "owner", "", false)

	if _, err := pool.Exec(ctx, `UPDATE oauth_tokens SET revoked_at = now() WHERE user_id = $1`, pm.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE oauth_tokens SET refresh_expires_at = now() - interval '1 minute' WHERE user_id = $1`, otherPM.ID); err != nil {
		t.Fatal(err)
	}
	want("manager after Disconnect", pm.ID, "project_manager", "mcp:skipped project:todo", false)
	want("another manager after the connection expired", otherPM.ID, "project_manager", "mcp:todo project:todo", false)
}

// Connect MCP is an owner's or admin's optional second step: they may skip it,
// and alone it does not hold an organization that has a project in its setup.
func TestIntegrationGetStarted_MCPIsOptionalForAnAdmin(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, _ := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: "http://localhost:8080"}, nil)

	acme := testutil.SeedTenant(t, q, "Acme")
	admin := testutil.SeedUserWithRole(t, q, acme.ID, "admin@test.com", "pw", "admin")
	second := testutil.SeedUserWithRole(t, q, acme.ID, "admin2@test.com", "pw", "admin")
	get := func(who string, userID int64, want string) {
		t.Helper()
		wantSteps(t, who, call(t, router, "GET", "/api/get-started", nil, userID, acme.ID, "admin", http.StatusOK), want)
	}

	testutil.SeedAIAssistantToken(t, q, acme.ID, "claude", "Chat", "sk-test", "")
	testutil.SeedAIVendorToken(t, q, acme.ID, "deepl", "MT", "key")
	get("no project yet", admin.ID, "ai:done/claude mcp:todo project:todo invite:done integrations:done")
	wantSteps(t, "after the admin's skip", call(t, router, "POST", "/api/get-started/mcp-skip", nil, admin.ID, acme.ID, "admin", http.StatusOK),
		"ai:done/claude mcp:skipped project:todo invite:done integrations:done")
	get("another admin", second.ID, "ai:done/claude mcp:todo project:todo invite:done integrations:done")

	byAssistant(t, pool, testutil.SeedProject(t, q, acme.ID, "First", "en", []string{"de"}).ID)
	get("another admin, with a project", second.ID, "ai:done/claude mcp:skipped project:done invite:done integrations:done")
	testutil.SeedOAuthToken(t, q, acme.ID, second.ID, "read")
	get("another admin, connected", second.ID, "ai:done/claude mcp:done project:done invite:done integrations:done")
}

// What a person did in one organization stays there: their guide in a second
// one, such as its test organization, starts from the first step.
func TestIntegrationGetStarted_SamePersonTwoOrganizations(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, _ := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: "http://localhost:8080"}, nil)

	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	second := testutil.SeedTenant(t, q, "Acme test")
	testutil.SeedMembership(t, q, owner.ID, second.ID, "owner")
	pm := testutil.SeedUserWithRole(t, q, acme.ID, "pm@test.com", "pw", "project_manager")
	testutil.SeedMembership(t, q, pm.ID, second.ID, "project_manager")

	testutil.SeedProject(t, q, acme.ID, "First", "en", []string{"de"})
	for _, step := range []string{"store", "integrations"} {
		call(t, router, "POST", "/api/get-started/skip", map[string]string{"step": step}, owner.ID, acme.ID, "owner", http.StatusOK)
	}
	// With another step left, a project does not skip Connect MCP.
	wantSteps(t, "a project and two steps left", call(t, router, "GET", "/api/get-started", nil, owner.ID, acme.ID, "owner", http.StatusOK),
		"store:skipped ai:todo mcp:todo project:done invite:done integrations:skipped")
	testutil.SeedOAuthToken(t, q, acme.ID, owner.ID, "read")
	c := call(t, router, "PUT", "/api/get-started/hidden", map[string]bool{"hidden": true}, owner.ID, acme.ID, "owner", http.StatusOK)
	wantSteps(t, "first organization", c, "store:skipped ai:todo mcp:done project:done invite:done integrations:skipped")
	if !c.MCPConnected {
		t.Error("first organization: mcp_connected = false with a connected AI tool")
	}

	c = call(t, router, "GET", "/api/get-started", nil, owner.ID, second.ID, "owner", http.StatusOK)
	wantSteps(t, "second organization", c, "store:todo ai:todo mcp:todo project:todo invite:done integrations:todo")
	if c.Hidden || c.MCPConnected {
		t.Errorf("second organization: hidden = %v, mcp_connected = %v, want both false", c.Hidden, c.MCPConnected)
	}

	wantSteps(t, "manager's skip, first organization",
		call(t, router, "POST", "/api/get-started/mcp-skip", nil, pm.ID, acme.ID, "project_manager", http.StatusOK), "mcp:skipped project:done")
	wantSteps(t, "manager's skip, second organization",
		call(t, router, "GET", "/api/get-started", nil, pm.ID, second.ID, "project_manager", http.StatusOK), "mcp:todo project:todo")
}

// A draft is a project not yet started: only a created project counts as the
// organization's first project.
func TestIntegrationGetStarted_DraftIsNotAProject(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, _ := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: "http://localhost:8080"}, nil)

	acme := testutil.SeedTenant(t, q, "Acme")
	other := testutil.SeedTenant(t, q, "Other")
	pm := testutil.SeedUserWithRole(t, q, acme.ID, "pm@test.com", "pw", "project_manager")
	draft := testutil.SeedProject(t, q, acme.ID, "Draft", "en", []string{"de"})
	testutil.MakeDraft(t, pool, draft.ID)
	testutil.SeedProject(t, q, other.ID, "Theirs", "en", []string{"de"})
	if c := call(t, router, "GET", "/api/get-started", nil, pm.ID, acme.ID, "project_manager", http.StatusOK); c.HasProject {
		t.Error("with a draft and another organization's project: has_project = true")
	}

	testutil.SeedProject(t, q, acme.ID, "Created", "en", []string{"de"})
	if c := call(t, router, "GET", "/api/get-started", nil, pm.ID, acme.ID, "project_manager", http.StatusOK); !c.HasProject {
		t.Error("with a created project: has_project = false")
	}
}

// On a server we host, nobody gets the Store step: the server is connected
// for its organizations, and none of them may change that.
func TestIntegrationGetStarted_HostedServerHasNoStoreStep(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	hosted := &appstore.HostedCredentials{InstanceID: "hosted-1", Secret: "hosted-secret", Company: "OpenLoc", AdminEmail: "ops@openloc.example"}
	router, _ := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: "http://localhost:8080", Hosted: hosted}, nil)

	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	wantSteps(t, "owner on a hosted server", call(t, router, "GET", "/api/get-started", nil, owner.ID, acme.ID, "owner", http.StatusOK),
		"ai:todo mcp:todo project:todo invite:todo integrations:todo")
	call(t, router, "POST", "/api/get-started/skip", map[string]string{"step": "store"}, owner.ID, acme.ID, "owner", http.StatusForbidden)
}

// The demo gets no card. An operator viewing an organization sees the card of
// the role they view it with, to look at. Neither may change anything on it.
func TestIntegrationGetStarted_DemoAndOperatorViewChangeNothing(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	testutil.SeedAIAssistantToken(t, q, acme.ID, "claude", "Chat", "enc", "")
	testutil.SeedAIVendorToken(t, q, acme.ID, "claude", "Engines", "enc")
	h := getstarted.NewHandler(q, nil, nil, func(context.Context, string, *auth.Claims) bool { return false }).
		WithFirstProject(aisetup.NewService(q, pool, testutil.TestAICatalog(pool), nil), pool)

	do := func(claims auth.Claims, method string, serve http.HandlerFunc, body string, want int) card {
		t.Helper()
		claims.Scope, claims.TenantID, claims.UserID, claims.Role = auth.ScopeTenant, acme.ID, owner.ID, "owner"
		req := httptest.NewRequest(method, "/", strings.NewReader(body))
		req = req.WithContext(auth.WithClaims(req.Context(), &claims))
		rec := httptest.NewRecorder()
		serve(rec, req)
		testutil.AssertStatus(t, rec, want)
		var r struct {
			Data card `json:"data"`
		}
		if want == http.StatusOK {
			testutil.DecodeJSON(t, rec, &r)
		}
		return r.Data
	}

	for name, claims := range map[string]auth.Claims{"demo": {Demo: true}, "operator view": {Impersonated: true}} {
		c := do(claims, "GET", h.HandleGet, "", http.StatusOK)
		if claims.Demo && (c.Audience != getstarted.AudienceNone || len(c.Steps) != 0) {
			t.Errorf("%s: GET = %+v, want no card", name, c)
		}
		if claims.Impersonated {
			if c.Audience != getstarted.AudienceAdmin || !c.ViewOnly {
				t.Errorf("%s: GET = %+v, want the admin's card to look at", name, c)
			}
			wantSteps(t, name, c, "ai:done/claude mcp:todo project:todo invite:todo integrations:todo")
		}
		do(claims, "POST", h.HandleSkip, `{"step":"integrations"}`, http.StatusForbidden)
		do(claims, "POST", h.HandleSkipMCP, "", http.StatusForbidden)
		do(claims, "PUT", h.HandleHidden, `{"hidden":true}`, http.StatusForbidden)
		do(claims, "POST", h.HandleFirstProject, "", http.StatusForbidden)
	}
	if tmpls, err := q.ListTemplates(context.Background(), acme.ID); err != nil || len(tmpls) != 0 {
		t.Errorf("the demo or an operator prepared a project: %+v, %v", tmpls, err)
	}
	if c := do(auth.Claims{}, "GET", h.HandleGet, "", http.StatusOK); steps(c) != "ai:done/claude mcp:todo project:todo invite:todo integrations:todo" || c.Hidden || c.MCPConnected || c.ViewOnly {
		t.Errorf("the owner's own card changed: %+v", c)
	}
}

// Looking at the card saves nothing: an operator's view, and an admin's of the
// project managers' card, show the project step done and do not mark it. The
// owner's own card marks it.
func TestIntegrationGetStarted_OnlyTheOwnCardMarksTheProject(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	testutil.SeedProject(t, q, acme.ID, "First", "en", []string{"de"})
	h := getstarted.NewHandler(q, nil, nil, func(context.Context, string, *auth.Claims) bool { return false })
	for _, tc := range []struct {
		name, path  string
		impersonate bool
		marked      bool
	}{{"operator", "/", true, false}, {"admin's preview", "/?as=manager", false, false}, {"own card", "/", false, true}} {
		req := httptest.NewRequest("GET", tc.path, nil)
		req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{Scope: auth.ScopeTenant, TenantID: acme.ID, UserID: owner.ID, Role: "owner", Impersonated: tc.impersonate}))
		rec := httptest.NewRecorder()
		h.HandleGet(rec, req)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var r struct {
			Data card `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &r)
		if !strings.Contains(steps(r.Data)+" ", "project:done ") {
			t.Errorf("%s: steps = %q, want project:done", tc.name, steps(r.Data))
		}
		var marked bool
		if err := pool.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM get_started_org WHERE tenant_id = $1 AND project_done_at IS NOT NULL)`, acme.ID).Scan(&marked); err != nil {
			t.Fatal(err)
		}
		if marked != tc.marked {
			t.Errorf("%s: marked %v, want %v", tc.name, marked, tc.marked)
		}
	}
}

// An operator is no member: the team step stays to do while the owner is alone.
func TestIntegrationGetStarted_OperatorIsNotTheTeam(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme := testutil.SeedTenant(t, q, "Acme")
	testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	operator := testutil.SeedUserWithRole(t, q, testutil.SeedTenant(t, q, "Ours").ID, "operator@test.com", "pw", "owner")
	h := getstarted.NewHandler(q, nil, nil, func(context.Context, string, *auth.Claims) bool { return false })
	req := httptest.NewRequest("GET", "/", nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{Scope: auth.ScopeTenant, TenantID: acme.ID, UserID: operator.ID, Role: "owner", Impersonated: true}))
	rec := httptest.NewRecorder()
	h.HandleGet(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var r struct {
		Data card `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &r)
	wantSteps(t, "operator", r.Data, "ai:todo mcp:todo project:todo invite:todo integrations:todo")
}

// An owner or admin may look at a new project manager's steps, without their
// own skip or connection in them; a project manager sees no other role's.
func TestIntegrationGetStarted_LookAtAManagersSteps(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	acme := testutil.SeedTenant(t, q, "Acme")
	pm := testutil.SeedUserWithRole(t, q, acme.ID, "pm@test.com", "pw", "project_manager")
	for _, role := range []string{"owner", "admin"} {
		u := testutil.SeedUserWithRole(t, q, acme.ID, role+"@test.com", "pw", role)
		testutil.SeedOAuthToken(t, q, acme.ID, u.ID, "read")
		c := call(t, router, "GET", "/api/get-started?as=manager", nil, u.ID, acme.ID, role, http.StatusOK)
		wantSteps(t, role, c, "mcp:todo project:todo")
		if c.Audience != getstarted.AudienceManager || !c.ViewOnly || c.MCPConnected {
			t.Errorf("%s: %+v", role, c)
		}
		call(t, router, "GET", "/api/get-started?as=linguist", nil, u.ID, acme.ID, role, http.StatusBadRequest)
	}
	if c := call(t, router, "GET", "/api/get-started", nil, pm.ID, acme.ID, "project_manager", http.StatusOK); c.ViewOnly {
		t.Error("a project manager's own steps are for looking only")
	}
	call(t, router, "GET", "/api/get-started?as=manager", nil, pm.ID, acme.ID, "project_manager", http.StatusForbidden)
}

// The key for AI translation is skipped for the organization, by an owner or
// admin, and the AI step itself stays as it was.
func TestIntegrationGetStarted_SkipTranslationKey(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	admin := testutil.SeedUserWithRole(t, q, acme.ID, "admin@test.com", "pw", "admin")
	pm := testutil.SeedUserWithRole(t, q, acme.ID, "pm@test.com", "pw", "project_manager")
	other := testutil.SeedTenant(t, q, "Other")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "owner@other.test", "pw", "owner")
	skip := map[string]string{"step": "translation"}
	call(t, router, "POST", "/api/get-started/skip", skip, pm.ID, acme.ID, "project_manager", http.StatusForbidden)
	if c := call(t, router, "GET", "/api/get-started", nil, owner.ID, acme.ID, "owner", http.StatusOK); c.TranslationSkipped {
		t.Error("skipped before anybody did")
	}
	c := call(t, router, "POST", "/api/get-started/skip", skip, owner.ID, acme.ID, "owner", http.StatusOK)
	if !c.TranslationSkipped || c.Steps[0].State != getstarted.StateTodo {
		t.Errorf("after the skip: %+v", c)
	}
	if c := call(t, router, "GET", "/api/get-started", nil, admin.ID, acme.ID, "admin", http.StatusOK); !c.TranslationSkipped {
		t.Error("the owner's skip does not hold for the admin")
	}
	if c := call(t, router, "GET", "/api/get-started", nil, otherOwner.ID, other.ID, "owner", http.StatusOK); c.TranslationSkipped {
		t.Error("the skip reached another organization")
	}
}

// Offered the trial AI credit, the card says so with the real limit; the
// assistant's budget, turned on, ticks the AI step and makes the assistant
// ready, and translation's budget alone does not. The step stays done when
// the trial ends, and a test organization gets no credit: its AI step needs a
// key of its own.
func TestIntegrationGetStarted_TrialAICredit(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	credit := testutil.TestTrialCredit(t, q)
	testutil.SeedSharedTrial(t, q, acme.ID, 2000)
	h := getstarted.NewHandler(q, papersStore{}, credit, func(context.Context, string, *auth.Claims) bool { return false })
	get := func() card {
		t.Helper()
		req := httptest.NewRequest("GET", "/", nil)
		req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{Scope: auth.ScopeTenant, TenantID: acme.ID, UserID: owner.ID, Role: "owner"}))
		rec := httptest.NewRecorder()
		h.HandleGet(rec, req)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var r struct {
			Data card `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &r)
		return r.Data
	}

	c := get()
	// The Store named no translation limit: translation's is the assistant's.
	if !c.TrialAICredit || c.TrialAICreditCents != 2000 || c.TrialAICreditTranslationCents != 2000 || c.AssistantReady || c.TranslationReady {
		t.Fatalf("offered: %+v", c)
	}
	// Where the model runs, by the credit's region, and the hosted privacy
	// notice the Store gives this server.
	if c.TrialAICreditArea != "eu" || c.TrialAICreditPrivacyURL != "https://store.example.com/hosted-privacy" {
		t.Errorf("area %q, privacy %q", c.TrialAICreditArea, c.TrialAICreditPrivacyURL)
	}
	// Papers the server cannot read cost the link, not the page.
	broken := getstarted.NewHandler(q, papersStore{err: errors.New("bad papers")}, credit, func(context.Context, string, *auth.Claims) bool { return false })
	req := httptest.NewRequest("GET", "/", nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{Scope: auth.ScopeTenant, TenantID: acme.ID, UserID: owner.ID, Role: "owner"}))
	rec := httptest.NewRecorder()
	broken.HandleGet(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if strings.Contains(rec.Body.String(), "privacy_url") || !strings.Contains(rec.Body.String(), `"trial_ai_credit":true`) {
		t.Errorf("unreadable papers: %s", rec.Body.String())
	}
	// The assistant's key has no skip: the credit is its other way.
	skipAssistant := func(want int) {
		t.Helper()
		req := httptest.NewRequest("POST", "/skip", strings.NewReader(`{"step":"assistant"}`))
		req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{Scope: auth.ScopeTenant, TenantID: acme.ID, UserID: owner.ID, Role: "owner"}))
		rec := httptest.NewRecorder()
		h.HandleSkip(rec, req)
		testutil.AssertStatus(t, rec, want)
	}
	skipAssistant(http.StatusBadRequest)
	wantSteps(t, "offered", c, "ai:todo mcp:todo project:todo invite:todo integrations:todo")
	// The translation budget alone makes AI translate, and leaves the step to
	// do: only the assistant finishes it.
	if _, err := credit.SetOn(context.Background(), acme.ID, owner.ID, trialcredit.Translation, true); err != nil {
		t.Fatal(err)
	}
	if c = get(); c.AssistantReady || c.TrialAICreditAssistantOn || !c.TrialAICreditTranslationOn || !c.TranslationReady {
		t.Errorf("translation alone: %+v", c)
	}
	wantSteps(t, "translation alone", c, "ai:todo mcp:todo project:todo invite:todo integrations:todo")
	if _, err := credit.SetOn(context.Background(), acme.ID, owner.ID, trialcredit.Translation, false); err != nil {
		t.Fatal(err)
	}
	// The assistant's budget finishes the step and leaves translation off.
	if _, err := credit.SetOn(context.Background(), acme.ID, owner.ID, trialcredit.Assistant, true); err != nil {
		t.Fatal(err)
	}
	if c = get(); !c.AssistantReady || !c.TrialAICreditAssistantOn || c.TrialAICreditTranslationOn || c.TranslationReady {
		t.Errorf("assistant alone: %+v", c)
	}
	wantSteps(t, "assistant alone", c, "ai:done/trial_ai_credit mcp:todo project:todo invite:todo integrations:todo")
	if _, err := credit.SetOn(context.Background(), acme.ID, owner.ID, trialcredit.Translation, true); err != nil {
		t.Fatal(err)
	}
	c = get()
	if !c.AssistantReady || !c.TranslationReady || !c.TrialAICreditTranslationOn || c.TrialAICreditTranslationEnded || c.TranslationProvider != "" {
		t.Errorf("on: %+v", c)
	}
	wantSteps(t, "on", c, "ai:done/trial_ai_credit mcp:todo project:todo invite:todo integrations:todo")

	// Translation spends its whole budget: it says so, AI no longer
	// translates, and the assistant runs on its own budget.
	credit.Count(context.Background(), acme.ID, trialcredit.Assistant, 100_000, 0)
	credit.Count(context.Background(), acme.ID, trialcredit.Translation, 10_000_000, 0)
	c = get()
	if !c.TrialAICreditTranslationUsedUp || c.TranslationReady || !c.AssistantReady ||
		c.TrialAICreditAssistantSpentCents != 30 || c.TrialAICreditTranslationSpentCents != 3000 {
		t.Errorf("translation used up: %+v", c)
	}
	if c.TrialAICreditAssistantUsedUp {
		t.Errorf("assistant with budget left reads used up: %+v", c)
	}

	ctx := context.Background()
	testOrg := testutil.SeedTestOrg(t, q, pool, acme.ID, "Acme test")
	testutil.SeedSharedTrial(t, q, testOrg.ID, 2000)
	testutil.SeedMembership(t, q, owner.ID, testOrg.ID, "owner")
	req = httptest.NewRequest("GET", "/", nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{Scope: auth.ScopeTenant, TenantID: testOrg.ID, UserID: owner.ID, Role: "owner"}))
	rec = httptest.NewRecorder()
	h.HandleGet(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var r struct {
		Data card `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &r)
	if r.Data.TrialAICredit || r.Data.AssistantReady {
		t.Errorf("test organization: %+v", r.Data)
	}
	wantSteps(t, "test organization", r.Data, "ai:todo mcp:todo project:todo invite:todo integrations:todo")

	if _, err := pool.Exec(ctx, `UPDATE shared_org_access SET access_ends_at = now() - interval '1 day' WHERE tenant_id = $1`, acme.ID); err != nil {
		t.Fatal(err)
	}
	c = get()
	if c.TrialAICredit || c.AssistantReady || c.TranslationReady || !c.TrialAICreditTranslationEnded {
		t.Errorf("trial ended: %+v", c)
	}
	wantSteps(t, "trial ended", c, "ai:done/trial_ai_credit mcp:todo project:todo invite:todo integrations:todo")

	// The trial is open again, so only the spent budget turns the assistant off.
	if _, err := pool.Exec(ctx, `UPDATE shared_org_access SET access_ends_at = now() + interval '1 day' WHERE tenant_id = $1`, acme.ID); err != nil {
		t.Fatal(err)
	}
	if c = get(); !c.AssistantReady {
		t.Errorf("trial again: %+v", c)
	}
	credit.Count(ctx, acme.ID, trialcredit.Assistant, 10_000_000, 0)
	if c = get(); !c.TrialAICreditAssistantUsedUp || c.AssistantReady {
		t.Errorf("assistant used up: %+v", c)
	}
}

// An own assistant key finishes the AI step and leaves the credit on offer.
func TestIntegrationGetStarted_TrialAICreditBesideAnOwnKey(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	credit := testutil.TestTrialCredit(t, q)
	testutil.SeedSharedTrial(t, q, acme.ID, 2000)
	testutil.SeedAIAssistantToken(t, q, acme.ID, "gemini", "Gemini", "enc", "")
	h := getstarted.NewHandler(q, nil, credit, func(context.Context, string, *auth.Claims) bool { return false })
	for _, on := range []bool{false, true} {
		if _, err := credit.SetOn(context.Background(), acme.ID, owner.ID, trialcredit.Assistant, on); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("GET", "/", nil)
		req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{Scope: auth.ScopeTenant, TenantID: acme.ID, UserID: owner.ID, Role: "owner"}))
		rec := httptest.NewRecorder()
		h.HandleGet(rec, req)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var r struct {
			Data card `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &r)
		if !r.Data.TrialAICredit || r.Data.TrialAICreditAssistantOn != on || r.Data.TrialAICreditCents != 2000 {
			t.Errorf("credit on=%v: %+v", on, r.Data)
		}
		wantSteps(t, "own key", r.Data, "ai:done/gemini mcp:todo project:todo invite:todo integrations:todo")
	}
}

// The assistant works on a key only while its vendor does not refuse it: of
// each vendor the oldest one, the key the chat uses. A refused key leaves the
// step to do, except in an organization that has a project: it is past its
// setup, so it only reads that the assistant is off.
func TestIntegrationGetStarted_RejectedAssistantKey(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	credit := testutil.TestTrialCredit(t, q)
	router := apptest.NewTestRouterWithTrialCredit(pool, testutil.TestAICatalog(pool), credit)
	key := func(tenantID int64, provider string, rejected bool) {
		t.Helper()
		tok := testutil.SeedAIAssistantToken(t, q, tenantID, provider, fmt.Sprintf("Chat %v", rejected), "enc", "")
		if rejected {
			testutil.Exec(t, pool, `UPDATE ai_vendor_tokens SET rejected_at = now() WHERE id = $1`, tok.ID)
		}
	}
	for i, tc := range []struct {
		name     string
		setup    func(tenantID, ownerID int64)
		step     string
		ready    bool
		rejected bool
	}{
		{"only key rejected", func(id, _ int64) { key(id, "claude", true) }, "ai:todo", false, true},
		{"another vendor's key works", func(id, _ int64) { key(id, "claude", true); key(id, "openai", false) }, "ai:done/openai", true, false},
		{"a newer key of the same vendor is not used", func(id, _ int64) { key(id, "claude", true); key(id, "claude", false) }, "ai:todo", false, true},
		{"a newer rejected key of the same vendor", func(id, _ int64) { key(id, "claude", false); key(id, "claude", true) }, "ai:done/claude", true, false},
		{"rejected beside the credit", func(id, owner int64) {
			key(id, "claude", true)
			testutil.SeedSharedTrial(t, q, id, 1000)
			if _, err := credit.SetOn(context.Background(), id, owner, trialcredit.Assistant, true); err != nil {
				t.Fatal(err)
			}
		}, "ai:done/trial_ai_credit", true, true},
		{"rejected after the first project", func(id, _ int64) {
			key(id, "claude", true)
			testutil.SeedProject(t, q, id, "First", "en", []string{"de"})
		}, "ai:done/claude", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			org := testutil.SeedTenant(t, q, fmt.Sprintf("Org %d", i))
			owner := testutil.SeedUserWithRole(t, q, org.ID, fmt.Sprintf("owner%d@test.com", i), "pw", "owner")
			tc.setup(org.ID, owner.ID)
			c := call(t, router, "GET", "/api/get-started", nil, owner.ID, org.ID, "owner", http.StatusOK)
			step := c.Steps[0].ID + ":" + c.Steps[0].State
			if c.Steps[0].Detail != "" {
				step += "/" + c.Steps[0].Detail
			}
			if step != tc.step || c.AssistantReady != tc.ready || c.AssistantKeyRejected != tc.rejected {
				t.Errorf("step %s, ready %v, rejected %v", step, c.AssistantReady, c.AssistantKeyRejected)
			}
		})
	}
}

// papersStore is a server the Store shares, with its hosted papers.
type papersStore struct{ err error }

func (papersStore) Status(context.Context) (appstore.Status, error) { return appstore.Status{}, nil }
func (p papersStore) HostedPapers(context.Context) ([]storeapi.Paper, bool, error) {
	if p.err != nil {
		return nil, true, p.err
	}
	return []storeapi.Paper{
		{ID: storeapi.PaperHostedTerms, Name: "Hosted Terms", URL: "https://store.example.com/hosted-terms"},
		{ID: storeapi.PaperHostedPrivacy, Name: "Hosted Privacy Notice", URL: "https://store.example.com/hosted-privacy"},
	}, true, nil
}

// While the assistant works, only a project it made finishes the first
// project step; one made by hand leaves it to do, for managers too, until an
// admin skips it. A project older than the assistant counts, and so does any
// project while the assistant is off or in an organization marked done.
func TestIntegrationGetStarted_FirstProjectByTheAssistant(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	credit := testutil.TestTrialCredit(t, q)
	router := apptest.NewTestRouterWithTrialCredit(pool, testutil.TestAICatalog(pool), credit)

	project := func(id int64) int64 { return testutil.SeedProject(t, q, id, "First", "en", []string{"de"}).ID }
	key := func(id int64) { testutil.SeedAIAssistantToken(t, q, id, "claude", "Chat", "enc", "") }
	turnOn := func(id, owner int64, use trialcredit.Use) {
		t.Helper()
		if _, err := credit.SetOn(ctx, id, owner, use, true); err != nil {
			t.Fatal(err)
		}
	}
	for i, tc := range []struct {
		name           string
		setup          func(id, owner int64)
		admin, manager string
	}{
		{"by hand", func(id, _ int64) { key(id); project(id) }, "todo", "todo"},
		{"by the assistant", func(id, _ int64) { key(id); byAssistant(t, pool, project(id)) }, "done", "done"},
		{"a draft of the assistant's", func(id, _ int64) {
			key(id)
			p := project(id)
			byAssistant(t, pool, p)
			testutil.MakeDraft(t, pool, p)
		}, "todo", "todo"},
		{"older than the assistant's key", func(id, _ int64) { project(id); key(id) }, "done", "done"},
		{"the assistant is off", func(id, _ int64) { project(id) }, "done", "done"},
		{"by hand on the credit, translation's turned on later", func(id, owner int64) {
			testutil.SeedSharedTrial(t, q, id, 1000)
			turnOn(id, owner, trialcredit.Assistant)
			project(id)
			turnOn(id, owner, trialcredit.Translation)
		}, "todo", "todo"},
		{"older than the credit", func(id, owner int64) {
			testutil.SeedSharedTrial(t, q, id, 1000)
			project(id)
			turnOn(id, owner, trialcredit.Assistant)
		}, "done", "done"},
		{"by hand, then skipped", func(id, owner int64) {
			key(id)
			project(id)
			call(t, router, "POST", "/api/get-started/skip", map[string]string{"step": "project"}, owner, id, "owner", http.StatusOK)
		}, "skipped", "skipped"},
		{"skipped with no project", func(id, owner int64) {
			key(id)
			call(t, router, "POST", "/api/get-started/skip", map[string]string{"step": "project"}, owner, id, "owner", http.StatusOK)
		}, "skipped", "todo"},
		{"done while the credit was used up, then a key", func(id, owner int64) {
			testutil.SeedSharedTrial(t, q, id, 1000)
			turnOn(id, owner, trialcredit.Assistant)
			spend(t, pool, id)
			project(id)
			c := call(t, router, "GET", "/api/get-started", nil, owner, id, "owner", http.StatusOK)
			if !strings.Contains(steps(c)+" ", "project:done ") {
				t.Fatalf("credit used up: steps = %q, want project:done", steps(c))
			}
			key(id)
		}, "done", "done"},
		{"marked done", func(id, _ int64) {
			key(id)
			project(id)
			if _, err := pool.Exec(ctx, `INSERT INTO get_started_org (tenant_id, project_done_at) VALUES ($1, now())`, id); err != nil {
				t.Fatal(err)
			}
		}, "done", "done"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			org := testutil.SeedTenant(t, q, fmt.Sprintf("Org %d", i))
			owner := testutil.SeedUserWithRole(t, q, org.ID, fmt.Sprintf("owner%d@test.com", i), "pw", "owner")
			pm := testutil.SeedUserWithRole(t, q, org.ID, fmt.Sprintf("pm%d@test.com", i), "pw", "project_manager")
			tc.setup(org.ID, owner.ID)
			for role, want := range map[string]struct {
				user  int64
				state string
			}{"owner": {owner.ID, tc.admin}, "project_manager": {pm.ID, tc.manager}} {
				c := call(t, router, "GET", "/api/get-started", nil, want.user, org.ID, role, http.StatusOK)
				if !strings.Contains(steps(c)+" ", "project:"+want.state+" ") {
					t.Errorf("%s: steps = %q, want project:%s", role, steps(c), want.state)
				}
			}
		})
	}
}
