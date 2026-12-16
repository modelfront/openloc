// The Start card: who sees which step, steps that tick from the
// organization's data, what is remembered per organization and per person,
// and the gates on every write.
package getstarted_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openloc/internal/appstore"
	"openloc/internal/auth"
	"openloc/internal/getstarted"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

type step struct {
	ID     string `json:"id"`
	State  string `json:"state"`
	Detail string `json:"detail"`
}

type card struct {
	Audience           string `json:"audience"`
	Hidden             bool   `json:"hidden"`
	Steps              []step `json:"steps"`
	MCPConnected       bool   `json:"mcp_connected"`
	AssistantReady     bool   `json:"assistant_ready"`
	TrialAICredit      bool   `json:"trial_ai_credit"`
	TrialAICreditOn    bool   `json:"trial_ai_credit_on"`
	TrialAICreditCents int64  `json:"trial_ai_credit_cents"`
	HasProject         bool   `json:"has_project"`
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
	wantSteps(t, "owner", c, "ai:todo mcp:todo store:todo integrations:todo")
	wantSteps(t, "admin", call(t, router, "GET", "/api/get-started", nil, admin.ID, acme.ID, "admin", http.StatusOK),
		"ai:todo mcp:todo integrations:todo")
	c = call(t, router, "GET", "/api/get-started", nil, pm.ID, acme.ID, "project_manager", http.StatusOK)
	if c.Audience != getstarted.AudienceManager {
		t.Errorf("manager audience = %q", c.Audience)
	}
	wantSteps(t, "manager", c, "mcp:todo")

	// Linguists, customers and vendor organizations get no card.
	call(t, router, "GET", "/api/get-started", nil, linguist.ID, acme.ID, "linguist", http.StatusForbidden)
	call(t, router, "GET", "/api/get-started", nil, customer.ID, acme.ID, "customer", http.StatusForbidden)
	call(t, router, "GET", "/api/get-started", nil, vendorOwner.ID, vendor.ID, "owner", http.StatusForbidden)

	// Steps tick themselves from the organization's data.
	testutil.SeedAIAssistantToken(t, q, acme.ID, "claude", "Chat", "sk-test", "")
	testutil.SeedAIVendorToken(t, q, acme.ID, "deepl", "MT", "key")
	testutil.SeedProject(t, q, acme.ID, "First", "en", []string{"de"})
	if _, err := pool.Exec(ctx, `INSERT INTO app_store_connection (instance_id, secret_encrypted, plan, instance_key, key_expires_at, company, admin_email)
		VALUES ('iid-1', 'x', 'own_content', 'key', now() + interval '1 day', 'Acme', 'owner@test.com')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO app_store_access_history (instance_id, state, reason) VALUES ('iid-1', 'active', 'own')`); err != nil {
		t.Fatal(err)
	}
	c = call(t, router, "GET", "/api/get-started", nil, owner.ID, acme.ID, "owner", http.StatusOK)
	wantSteps(t, "owner after setup", c, "ai:done/claude mcp:skipped store:done integrations:done")
	if !c.AssistantReady {
		t.Error("owner after setup: assistant_ready = false")
	}
	wantSteps(t, "manager after setup", call(t, router, "GET", "/api/get-started", nil, pm.ID, acme.ID, "project_manager", http.StatusOK),
		"mcp:todo")

	// Another organization's data does not tick its steps; the server's one
	// Store connection does.
	wantSteps(t, "other organization", call(t, router, "GET", "/api/get-started", nil, otherOwner.ID, other.ID, "owner", http.StatusOK),
		"ai:todo mcp:todo store:done integrations:todo")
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
	wantSteps(t, "owner after skips", c, "ai:todo mcp:todo store:skipped integrations:skipped")
	wantSteps(t, "admin after the owner's skips", call(t, router, "GET", "/api/get-started", nil, admin.ID, acme.ID, "admin", http.StatusOK),
		"ai:todo mcp:todo integrations:skipped")
	wantSteps(t, "other organization", call(t, router, "GET", "/api/get-started", nil, otherOwner.ID, other.ID, "owner", http.StatusOK),
		"ai:todo mcp:todo store:todo integrations:todo")

	// A key ticks the AI step.
	testutil.SeedAIAssistantToken(t, q, acme.ID, "openai", "Chat", "sk-test", "")
	wantSteps(t, "owner after a key", call(t, router, "GET", "/api/get-started", nil, owner.ID, acme.ID, "owner", http.StatusOK),
		"ai:done/openai mcp:todo store:skipped integrations:skipped")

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
	wantSteps(t, "manager after a skip", c, "mcp:skipped")
	if c.MCPConnected {
		t.Error("manager after a skip: mcp_connected = true with no connection")
	}
	want("another manager after the skip", otherPM.ID, "project_manager", "mcp:todo", false)

	testutil.SeedOAuthToken(t, q, acme.ID, pm.ID, "read")
	testutil.SeedOAuthToken(t, q, acme.ID, otherPM.ID, "read")
	want("manager connected after a skip", pm.ID, "project_manager", "mcp:done", true)
	want("another manager connected", otherPM.ID, "project_manager", "mcp:done", true)
	want("owner, with only the managers connected", owner.ID, "owner", "", false)

	if _, err := pool.Exec(ctx, `UPDATE oauth_tokens SET revoked_at = now() WHERE user_id = $1`, pm.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE oauth_tokens SET refresh_expires_at = now() - interval '1 minute' WHERE user_id = $1`, otherPM.ID); err != nil {
		t.Fatal(err)
	}
	want("manager after Disconnect", pm.ID, "project_manager", "mcp:skipped", false)
	want("another manager after the connection expired", otherPM.ID, "project_manager", "mcp:todo", false)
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
	get("no project yet", admin.ID, "ai:done/claude mcp:todo integrations:done")
	wantSteps(t, "after the admin's skip", call(t, router, "POST", "/api/get-started/mcp-skip", nil, admin.ID, acme.ID, "admin", http.StatusOK),
		"ai:done/claude mcp:skipped integrations:done")
	get("another admin", second.ID, "ai:done/claude mcp:todo integrations:done")

	testutil.SeedProject(t, q, acme.ID, "First", "en", []string{"de"})
	get("another admin, with a project", second.ID, "ai:done/claude mcp:skipped integrations:done")
	testutil.SeedOAuthToken(t, q, acme.ID, second.ID, "read")
	get("another admin, connected", second.ID, "ai:done/claude mcp:done integrations:done")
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
		"ai:todo mcp:todo store:skipped integrations:skipped")
	testutil.SeedOAuthToken(t, q, acme.ID, owner.ID, "read")
	c := call(t, router, "PUT", "/api/get-started/hidden", map[string]bool{"hidden": true}, owner.ID, acme.ID, "owner", http.StatusOK)
	wantSteps(t, "first organization", c, "ai:todo mcp:done store:skipped integrations:skipped")
	if !c.MCPConnected {
		t.Error("first organization: mcp_connected = false with a connected AI tool")
	}

	c = call(t, router, "GET", "/api/get-started", nil, owner.ID, second.ID, "owner", http.StatusOK)
	wantSteps(t, "second organization", c, "ai:todo mcp:todo store:todo integrations:todo")
	if c.Hidden || c.MCPConnected {
		t.Errorf("second organization: hidden = %v, mcp_connected = %v, want both false", c.Hidden, c.MCPConnected)
	}

	wantSteps(t, "manager's skip, first organization",
		call(t, router, "POST", "/api/get-started/mcp-skip", nil, pm.ID, acme.ID, "project_manager", http.StatusOK), "mcp:skipped")
	wantSteps(t, "manager's skip, second organization",
		call(t, router, "GET", "/api/get-started", nil, pm.ID, second.ID, "project_manager", http.StatusOK), "mcp:todo")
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
		"ai:todo mcp:todo integrations:todo")
	call(t, router, "POST", "/api/get-started/skip", map[string]string{"step": "store"}, owner.ID, acme.ID, "owner", http.StatusForbidden)
}

// The demo and an operator viewing an organization as its owner get no card
// and may change nothing on it.
func TestIntegrationGetStarted_DemoAndOperatorViewGetNothing(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	h := getstarted.NewHandler(q, nil, nil, func(context.Context, string, *auth.Claims) bool { return false })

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
		if c := do(claims, "GET", h.HandleGet, "", http.StatusOK); c.Audience != getstarted.AudienceNone || len(c.Steps) != 0 {
			t.Errorf("%s: GET = %+v, want no card", name, c)
		}
		do(claims, "POST", h.HandleSkip, `{"step":"integrations"}`, http.StatusForbidden)
		do(claims, "POST", h.HandleSkipMCP, "", http.StatusForbidden)
		do(claims, "PUT", h.HandleHidden, `{"hidden":true}`, http.StatusForbidden)
	}
	if c := do(auth.Claims{}, "GET", h.HandleGet, "", http.StatusOK); steps(c) != "ai:todo mcp:todo integrations:todo" || c.Hidden || c.MCPConnected {
		t.Errorf("the owner's own card changed: %+v", c)
	}
}

// Offered the trial AI credit, the card says so with the real limit; turned
// on, the AI step ticks and the assistant is ready. The step stays done when
// the trial ends, and a test organization gets no credit: its AI step needs a
// key of its own.
func TestIntegrationGetStarted_TrialAICredit(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	credit := testutil.TestTrialCredit(t, q)
	testutil.SeedSharedTrial(t, q, acme.ID, 2000)
	h := getstarted.NewHandler(q, nil, credit, func(context.Context, string, *auth.Claims) bool { return false })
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
	if !c.TrialAICredit || c.TrialAICreditCents != 2000 || c.AssistantReady {
		t.Fatalf("offered: %+v", c)
	}
	wantSteps(t, "offered", c, "ai:todo mcp:todo integrations:todo")
	if _, err := credit.SetOn(context.Background(), acme.ID, owner.ID, true); err != nil {
		t.Fatal(err)
	}
	c = get()
	if !c.AssistantReady {
		t.Errorf("on: assistant not ready")
	}
	wantSteps(t, "on", c, "ai:done/trial_ai_credit mcp:todo integrations:todo")

	ctx := context.Background()
	testOrg := testutil.SeedTestOrg(t, q, pool, acme.ID, "Acme test")
	testutil.SeedSharedTrial(t, q, testOrg.ID, 2000)
	testutil.SeedMembership(t, q, owner.ID, testOrg.ID, "owner")
	req := httptest.NewRequest("GET", "/", nil)
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{Scope: auth.ScopeTenant, TenantID: testOrg.ID, UserID: owner.ID, Role: "owner"}))
	rec := httptest.NewRecorder()
	h.HandleGet(rec, req)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var r struct {
		Data card `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &r)
	if r.Data.TrialAICredit || r.Data.AssistantReady {
		t.Errorf("test organization: %+v", r.Data)
	}
	wantSteps(t, "test organization", r.Data, "ai:todo mcp:todo integrations:todo")

	if _, err := pool.Exec(ctx, `UPDATE shared_org_access SET access_ends_at = now() - interval '1 day' WHERE tenant_id = $1`, acme.ID); err != nil {
		t.Fatal(err)
	}
	c = get()
	if c.TrialAICredit || c.AssistantReady {
		t.Errorf("trial ended: %+v", c)
	}
	wantSteps(t, "trial ended", c, "ai:done/trial_ai_credit mcp:todo integrations:todo")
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
		if _, err := credit.SetOn(context.Background(), acme.ID, owner.ID, on); err != nil {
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
		if !r.Data.TrialAICredit || r.Data.TrialAICreditOn != on || r.Data.TrialAICreditCents != 2000 {
			t.Errorf("credit on=%v: %+v", on, r.Data)
		}
		wantSteps(t, "own key", r.Data, "ai:done/gemini mcp:todo integrations:todo")
	}
}
