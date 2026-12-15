package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/demodata"
	"openloc/internal/label"
	"openloc/internal/ptr"
	"openloc/internal/settings"
	"openloc/internal/template"
)

// customerKey is the built-in Customer label's system key.
const customerKey = "customer"

// departmentLabel is an organization's own label, for templates and projects
// that carry a label other than Customer and Domain.
const departmentLabel = "Department"

// portalSetupDemo is one more portal setup, published under name, made from
// its own template. workflow names a library workflow; a nil workflow and
// aiOnly give the template the Auto APE step alone. labels are the
// template's label values: Customer, Domain and Department.
type portalSetupDemo struct {
	name, template   string
	workflow         string
	aiOnly           bool
	source           string
	targets          []string
	customer, domain string
	department       string
}

// portalSetupsDemo follows the seed's General setup (Raw MT, translates text
// too, the default): AI with no Pre-translation (files only), AI with a
// human review, and human only.
var portalSetupsDemo = []portalSetupDemo{
	{name: "Documents · AI review", template: "Portal · Documents (AI)", aiOnly: true,
		customer: "Contoso", domain: "Legal", department: "Support"},
	{name: "Marketing · AI + human review", template: "Portal · Marketing (AI + review)", workflow: demodata.WorkflowAIFirst,
		source: "en", targets: []string{"de", "fr"}, customer: "Fabrikam", domain: "Finance", department: "Marketing"},
	{name: "Legal · human translation", template: "Portal · Legal (human)", workflow: demodata.WorkflowStandard,
		source: "en", targets: []string{"de"}, customer: "Contoso", domain: "Legal"},
}

// healPortalSetupsDemo publishes the setups above after the org's own, each
// once. Runs after healPortal and healWorkflowLibrary. Without the demo
// QE+APE engine the setups with an AI step are left out.
func healPortalSetupsDemo(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, tenantID int64) {
	published, err := q.ListPortalOrgSetups(ctx, tenantID)
	if err != nil {
		log.Printf("⚠ Could not read the portal setups: %v", err)
		return
	}
	if len(published) == 0 {
		log.Printf("  ⚠ The portal is not set up; no demo setups")
		return
	}
	for _, d := range portalSetupsDemo {
		tmpl, err := ensurePortalTemplate(ctx, q, pool, tenantID, d)
		if err != nil {
			log.Printf("⚠ Portal setup %q skipped: %v", d.name, err)
			continue
		}
		if setupPublished(published, tmpl.ID) {
			continue
		}
		if err := q.InsertPortalOrgSetup(ctx, db.InsertPortalOrgSetupParams{
			TenantID: tenantID, TemplateID: tmpl.ID, Label: d.name, Position: int32(len(published)),
		}); err != nil {
			log.Printf("⚠ Could not publish the portal setup %q: %v", d.name, err)
			continue
		}
		published = append(published, db.ListPortalOrgSetupsRow{TemplateID: tmpl.ID, Label: d.name})
		log.Printf("  ✓ Portal setup %q", d.name)
	}
}

func setupPublished(published []db.ListPortalOrgSetupsRow, templateID int64) bool {
	for _, s := range published {
		if s.TemplateID == templateID {
			return true
		}
	}
	return false
}

// ensurePortalTemplate returns the setup's template, creating it with its
// workflow, the demo MT router and its labels when missing.
func ensurePortalTemplate(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, tenantID int64, d portalSetupDemo) (db.Template, error) {
	if t, ok, err := templateByName(ctx, q, tenantID, d.template); err != nil || ok {
		return t, err
	}
	router, err := mtRouterByName(ctx, q, tenantID, demodata.MTRouterName)
	if err != nil {
		return db.Template{}, err
	}
	setup := settings.Setup{MTRouterID: &router}
	if d.aiOnly {
		ape, err := q.GetStepDefinitionByName(ctx, db.GetStepDefinitionByNameParams{TenantID: tenantID, Name: demodata.StepAutoAPE})
		if err != nil {
			return db.Template{}, fmt.Errorf("step %q: %w", demodata.StepAutoAPE, err)
		}
		setup.WorkflowSteps = []settings.StepInput{{StepDefinitionID: &ape.ID}}
	} else {
		wf, err := workflowByName(ctx, q, tenantID, d.workflow)
		if err != nil {
			return db.Template{}, err
		}
		setup.WorkflowID = &wf
	}
	in := template.CreateInput{Name: d.template, TargetLanguages: d.targets, Setup: setup}
	if d.source != "" {
		in.SourceLanguage = ptr.To(d.source)
	}
	tmpl, _, err := template.Create(ctx, q, pool, tenantID, in)
	if err != nil {
		return db.Template{}, fmt.Errorf("create template: %w", err)
	}
	values, err := demoLabelValues(ctx, q, pool, tenantID, d.customer, d.domain, d.department)
	if err != nil {
		return db.Template{}, err
	}
	for _, v := range values {
		if err := q.SetTemplateLabel(ctx, db.SetTemplateLabelParams{
			TemplateID: tmpl.ID, LabelDefinitionID: v.LabelDefinitionID, LabelValueID: v.LabelValueID,
		}); err != nil {
			return db.Template{}, fmt.Errorf("set template label: %w", err)
		}
	}
	return tmpl, nil
}

// demoLabelValues returns the picks for a Customer, a Domain and a
// Department value, each skipped when empty, adding a value or the
// Department label when missing.
func demoLabelValues(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, tenantID int64, customer, domain, department string) ([]label.Pick, error) {
	var out []label.Pick
	for _, want := range []struct {
		value  string
		custom bool
		match  func(label.Label) bool
	}{
		{customer, false, func(l label.Label) bool { return l.SystemKey == customerKey }},
		{domain, false, func(l label.Label) bool { return l.SystemKey == label.DomainKey }},
		{department, true, func(l label.Label) bool { return !l.System && l.Name == departmentLabel }},
	} {
		if want.value == "" {
			continue
		}
		if want.custom {
			if err := ensureCustomLabel(ctx, q, pool, tenantID, departmentLabel); err != nil {
				return nil, err
			}
		}
		pick, err := ensureLabelValue(ctx, q, tenantID, want.match, want.value)
		if err != nil {
			return nil, err
		}
		out = append(out, pick)
	}
	return out, nil
}

// ensureCustomLabel gives the org its own label called name, with no values
// yet, when it has none.
func ensureCustomLabel(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, tenantID int64, name string) error {
	labels, err := label.List(ctx, q, tenantID)
	if err != nil {
		return err
	}
	for _, l := range labels {
		if !l.System && l.Name == name {
			return nil
		}
	}
	if _, err := label.Create(ctx, pool, tenantID, name, nil); err != nil {
		return fmt.Errorf("create label %q: %w", name, err)
	}
	return nil
}

// ensureLabelValue returns the value of the first label match accepts,
// adding the value when the label lacks it.
func ensureLabelValue(ctx context.Context, q *db.Queries, tenantID int64, match func(label.Label) bool, value string) (label.Pick, error) {
	labels, err := label.List(ctx, q, tenantID)
	if err != nil {
		return label.Pick{}, err
	}
	for _, l := range labels {
		if !match(l) {
			continue
		}
		pick := label.Pick{LabelDefinitionID: l.ID, LabelName: l.Name, LabelValue: value}
		for _, v := range l.Values {
			if v.Value == value {
				pick.LabelValueID = v.ID
				return pick, nil
			}
		}
		v, err := label.AddValue(ctx, q, tenantID, l.ID, value)
		if err != nil {
			return label.Pick{}, fmt.Errorf("add %s value %q: %w", l.Name, value, err)
		}
		pick.LabelValueID = v.ID
		return pick, nil
	}
	return label.Pick{}, fmt.Errorf("no label for the value %q", value)
}

func templateByName(ctx context.Context, q *db.Queries, tenantID int64, name string) (db.Template, bool, error) {
	templates, err := q.ListTemplates(ctx, tenantID)
	if err != nil {
		return db.Template{}, false, fmt.Errorf("list templates: %w", err)
	}
	for _, t := range templates {
		if t.Name == name {
			return t, true, nil
		}
	}
	return db.Template{}, false, nil
}

func mtRouterByName(ctx context.Context, q *db.Queries, tenantID int64, name string) (int64, error) {
	routers, err := q.ListMTRouters(ctx, tenantID)
	if err != nil {
		return 0, fmt.Errorf("list MT routers: %w", err)
	}
	for _, r := range routers {
		if r.Name == name {
			return r.ID, nil
		}
	}
	return 0, fmt.Errorf("no MT router %q", name)
}

func workflowByName(ctx context.Context, q *db.Queries, tenantID int64, name string) (int64, error) {
	workflows, err := q.ListWorkflows(ctx, tenantID)
	if err != nil {
		return 0, fmt.Errorf("list workflows: %w", err)
	}
	for _, w := range workflows {
		if w.Name == name {
			return w.ID, nil
		}
	}
	return 0, errors.New("no workflow " + name)
}
