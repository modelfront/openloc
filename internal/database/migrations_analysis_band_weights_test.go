package database_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeAnalysisBandWeights = int64(20261207131722)
	verAnalysisBandWeights       = int64(20261208091040)
)

// TestMigrationAnalysisBandWeights verifies migration 20261208091040: each
// organization's analysis bands are built from its fuzzy cuts and its
// analysis weights, a fuzzy band taking the weight of the weight band its
// start falls in and 101% the exact weight; a weight never set takes its
// default. Down drops the new columns.
func TestMigrationAnalysisBandWeights(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verBeforeAnalysisBandWeights); err != nil {
		t.Fatalf("up to pre-migration: %v", err)
	}
	custom := f.scanID("insert tenant", `INSERT INTO tenants (name, slug, analysis_fuzzy_cuts) VALUES ('Alpha','alpha','{97,88,80,60,30}') RETURNING id`)
	for band, pct := range map[string]int{"tm_exact": 5, "tm_fuzzy_95": 20, "tm_fuzzy_85": 45, "tm_fuzzy_75": 70, "tm_fuzzy_50": 90, "repetitions": 15, "qe": 10} {
		if _, err := sqldb.Exec(`INSERT INTO analysis_weights (tenant_id, band, weight_pct) VALUES ($1, $2, $3)`, custom, band, pct); err != nil {
			t.Fatalf("insert weight %s: %v", band, err)
		}
	}
	plain := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Beta','beta') RETURNING id`)

	if err := goose.UpTo(sqldb, dir, verAnalysisBandWeights); err != nil {
		t.Fatalf("up: %v", err)
	}
	bandsOf := func(id int64) map[string]any {
		t.Helper()
		var raw []byte
		if err := sqldb.QueryRow(`SELECT analysis_bands FROM tenants WHERE id = $1`, id).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	fuzzy := func(pairs ...float64) []any {
		out := []any{}
		for i := 0; i < len(pairs); i += 2 {
			out = append(out, map[string]any{"min": pairs[i], "weight_pct": pairs[i+1]})
		}
		return out
	}
	want := map[string]any{
		"repetitions": 15.0, "tm_101": 5.0, "tm_100": 5.0, "new": 100.0, "qe": 10.0,
		// 97 in 95–99, 88 in 85–94, 80 in 75–84, 60 and 30 below 75.
		"fuzzy": fuzzy(97, 20, 88, 45, 80, 70, 60, 90, 30, 90),
	}
	if got := bandsOf(custom); !reflect.DeepEqual(got, want) {
		t.Errorf("organization with weights:\n got %v\nwant %v", got, want)
	}
	wantPlain := map[string]any{
		"repetitions": 0.0, "tm_101": 0.0, "tm_100": 0.0, "new": 100.0, "qe": 0.0,
		"fuzzy": fuzzy(85, 50, 65, 100),
	}
	if got := bandsOf(plain); !reflect.DeepEqual(got, wantPlain) {
		t.Errorf("organization with no weights:\n got %v\nwant %v", got, wantPlain)
	}
	// A new organization gets the same through the column default.
	fresh := f.scanID("insert tenant", `INSERT INTO tenants (name, slug) VALUES ('Gamma','gamma') RETURNING id`)
	if got := bandsOf(fresh); !reflect.DeepEqual(got, wantPlain) {
		t.Errorf("new organization:\n got %v\nwant %v", got, wantPlain)
	}
	f.count(0, `SELECT count(*) FROM analyses WHERE analysis_bands IS NOT NULL`)

	if err := goose.DownTo(sqldb, dir, verBeforeAnalysisBandWeights); err != nil {
		t.Fatalf("down: %v", err)
	}
	f.count(0, `SELECT count(*) FROM information_schema.columns WHERE column_name = 'analysis_bands' AND table_name IN ('tenants', 'analyses')`)
}

const verSettingsProfileAnalysisBands = int64(20261208110918)

// TestMigrationSettingsProfileAnalysisBands verifies migration
// 20261208110918: a project's or template's own fuzzy starts become its own
// list, the organization's with those starts, each at the weight of the
// organization's band it falls in (below the lowest: New); a row that follows
// the organization stays NULL. Down drops the column.
func TestMigrationSettingsProfileAnalysisBands(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verAnalysisBandWeights); err != nil {
		t.Fatalf("up to pre-migration: %v", err)
	}
	tenant := f.scanID("insert tenant", `INSERT INTO tenants (name, slug, analysis_bands) VALUES ('Alpha','alpha',
		'{"repetitions":5,"tm_101":0,"tm_100":10,"fuzzy":[{"min":90,"weight_pct":30},{"min":70,"weight_pct":60}],"new":100,"qe":20}') RETURNING id`)
	own := f.scanID("insert profile", `INSERT INTO settings_profiles (tenant_id, analysis_fuzzy_cuts) VALUES ($1, '{95,80,60}') RETURNING id`, tenant)
	follows := f.scanID("insert profile", `INSERT INTO settings_profiles (tenant_id) VALUES ($1) RETURNING id`, tenant)

	if err := goose.UpTo(sqldb, dir, verSettingsProfileAnalysisBands); err != nil {
		t.Fatalf("up: %v", err)
	}
	var raw []byte
	if err := sqldb.QueryRow(`SELECT analysis_bands FROM settings_profiles WHERE id = $1`, own).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"repetitions": 5.0, "tm_101": 0.0, "tm_100": 10.0, "new": 100.0, "qe": 20.0,
		// 95 in 90–99, 80 in 70–89, 60 below 70: New.
		"fuzzy": []any{
			map[string]any{"min": 95.0, "weight_pct": 30.0},
			map[string]any{"min": 80.0, "weight_pct": 60.0},
			map[string]any{"min": 60.0, "weight_pct": 100.0},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("own starts:\n got %v\nwant %v", got, want)
	}
	f.count(1, `SELECT count(*) FROM settings_profiles WHERE id = $1 AND analysis_bands IS NULL`, follows)

	if err := goose.DownTo(sqldb, dir, verAnalysisBandWeights); err != nil {
		t.Fatalf("down: %v", err)
	}
	f.count(0, `SELECT count(*) FROM information_schema.columns WHERE column_name = 'analysis_bands' AND table_name = 'settings_profiles'`)
}
