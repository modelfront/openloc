package mcp_test

import (
	"context"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

type cfgTemplateDomainOut struct {
	TemplateID int64  `json:"template_id"`
	Domain     string `json:"domain"`
}

// The MCP template tools read and write the template's Domain label pick, the
// same one the app's template editor shows and a new project copies.
func TestIntegrationMCPTemplateDomainIsTheLabel(t *testing.T) {
	c := newConfigFixture(t)
	ctx := context.Background()
	finance := testutil.SeedProjectSystemLabel(t, c.q, c.tenantA.ID, c.projectA.ID, "domain", "Finance")
	otherProject := testutil.SeedProject(t, c.q, c.tenantB.ID, "Cfg B project", "en", []string{"de"})
	testutil.SeedProjectSystemLabel(t, c.q, c.tenantB.ID, otherProject.ID, "domain", "Legal")

	domainPick := func(templateID int64) string {
		t.Helper()
		rows, err := c.q.ListTemplateLabels(ctx, db.ListTemplateLabelsParams{TemplateID: templateID, TenantID: c.tenantA.ID})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.LabelValueID == finance.ID {
				return r.LabelValue
			}
		}
		if len(rows) > 0 {
			return rows[0].LabelValue
		}
		return ""
	}

	// Matched case-insensitively against the tenant's Domain values.
	var created cfgTemplateDomainOut
	if isErr, text := callTool(t, c.asManager(t), "openloc_create_template", map[string]any{
		"name": "Domain tpl", "domain": "finance",
	}, &created); isErr {
		t.Fatalf("create_template: %s", text)
	}
	if got := domainPick(created.TemplateID); got != "Finance" {
		t.Fatalf("template Domain pick = %q, want Finance", got)
	}
	if created.Domain != "Finance" {
		t.Errorf("create_template domain = %q, want Finance", created.Domain)
	}

	var got cfgTemplateDomainOut
	if isErr, text := callTool(t, c.asManager(t), "openloc_get_template", map[string]any{"template_id": created.TemplateID}, &got); isErr {
		t.Fatalf("get_template: %s", text)
	}
	if got.Domain != "Finance" {
		t.Errorf("get_template domain = %q, want Finance", got.Domain)
	}

	var list struct {
		Templates []cfgTemplateDomainOut `json:"templates"`
	}
	if isErr, text := callTool(t, c.asManager(t), "openloc_list_templates", map[string]any{}, &list); isErr {
		t.Fatalf("list_templates: %s", text)
	}
	found := false
	for _, tpl := range list.Templates {
		if tpl.TemplateID == created.TemplateID {
			found = true
			if tpl.Domain != "Finance" {
				t.Errorf("list_templates domain = %q, want Finance", tpl.Domain)
			}
		}
	}
	if !found {
		t.Fatalf("list_templates misses template %d", created.TemplateID)
	}

	// A value the tenant does not have is refused, and so is another
	// tenant's value; the pick stays. The refusal comes with the preview.
	for _, unknown := range []string{"Medicine", "Legal"} {
		if isErr, text := callTool(t, c.asManager(t), "openloc_update_template", map[string]any{
			"template_id": created.TemplateID, "domain": unknown,
		}, nil); !isErr {
			t.Errorf("update_template domain %q: want an error, got %s", unknown, text)
		}
		if got := domainPick(created.TemplateID); got != "Finance" {
			t.Errorf("after refused %q: pick = %q, want Finance", unknown, got)
		}
	}

	// Empty clears the pick.
	if isErr, text := confirmedCall(t, c.asManager(t), "openloc_update_template", map[string]any{
		"template_id": created.TemplateID, "domain": "",
	}, nil); isErr {
		t.Fatalf("update_template clear domain: %s", text)
	}
	if got := domainPick(created.TemplateID); got != "" {
		t.Errorf("after clearing: pick = %q, want none", got)
	}
}
