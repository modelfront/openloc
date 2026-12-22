package appstore_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/appstore"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/planlimit"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

// A test organization has its limits: its bulk machine words are counted as
// they run, up to its processed words of the month; past its words of the
// month (counted live or in the daily rows) a new file is refused and the
// work waits; a file over its 1 GB is refused. Its organization's plan is not
// touched, and the Usage page shows the month.
func TestIntegrationTestOrgLimits(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := testutil.Ctx()
	store := newFakeStore(t)
	store.papers = nil // a Store that gives no papers holds nobody
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	test, err := auth.EnsureTestOrg(ctx, pool, acme.ID)
	if err != nil {
		t.Fatal(err)
	}
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil)
	since := time.Now().UTC().AddDate(0, 0, -20)
	store.orgs = []storeapi.OrganizationAccess{{ID: strconv.FormatInt(acme.ID, 10), Plan: storeapi.PlanTrial,
		Access: storeapi.Access{State: storeapi.StateTrial, Since: &since,
			Limits: &storeapi.Limits{Period: storeapi.LimitsPerYear, ProcessedWords: 1000, NewHumanWords: 1_000_000, StorageBytes: 1 << 40}}}}
	if err := svc.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}
	usageDay(t, pool, acme.ID, 1, 0, 1500) // past its processed words: Acme runs on a day allowance
	acmeBefore := usagePage(t, router, owner.ID, acme.ID)
	room := func() bool {
		t.Helper()
		_, room, err := planlimit.RoomToday(ctx, svc, test)
		if err != nil {
			t.Fatal(err)
		}
		return room
	}
	usedUp := func(what string) {
		t.Helper()
		err := svc.NewFile(ctx, test, 10)
		if msg, ok := planlimit.Message(err); !ok || !strings.Contains(msg, "used its words for this month") {
			t.Fatalf("a new file past %s: %v", what, err)
		}
		if room() {
			t.Fatalf("room past %s", what)
		}
	}

	day, err := svc.BulkWords(ctx, test)
	if err != nil || day == nil {
		t.Fatalf("allowance %v, err %v; want the month's", day, err)
	}
	if ok, err := day.Take(ctx, 99_999); err != nil || !ok || !room() {
		t.Fatalf("take 99,999: %v %v, room %v", ok, err, room())
	}
	if err := svc.NewFile(ctx, test, 10); err != nil {
		t.Fatalf("a new file under the words of the month: %v", err)
	}
	if ok, err := day.Take(ctx, 1); err != nil || !ok {
		t.Fatalf("take the last word: %v %v", ok, err)
	}
	usedUp("the processed words counted live")

	testutil.Exec(t, pool, `DELETE FROM plan_day_words WHERE tenant_id = $1`, test)
	testutil.Exec(t, pool, `DELETE FROM app_store_usage_daily WHERE tenant_id = $1`, test)
	usageDay(t, pool, test, 0, 9_999, 100_000)
	usedUp("the processed words of the daily rows")

	testutil.Exec(t, pool, `DELETE FROM app_store_usage_daily WHERE tenant_id = $1`, test)
	usageDay(t, pool, test, 0, 10_000, 10_000)
	usedUp("the new human words")
	if day, _ := svc.BulkWords(ctx, test); day == nil {
		t.Fatal("no allowance past the new human words")
	} else if ok, err := day.Take(ctx, 1); err != nil || ok {
		t.Fatalf("take past the new human words: %v %v", ok, err)
	}

	acmeAfter := usagePage(t, router, owner.ID, acme.ID)
	if acmeBefore.Used == nil || acmeBefore.Today == nil || acmeAfter.Used == nil || acmeAfter.Today == nil ||
		acmeAfter.Used.ProcessedWords != acmeBefore.Used.ProcessedWords || *acmeAfter.Today != *acmeBefore.Today {
		t.Fatalf("Acme's plan before %+v %+v, after %+v %+v; want it untouched", acmeBefore.Used, acmeBefore.Today, acmeAfter.Used, acmeAfter.Today)
	}
	if err := svc.NewFile(ctx, acme.ID, 10); err != nil {
		t.Fatalf("the organization's new file: %v", err)
	}

	testutil.Exec(t, pool, `DELETE FROM app_store_usage_daily WHERE tenant_id = $1`, test)
	p := testutil.SeedProject(t, q, test, "P", "en", []string{"de"})
	testutil.Exec(t, pool, `UPDATE files SET size_bytes = $2 WHERE id = $1`, testutil.SeedFile(t, q, p.ID, "big.txt", db.FileFormatTxt).ID, int64(1<<30)-5)
	if err := svc.NewFile(ctx, test, 5); err != nil {
		t.Fatalf("a file that fits in 1 GB: %v", err)
	}
	err = svc.NewFile(ctx, test, 6)
	if msg, ok := planlimit.Message(err); !ok || !strings.Contains(msg, "1 GB") {
		t.Fatalf("a file over 1 GB: %v", err)
	}

	u := usagePage(t, router, owner.ID, test)
	y, m, _ := time.Now().UTC().Date()
	if u.Limits == nil || u.Limits.Period != appstore.PeriodMonth || u.Limits.ProcessedWords != 100_000 || u.Limits.NewHumanWords != 10_000 ||
		u.PeriodStart != time.Date(y, m, 1, 0, 0, 0, 0, time.UTC).Format(time.DateOnly) || u.Today != nil {
		t.Fatalf("usage page = %+v, limits %+v", u, u.Limits)
	}
}

// On a self-hosted server with no Store connection a test organization has
// its limits too: the month's allowance, and a new file refused past its
// words of the month.
func TestIntegrationTestOrgLimits_SelfHosted(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := testutil.Ctx()
	acme := testutil.SeedTenant(t, q, "Acme")
	test, err := auth.EnsureTestOrg(ctx, pool, acme.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}, nil)

	day, err := svc.BulkWords(ctx, test)
	if err != nil || day == nil {
		t.Fatalf("allowance %v, err %v; want the month's", day, err)
	}
	if ok, err := day.Take(ctx, 100_000); err != nil || !ok {
		t.Fatalf("take 100,000: %v %v", ok, err)
	}
	if ok, err := day.Take(ctx, 1); err != nil || ok {
		t.Fatalf("take past the month: %v %v", ok, err)
	}
	err = svc.NewFile(ctx, test, 10)
	if msg, ok := planlimit.Message(err); !ok || !strings.Contains(msg, "used its words for this month") {
		t.Fatalf("a new file past the month: %v", err)
	}
	if day, err := svc.BulkWords(ctx, acme.ID); err != nil || day != nil {
		t.Fatalf("the organization's allowance %v, err %v; want none", day, err)
	}
	if err := svc.NewFile(ctx, acme.ID, 10); err != nil {
		t.Fatalf("the organization's new file: %v", err)
	}
}

// Runs share a test organization's words left of the month: one counted
// day holds 95,000 processed words, and two runs on the next day get 5,000
// between them. A chunk may go past the line, as with the day allowance.
func TestIntegrationTestOrgLimits_RunsShareTheMonth(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := testutil.Ctx()
	acme := testutil.SeedTenant(t, q, "Acme")
	test, err := auth.EnsureTestOrg(ctx, pool, acme.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}, nil)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	testutil.Exec(t, pool, `INSERT INTO app_store_usage_daily (day, tenant_id, processed_words, test) VALUES ('2026-06-14', $1, 95000, true)`, test)
	// Live words of the counted day are in its daily row already.
	testutil.Exec(t, pool, `INSERT INTO plan_day_words (day, tenant_id, words) VALUES ('2026-06-14', $1, 40000)`, test)

	first, err := svc.BulkWordsAt(ctx, test, now)
	if err != nil || first == nil {
		t.Fatalf("first run: %v, err %v", first, err)
	}
	if ok, err := first.Take(ctx, 3_000); err != nil || !ok {
		t.Fatalf("first run takes 3,000: %v %v", ok, err)
	}
	second, err := svc.BulkWordsAt(ctx, test, now)
	if err != nil || second == nil {
		t.Fatalf("second run: %v, err %v", second, err)
	}
	if ok, err := second.Take(ctx, 2_500); err != nil || !ok {
		t.Fatalf("second run takes the 2,000 left (one chunk past the line): %v %v", ok, err)
	}
	for name, run := range map[string]planlimit.DayWords{"first": first, "second": second} {
		if ok, err := run.HasRoom(ctx); err != nil || ok {
			t.Errorf("%s run has room past the month: %v %v", name, ok, err)
		}
		if ok, err := run.Take(ctx, 1); err != nil || ok {
			t.Errorf("%s run takes past the month: %v %v", name, ok, err)
		}
	}
	third, err := svc.BulkWordsAt(ctx, test, now)
	if err != nil || third == nil {
		t.Fatalf("third run: %v, err %v", third, err)
	}
	if ok, err := third.Take(ctx, 1); err != nil || ok {
		t.Errorf("a third run takes past the month: %v %v", ok, err)
	}
	u, err := svc.OrgUsage(ctx, test, now)
	if err != nil || u.Used == nil || u.Used.ProcessedWords != 95_000+5_500 {
		t.Errorf("used = %+v, err %v; want the counted 95,000 and today's 5,500", u.Used, err)
	}
}

// A test organization's run gets exactly the words left of the month: May's
// live words are another month, and no day is counted yet.
func TestIntegrationTestOrgLimits_RunGetsTheMonthLeft(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := testutil.Ctx()
	acme := testutil.SeedTenant(t, q, "Acme")
	test, err := auth.EnsureTestOrg(ctx, pool, acme.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}, nil)
	testutil.Exec(t, pool, `INSERT INTO plan_day_words (day, tenant_id, words) VALUES ('2026-05-20', $1, 50000)`, test)
	now := time.Date(2026, 6, 14, 12, 0, 0, 0, time.UTC)

	first, err := svc.BulkWordsAt(ctx, test, now)
	if err != nil || first == nil {
		t.Fatalf("first run: %v, err %v", first, err)
	}
	if ok, err := first.Take(ctx, 60_000); err != nil || !ok {
		t.Fatalf("first run takes 60,000: %v %v", ok, err)
	}
	next, err := svc.BulkWordsAt(ctx, test, now)
	if err != nil || next == nil {
		t.Fatalf("next run: %v, err %v", next, err)
	}
	if ok, err := next.Take(ctx, 40_000); err != nil || !ok {
		t.Fatalf("next run takes the 40,000 left: %v %v", ok, err)
	}
	if ok, err := next.HasRoom(ctx); err != nil || ok {
		t.Errorf("room past the month: %v %v", ok, err)
	}
	if ok, err := next.Take(ctx, 1); err != nil || ok {
		t.Errorf("take past the month: %v %v", ok, err)
	}
}

// A test organization's daily rows are marked test, and the server's words
// and storage leave them out. The report lists it with its organization,
// after every other organization.
func TestIntegrationTestOrgReport(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := testutil.Ctx()
	acme := testutil.SeedTenant(t, q, "Acme")
	testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	test, err := auth.EnsureTestOrg(ctx, pool, acme.ID)
	if err != nil {
		t.Fatal(err)
	}
	quiet := testutil.SeedTenant(t, q, "Quiet")
	for _, tenantID := range []int64{acme.ID, test} {
		p := testutil.SeedProject(t, q, tenantID, "P", "en", []string{"de"})
		testutil.Exec(t, pool, `UPDATE files SET size_bytes = 7 WHERE id = $1`, testutil.SeedFile(t, q, p.ID, "f.txt", db.FileFormatTxt).ID)
		// A MadCap Flare project zip is storage too; a replaced one is not.
		seedFlareZip(t, pool, tenantID, p.ID, 3, false)
		seedFlareZip(t, pool, tenantID, testutil.SeedProject(t, q, tenantID, "Old", "en", []string{"de"}).ID, 100, true)
	}
	day := reportDay()
	if err := q.RecordAppStoreUsage(ctx, db.RecordAppStoreUsageParams{
		FromAt: pgtype.Timestamptz{Time: day, Valid: true}, ToAt: pgtype.Timestamptz{Time: day.AddDate(0, 0, 1), Valid: true},
	}); err != nil {
		t.Fatal(err)
	}
	var marked int64
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM app_store_usage_daily WHERE test AND tenant_id = $1`, test).Scan(&marked); err != nil || marked != 1 {
		t.Fatalf("test rows of the test organization = %d, err %v; want 1", marked, err)
	}
	testutil.Exec(t, pool, `UPDATE app_store_usage_daily SET processed_words = 5 WHERE tenant_id <> $1`, quiet.ID)

	if w, err := q.SumServerWordsSince(ctx, pgtype.Date{Time: day, Valid: true}); err != nil || w.ProcessedWords != 5 {
		t.Fatalf("server words %+v, err %v; want the organization's 5", w, err)
	}
	if n, err := q.GetServerStorageBytes(ctx); err != nil || n != 10 {
		t.Fatalf("server storage %d, err %v; want the organization's file and zip, 10", n, err)
	}

	operator := testutil.SeedIdentity(t, q, "ops@openloc.example")
	withOps, _ := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}, []string{"ops@openloc.example"})
	r := preview(t, withOps, operator.ID, acme.ID)
	if r.Total.ProcessedWords != 5 || r.Total.StorageBytes != 10 {
		t.Fatalf("server total %+v; want the organization's words and storage only", r.Total)
	}
	acmeID, testID := strconv.FormatInt(acme.ID, 10), strconv.FormatInt(test, 10)
	var got []string
	for _, o := range r.Organizations {
		got = append(got, o.ID+"/"+o.TestOf)
	}
	if want := []string{acmeID + "/", strconv.FormatInt(quiet.ID, 10) + "/", testID + "/" + acmeID}; !slices.Equal(got, want) {
		t.Fatalf("report organizations %v; want %v: Acme, Quiet with no users, then Acme's test organization naming it", got, want)
	}
}
