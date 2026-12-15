package metrics_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/metrics"
	"openloc/internal/testutil"
)

// systemLabelID returns the id of a tenant's built-in label.
func systemLabelID(t *testing.T, pool *pgxpool.Pool, tenantID int64, systemKey string) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(),
		`SELECT id FROM label_definitions WHERE tenant_id = $1 AND system_key = $2 AND deleted_at IS NULL`,
		tenantID, systemKey).Scan(&id); err != nil {
		t.Fatalf("system label %s: %v", systemKey, err)
	}
	return id
}

// customLabel creates a tenant label and gives one project a value of it.
func customLabel(t *testing.T, pool *pgxpool.Pool, project db.Project, name, value string) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(), `
		WITH d AS (INSERT INTO label_definitions (tenant_id, name) VALUES ($1, $2) RETURNING id),
		     v AS (INSERT INTO label_values (label_definition_id, value) SELECT id, $3 FROM d RETURNING id, label_definition_id),
		     p AS (INSERT INTO project_labels (project_id, label_definition_id, label_value_id) SELECT $4, label_definition_id, id FROM v)
		SELECT id FROM d`, project.TenantID, name, value, project.ID).Scan(&id); err != nil {
		t.Fatalf("custom label: %v", err)
	}
	return id
}

// labelFixture adds a second tenant-A project (one 4-word segment) labelled
// Domain=Medical next to projectA's Domain=Legal, a custom Region label on
// projectA only, and Domain=Secret on tenant B's project.
type labelFixture struct {
	*metricsFixture
	domainA, domainB, regionA int64
}

func newLabelFixture(t *testing.T) *labelFixture {
	t.Helper()
	f := &labelFixture{metricsFixture: newMetricsFixture(t)}
	q := f.q
	labelProject(t, f.pool, f.projectA, "domain", "Legal")
	p2 := testutil.SeedProject(t, q, f.tenantA.ID, "Metrics Alpha Two", "en", []string{"de"})
	file2 := testutil.SeedFile(t, q, p2.ID, "c.txt", "txt")
	s := testutil.SeedSegment(t, q, file2.ID, "second project source", 1)
	setWords(t, f.pool, s.ID, 4)
	testutil.SeedTranslation(t, q, s.ID, "de", "needs_review")
	labelProject(t, f.pool, p2, "domain", "Medical")
	labelProject(t, f.pool, f.projectB, "domain", "Secret")

	f.domainA = systemLabelID(t, f.pool, f.tenantA.ID, "domain")
	f.domainB = systemLabelID(t, f.pool, f.tenantB.ID, "domain")
	f.regionA = customLabel(t, f.pool, f.projectA, "Region", "EMEA")
	return f
}

func TestIntegrationMetricsGroupsByAnyLabel(t *testing.T) {
	f := newLabelFixture(t)
	domain := metrics.LabelDimKey(f.domainA)

	got := wordsBy(t, f.run(t, f.tenantA.ID, metrics.Request{Measure: "source_volume", Dimensions: []string{domain}}), domain)
	if got["Legal"] != 25 || got["Medical"] != 4 || len(got) != 2 {
		t.Errorf("source volume by domain = %v, want Legal:25 Medical:4", got)
	}

	// A history measure: t1 (10), t2 (7) and t3 (5) were confirmed by a person.
	got = wordsBy(t, f.run(t, f.tenantA.ID, metrics.Request{Measure: "words_processed", Dimensions: []string{domain}}), domain)
	if got["Legal"] != 22 || len(got) != 1 {
		t.Errorf("words processed by domain = %v, want Legal:22", got)
	}

	// A custom label: the project without a value reads as empty.
	region := metrics.LabelDimKey(f.regionA)
	got = wordsBy(t, f.run(t, f.tenantA.ID, metrics.Request{Measure: "source_volume", Dimensions: []string{region}}), region)
	if got["EMEA"] != 25 || got[""] != 4 || len(got) != 2 {
		t.Errorf("source volume by region = %v, want EMEA:25 (none):4", got)
	}
}

// A label filter narrows case-insensitively, and the same label can split and
// filter in one query.
func TestIntegrationMetricsFiltersByLabel(t *testing.T) {
	f := newLabelFixture(t)
	domain := metrics.LabelDimKey(f.domainA)
	region := metrics.LabelDimKey(f.regionA)

	res := f.run(t, f.tenantA.ID, metrics.Request{Measure: "source_volume", Filters: map[string]string{domain: "medical"}})
	if len(res.Rows) != 1 || asInt64(t, res.Rows[0]["words"]) != 4 {
		t.Errorf("domain=medical = %+v, want 4 words", res.Rows)
	}

	got := wordsBy(t, f.run(t, f.tenantA.ID, metrics.Request{
		Measure: "source_volume", Dimensions: []string{domain}, Filters: map[string]string{region: "EMEA"},
	}), domain)
	if got["Legal"] != 25 || len(got) != 1 {
		t.Errorf("by domain where region=EMEA = %v, want Legal:25", got)
	}
}

// Another tenant's label id reads as empty: its values never surface, and its
// project's words never join in. The pick linking projectA to tenant B's value
// is a row the app never writes; it is here so the label join's own tenant pin
// is what keeps "Secret" out, not only the way picks are written.
func TestIntegrationMetricsForeignLabelReadsEmpty(t *testing.T) {
	f := newLabelFixture(t)
	foreign := metrics.LabelDimKey(f.domainB)
	if _, err := f.pool.Exec(context.Background(), `
		INSERT INTO project_labels (project_id, label_definition_id, label_value_id)
		SELECT $1, label_definition_id, label_value_id FROM project_labels WHERE project_id = $2 AND label_definition_id = $3`,
		f.projectA.ID, f.projectB.ID, f.domainB); err != nil {
		t.Fatalf("cross-tenant pick: %v", err)
	}

	got := wordsBy(t, f.run(t, f.tenantA.ID, metrics.Request{Measure: "source_volume", Dimensions: []string{foreign}}), foreign)
	if got[""] != 29 || len(got) != 1 {
		t.Errorf("tenant A by tenant B's domain = %v, want (none):29", got)
	}

	res := f.run(t, f.tenantA.ID, metrics.Request{Measure: "source_volume", Filters: map[string]string{foreign: "Secret"}})
	for _, r := range res.Rows {
		if w := asInt64(t, r["words"]); w != 0 {
			t.Errorf("tenant A filtered on tenant B's label value = %d words, want 0", w)
		}
	}
}

// One query lists every label's values with data in the window, busiest first,
// and never another tenant's.
func TestIntegrationLabelOptions(t *testing.T) {
	f := newLabelFixture(t)
	ctx := context.Background()
	from, to := time.Now().AddDate(0, 0, -1), time.Now().AddDate(0, 0, 1)
	// A pick the app never writes: projectA on tenant B's value. The join's own
	// tenant pin is what keeps "Secret" out.
	if _, err := f.pool.Exec(ctx, `
		INSERT INTO project_labels (project_id, label_definition_id, label_value_id)
		SELECT $1, label_definition_id, label_value_id FROM project_labels WHERE project_id = $2 AND label_definition_id = $3`,
		f.projectA.ID, f.projectB.ID, f.domainB); err != nil {
		t.Fatalf("cross-tenant pick: %v", err)
	}

	got, err := metrics.LabelOptions(ctx, f.pool, f.tenantA.ID, "source_volume", []int64{f.domainA, f.regionA, f.domainB}, from, to, 10)
	if err != nil {
		t.Fatalf("label options: %v", err)
	}
	// Legal's project holds four translations to Medical's one.
	if want := []string{"Legal", "Medical"}; !slices.Equal(got[f.domainA], want) {
		t.Errorf("domain = %v, want %v", got[f.domainA], want)
	}
	if want := []string{"EMEA"}; !slices.Equal(got[f.regionA], want) {
		t.Errorf("region = %v, want %v", got[f.regionA], want)
	}
	if len(got[f.domainB]) != 0 {
		t.Errorf("tenant B's domain listed for tenant A: %v", got[f.domainB])
	}

	limited, err := metrics.LabelOptions(ctx, f.pool, f.tenantA.ID, "source_volume", []int64{f.domainA}, from, to, 1)
	if err != nil || !slices.Equal(limited[f.domainA], []string{"Legal"}) {
		t.Errorf("limit 1 = %v, %v; want [Legal]", limited[f.domainA], err)
	}

	past, err := metrics.LabelOptions(ctx, f.pool, f.tenantA.ID, "source_volume", []int64{f.domainA}, from.AddDate(-1, 0, 0), to.AddDate(-1, 0, 0), 10)
	if err != nil || len(past[f.domainA]) != 0 {
		t.Errorf("a window with no data = %v, %v; want none", past[f.domainA], err)
	}
}
