package appstore_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/appstore"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/projectdelete"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

// workFixture is one project of one organization, with segments to translate.
type workFixture struct {
	t        *testing.T
	pool     *pgxpool.Pool
	tenantID int64
	project  db.Project
	fileID   int64
	position int
}

func newWork(t *testing.T, pool *pgxpool.Pool, q db.Querier, tenantID int64, name string) *workFixture {
	t.Helper()
	p := testutil.SeedProject(t, q, tenantID, name, "en", []string{"de"})
	f := testutil.SeedFile(t, q, p.ID, name+".txt", db.FileFormatTxt)
	return &workFixture{t: t, pool: pool, tenantID: tenantID, project: p, fileID: f.ID}
}

// translation adds a segment of words words and its German translation with
// origin and TM match ("" and 0 for none).
func (w *workFixture) translation(source string, words int, origin string, match int) int64 {
	w.t.Helper()
	w.position++
	ctx := context.Background()
	var segID, trID int64
	if err := w.pool.QueryRow(ctx, `INSERT INTO segments (file_id, source_text, position, word_count) VALUES ($1, $2, $3, $4) RETURNING id`,
		w.fileID, source, w.position, words).Scan(&segID); err != nil {
		w.t.Fatal(err)
	}
	if err := w.pool.QueryRow(ctx, `INSERT INTO translations (segment_id, target_language, origin, tm_match_percent)
		VALUES ($1, 'de', NULLIF($2, '')::translation_origin, NULLIF($3, 0)::smallint) RETURNING id`, segID, origin, match).Scan(&trID); err != nil {
		w.t.Fatal(err)
	}
	return trID
}

// history adds a history row of kind at at; mt and ai are engine ids (0: none).
func (w *workFixture) history(trID int64, kind string, at time.Time, mt, ai int64) {
	w.t.Helper()
	if _, err := w.pool.Exec(context.Background(), `INSERT INTO translation_history (translation_id, kind, created_at, tenant_id, mt_engine_id, ai_engine_id)
		VALUES ($1, $2::translation_history_kind, $3, $4, NULLIF($5, 0), NULLIF($6, 0))`, trID, kind, at, w.tenantID, mt, ai); err != nil {
		w.t.Fatal(err)
	}
}

// confirm adds a confirm row of kind ("human" or "approved") by user by at at,
// with details as JSON ("" for none).
func (w *workFixture) confirm(trID int64, kind string, at time.Time, by int64, details string) {
	w.t.Helper()
	if details == "" {
		details = "{}"
	}
	if _, err := w.pool.Exec(context.Background(), `INSERT INTO translation_history (translation_id, kind, created_at, tenant_id, created_by, details)
		VALUES ($1, $2::translation_history_kind, $3, $4, $5, $6::jsonb)`, trID, kind, at, w.tenantID, by, details); err != nil {
		w.t.Fatal(err)
	}
}

func portalText(t *testing.T, q db.Querier, pool *pgxpool.Pool, tenantID int64, words int32, engine *string, at time.Time) {
	t.Helper()
	if err := q.InsertPortalTextUsage(context.Background(), db.InsertPortalTextUsageParams{TenantID: tenantID,
		SourceLanguage: "en", TargetLanguage: "de", Words: words, Characters: words * 5, Segments: 1, Engine: engine}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE portal_text_usage SET created_at = $1 WHERE id = (SELECT max(id) FROM portal_text_usage)`, at); err != nil {
		t.Fatal(err)
	}
}

func dayRow(t *testing.T, pool *pgxpool.Pool, tenantID int64, day time.Time) storeapi.Usage {
	t.Helper()
	var u storeapi.Usage
	err := pool.QueryRow(context.Background(), `SELECT words_exact, words_fuzzy, words_repetitions, words_no_match,
		new_human_words, processed_words, mt_words, ai_words, storage_bytes
		FROM app_store_usage_daily WHERE tenant_id = $1 AND day = $2::date`, tenantID, day.Format(time.DateOnly)).Scan(
		&u.WordsExact, &u.WordsFuzzy, &u.WordsRepetitions, &u.WordsNoMatch, &u.NewHumanWords, &u.ProcessedWords,
		&u.MTWords, &u.AIWords, &u.StorageBytes)
	if err != nil {
		t.Fatalf("usage row of tenant %d on %s: %v", tenantID, day.Format(time.DateOnly), err)
	}
	return u
}

func preview(t *testing.T, router chi.Router, userID, tenantID int64) storeapi.Report {
	t.Helper()
	rec := request(t, router, "GET", "/api/platform/app-store/report", userID, tenantID, "owner")
	var out struct{ Data storeapi.Report }
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("report preview: %d %s", rec.Code, rec.Body)
	}
	return out.Data
}

// reportDay is the day the report counts now.
func reportDay() time.Time { return appstore.ReportDay(time.Now()) }

// The report day's words land in one band each by the translation's origin and
// match, a repeated source in repetitions, MT and AI words on their own, and
// portal texts as no-match words; all of them are processed words. Work of
// another day, of a translation first handled before, and of the demo
// organization stays out; a second run on the same day changes nothing.
func TestIntegrationAppStoreUsage_DailyWords(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme := testutil.SeedTenant(t, q, "Acme")
	demo := testutil.SeedTenant(t, q, "Playground")
	if _, err := pool.Exec(context.Background(), `UPDATE tenants SET kind = 'demo' WHERE id = $1`, demo.ID); err != nil {
		t.Fatal(err)
	}
	mt := testutil.SeedMTEngine(t, q, acme.ID, "MT", "mock").ID
	ai := testutil.SeedAIEngine(t, q, acme.ID, "AI", "mt").ID
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}, nil)

	day := reportDay()
	noon := day.Add(12 * time.Hour)
	w := newWork(t, pool, q, acme.ID, "Docs")
	w.history(w.translation("Hello", 3, "tm", 101), "tm", noon, 0, 0)
	w.history(w.translation("World", 5, "tm", 100), "tm", noon, 0, 0)
	w.history(w.translation("Fuzzy high", 7, "tm", 90), "tm", noon, 0, 0)
	w.history(w.translation("Fuzzy low", 11, "tm", 70), "tm", noon, 0, 0)
	w.history(w.translation("Weak match", 13, "tm", 50), "tm", noon, 0, 0)
	machine := w.translation("Machine", 17, "mt", 0)
	w.history(machine, "mt", noon, mt, 0)
	w.history(machine, "human", noon.Add(time.Hour), 0, 0)
	w.history(w.translation("Hello", 3, "tm", 101), "tm", noon, 0, 0)    // a repetition
	w.history(w.translation("Assisted", 19, "mt", 0), "mt", noon, 0, ai) // an AI engine as MT: AI words, not MT
	w.history(w.translation("", 2, "", 0), "human", noon, 0, 0)          // empty sources never repeat
	w.history(w.translation("", 2, "", 0), "human", noon, 0, 0)
	older := w.translation("Older", 23, "", 0)
	w.history(older, "human", noon.AddDate(0, 0, -3), 0, 0) // first handled earlier
	w.history(older, "mt", noon, mt, 0)
	w.history(w.translation("Later", 41, "", 0), "human", day.AddDate(0, 0, 1).Add(time.Minute), 0, 0)
	mtKind, aiKind := "mt", "ai"
	portalText(t, q, pool, acme.ID, 29, &mtKind, noon)
	portalText(t, q, pool, acme.ID, 31, &aiKind, noon)
	portalText(t, q, pool, acme.ID, 37, nil, noon)
	dw := newWork(t, pool, q, demo.ID, "Demo")
	dw.history(dw.translation("Demo", 43, "", 0), "human", noon, 0, 0)

	if err := svc.RecordUsage(testutil.Ctx(), time.Now()); err != nil {
		t.Fatal(err)
	}
	noMatch := int64(17 + 19 + 2 + 2 + 29 + 31 + 37)
	want := storeapi.Usage{WordsExact: 3 + 5, WordsFuzzy: 7 + 11 + 13, WordsRepetitions: 3, WordsNoMatch: noMatch,
		ProcessedWords: 3 + 5 + 7 + 11 + 13 + 3 + noMatch, MTWords: 17 + 23 + 29, AIWords: 19 + 31}
	if got := dayRow(t, pool, acme.ID, day); got != want {
		t.Fatalf("report day words:\n got %+v\nwant %+v", got, want)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM app_store_usage_daily`); n != 1 {
		t.Fatalf("usage rows = %d, want only Acme on the report day (not the demo organization, not a later day)", n)
	}

	// A late row for the report day: the day is recorded, so a second run keeps it.
	w.history(w.translation("Late", 47, "", 0), "human", noon, 0, 0)
	if err := svc.RecordUsage(testutil.Ctx(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := dayRow(t, pool, acme.ID, day); got != want {
		t.Fatalf("after a second run: %+v, want %+v unchanged", got, want)
	}
}

// New human words are the no-match words a person confirms for the first
// time that day, once per translation and source text. A TM match, the
// assistant, a step hand-off, a view cancel, a system row, an earlier confirm
// and a repetition add none. Confirmed segments count each first confirm of the
// day, repetitions and TM matches too. Storage is the size of the files of
// live projects.
func TestIntegrationAppStoreUsage_NewHumanWordsAndStorage(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme := testutil.SeedTenant(t, q, "Acme")
	user := testutil.SeedUserWithRole(t, q, acme.ID, "pm@acme.example", "pw", "project_manager")
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}, nil)

	day := reportDay()
	noon := day.Add(12 * time.Hour)
	w := newWork(t, pool, q, acme.ID, "Docs")
	edited := w.translation("Edited", 3, "mt", 0)
	w.confirm(edited, "human", noon, user.ID, "")
	w.confirm(edited, "approved", noon.Add(time.Hour), user.ID, "") // a second confirm: once
	w.confirm(w.translation("Approved", 5, "", 0), "approved", noon, user.ID, "")
	w.confirm(w.translation("Edited", 3, "mt", 0), "human", noon, user.ID, "")   // a repetition
	w.confirm(w.translation("Matched", 7, "tm", 80), "human", noon, user.ID, "") // a TM match
	w.confirm(w.translation("Assistant", 11, "mt", 0), "approved", noon, user.ID, `{"confirmed_via": "assistant"}`)
	w.confirm(w.translation("Hand-off", 13, "mt", 0), "human", noon, user.ID, `{"source": "step_handoff"}`)
	const viewCancel = `{"source": "filtered_view_cancel"}`
	w.confirm(w.translation("View cancelled", 23, "mt", 0), "human", noon, user.ID, viewCancel)
	later := w.translation("Confirmed after a view cancel", 29, "mt", 0)
	w.confirm(later, "human", noon.AddDate(0, 0, -1), user.ID, viewCancel)
	w.confirm(later, "approved", noon, user.ID, "")
	w.history(w.translation("System", 17, "mt", 0), "human", noon, 0, 0)
	before := w.translation("Before", 19, "mt", 0)
	w.confirm(before, "human", noon.AddDate(0, 0, -2), user.ID, "")
	w.confirm(before, "approved", noon, user.ID, "")
	if _, err := pool.Exec(context.Background(), `UPDATE files SET size_bytes = 1000 WHERE id = $1`, w.fileID); err != nil {
		t.Fatal(err)
	}
	dropped := newWork(t, pool, q, acme.ID, "Dropped")
	if _, err := pool.Exec(context.Background(), `UPDATE files SET size_bytes = 500 WHERE id = $1`, dropped.fileID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE projects SET deleted_at = now() WHERE id = $1`, dropped.project.ID); err != nil {
		t.Fatal(err)
	}

	if err := svc.RecordUsage(testutil.Ctx(), time.Now()); err != nil {
		t.Fatal(err)
	}
	got := dayRow(t, pool, acme.ID, day)
	if got.NewHumanWords != 3+5+29 || got.StorageBytes != 1000 {
		t.Fatalf("new human words %d, storage %d; want 37 and 1000", got.NewHumanWords, got.StorageBytes)
	}
	// Confirmed segments: Edited, Approved, the repetition, the TM match and
	// the one confirmed after a view cancel, each once; not the assistant's,
	// the hand-off, the view cancel, the system row or Before, which a person
	// confirmed two days earlier.
	if n := testutil.CountRows(t, pool, `SELECT segments_confirmed FROM app_store_usage_daily WHERE tenant_id = $1 AND day = $2`, acme.ID, day); n != 5 {
		t.Fatalf("segments confirmed %d, want 5", n)
	}
}

// Days the server missed are recorded on the next run, each on its own day.
func TestIntegrationAppStoreUsage_MissedDaysCaughtUp(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme := testutil.SeedTenant(t, q, "Acme")
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}, nil)
	last := reportDay().AddDate(0, 0, -3)
	if _, err := pool.Exec(context.Background(), `INSERT INTO app_store_usage_daily (day, tenant_id, words_no_match) VALUES ($1::date, $2, 1)`,
		last.Format(time.DateOnly), acme.ID); err != nil {
		t.Fatal(err)
	}
	w := newWork(t, pool, q, acme.ID, "Docs")
	w.history(w.translation("Three days ago", 5, "", 0), "human", last.AddDate(0, 0, 1).Add(time.Hour), 0, 0)
	w.history(w.translation("Two days ago", 7, "", 0), "human", last.AddDate(0, 0, 2).Add(time.Hour), 0, 0)

	if err := svc.RecordUsage(testutil.Ctx(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := dayRow(t, pool, acme.ID, last.AddDate(0, 0, 1)); got.WordsNoMatch != 5 {
		t.Fatalf("three days ago: %+v, want 5 no-match words", got)
	}
	if got := dayRow(t, pool, acme.ID, last.AddDate(0, 0, 2)); got.WordsNoMatch != 7 {
		t.Fatalf("two days ago: %+v, want 7 no-match words", got)
	}
}

// Purging a deleted project removes its translations and history, but the
// words already counted stay in the totals.
func TestIntegrationAppStoreUsage_TotalsKeepPurgedProjects(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}, nil)
	w := newWork(t, pool, q, acme.ID, "Docs")
	w.history(w.translation("Hello", 5, "", 0), "human", reportDay().Add(time.Hour), 0, 0)
	if err := svc.RecordUsage(testutil.Ctx(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if r := preview(t, router, owner.ID, acme.ID); r.Total.WordsNoMatch != 5 || r.Organizations[0].Total.WordsNoMatch != 5 {
		t.Fatalf("before the purge: server %+v, organization %+v", r.Total, r.Organizations[0].Total)
	}

	if _, err := pool.Exec(context.Background(), `UPDATE projects SET deleted_at = now() WHERE id = $1`, w.project.ID); err != nil {
		t.Fatal(err)
	}
	if err := projectdelete.New(pool, nil).Purge(testutil.Ctx(), acme.ID, w.project.ID); err != nil {
		t.Fatal(err)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM translation_history WHERE tenant_id = $1`, acme.ID); n != 0 {
		t.Fatalf("history rows after the purge = %d, want 0", n)
	}
	r := preview(t, router, owner.ID, acme.ID)
	if r.Total.WordsNoMatch != 5 || r.LastDay.WordsNoMatch != 5 || r.Organizations[0].Total.WordsNoMatch != 5 || r.Total.Projects != 0 {
		t.Fatalf("after the purge: server total %+v, last day %+v, organization %+v", r.Total, r.LastDay, r.Organizations[0].Total)
	}
}

// The report lists approved customer organizations only, most users first.
// It counts active memberships of active users; the server's users are
// counted once each, members of vendor organizations included, and never
// the demo organization's. A name never carries an email address.
func TestIntegrationAppStoreUsage_ListedOrganizations(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	acme := testutil.SeedTenant(t, q, "Acme")
	testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	shared := testutil.SeedUserWithRole(t, q, acme.ID, "pm@acme.example", "pw", "project_manager")
	disabled := testutil.SeedUserWithRole(t, q, acme.ID, "gone@acme.example", "pw", "linguist")
	exec(`UPDATE memberships SET disabled_at = now() WHERE user_id = $1`, disabled.ID)
	inactive := testutil.SeedUserWithRole(t, q, acme.ID, "off@acme.example", "pw", "linguist")
	exec(`UPDATE users SET is_active = false WHERE id = $1`, inactive.ID)

	named := testutil.SeedTenant(t, q, "Team of jane@solo.example")
	testutil.SeedUserWithRole(t, q, named.ID, "jane@solo.example", "pw", "owner")

	vendor := testutil.SeedVendorTenant(t, q, acme.ID, "Vendor")
	testutil.SeedMembership(t, q, shared.ID, vendor.ID, "linguist")
	testutil.SeedUserWithRole(t, q, vendor.ID, "translator@vendor.example", "pw", "linguist")

	demo := testutil.SeedTenant(t, q, "Playground")
	exec(`UPDATE tenants SET kind = 'demo' WHERE id = $1`, demo.ID)
	testutil.SeedUserWithRole(t, q, demo.ID, "made-up@playground.example", "pw", "linguist")
	pending := testutil.SeedTenant(t, q, "Pending")
	exec(`UPDATE tenants SET status = 'pending' WHERE id = $1`, pending.ID)
	testutil.SeedUserWithRole(t, q, pending.ID, "signup@pending.example", "pw", "owner")

	tm := testutil.SeedTM(t, q, acme.ID, "Main")
	testutil.SeedTMEntry(t, q, tm.ID, "en", "de", "One", "Eins")
	testutil.SeedTMEntry(t, q, tm.ID, "en", "de", "Two", "Zwei")
	exec(`UPDATE translation_memory SET status = 'pending' WHERE id = (SELECT max(id) FROM translation_memory)`)
	gone := testutil.SeedTM(t, q, acme.ID, "Gone")
	testutil.SeedTMEntry(t, q, gone.ID, "en", "de", "Three", "Drei")
	exec(`UPDATE tm_collections SET deleted_at = now() WHERE id = $1`, gone.ID)
	newWork(t, pool, q, acme.ID, "Live")
	dropped := newWork(t, pool, q, acme.ID, "Dropped")
	exec(`UPDATE projects SET deleted_at = now() WHERE id = $1`, dropped.project.ID)

	// Read as a platform admin with no membership, who sees every organization.
	operator := testutil.SeedIdentity(t, q, "ops@openloc.example")
	router, _ := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}, []string{"ops@openloc.example"})
	r := preview(t, router, operator.ID, acme.ID)

	if r.OrganizationCount != 2 || len(r.Organizations) != 2 {
		t.Fatalf("organizations = %d listed of %d: %+v, want Acme and the named one", len(r.Organizations), r.OrganizationCount, r.Organizations)
	}
	a, n := r.Organizations[0], r.Organizations[1]
	if a.ID != fmt.Sprint(acme.ID) || a.Name != "Acme" || n.Name != "Team of solo.example" {
		t.Fatalf("organizations = %+v, %+v", a, n)
	}
	wantAcme := storeapi.Usage{Users: 2, EmailDomains: 1, Memories: 1, MemoryEntries: 1, Projects: 1, Files: 1}
	if *a.Total != wantAcme {
		t.Fatalf("Acme total = %+v, want %+v", *a.Total, wantAcme)
	}
	// Users: owner, pm (also a vendor member), jane, the vendor's translator.
	if r.Total.Users != 4 || r.Total.Memories != 1 || r.Total.Projects != 1 || r.Total.Files != 1 {
		t.Fatalf("server: total %+v", *r.Total)
	}
	// acme.example, solo.example and vendor.example: a number, never a list.
	if r.Total.EmailDomains != 3 {
		t.Fatalf("server email domains = %d, want 3", r.Total.EmailDomains)
	}
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "acme.example") {
		t.Fatalf("the report carries an address or a domain: %s", raw)
	}
	if r.UsageDay != reportDay().Format(time.DateOnly) {
		t.Fatalf("usage_day = %q, want the report day", r.UsageDay)
	}
}

// The preview is for instance admins. A platform admin sees the first 5
// organizations with the real count. The preview writes no usage, and the
// status does not carry it.
func TestIntegrationAppStoreUsage_PreviewListsFiveToPlatformAdmin(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	operator := testutil.SeedUserWithRole(t, q, acme.ID, "ops@openloc.example", "pw", "admin")
	for i := range 6 {
		testutil.SeedTenant(t, q, fmt.Sprintf("Org %d", i))
	}
	w := newWork(t, pool, q, acme.ID, "Docs")
	w.history(w.translation("Hello", 5, "", 0), "human", reportDay().Add(time.Hour), 0, 0)
	cfg := appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}

	withOps, _ := apptest.NewTestRouterWithAppStore(t, pool, cfg, []string{"ops@openloc.example"})
	if rec := request(t, withOps, "GET", "/api/platform/app-store/report", owner.ID, acme.ID, "owner"); rec.Code != 403 {
		t.Fatalf("owner with platform admins configured: %d, want 403", rec.Code)
	}
	if rec := request(t, withOps, "GET", "/api/platform/app-store/report", operator.ID, acme.ID, "admin"); rec.Code != 200 {
		t.Fatalf("platform admin: %d %s", rec.Code, rec.Body)
	}

	r := preview(t, withOps, operator.ID, acme.ID)
	if len(r.Organizations) != 5 || r.OrganizationCount != 7 || r.Organizations[0].Name != "Acme" {
		t.Fatalf("preview lists %d of %d, first %+v; want 5 of 7, Acme first", len(r.Organizations), r.OrganizationCount, r.Organizations[0])
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM app_store_usage_daily`); n != 0 {
		t.Fatalf("usage rows after a preview = %d, want 0", n)
	}
	rec := request(t, withOps, "GET", "/api/platform/app-store", operator.ID, acme.ID, "admin")
	if rec.Code != 200 || strings.Contains(rec.Body.String(), `"report"`) {
		t.Fatalf("status: %d %s; want no report in it", rec.Code, rec.Body)
	}
}

// A day is recorded and reported only once it has been over for an hour: a
// transaction that starts just before midnight still lands in its day.
func TestIntegrationAppStoreUsage_DaySettlesForAnHour(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme := testutil.SeedTenant(t, q, "Acme")
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}, nil)
	d := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	w := newWork(t, pool, q, acme.ID, "Docs")
	w.history(w.translation("Late night", 9, "", 0), "human", d.Add(23*time.Hour+59*time.Minute), 0, 0)

	early := d.AddDate(0, 0, 1).Add(30 * time.Minute)
	if err := svc.RecordUsage(testutil.Ctx(), early); err != nil {
		t.Fatal(err)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM app_store_usage_daily WHERE day = $1::date`, d.Format(time.DateOnly)); n != 0 {
		t.Fatalf("usage rows of June 10 at 00:30 = %d, want none: the day is not settled", n)
	}
	r, err := svc.Report(testutil.Ctx(), "Acme", "test@test.com", early)
	if err != nil || r.UsageDay != "2026-06-09" {
		t.Fatalf("usage day at 00:30 = %q, %v; want 2026-06-09", r.UsageDay, err)
	}

	settled := d.AddDate(0, 0, 1).Add(time.Hour)
	if err := svc.RecordUsage(testutil.Ctx(), settled); err != nil {
		t.Fatal(err)
	}
	if got := dayRow(t, pool, acme.ID, d); got.WordsNoMatch != 9 {
		t.Fatalf("day at 01:00: %+v, want 9 no-match words", got)
	}
	r, err = svc.Report(testutil.Ctx(), "Acme", "test@test.com", settled)
	if err != nil || r.UsageDay != "2026-06-10" || r.LastDay.WordsNoMatch != 9 {
		t.Fatalf("report at 01:00: day %q, last day %+v, %v; want 2026-06-10 with 9 no-match words", r.UsageDay, r.LastDay, err)
	}
}

// The heartbeat records the report day's words before it builds the report,
// so the report it sends carries them.
func TestIntegrationAppStoreUsage_HeartbeatSendsTheDaysWords(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL}, nil)
	connectThroughStore(t, router, store, owner.ID, acme.ID)
	w := newWork(t, pool, q, acme.ID, "Docs")
	w.history(w.translation("Hello", 5, "", 0), "human", reportDay().Add(time.Hour), 0, 0)

	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	if len(store.reports) != 1 {
		t.Fatalf("reports = %d, want 1", len(store.reports))
	}
	r := store.reports[0].Report
	if r.LastDay == nil || r.LastDay.WordsNoMatch != 5 || len(r.Organizations) != 1 || r.Organizations[0].Total.WordsNoMatch != 5 {
		t.Fatalf("sent report: last day %+v, organizations %+v; want 5 no-match words in both", r.LastDay, r.Organizations)
	}
}
