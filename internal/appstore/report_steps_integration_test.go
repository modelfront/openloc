package appstore_test

import (
	"context"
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

// Each organization carries how many segments it confirmed, language model
// keys it added and invites it sent, on the usage day and in total, its own
// only, from the recorded days. Its first confirmed day is its first day with
// a confirmed segment. An organization with none carries neither count.
func TestIntegrationAppStoreReport_StepCounts(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	alpha, bravo, carol := featureData(t, pool, q)
	// featureData records alpha's days 6 and 3 days before the usage day,
	// with new human words on the second only.
	exec(t, pool, `UPDATE app_store_usage_daily SET segments_confirmed = 1 WHERE tenant_id = $1 AND day = $2`,
		alpha.ID, featureDay.AddDate(0, 0, -6))
	exec(t, pool, `UPDATE app_store_usage_daily SET segments_confirmed = 7, ai_keys_added = 1, invites_sent = 1 WHERE tenant_id = $1 AND day = $2`,
		alpha.ID, featureDay.AddDate(0, 0, -3))
	exec(t, pool, `INSERT INTO app_store_usage_daily (day, tenant_id, segments_confirmed, ai_keys_added, invites_sent)
		VALUES ($1, $2, 2, 1, 1), ($1, $3, 5, 0, 1)`, featureDay, alpha.ID, bravo.ID)

	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL, Hosted: hosted}, nil)
	r, err := svc.Report(testutil.Ctx(), "OpenLoc", "ops@openloc.example", featureNow)
	if err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		name       string
		id         int64
		day, total *storeapi.StepCounts
	}{
		{"alpha", alpha.ID, &storeapi.StepCounts{ConfirmedSegments: 2, AIKeys: 1, Invites: 1}, &storeapi.StepCounts{ConfirmedSegments: 10, AIKeys: 2, Invites: 2}},
		{"bravo", bravo.ID, &storeapi.StepCounts{ConfirmedSegments: 5, Invites: 1}, &storeapi.StepCounts{ConfirmedSegments: 5, Invites: 1}},
		{"carol", carol.ID, nil, nil},
	}
	for _, c := range checks {
		o := reportedOrg(t, r, c.id)
		if !sameSteps(o.StepsLastDay, c.day) || !sameSteps(o.StepsTotal, c.total) {
			t.Errorf("%s steps = day %+v, total %+v; want day %+v, total %+v", c.name, o.StepsLastDay, o.StepsTotal, c.day, c.total)
		}
	}
	if a := reportedOrg(t, r, alpha.ID); a.FirstSteps == nil || a.FirstSteps.ConfirmedSegment != featureDay.AddDate(0, 0, -6).Format(time.DateOnly) {
		t.Errorf("alpha's first confirmed segment = %+v, want the day of its first confirmed segment", a.FirstSteps)
	}
}

func sameSteps(got, want *storeapi.StepCounts) bool {
	if got == nil || want == nil {
		return got == want
	}
	return *got == *want
}

// Each day records the language model keys an organization added and the
// invites it sent that day; a key removed after the day it was recorded
// still counts.
func TestIntegrationAppStoreUsage_KeysAndInvites(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	bravo := testutil.SeedTenant(t, q, "Bravo")
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}, nil)

	day := reportDay()
	noon := day.Add(12 * time.Hour)
	openai := testutil.SeedAIVendorToken(t, q, acme.ID, "openai", "OpenAI", "k1")
	deepl := testutil.SeedAIVendorToken(t, q, acme.ID, "deepl", "DeepL", "k2") // no language model key
	for _, id := range []int64{openai.ID, deepl.ID} {
		if _, err := pool.Exec(context.Background(), `UPDATE ai_vendor_tokens SET created_at = $2 WHERE id = $1`, id, noon); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(context.Background(), `INSERT INTO invites (tenant_id, email, role, invited_by, token, expires_at, created_at)
		VALUES ($1, 'a@acme.example', 'linguist', $2, 'tok-a', now() + interval '7 days', $3),
		       ($1, 'b@acme.example', 'linguist', $2, 'tok-b', now() + interval '7 days', $3)`, acme.ID, owner.ID, noon); err != nil {
		t.Fatal(err)
	}

	if err := svc.RecordUsage(testutil.Ctx(), time.Now()); err != nil {
		t.Fatal(err)
	}
	keysAndInvites := func(tenantID int64) (keys, invites int64) {
		t.Helper()
		if err := pool.QueryRow(context.Background(), `SELECT ai_keys_added, invites_sent FROM app_store_usage_daily WHERE tenant_id = $1 AND day = $2`,
			tenantID, day).Scan(&keys, &invites); err != nil {
			t.Fatal(err)
		}
		return keys, invites
	}
	if keys, invites := keysAndInvites(acme.ID); keys != 1 || invites != 2 {
		t.Fatalf("acme recorded %d keys and %d invites, want 1 and 2", keys, invites)
	}
	if keys, invites := keysAndInvites(bravo.ID); keys != 0 || invites != 0 {
		t.Fatalf("bravo recorded %d keys and %d invites, want none", keys, invites)
	}

	if _, err := pool.Exec(context.Background(), `DELETE FROM ai_vendor_tokens WHERE id = $1`, openai.ID); err != nil {
		t.Fatal(err)
	}
	r, err := svc.Report(testutil.Ctx(), "Acme", "test@test.com", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var steps *storeapi.StepCounts
	for _, o := range r.Organizations {
		if o.ID == strconv.FormatInt(acme.ID, 10) {
			steps = o.StepsTotal
		}
	}
	if steps == nil || steps.AIKeys != 1 || steps.Invites != 2 {
		t.Fatalf("acme's step totals after deleting its key = %+v, want 1 key and 2 invites", steps)
	}
}

// Turning an organization's feature use off zeroes the step counts it
// recorded so far, and the days recorded while it is off keep none; another
// organization keeps its own.
func TestIntegrationAppStoreUsage_StepCountsFollowTheSetting(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme, acmeOwner, bravo, bravoOwner := stepOrgs(t, q)
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, selfHostedCfg, nil)

	day := reportDay()
	exec(t, pool, `INSERT INTO app_store_usage_daily (day, tenant_id, segments_confirmed, ai_keys_added, invites_sent)
		VALUES ($1, $2, 3, 1, 1), ($1, $3, 3, 1, 1)`, day.AddDate(0, 0, -2), acme, bravo)

	if err := svc.SetFeatureUse(testutil.Ctx(), pool, acme, false); err != nil {
		t.Fatal(err)
	}
	if n := steps(t, pool, acme, nil); n != 0 {
		t.Fatalf("acme keeps %d steps after turning feature use off, want 0", n)
	}
	if n := steps(t, pool, bravo, nil); n != 5 {
		t.Fatalf("bravo has %d steps after acme turned off, want 5", n)
	}

	invite(t, pool, acme, acmeOwner, day.Add(12*time.Hour))
	invite(t, pool, bravo, bravoOwner, day.Add(12*time.Hour))
	if err := svc.RecordUsage(testutil.Ctx(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if n := steps(t, pool, acme, nil); n != 0 {
		t.Fatalf("acme recorded %d steps while off, want 0", n)
	}
	if n := steps(t, pool, bravo, nil); n != 6 {
		t.Fatalf("bravo has %d steps after the record, want 6", n)
	}
}

// Turned off and on again before its day is recorded, an organization
// records no steps for the days up to and including the day of the change;
// counting starts with the next full UTC day. Another organization keeps its
// own, and a server the Store shares records them whatever the setting.
func TestIntegrationAppStoreUsage_StepCountsStartTheDayAfterAChange(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme, acmeOwner, bravo, bravoOwner := stepOrgs(t, q)
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, selfHostedCfg, nil)

	// Each run is at noon UTC, so it records the day before; today is the day
	// of the change.
	today := utcToday()
	noon := today.Add(12 * time.Hour)
	day := today.AddDate(0, 0, -1)
	for _, d := range []time.Time{day, today, today.AddDate(0, 0, 1)} {
		invite(t, pool, acme, acmeOwner, d.Add(12*time.Hour))
		invite(t, pool, bravo, bravoOwner, d.Add(12*time.Hour))
	}
	for _, on := range []bool{false, true} {
		if err := svc.SetFeatureUse(testutil.Ctx(), pool, acme, on); err != nil {
			t.Fatal(err)
		}
	}
	exec(t, pool, `UPDATE feature_use_settings SET changed_at = $2 WHERE tenant_id = $1`, acme, today.Add(time.Hour))
	for _, now := range []time.Time{noon, noon.AddDate(0, 0, 1), noon.AddDate(0, 0, 2)} {
		if err := svc.RecordUsage(testutil.Ctx(), now); err != nil {
			t.Fatal(err)
		}
	}
	if n := steps(t, pool, acme, &today); n != 0 {
		t.Fatalf("acme recorded %d steps up to the day it turned off and on, want 0", n)
	}
	if n := steps(t, pool, acme, nil); n != 1 {
		t.Fatalf("acme recorded %d steps in all, want the 1 of the next full day", n)
	}
	if n := steps(t, pool, bravo, nil); n < 3 {
		t.Fatalf("bravo recorded %d steps, want each of its invites", n)
	}

	// The same change on a server the Store shares changes nothing it records.
	next := today.AddDate(0, 0, 2)
	exec(t, pool, `UPDATE feature_use_settings SET send = true, changed_at = $2 WHERE tenant_id = $1`, acme, next.Add(time.Hour))
	invite(t, pool, acme, acmeOwner, next.Add(12*time.Hour))
	_, shared := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL, Hosted: hosted}, nil)
	if err := shared.RecordUsage(testutil.Ctx(), noon.AddDate(0, 0, 3)); err != nil {
		t.Fatal(err)
	}
	if n := steps(t, pool, acme, nil); n != 2 {
		t.Fatalf("acme recorded %d steps in all on a shared server, want 2", n)
	}
}

// Saving the setting it already has is no change: an organization that never
// turned it off keeps no row, and an "on" saved again keeps the time it was
// turned on, so the day's steps still count.
func TestIntegrationAppStoreUsage_SavingTheSameSettingIsNoChange(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme, _, bravo, _ := stepOrgs(t, q)
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, selfHostedCfg, nil)

	if err := svc.SetFeatureUse(testutil.Ctx(), pool, bravo, true); err != nil {
		t.Fatal(err)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM feature_use_settings WHERE tenant_id = $1`, bravo); n != 0 {
		t.Fatalf("an on saved by an organization that never turned it off wrote %d rows, want none", n)
	}

	for _, on := range []bool{false, true} {
		if err := svc.SetFeatureUse(testutil.Ctx(), pool, acme, on); err != nil {
			t.Fatal(err)
		}
	}
	turnedOn := utcToday().AddDate(0, 0, -3)
	exec(t, pool, `UPDATE feature_use_settings SET changed_at = $2 WHERE tenant_id = $1`, acme, turnedOn)
	if err := svc.SetFeatureUse(testutil.Ctx(), pool, acme, true); err != nil {
		t.Fatal(err)
	}
	var changed time.Time
	if err := pool.QueryRow(context.Background(), `SELECT changed_at FROM feature_use_settings WHERE tenant_id = $1`, acme).Scan(&changed); err != nil {
		t.Fatal(err)
	}
	if !changed.Equal(turnedOn) {
		t.Fatalf("an on saved again moved changed_at to %v, want %v", changed, turnedOn)
	}
}

// stepOrgs seeds two organizations, each with an owner.
func stepOrgs(t *testing.T, q db.Querier) (acme, acmeOwner, bravo, bravoOwner int64) {
	t.Helper()
	a := testutil.SeedTenant(t, q, "Acme")
	b := testutil.SeedTenant(t, q, "Bravo")
	return a.ID, testutil.SeedUserWithRole(t, q, a.ID, "owner@acme.example", "pw", "owner").ID,
		b.ID, testutil.SeedUserWithRole(t, q, b.ID, "owner@bravo.example", "pw", "owner").ID
}

func invite(t *testing.T, pool *pgxpool.Pool, tenantID, ownerID int64, on time.Time) {
	t.Helper()
	exec(t, pool, `INSERT INTO invites (tenant_id, email, role, invited_by, token, expires_at, created_at)
		VALUES ($1, $2, 'linguist', $3, $2, now() + interval '7 days', $4)`,
		tenantID, "x"+strconv.FormatInt(on.Unix(), 10)+"@"+strconv.FormatInt(tenantID, 10)+".example", ownerID, on)
}

// steps sums an organization's recorded step counts, up to and including
// until when it is set.
func steps(t *testing.T, pool *pgxpool.Pool, tenantID int64, until *time.Time) (n int64) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), `SELECT COALESCE(sum(segments_confirmed + ai_keys_added + invites_sent), 0)
		FROM app_store_usage_daily WHERE tenant_id = $1 AND ($2::date IS NULL OR day <= $2::date)`, tenantID, until).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func utcToday() time.Time {
	y, m, d := time.Now().UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
