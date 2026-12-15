package mcp_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	mcppkg "openloc/internal/mcp"
	"openloc/internal/pipeline"
	"openloc/internal/portal"
	"openloc/internal/settings"
	"openloc/internal/systemworkflow"
	"openloc/internal/template"
	"openloc/internal/testutil"
)

// openloc_translate_text translates a text with the portal's setup for a
// manager and a customer, keeps nothing but a usage row, and refuses until
// the portal is set up. A linguist does not use the portal: the tool is
// neither listed nor callable for them. A customer gets nothing else but the
// docs.
func TestIntegrationMCPTranslateText(t *testing.T) {
	c := newConfigFixture(t)
	ctx := context.Background()
	args := map[string]any{"text": "Hello world.", "source": "en", "targets": []string{"de"}}

	if isErr, text := callTool(t, c.asManager(t), "openloc_translate_text", args, nil); !isErr || !strings.Contains(text, "not set up") {
		t.Fatalf("portal not set up: error=%v %q, want the not-set-up refusal", isErr, text)
	}

	engine := testutil.SeedMTEngine(t, c.q, c.tenantA.ID, "Mock", "mock")
	router := testutil.SeedMTRouter(t, c.q, c.tenantA.ID, "Portal router", &engine.ID, nil)
	if err := systemworkflow.EnsurePretranslate(ctx, c.q, c.tenantA.ID); err != nil {
		t.Fatal(err)
	}
	wf, err := systemworkflow.Pretranslate(ctx, c.q, c.tenantA.ID)
	if err != nil {
		t.Fatal(err)
	}
	tmpl, _, err := template.Create(ctx, c.q, c.pool, c.tenantA.ID, template.CreateInput{
		Name: "Raw MT", Setup: settings.Setup{MTRouterID: &router, WorkflowID: &wf.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.q.InsertPortalOrgSetup(ctx, db.InsertPortalOrgSetupParams{
		TenantID: c.tenantA.ID, TemplateID: tmpl.ID, Label: "General", IsDefault: true,
	}); err != nil {
		t.Fatal(err)
	}

	var out struct {
		Translations []struct {
			Language string `json:"language"`
			Status   string `json:"status"`
			Text     string `json:"text"`
		} `json:"translations"`
	}
	linguist := connect(t, c.url, writeToken(t, c.fixture, c.tenantA.ID, c.linguistA.ID))
	if slices.Contains(listToolNames(t, linguist), "openloc_translate_text") {
		t.Error("a linguist's tool list offers openloc_translate_text")
	}
	if res, err := linguist.CallTool(ctx, &sdk.CallToolParams{Name: "openloc_translate_text", Arguments: args}); err == nil && !res.IsError {
		t.Error("a linguist translated a text through the portal tool")
	}
	if n := countRows(t, c, `SELECT count(*) FROM portal_text_usage WHERE user_id = $1`, c.linguistA.ID); n != 0 {
		t.Errorf("linguist usage rows = %d, want 0", n)
	}

	projectsBefore := countRows(t, c, `SELECT count(*) FROM projects`)
	if isErr, text := callTool(t, c.asManager(t), "openloc_translate_text", args, &out); isErr {
		t.Fatalf("project manager: %s", text)
	}
	if len(out.Translations) != 1 || out.Translations[0].Status != "done" || out.Translations[0].Text != "[DE] Hello world." {
		t.Fatalf("translations = %+v, want the mock engine's German", out.Translations)
	}
	if n := countRows(t, c, `SELECT count(*) FROM projects`); n != projectsBefore {
		t.Errorf("projects went from %d to %d; a text makes no project", projectsBefore, n)
	}
	if n := countRows(t, c, `SELECT count(*) FROM portal_text_usage WHERE user_id = $1`, c.pm.ID); n != 1 {
		t.Errorf("usage rows = %d, want 1", n)
	}
	// A customer connects over MCP to the portal and the docs, nothing else.
	customer := testutil.SeedUserWithRole(t, c.q, c.tenantA.ID, "cfg-req@test.com", "pass", "requester")
	asCustomer := connect(t, c.url, writeToken(t, c.fixture, c.tenantA.ID, customer.ID))
	checkToolGolden(t, "customer", asCustomer)
	if isErr, text := callTool(t, asCustomer, "openloc_translate_text", args, &out); isErr {
		t.Fatalf("customer: %s", text)
	}
	if len(out.Translations) != 1 || out.Translations[0].Text != "[DE] Hello world." {
		t.Fatalf("customer translations = %+v, want the mock engine's German", out.Translations)
	}
	if n := countRows(t, c, `SELECT count(*) FROM portal_text_usage WHERE user_id = $1`, customer.ID); n != 1 {
		t.Errorf("customer usage rows = %d, want 1", n)
	}
	if res, err := asCustomer.CallTool(ctx, &sdk.CallToolParams{Name: "openloc_list_projects", Arguments: map[string]any{}}); err == nil && !res.IsError {
		t.Error("a customer called a manager tool")
	}

	// The gate of POST /api/v1/portal/translate: a read-only token is
	// refused.
	readOnly := connect(t, c.url, testutil.SeedAPIToken(t, c.q, c.tenantA.ID, c.pm.ID, auth.CapabilityRead, time.Hour))
	if isErr, _ := callTool(t, readOnly, "openloc_translate_text", args, nil); !isErr {
		t.Error("a read-only token should be refused")
	}
	if n := countRows(t, c, `SELECT count(*) FROM portal_text_usage WHERE user_id = $1`, c.pm.ID); n != 1 {
		t.Errorf("usage rows = %d after a refused call, want still 1", n)
	}
	// Another organization's portal is not set up: its owner is refused.
	if isErr, text := callTool(t, c.asOwnerB(t), "openloc_translate_text", args, nil); !isErr || !strings.Contains(text, "not set up") {
		t.Errorf("another organization: error=%v %q, want the not-set-up refusal", isErr, text)
	}
}

func countRows(t *testing.T, c *configFixture, query string, args ...any) int {
	t.Helper()
	var n int
	if err := c.pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// echoTranslator stands for the pipeline in the in-process test.
type echoTranslator struct{}

func (echoTranslator) TranslateText(_ context.Context, in pipeline.TextInput) (pipeline.TextOutput, error) {
	return pipeline.TextOutput{Text: "[" + in.TargetLang + "] " + in.Text, Segments: 1}, nil
}

// The app's own assistant translates with the portal's setup, within the
// portal's per-user rate for texts.
func TestInProcessTranslateTextRateLimit(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	engine := testutil.SeedMTEngine(t, f.q, f.tenantA.ID, "Mock", "mock")
	router := testutil.SeedMTRouter(t, f.q, f.tenantA.ID, "Portal router", &engine.ID, nil)
	if err := systemworkflow.EnsurePretranslate(ctx, f.q, f.tenantA.ID); err != nil {
		t.Fatal(err)
	}
	wf, err := systemworkflow.Pretranslate(ctx, f.q, f.tenantA.ID)
	if err != nil {
		t.Fatal(err)
	}
	tmpl, _, err := template.Create(ctx, f.q, f.pool, f.tenantA.ID, template.CreateInput{
		Name: "Raw MT", Setup: settings.Setup{MTRouterID: &router, WorkflowID: &wf.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.q.InsertPortalOrgSetup(ctx, db.InsertPortalOrgSetupParams{
		TenantID: f.tenantA.ID, TemplateID: tmpl.ID, Label: "General", IsDefault: true,
	}); err != nil {
		t.Fatal(err)
	}

	b := mcppkg.NewDirectBackend(f.q)
	mcppkg.WirePortal(b, mcppkg.PortalServices{Service: portal.NewService(f.q, f.pool, nil), Translator: echoTranslator{}})
	s, err := mcppkg.NewServer(mcppkg.Deps{Backend: b, Audit: f.q, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	cs, err := s.ConnectInProcess(auth.WithWriteGrant(claimsCtx(f.tenantA.ID, f.ownerA.ID, "owner")), "owner")
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	args := map[string]any{"text": "Hello.", "source": "en", "targets": []string{"de"}}
	isErr, text := callInProcess(t, cs, "openloc_translate_text", args)
	if isErr || !strings.Contains(text, "[de] Hello.") {
		t.Fatalf("assistant: error=%v %s, want the translation", isErr, text)
	}

	// Its texts count against the portal's per-user rate for texts (a burst
	// of 20): past it, the tool refuses until the bucket refills.
	limited := false
	for i := 0; i < 25 && !limited; i++ {
		isErr, text := callInProcess(t, cs, "openloc_translate_text", args)
		limited = isErr && strings.Contains(text, "too many translations")
		if isErr && !limited {
			t.Fatalf("call %d: %s", i+2, text)
		}
	}
	if !limited {
		t.Error("25 texts in a row were never limited")
	}
}
