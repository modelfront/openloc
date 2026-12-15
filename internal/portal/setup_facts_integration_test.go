package portal_test

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// labelTemplate gives a template the value of one label: a built-in one by
// its system key, or an org label by name, created when missing.
func (f *fixture) labelTemplate(templateID int64, systemKey, name, value string) {
	f.t.Helper()
	ctx := context.Background()
	defs, err := f.q.ListLabelDefinitions(ctx, f.tenant)
	if err != nil {
		f.t.Fatal(err)
	}
	var defID int64
	for _, d := range defs {
		if (systemKey != "" && d.SystemKey != nil && *d.SystemKey == systemKey) || (systemKey == "" && d.Name == name) {
			defID = d.ID
		}
	}
	if defID == 0 {
		d, err := f.q.CreateLabelDefinition(ctx, db.CreateLabelDefinitionParams{TenantID: f.tenant, Name: name})
		if err != nil {
			f.t.Fatal(err)
		}
		defID = d.ID
	}
	v, err := f.q.CreateLabelValue(ctx, db.CreateLabelValueParams{LabelDefinitionID: defID, Value: value})
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.q.SetTemplateLabel(ctx, db.SetTemplateLabelParams{TemplateID: templateID, LabelDefinitionID: defID, LabelValueID: v.ID}); err != nil {
		f.t.Fatal(err)
	}
}

type labelJSON struct {
	Name      string `json:"name"`
	Value     string `json:"value"`
	SystemKey string `json:"system_key"`
}

type setupFactsJSON struct {
	TemplateID int64       `json:"template_id"`
	Kind       string      `json:"kind"`
	Automated  bool        `json:"automated"`
	Labels     []labelJSON `json:"labels"`
}

// The settings show, for each setup and each candidate, who works on it and
// the template's labels. Kind says whether a person works a step; automated
// says whether a step runs on its own, so a human workflow with a machine
// translation step is both. The labels come Customer first, then Domain,
// then the org's own labels by name.
func TestIntegrationPortalSettingsSetupFacts(t *testing.T) {
	f := newFixture(t)
	humanOnly := f.humanTemplate("Human only")
	both := f.humanTemplate("Machine then human")
	if _, err := f.q.CreateSettingsWorkflowStep(context.Background(), db.CreateSettingsWorkflowStepParams{
		SettingsProfileID: both.SettingsProfileID, Name: "Pre-translate", StepOrder: 1, RoleRequired: "linguist", StepType: "pretranslate",
	}); err != nil {
		t.Fatal(err)
	}
	f.labelTemplate(f.template, "", "Region", "Europe")
	f.labelTemplate(f.template, "domain", "", "Legal")
	f.labelTemplate(f.template, "customer", "", "Acme")
	f.enable(map[string]any{"org_setups": []map[string]any{
		{"template_id": f.template, "label": "General", "is_default": true},
		{"template_id": both.ID, "label": "Reviewed"},
	}})

	rec := f.as(f.owner, "owner", "GET", "/api/portal/settings", nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var got struct {
		Data struct {
			OrgSetups  []setupFactsJSON `json:"org_setups"`
			Candidates []setupFactsJSON `json:"candidates"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &got)

	wantLabels := []labelJSON{
		{Name: "Customer", Value: "Acme", SystemKey: "customer"},
		{Name: "Domain", Value: "Legal", SystemKey: "domain"},
		{Name: "Region", Value: "Europe"},
	}
	byID := func(list []setupFactsJSON) map[int64]setupFactsJSON {
		out := map[int64]setupFactsJSON{}
		for _, s := range list {
			out[s.TemplateID] = s
		}
		return out
	}
	for name, list := range map[string][]setupFactsJSON{"org_setups": got.Data.OrgSetups, "candidates": got.Data.Candidates} {
		m := byID(list)
		if s := m[f.template]; s.Kind != "ai" || !s.Automated || !reflect.DeepEqual(s.Labels, wantLabels) {
			t.Errorf("%s: Raw MT = %+v, want ai, automated, labels %+v", name, s, wantLabels)
		}
		if s := m[both.ID]; s.Kind != "human" || !s.Automated || s.Labels == nil || len(s.Labels) != 0 {
			t.Errorf("%s: machine then human = %+v, want human, automated, no labels (an empty list)", name, s)
		}
	}
	if s := byID(got.Data.Candidates)[humanOnly.ID]; s.Kind != "human" || s.Automated {
		t.Errorf("human only candidate = %+v, want human, not automated", s)
	}
}
