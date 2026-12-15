package portal_test

import (
	"context"
	"sync"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/label"
	"openloc/internal/pipeline"
	"openloc/internal/portal"
)

// domainRecorder stands for the pipeline and keeps the domain each language
// was translated with.
type domainRecorder struct {
	mu      sync.Mutex
	domains map[string]string
}

func (d *domainRecorder) TranslateText(_ context.Context, in pipeline.TextInput) (pipeline.TextOutput, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.domains[in.TargetLang] = in.Domain
	return pipeline.TextOutput{Text: in.Text, Segments: 1}, nil
}

// A portal text is translated with the domain of the portal setup's
// template: its Domain label pick, or none.
func TestIntegrationPortalTextUsesTheTemplateDomain(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	svc := portal.NewService(f.q, f.pool, nil)
	translate := func() string {
		t.Helper()
		rec := &domainRecorder{domains: map[string]string{}}
		if _, err := svc.TranslateText(t.Context(), rec, f.tenant, f.req, portal.TextInput{
			Source: "en", Targets: []string{"fr"}, Text: "Hello.",
		}); err != nil {
			t.Fatal(err)
		}
		return rec.domains["fr"]
	}

	if got := translate(); got != "" {
		t.Fatalf("domain without a pick = %q, want none", got)
	}

	defs, err := f.q.ListLabelDefinitions(t.Context(), f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range defs {
		if d.SystemKey != nil && *d.SystemKey == label.DomainKey {
			if _, err := f.q.CreateLabelValue(t.Context(), db.CreateLabelValueParams{LabelDefinitionID: d.ID, Value: "Legal"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := label.SetTemplateSystemValue(t.Context(), f.q, f.tenant, f.template, label.DomainKey, "Legal"); err != nil {
		t.Fatal(err)
	}
	if got := translate(); got != "Legal" {
		t.Fatalf("domain = %q, want the template's Domain label value Legal", got)
	}
}
