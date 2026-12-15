package label_test

import (
	"context"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/label"
	"openloc/internal/testutil"
)

// CopyTemplateLabels copies picks only between two templates of the tenant
// it is given: a source or a target of another tenant copies nothing.
func TestIntegrationCopyTemplateLabelsStaysInTheTenant(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	tenantA := testutil.SeedTenant(t, q, "CopyA")
	tenantB := testutil.SeedTenant(t, q, "CopyB")

	pickedTemplate := func(tenantID int64, name, value string) db.Template {
		t.Helper()
		tpl := testutil.SeedTemplate(t, q, tenantID, name)
		defs, err := q.ListLabelDefinitions(ctx, tenantID)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range defs {
			if d.SystemKey != nil && *d.SystemKey == label.DomainKey {
				if _, err := q.CreateLabelValue(ctx, db.CreateLabelValueParams{LabelDefinitionID: d.ID, Value: value}); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := label.SetTemplateSystemValue(ctx, q, tenantID, tpl.ID, label.DomainKey, value); err != nil {
			t.Fatal(err)
		}
		return tpl
	}
	picks := func(tenantID, templateID int64) int {
		t.Helper()
		rows, err := q.ListTemplateLabels(ctx, db.ListTemplateLabelsParams{TemplateID: templateID, TenantID: tenantID})
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}

	sourceA := pickedTemplate(tenantA.ID, "Source A", "Finance")
	sourceB := pickedTemplate(tenantB.ID, "Source B", "Legal")
	targetA := testutil.SeedTemplate(t, q, tenantA.ID, "Target A")
	targetB := testutil.SeedTemplate(t, q, tenantB.ID, "Target B")

	for _, c := range []struct {
		name     string
		from, to db.Template
		target   int64
	}{
		{"another tenant's source", sourceB, targetA, tenantA.ID},
		{"another tenant's target", sourceA, targetB, tenantB.ID},
	} {
		if err := q.CopyTemplateLabels(ctx, db.CopyTemplateLabelsParams{
			FromTemplateID: c.from.ID, ToTemplateID: c.to.ID, TenantID: tenantA.ID,
		}); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if n := picks(c.target, c.to.ID); n != 0 {
			t.Errorf("%s: target has %d picks, want none", c.name, n)
		}
	}

	// Within the tenant the picks are copied.
	if err := q.CopyTemplateLabels(ctx, db.CopyTemplateLabelsParams{
		FromTemplateID: sourceA.ID, ToTemplateID: targetA.ID, TenantID: tenantA.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if d, err := label.TemplateDomain(ctx, q, tenantA.ID, targetA.ID); err != nil || d != "Finance" {
		t.Fatalf("copied domain = %q (%v), want Finance", d, err)
	}
}
