package appstore_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"openloc/internal/appstore"
	"openloc/internal/planlimit"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

func usagePage(t *testing.T, router chi.Router, userID, tenantID int64) appstore.Usage {
	t.Helper()
	rec := request(t, router, "GET", "/api/org/usage", userID, tenantID, "owner")
	var page struct{ Data appstore.Usage }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &page) != nil {
		t.Fatalf("usage: %d %s", rec.Code, rec.Body)
	}
	return page.Data
}

// On a server we host and share, an organization past the processed words of
// its own plan gets the day's allowance for its bulk machine work: takes pass
// while the day's count is under it, then the work waits. Within the plan's
// words, or with no number for them, there is no allowance at all. Another
// organization is not touched, a vendor organization counts with its client,
// yesterday's count is not today's, and a missing number is the default.
func TestIntegrationDayAllowance_OrganizationOnASharedServer(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	store.papers = nil // a Store that gives no papers holds nobody
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	vendor := testutil.SeedVendorTenant(t, q, acme.ID, "Acme Vendor")
	other := testutil.SeedTenant(t, q, "Other")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil)
	ctx := testutil.Ctx()

	since := time.Now().UTC().AddDate(0, 0, -20)
	limits := func(l storeapi.Limits) {
		t.Helper()
		l.Period = storeapi.LimitsPerYear
		store.orgs = []storeapi.OrganizationAccess{{ID: strconv.FormatInt(acme.ID, 10), Plan: storeapi.PlanTrial,
			Access: storeapi.Access{State: storeapi.StateTrial, Since: &since, Limits: &l}}}
		if err := svc.Heartbeat(ctx); err != nil {
			t.Fatal(err)
		}
	}
	limits(storeapi.Limits{ProcessedWords: 1000, ProcessedWordsPerDayOver: 100})
	usageDay(t, pool, acme.ID, 3, 0, 999)
	usageDay(t, pool, other.ID, 3, 0, 50_000)

	if day, err := svc.BulkWords(ctx, acme.ID); err != nil || day != nil {
		t.Fatalf("within the processed words: allowance %v, err %v; want none", day, err)
	}
	if u := usagePage(t, router, owner.ID, acme.ID); u.Today != nil {
		t.Fatalf("usage page within the processed words shows an allowance: %+v", u.Today)
	}

	usageDay(t, pool, acme.ID, 2, 0, 1) // the plan's words are used
	if day, err := svc.BulkWords(ctx, other.ID); err != nil || day != nil {
		t.Fatalf("an organization with no plan of its own: allowance %v, err %v; want none", day, err)
	}
	// Yesterday's count is not today's.
	testutil.Exec(t, pool, `INSERT INTO plan_day_words (day, tenant_id, words) VALUES ($1::date, $2, 100000)`,
		time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly), acme.ID)
	day, err := svc.BulkWords(ctx, acme.ID)
	if err != nil || day == nil {
		t.Fatalf("past the processed words: allowance %v, err %v; want one", day, err)
	}
	for _, words := range []int64{60, 60} { // 0 and 60 are under 100
		if ok, err := day.Take(ctx, words); err != nil || !ok {
			t.Fatalf("a take under the day's allowance: %v, %v", ok, err)
		}
	}
	if ok, err := day.Take(ctx, 1); err != nil || ok {
		t.Fatalf("a take with the day's allowance used: %v, %v; want refused", ok, err)
	}
	// A vendor organization counts with its client.
	vendorDay, err := svc.BulkWords(ctx, vendor.ID)
	if err != nil || vendorDay == nil {
		t.Fatalf("the vendor organization of a client past its words: allowance %v, err %v", vendorDay, err)
	}
	if ok, err := vendorDay.Take(ctx, 1); err != nil || ok {
		t.Fatalf("the vendor organization of a client whose day is used: %v, %v; want refused", ok, err)
	}
	if u := usagePage(t, router, owner.ID, acme.ID); u.Today == nil || *u.Today != (appstore.DayAllowance{Used: 120, Allowed: 100}) {
		t.Fatalf("usage page today = %+v, want 120 of 100", u.Today)
	}
	// Words that were counted and not processed come back.
	day.GiveBack(ctx, 60)
	if ok, err := day.Take(ctx, 10); err != nil || !ok {
		t.Fatalf("a take after words were given back: %v, %v", ok, err)
	}

	// No number from the Store: the server's default.
	limits(storeapi.Limits{ProcessedWords: 1000})
	if u := usagePage(t, router, owner.ID, acme.ID); u.Today == nil || u.Today.Allowed != appstore.DefaultProcessedWordsPerDayOver {
		t.Fatalf("usage page today with no number = %+v, want the default %d", u.Today, appstore.DefaultProcessedWordsPerDayOver)
	}
	// No number for processed words: no allowance, whatever was used.
	limits(storeapi.Limits{NewHumanWords: 10, ProcessedWordsPerDayOver: 100})
	if day, err := svc.BulkWords(ctx, acme.ID); err != nil || day != nil {
		t.Fatalf("with no number for processed words: allowance %v, err %v; want none", day, err)
	}
}

// Two organizations on a shared server, each past the words of its own plan,
// each have a day of their own: one that used its day up does not stop the
// other, and neither sees the other's words.
func TestIntegrationDayAllowance_EachOrganizationHasItsOwnDay(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	store.papers = nil // a Store that gives no papers holds nobody
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	other := testutil.SeedTenant(t, q, "Other")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil)
	ctx := testutil.Ctx()

	since := time.Now().UTC().AddDate(0, 0, -20)
	for _, tenantID := range []int64{acme.ID, other.ID} {
		store.orgs = append(store.orgs, storeapi.OrganizationAccess{ID: strconv.FormatInt(tenantID, 10), Plan: storeapi.PlanTrial,
			Access: storeapi.Access{State: storeapi.StateTrial, Since: &since,
				Limits: &storeapi.Limits{Period: storeapi.LimitsPerYear, ProcessedWords: 1000, ProcessedWordsPerDayOver: 100}}})
		usageDay(t, pool, tenantID, 2, 0, 1000)
	}
	if err := svc.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}

	acmeDay, err := svc.BulkWords(ctx, acme.ID)
	if err != nil || acmeDay == nil {
		t.Fatalf("Acme past its words: allowance %v, err %v; want one", acmeDay, err)
	}
	if ok, err := acmeDay.Take(ctx, 150); err != nil || !ok {
		t.Fatalf("Acme's first take: %v, %v", ok, err)
	}
	if ok, err := acmeDay.Take(ctx, 1); err != nil || ok {
		t.Fatalf("Acme with its day used: %v, %v; want refused", ok, err)
	}
	otherDay, err := svc.BulkWords(ctx, other.ID)
	if err != nil || otherDay == nil {
		t.Fatalf("the other organization past its words: allowance %v, err %v; want one", otherDay, err)
	}
	if ok, err := otherDay.Take(ctx, 40); err != nil || !ok {
		t.Fatalf("the other organization after Acme used its day: %v, %v; want passed", ok, err)
	}
	for tenantID, want := range map[int64]int{acme.ID: 150, other.ID: 40} {
		if n := testutil.CountRows(t, pool, `SELECT count(*) FROM plan_day_words WHERE tenant_id = $1 AND words = $2`, tenantID, want); n != 1 {
			t.Fatalf("day rows of organization %d with %d words = %d, want 1", tenantID, want, n)
		}
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM plan_day_words`); n != 2 {
		t.Fatalf("day rows = %d, want one per organization", n)
	}
	if u := usagePage(t, router, owner.ID, acme.ID); u.Today == nil || *u.Today != (appstore.DayAllowance{Used: 150, Allowed: 100}) {
		t.Fatalf("Acme's usage page today = %+v, want 150 of 100", u.Today)
	}
	// Words Acme gives back do not reach the other organization's day.
	acmeDay.GiveBack(ctx, 150)
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM plan_day_words WHERE tenant_id = $1 AND words = 40`, other.ID); n != 1 {
		t.Fatalf("the other organization's day changed when Acme gave words back")
	}
}

// On a server that shares no organizations the server's plan counts all its
// organizations together: their words decide whether the plan is past its
// number, and they share one day.
func TestIntegrationDayAllowance_WholeServer(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	acme := testutil.SeedTenant(t, q, "Acme")
	other := testutil.SeedTenant(t, q, "Other")
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil)
	ctx := testutil.Ctx()

	since := time.Now().UTC().AddDate(0, 0, -20)
	store.access = &storeapi.Access{State: storeapi.StateActive, Since: &since,
		Limits: &storeapi.Limits{Period: storeapi.LimitsPerYear, ProcessedWords: 100, ProcessedWordsPerDayOver: 50}}
	if err := svc.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `DELETE FROM app_store_usage_daily`)
	usageDay(t, pool, acme.ID, 2, 0, 60)
	if day, err := svc.BulkWords(ctx, acme.ID); err != nil || day != nil {
		t.Fatalf("the server within its processed words: allowance %v, err %v; want none", day, err)
	}
	usageDay(t, pool, other.ID, 2, 0, 40)

	day, err := svc.BulkWords(ctx, acme.ID)
	if err != nil || day == nil {
		t.Fatalf("the server past its processed words: allowance %v, err %v; want one", day, err)
	}
	if ok, err := day.Take(ctx, 50); err != nil || !ok {
		t.Fatalf("the day's first take: %v, %v", ok, err)
	}
	otherDay, err := svc.BulkWords(ctx, other.ID)
	if err != nil || otherDay == nil {
		t.Fatalf("another organization of the server: allowance %v, err %v", otherDay, err)
	}
	if ok, err := otherDay.Take(ctx, 1); err != nil || ok {
		t.Fatalf("another organization after the server's day is used: %v, %v; want refused", ok, err)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM plan_day_words WHERE tenant_id IS NULL AND words = 50`); n != 1 {
		t.Fatalf("server day rows with 50 words = %d, want 1", n)
	}
}

// A server that never connected to the Store has no allowance: all its work
// runs at once.
func TestIntegrationDayAllowance_NotConnected(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme := testutil.SeedTenant(t, q, "Acme")
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}, nil)
	usageDay(t, pool, acme.ID, 2, 1_000_000, 1_000_000)
	if day, err := svc.BulkWords(testutil.Ctx(), acme.ID); err != nil || day != nil {
		t.Fatalf("allowance %v, err %v; want none", day, err)
	}
}

// A plan has room while today's count is under its allowance. It is each
// organization's own count, of today only, and a higher number from the
// Store gives room again the same day.
func TestIntegrationDayAllowance_HasRoom(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	acme := testutil.SeedTenant(t, q, "Acme")
	other := testutil.SeedTenant(t, q, "Other")
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil)
	ctx := testutil.Ctx()

	since := time.Now().UTC().AddDate(0, 0, -20)
	for _, tenantID := range []int64{acme.ID, other.ID} {
		store.orgs = append(store.orgs, storeapi.OrganizationAccess{ID: strconv.FormatInt(tenantID, 10), Plan: storeapi.PlanTrial,
			Access: storeapi.Access{State: storeapi.StateTrial, Since: &since,
				Limits: &storeapi.Limits{Period: storeapi.LimitsPerYear, ProcessedWords: 1000, ProcessedWordsPerDayOver: 100}}})
		usageDay(t, pool, tenantID, 2, 0, 1000)
	}
	if err := svc.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}
	room := func(tenantID int64) bool {
		t.Helper()
		_, room, err := planlimit.RoomToday(ctx, svc, tenantID)
		if err != nil {
			t.Fatal(err)
		}
		return room
	}
	take := func(tenantID, words int64) {
		t.Helper()
		day, err := svc.BulkWords(ctx, tenantID)
		if err != nil || day == nil {
			t.Fatalf("allowance %v, err %v; want one", day, err)
		}
		if _, err := day.Take(ctx, words); err != nil {
			t.Fatal(err)
		}
	}

	testutil.Exec(t, pool, `INSERT INTO plan_day_words (day, tenant_id, words) VALUES ($1::date, $2, 100000)`,
		time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly), acme.ID)
	if !room(acme.ID) {
		t.Fatal("no room on a day with nothing counted; yesterday's count is not today's")
	}
	take(acme.ID, 99)
	if !room(acme.ID) {
		t.Fatal("no room at 99 of 100")
	}
	take(acme.ID, 1)
	if room(acme.ID) {
		t.Fatal("room at 100 of 100")
	}
	if !room(other.ID) {
		t.Fatal("the other organization has no room after Acme used its own day")
	}

	store.orgs[0].Access.Limits.ProcessedWordsPerDayOver = 500
	if err := svc.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}
	if !room(acme.ID) {
		t.Fatal("no room at 100 of 500, after the Store raised the number")
	}
}
