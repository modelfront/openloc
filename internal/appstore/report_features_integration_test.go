package appstore_test

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/appstore"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

// featureNow is a report time whose usage day is featureDay.
var (
	featureNow = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	featureDay = time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
)

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// daysBefore is featureDay minus n days, at noon UTC.
func daysBefore(n int) time.Time { return featureDay.AddDate(0, 0, -n).Add(12 * time.Hour) }

// featureData gives Alpha feature use, active people, MCP calls and first
// steps around featureDay, and Bravo one call; Carol has nothing.
func featureData(t *testing.T, pool *pgxpool.Pool, q db.Querier) (alpha, bravo, carol db.Tenant) {
	t.Helper()
	alpha = testutil.SeedTenant(t, q, "Alpha")
	a1 := testutil.SeedUserWithRole(t, q, alpha.ID, "a1@alpha.example", "pw", "owner")
	a2 := testutil.SeedUserWithRole(t, q, alpha.ID, "a2@alpha.example", "pw", "owner")
	a3 := testutil.SeedUserWithRole(t, q, alpha.ID, "a3@alpha.example", "pw", "owner")
	// a4 is active only the day before and has only a refused call on the
	// day: never counted.
	a4 := testutil.SeedUserWithRole(t, q, alpha.ID, "a4@alpha.example", "pw", "owner")
	bravo = testutil.SeedTenant(t, q, "Bravo")
	b1 := testutil.SeedUserWithRole(t, q, bravo.ID, "b1@bravo.example", "pw", "owner")
	carol = testutil.SeedTenant(t, q, "Carol")

	exec(t, pool, `INSERT INTO feature_use_daily (tenant_id, day, feature, uses) VALUES
		($1, $3, 'editor', 5), ($1, $3, 'tm', 2), ($1, $4, 'editor', 99), ($2, $3, 'projects', 1)`,
		alpha.ID, bravo.ID, featureDay, featureDay.AddDate(0, 0, -1))
	exec(t, pool, `INSERT INTO feature_active_users (tenant_id, day, user_id) VALUES
		($1, $4, $2), ($1, $4, $3), ($1, $5, $6), ($7, $4, $8)`,
		alpha.ID, a1.ID, a2.ID, featureDay, featureDay.AddDate(0, 0, -1), a4.ID, bravo.ID, b1.ID)
	// Two successful MCP tool calls that are a use on the day, by a person
	// already active; a3's read makes a3 active and is no use; a4's refused
	// call and call the day before count nothing.
	exec(t, pool, `INSERT INTO mcp_tool_calls (tenant_id, user_id, tool, outcome, created_at, feature_use) VALUES
		($1, $2, 'openloc_create_label', 'ok', $5, true), ($1, $2, 'openloc_create_tm', 'ok', $5, true),
		($1, $2, 'openloc_list_projects', 'ok', $5, false), ($1, $3, 'openloc_get_job', 'ok', $5, false),
		($1, $4, 'openloc_delete_tm', 'denied', $5, false), ($1, $4, 'openloc_create_tm', 'ok', $6, true)`,
		alpha.ID, a1.ID, a3.ID, a4.ID, featureDay.Add(9*time.Hour), featureDay.Add(-time.Hour))

	// First steps: the first project is deleted, yet its day stays.
	first := testutil.SeedProject(t, q, alpha.ID, "First", "en", []string{"de"})
	second := testutil.SeedProject(t, q, alpha.ID, "Second", "en", []string{"de"})
	exec(t, pool, `UPDATE projects SET created_at = $2, deleted_at = now() WHERE id = $1`, first.ID, daysBefore(10))
	exec(t, pool, `UPDATE projects SET created_at = $2 WHERE id = $1`, second.ID, daysBefore(5))
	file := testutil.SeedFile(t, q, second.ID, "a.txt", db.FileFormatTxt)
	exec(t, pool, `UPDATE files SET created_at = $2 WHERE id = $1`, file.ID, daysBefore(4))
	exec(t, pool, `INSERT INTO app_store_usage_daily (day, tenant_id, new_human_words) VALUES ($2, $1, 0), ($3, $1, 12)`,
		alpha.ID, featureDay.AddDate(0, 0, -6), featureDay.AddDate(0, 0, -3))
	// A machine translation key is no language model key.
	deepl := testutil.SeedAIVendorToken(t, q, alpha.ID, "deepl", "DeepL", "k1")
	openai := testutil.SeedAIVendorToken(t, q, alpha.ID, "openai", "OpenAI", "k2")
	exec(t, pool, `UPDATE ai_vendor_tokens SET created_at = $2 WHERE id = $1`, deepl.ID, daysBefore(8))
	exec(t, pool, `UPDATE ai_vendor_tokens SET created_at = $2 WHERE id = $1`, openai.ID, daysBefore(2))
	exec(t, pool, `INSERT INTO invites (tenant_id, email, role, invited_by, token, expires_at, created_at)
		VALUES ($1, 'new@alpha.example', 'linguist', $2, 'tok-1', now() + interval '7 days', $3)`, alpha.ID, a1.ID, daysBefore(7))
	return alpha, bravo, carol
}

func reportedOrg(t *testing.T, r storeapi.Report, id int64) storeapi.ReportOrganization {
	t.Helper()
	for _, o := range r.Organizations {
		if o.ID == strconv.FormatInt(id, 10) {
			return o
		}
	}
	t.Fatalf("organization %d not in the report", id)
	return storeapi.ReportOrganization{}
}

// On a shared server each organization carries its own feature use of the
// usage day (MCP calls added), its active people (MCP callers included, each
// once) and the days of its first steps, a deleted project's included.
func TestIntegrationAppStoreReport_SharedServerSendsFeatureUse(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	alpha, bravo, carol := featureData(t, pool, q)
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL, Hosted: hosted}, nil)

	r, err := svc.Report(testutil.Ctx(), "OpenLoc", "ops@openloc.example", featureNow)
	if err != nil {
		t.Fatal(err)
	}
	if r.UsageDay != featureDay.Format(time.DateOnly) {
		t.Fatalf("usage day %s, want %s", r.UsageDay, featureDay.Format(time.DateOnly))
	}
	a := reportedOrg(t, r, alpha.ID)
	if want := map[string]int64{"editor": 5, "tm": 2, "mcp": 2}; !maps.Equal(a.FeatureUses, want) {
		t.Errorf("alpha's feature uses = %v, want %v", a.FeatureUses, want)
	}
	if a.ActiveUsers != 3 {
		t.Errorf("alpha's active users = %d, want 3 (two counted, one more by MCP)", a.ActiveUsers)
	}
	want := storeapi.FirstSteps{Project: "2026-11-29", File: "2026-12-05", ConfirmedSegment: "2026-12-06", AIKey: "2026-12-07", Invite: "2026-12-02"}
	if a.FirstSteps == nil || *a.FirstSteps != want {
		t.Errorf("alpha's first steps = %+v, want %+v", a.FirstSteps, want)
	}
	b := reportedOrg(t, r, bravo.ID)
	if want := map[string]int64{"projects": 1}; !maps.Equal(b.FeatureUses, want) || b.ActiveUsers != 1 || b.FirstSteps != nil {
		t.Errorf("bravo = uses %v, active %d, first steps %+v; want projects 1, 1 active, no first steps", b.FeatureUses, b.ActiveUsers, b.FirstSteps)
	}
	c := reportedOrg(t, r, carol.ID)
	if c.FeatureUses != nil || c.ActiveUsers != 0 || c.FirstSteps != nil {
		t.Errorf("carol = uses %v, active %d, first steps %+v; want none", c.FeatureUses, c.ActiveUsers, c.FirstSteps)
	}
}

// A report the Store took deletes the active people of the days before its
// usage day, and keeps that day's for the syncs of the day. The Store gets
// the feature use in the report itself.
func TestIntegrationAppStoreReport_ReportDeletesOlderActiveUsers(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil)
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	day := appstore.ReportDay(time.Now())
	exec(t, pool, `INSERT INTO feature_active_users (tenant_id, day, user_id) VALUES ($1, $3, $2), ($1, $4, $2)`,
		acme.ID, owner.ID, day, day.AddDate(0, 0, -1))
	exec(t, pool, `INSERT INTO feature_use_daily (tenant_id, day, feature, uses) VALUES ($1, $2, 'editor', 4)`, acme.ID, day)

	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	var days []time.Time
	rows, err := pool.Query(context.Background(), `SELECT day FROM feature_active_users ORDER BY day`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var d time.Time
		if err := rows.Scan(&d); err != nil {
			t.Fatal(err)
		}
		days = append(days, d)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(days) != 1 || !days[0].Equal(day) {
		t.Fatalf("active people left on %v, want only the usage day %s", days, day.Format(time.DateOnly))
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.reports) != 1 {
		t.Fatalf("%d reports sent, want 1", len(store.reports))
	}
	sent := reportedOrg(t, store.reports[0].Report, acme.ID)
	if sent.FeatureUses["editor"] != 4 || sent.ActiveUsers != 1 {
		t.Fatalf("sent uses %v and %d active, want editor 4 and 1", sent.FeatureUses, sent.ActiveUsers)
	}
}

// activeDays is the days feature_active_users holds, oldest first.
func activeDays(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT day FROM feature_active_users ORDER BY day`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var d time.Time
		if err := rows.Scan(&d); err != nil {
			t.Fatal(err)
		}
		out = append(out, d.Format(time.DateOnly))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// Whatever the Store answers, and on a server that is not connected, each
// daily run deletes the active people of the days before the day before the
// usage day.
func TestIntegrationAppStoreReport_ActiveUsersGoWithoutTheStore(t *testing.T) {
	for _, tc := range []struct {
		name string
		cfg  func(store *fakeStore) appstore.Config
	}{
		{"not connected", func(*fakeStore) appstore.Config {
			return appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}
		}},
		{"refused", func(store *fakeStore) appstore.Config {
			store.heartbeatStatus = 403
			return appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool, q, cleanup := testutil.SetupTestDB(t)
			defer cleanup()
			store := newFakeStore(t)
			_, svc := apptest.NewTestRouterWithAppStore(t, pool, tc.cfg(store), nil)
			acme := testutil.SeedTenant(t, q, "Acme")
			owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
			svc.SetHeartbeatNow(func() time.Time { return featureNow })
			day := appstore.ReportDay(featureNow)
			exec(t, pool, `INSERT INTO feature_active_users (tenant_id, day, user_id) VALUES ($1, $3, $2), ($1, $4, $2), ($1, $5, $2)`,
				acme.ID, owner.ID, day, day.AddDate(0, 0, -1), day.AddDate(0, 0, -5))
			// The refused report is an error or not; either way the old rows go.
			_ = svc.Heartbeat(testutil.Ctx()) //nolint:errcheck // the purge is what this test checks
			want := []string{day.AddDate(0, 0, -1).Format(time.DateOnly), day.Format(time.DateOnly)}
			if got := activeDays(t, pool); !slices.Equal(got, want) {
				t.Fatalf("active people left on %v, want %v", got, want)
			}
		})
	}
}

// A failing feature use query leaves every feature use field out; the
// report is still built and sent.
func TestIntegrationAppStoreReport_FeatureUseFailureKeepsTheReport(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	alpha, _, _ := featureData(t, pool, q)
	exec(t, pool, `UPDATE app_store_usage_daily SET segments_confirmed = 4, invites_sent = 1 WHERE tenant_id = $1`, alpha.ID)
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL, Hosted: hosted}, nil)
	// The table is put back before the package's wipe runs.
	exec(t, pool, `ALTER TABLE feature_use_daily RENAME TO feature_use_daily_away`)
	defer exec(t, pool, `ALTER TABLE feature_use_daily_away RENAME TO feature_use_daily`)

	r, err := svc.Report(testutil.Ctx(), "OpenLoc", "ops@openloc.example", featureNow)
	if err != nil {
		t.Fatalf("the report failed with its feature use: %v", err)
	}
	a := reportedOrg(t, r, alpha.ID)
	if a.FeatureUses != nil || a.ActiveUsers != 0 || a.FirstSteps != nil || a.StepsLastDay != nil || a.StepsTotal != nil {
		t.Fatalf("alpha = uses %v, active %d, first steps %+v, steps %+v / %+v; want none",
			a.FeatureUses, a.ActiveUsers, a.FirstSteps, a.StepsLastDay, a.StepsTotal)
	}
	if a.Total == nil || a.Total.Projects != 1 {
		t.Fatalf("alpha's totals %+v, want the usual numbers (1 live project)", a.Total)
	}
}

// A server we host that the Store marks not shared follows the feature use
// setting like a self-hosted one: it counts by default, and turned off it
// counts no call and sends no feature use.
func TestIntegrationAppStoreReport_HostedNotSharedFollowsTheSetting(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	store.notShared = true
	router, svc, counter := apptest.NewTestRouterWithFeatureUse(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted})
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	if shared, err := svc.SharedNow(testutil.Ctx()); err != nil || shared {
		t.Fatalf("shared = %v, %v after the Store marked the server not shared", shared, err)
	}
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	addLabel := func(name string) {
		t.Helper()
		if rec := testutil.DoRequestWithRole(t, router, "POST", "/api/labels/", map[string]string{"name": name}, owner.ID, acme.ID, "owner"); rec.Code != 201 {
			t.Fatalf("create a label: %d %s", rec.Code, rec.Body)
		}
		if err := counter.Flush(testutil.Ctx()); err != nil {
			t.Fatal(err)
		}
	}

	addLabel("One")
	if n := keptFeatureRows(t, pool, 0); n != 2 {
		t.Fatalf("%d feature use rows with the setting on, want 2 (projects, one person)", n)
	}
	if err := svc.SetFeatureUse(testutil.Ctx(), pool, acme.ID, false); err != nil {
		t.Fatal(err)
	}
	addLabel("Two")
	if n := keptFeatureRows(t, pool, 0); n != 0 {
		t.Fatalf("%d feature use rows with the setting off, want none", n)
	}
	r, err := svc.Report(testutil.Ctx(), "OpenLoc", "ops@openloc.example", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if a := reportedOrg(t, r, acme.ID); a.FeatureUses != nil || a.ActiveUsers != 0 || a.FirstSteps != nil {
		t.Fatalf("acme = uses %v, active %d, first steps %+v; want none", a.FeatureUses, a.ActiveUsers, a.FirstSteps)
	}
}
