package metrics_test

import (
	"context"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/metrics"
)

// portal_text_words counts texts translated without a project, by the person
// who asked and the pair, and stays inside the tenant; it has no labels.
func TestIntegrationMetricsPortalTextWords(t *testing.T) {
	f := newMetricsFixture(t)
	ctx := context.Background()
	for _, u := range []db.InsertPortalTextUsageParams{
		{TenantID: f.tenantA.ID, UserID: &f.userA.ID, SourceLanguage: "en", TargetLanguage: "de", Words: 12, Characters: 60, Segments: 2},
		{TenantID: f.tenantA.ID, UserID: &f.userA.ID, SourceLanguage: "en", TargetLanguage: "fr", Words: 12, Characters: 60, Segments: 2},
		{TenantID: f.tenantB.ID, UserID: &f.userB.ID, SourceLanguage: "en", TargetLanguage: "de", Words: 99, Characters: 500, Segments: 9},
	} {
		if err := f.q.InsertPortalTextUsage(ctx, u); err != nil {
			t.Fatal(err)
		}
	}

	rows := f.run(t, f.tenantA.ID, metrics.Request{Measure: "portal_text_words", Dimensions: []string{"user", "target_language"}}).Rows
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want one per language of tenant A", rows)
	}
	for _, r := range rows {
		if asInt64(t, r["words"]) != 12 || asInt64(t, r["texts"]) != 1 || r["user"] == nil || r["user"] == "" {
			t.Errorf("row = %+v, want 12 words of one text by the customer", r)
		}
	}
	total := f.run(t, f.tenantA.ID, metrics.Request{Measure: "portal_text_words"}).Rows
	// Tenant B's 99 words would make this 123.
	if len(total) != 1 || asInt64(t, total[0]["words"]) != 24 {
		t.Errorf("tenant A total = %+v, want 24 words", total)
	}
	if _, err := metrics.Run(ctx, f.pool, f.tenantA.ID, metrics.Request{Measure: "portal_text_words", Dimensions: []string{"label:1"},
		From: time.Now().AddDate(0, 0, -1), To: time.Now().AddDate(0, 0, 1)}); err == nil {
		t.Error("a label dimension should be refused: a text has no project")
	}
}
