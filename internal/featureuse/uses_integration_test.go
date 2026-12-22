package featureuse_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/featureuse"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// Opening pages and moving between segments makes a person active and is no
// use of any feature: the New project page reads the memories, MT routers,
// QA profiles and workflows, and a segment reads its matches and terms.
// What the person then does counts once, under its own feature.
func TestIntegrationFeatureUse_OnlyActionsAreUses(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, _, counter := newCounting(t, pool, hosted)
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	p := testutil.SeedProject(t, q, acme.ID, "Brochure", "en", []string{"de"})
	f := testutil.SeedFile(t, q, p.ID, "a.txt", db.FileFormatTxt)
	seg := testutil.SeedSegment(t, q, f.ID, "Hello", 0)
	tr := testutil.SeedTranslation(t, q, seg.ID, "de", db.TranslationStatusNeedsReview)
	if _, err := pool.Exec(testutil.Ctx(), `UPDATE translations SET active_text = 'Hallo' WHERE id = $1`, tr.ID); err != nil {
		t.Fatal(err)
	}
	job := testutil.SeedJob(t, q, f.ID, "de")
	tm := testutil.SeedTM(t, q, acme.ID, "Memory")

	type request struct {
		method, path string
		body         any
	}
	do := func(calls []request) {
		t.Helper()
		for _, c := range calls {
			if code := testutil.DoRequestWithRole(t, router, c.method, c.path, c.body, owner.ID, acme.ID, "owner").Code; code < 200 || code > 299 {
				t.Fatalf("%s %s: %d, want a success", c.method, c.path, code)
			}
		}
		flush(t, counter)
	}

	do([]request{
		{"GET", "/api/projects/", nil},
		{"GET", "/api/tms/", nil},
		{"GET", "/api/tm-profiles/", nil},
		{"GET", "/api/mt-routers/", nil},
		{"GET", "/api/qa-profiles/", nil},
		{"GET", "/api/workflows/", nil},
		{"GET", "/api/terminology/", nil},
		{"GET", "/api/ai/engines/", nil},
		{"GET", fmt.Sprintf("/api/jobs/%d/mt-preview?source_text=Hello&translation_id=%d", job.ID, tr.ID), nil},
		{"GET", fmt.Sprintf("/api/translations/%d/step-statuses", tr.ID), nil},
		{"GET", fmt.Sprintf("/api/translations/%d/history", tr.ID), nil},
		{"POST", fmt.Sprintf("/api/translations/%d/qa", tr.ID), nil},
		{"PUT", fmt.Sprintf("/api/projects/%d/labels", p.ID), map[string]any{"labels": []any{}}},
	})
	if got := uses(t, pool, acme.ID); len(got) != 0 {
		t.Fatalf("opening pages wrote uses %v, want none", got)
	}
	if n := activeRows(t, pool, acme.ID); n != 1 {
		t.Fatalf("%d active people after opening pages, want 1", n)
	}

	do([]request{
		{"POST", fmt.Sprintf("/api/jobs/%d/translations/confirm", job.ID), map[string]any{"translation_ids": []int64{tr.ID}}},
		{"GET", fmt.Sprintf("/api/tms/%d/conflicts/export", tm.ID), nil},
		{"POST", "/api/labels/", map[string]any{"name": "Team"}},
	})
	want := map[string]int64{featureuse.Editor: 1, featureuse.TM: 1, featureuse.Projects: 1}
	if got := uses(t, pool, acme.ID); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("uses = %v, want %v", got, want)
	}
}

// A run started over HTTP counts once, as the run and not as the call that
// starts it.
func TestIntegrationFeatureUse_RunStartedByAPersonCountsOnce(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, _, counter := newCounting(t, pool, hosted, apptest.SetupTMSearch(t, pool).Wire)
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	p := testutil.SeedProject(t, q, acme.ID, "Brochure", "en", []string{"de"})
	tm := testutil.SeedTM(t, q, acme.ID, "Memory")
	testutil.SeedTMEntry(t, q, tm.ID, "en", "de", "Hello", "Hallo")
	if _, err := q.CreateSettingsTMAssignment(testutil.Ctx(), db.CreateSettingsTMAssignmentParams{
		SettingsProfileID: p.SettingsProfileID, TmID: tm.ID, Mode: "read_write", Priority: 1,
	}); err != nil {
		t.Fatal(err)
	}
	engine := testutil.SeedMTEngine(t, q, acme.ID, "Mock", "mock")
	testutil.SeedMTRouterForProfile(t, q, acme.ID, p.SettingsProfileID, &engine.ID, nil)
	f := testutil.SeedFile(t, q, p.ID, "a.txt", db.FileFormatTxt)
	for i, source := range []string{"Hello", "Open the file"} {
		testutil.SeedTranslation(t, q, testutil.SeedSegment(t, q, f.ID, source, int32(i)).ID, "de", db.TranslationStatusNeedsReview)
	}
	job := testutil.SeedJob(t, q, f.ID, "de")

	want := map[string]int64{}
	for _, run := range []struct{ call, feature string }{{"tm-apply", featureuse.TM}, {"mt-apply", featureuse.MT}} {
		rec := testutil.DoRequestWithRole(t, router, "POST", fmt.Sprintf("/api/jobs/%d/%s", job.ID, run.call), nil, owner.ID, acme.ID, "owner")
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", run.call, rec.Code, rec.Body)
		}
		flush(t, counter)
		want[run.feature] = 1
		if got := uses(t, pool, acme.ID); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("after %s: uses = %v, want %v", run.call, got, want)
		}
	}
}

// Apply TM on a long selection goes in parts: the run of a later part is no
// use, so the click counts once.
func TestIntegrationFeatureUse_RunInPartsCountsOnce(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, _, counter := newCounting(t, pool, hosted, apptest.SetupTMSearch(t, pool).Wire)
	o := newOwned(t, q, "Acme")
	p := testutil.SeedProject(t, q, o.tenantID, "Brochure", "en", []string{"de"})
	tm := testutil.SeedTM(t, q, o.tenantID, "Memory")
	testutil.SeedTMEntry(t, q, tm.ID, "en", "de", "Hello", "Hallo")
	testutil.SeedTMEntry(t, q, tm.ID, "en", "de", "Goodbye", "Tschüss")
	if _, err := q.CreateSettingsTMAssignment(testutil.Ctx(), db.CreateSettingsTMAssignmentParams{
		SettingsProfileID: p.SettingsProfileID, TmID: tm.ID, Mode: "read_write", Priority: 1,
	}); err != nil {
		t.Fatal(err)
	}
	f := testutil.SeedFile(t, q, p.ID, "a.txt", db.FileFormatTxt)
	var ids []int64
	for i, source := range []string{"Hello", "Goodbye"} {
		ids = append(ids, testutil.SeedTranslation(t, q, testutil.SeedSegment(t, q, f.ID, source, int32(i)).ID, "de", db.TranslationStatusNeedsReview).ID)
	}
	job := testutil.SeedJob(t, q, f.ID, "de")
	auth := testutil.AuthHeaderWithRole(o.ownerID, o.tenantID, "owner")
	for i, id := range ids {
		req := httptest.NewRequest("POST", fmt.Sprintf("/api/jobs/%d/tm-apply", job.ID), strings.NewReader(fmt.Sprintf(`{"translation_ids":[%d]}`, id)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", auth)
		if i > 0 {
			req.Header.Set(featureuse.PartHeader, featureuse.PartContinued)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("part %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	var filled int
	if err := pool.QueryRow(testutil.Ctx(), `SELECT count(*) FROM translations WHERE id = ANY($1) AND origin = 'tm'`, ids).Scan(&filled); err != nil {
		t.Fatal(err)
	}
	if filled != 2 {
		t.Fatalf("%d segments filled from the TM, want both", filled)
	}
	wantUses(t, pool, counter, o.tenantID, map[string]int64{featureuse.TM: 1})
}

// Every call the lists name is a route of the router, so a renamed route
// cannot leave its list unseen.
func TestIntegrationFeatureUse_ListedCallsAreRoutes(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, _, _ := apptest.NewTestRouterWithFeatureUse(t, pool, hosted)
	routes := map[string]bool{}
	if err := chi.Walk(router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		routes[method+" "+strings.TrimSuffix(route, "/")] = true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, call := range featureuse.ListedCalls() {
		if !routes[call] {
			t.Errorf("listed call %q is no route of the router", call)
		}
	}
}

// owned is an organization with its owner, for the tests below.
type owned struct {
	tenantID, ownerID int64
}

func newOwned(t *testing.T, q db.Querier, name string) owned {
	t.Helper()
	tenant := testutil.SeedTenant(t, q, name)
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@"+strings.ToLower(name)+".example", "pw", "owner")
	return owned{tenant.ID, owner.ID}
}

// do sends a call as the owner and fails on anything but a success.
func (o owned) do(t *testing.T, router http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, router, method, path, body, o.ownerID, o.tenantID, "owner")
	if rec.Code < 200 || rec.Code > 299 {
		t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
	}
	return rec
}

func wantUses(t *testing.T, pool *pgxpool.Pool, counter *featureuse.Counter, tenantID int64, want map[string]int64) {
	t.Helper()
	flush(t, counter)
	if got := uses(t, pool, tenantID); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("uses = %v, want %v", got, want)
	}
}

// A TM match or an MT suggestion the person inserts in the editor is a use
// of TM or MT; the lookups the editor makes on its own are not.
func TestIntegrationFeatureUse_InsertedSuggestionsAreUses(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, _, counter := newCounting(t, pool, hosted, apptest.SetupTMSearch(t, pool).Wire)
	o := newOwned(t, q, "Acme")
	p := testutil.SeedProject(t, q, o.tenantID, "Brochure", "en", []string{"de"})
	tm := testutil.SeedTM(t, q, o.tenantID, "Memory")
	testutil.SeedTMEntry(t, q, tm.ID, "en", "de", "Hello", "Hallo")
	if _, err := q.CreateSettingsTMAssignment(testutil.Ctx(), db.CreateSettingsTMAssignmentParams{
		SettingsProfileID: p.SettingsProfileID, TmID: tm.ID, Mode: "read_write", Priority: 1,
	}); err != nil {
		t.Fatal(err)
	}
	engine := testutil.SeedMTEngine(t, q, o.tenantID, "Mock", "mock")
	testutil.SeedMTRouterForProfile(t, q, o.tenantID, p.SettingsProfileID, &engine.ID, nil)
	f := testutil.SeedFile(t, q, p.ID, "a.txt", db.FileFormatTxt)
	tr := testutil.SeedTranslation(t, q, testutil.SeedSegment(t, q, f.ID, "Hello", 0).ID, "de", db.TranslationStatusNeedsReview)
	job := testutil.SeedJob(t, q, f.ID, "de")
	draft := fmt.Sprintf("/api/files/%d/translations/%d/draft", f.ID, tr.ID)

	var tmResp struct {
		Matches []struct {
			InsertToken string `json:"insert_token"`
		} `json:"matches"`
	}
	testutil.DecodeJSON(t, o.do(t, router, "GET", fmt.Sprintf("/api/jobs/%d/tm-matches?source_text=Hello&translation_id=%d", job.ID, tr.ID), nil), &tmResp)
	var mtResp struct {
		InsertToken string `json:"insert_token"`
	}
	testutil.DecodeJSON(t, o.do(t, router, "GET", fmt.Sprintf("/api/jobs/%d/mt-preview?source_text=Hello&translation_id=%d", job.ID, tr.ID), nil), &mtResp)
	if len(tmResp.Matches) == 0 || tmResp.Matches[0].InsertToken == "" || mtResp.InsertToken == "" {
		t.Fatalf("no insert tokens: TM %+v, MT %+v", tmResp, mtResp)
	}
	o.do(t, router, "PUT", draft, map[string]any{"human_text": "Hallo!"})
	wantUses(t, pool, counter, o.tenantID, map[string]int64{})

	o.do(t, router, "PUT", draft, map[string]any{"human_text": "Hallo", "suggestion": tmResp.Matches[0].InsertToken})
	wantUses(t, pool, counter, o.tenantID, map[string]int64{featureuse.TM: 1})
	o.do(t, router, "PUT", draft, map[string]any{"human_text": "Hallo", "suggestion": mtResp.InsertToken})
	wantUses(t, pool, counter, o.tenantID, map[string]int64{featureuse.MT: 1, featureuse.TM: 1})
}

// A term the person inserts in the editor (from the Resources panel, the
// type-ahead or F8) is a use of terms: the editor says so with its own call,
// since its term lookups are reads it makes on its own.
func TestIntegrationFeatureUse_InsertedTermIsAUse(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, _, counter := newCounting(t, pool, hosted)
	o := newOwned(t, q, "Acme")
	p := testutil.SeedProject(t, q, o.tenantID, "Brochure", "en", []string{"de"})
	job := testutil.SeedJob(t, q, testutil.SeedFile(t, q, p.ID, "a.txt", db.FileFormatTxt).ID, "de")

	o.do(t, router, "GET", fmt.Sprintf("/api/terminology/lookup?project_id=%d&source_language=en&target_language=de&source_text=Hello", p.ID), nil)
	wantUses(t, pool, counter, o.tenantID, map[string]int64{})
	if rec := o.do(t, router, "POST", fmt.Sprintf("/api/jobs/%d/terms/inserted", job.ID), nil); rec.Code != http.StatusNoContent {
		t.Fatalf("terms/inserted: %d, want 204", rec.Code)
	}
	wantUses(t, pool, counter, o.tenantID, map[string]int64{featureuse.Terms: 1})

	other := newOwned(t, q, "Other")
	if code := testutil.DoRequestWithRole(t, router, "POST", fmt.Sprintf("/api/jobs/%d/terms/inserted", job.ID), nil, other.ownerID, other.tenantID, "owner").Code; code != http.StatusNotFound {
		t.Fatalf("another organization's job: %d, want 404", code)
	}
	wantUses(t, pool, counter, other.tenantID, map[string]int64{})
}

// Giving a task to a vendor organization is a use of vendors, from the job's
// workflow, the jobs list and the Tasks tab alike; giving it to a person of
// the organization is a use of workflows or projects, as before.
func TestIntegrationFeatureUse_TaskToAVendorIsAVendorsUse(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, _, counter := newCounting(t, pool, hosted)
	o := newOwned(t, q, "Acme")
	vendor := testutil.SeedVendorTenant(t, q, o.tenantID, "Acme Vendors")
	p := testutil.SeedProject(t, q, o.tenantID, "Brochure", "en", []string{"es"})
	job := testutil.SeedJob(t, q, testutil.SeedFile(t, q, p.ID, "a.txt", db.FileFormatTxt).ID, "es")
	steps := testutil.SeedWorkflow(t, q, p.SettingsProfileID, job.ID,
		testutil.WorkflowStepSpec{Name: "Translation", StepType: "human", Status: "in_progress"},
		testutil.WorkflowStepSpec{Name: "Review", StepType: "human"},
	)
	toVendor := map[string]any{"vendor_org_id": vendor.ID}

	o.do(t, router, "POST", fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", job.ID, steps[0]), map[string]any{"user_id": o.ownerID})
	wantUses(t, pool, counter, o.tenantID, map[string]int64{featureuse.Workflows: 1})
	o.do(t, router, "POST", fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", job.ID, steps[0]), toVendor)
	o.do(t, router, "POST", fmt.Sprintf("/api/projects/%d/tasks/assign", p.ID), map[string]any{"task_ids": []int64{steps[1]}, "vendor_org_id": vendor.ID})
	o.do(t, router, "POST", fmt.Sprintf("/api/jobs/%d/assign", job.ID), toVendor)
	wantUses(t, pool, counter, o.tenantID, map[string]int64{featureuse.Vendors: 3, featureuse.Workflows: 1})
}

// Discard on the New project page makes no project, so it is no use;
// deleting a live project is one.
func TestIntegrationFeatureUse_DiscardedDraftIsNoUse(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, _, counter := newCounting(t, pool, hosted)
	o := newOwned(t, q, "Acme")
	draft := testutil.SeedProject(t, q, o.tenantID, "Draft", "en", []string{"de"})
	if _, err := pool.Exec(testutil.Ctx(), `UPDATE projects SET status = 'draft' WHERE id = $1`, draft.ID); err != nil {
		t.Fatal(err)
	}
	live := testutil.SeedProject(t, q, o.tenantID, "Live", "en", []string{"de"})

	o.do(t, router, "DELETE", fmt.Sprintf("/api/projects/%d", draft.ID), nil)
	wantUses(t, pool, counter, o.tenantID, map[string]int64{})
	if n := activeRows(t, pool, o.tenantID); n != 1 {
		t.Fatalf("%d active people after a discard, want 1", n)
	}
	o.do(t, router, "DELETE", fmt.Sprintf("/api/projects/%d", live.ID), nil)
	wantUses(t, pool, counter, o.tenantID, map[string]int64{featureuse.Projects: 1})

	// Over the API a delete is a write like any other, a draft's too.
	apiDraft := testutil.SeedProject(t, q, o.tenantID, "API draft", "en", []string{"de"})
	if _, err := pool.Exec(testutil.Ctx(), `UPDATE projects SET status = 'draft' WHERE id = $1`, apiDraft.ID); err != nil {
		t.Fatal(err)
	}
	key := testutil.SeedAPIToken(t, q, o.tenantID, o.ownerID, "write", time.Hour)
	if rec := testutil.DoRequestWithRawToken(t, router, "DELETE", fmt.Sprintf("/api/v1/projects/%d", apiDraft.ID), nil, key); rec.Code < 200 || rec.Code > 299 {
		t.Fatalf("delete a draft over the API: %d %s", rec.Code, rec.Body)
	}
	wantUses(t, pool, counter, o.tenantID, map[string]int64{featureuse.API: 1, featureuse.Projects: 1})
}

// One click that the web app sends in several parts is one use: each part
// after the first says it continues the first.
func TestIntegrationFeatureUse_PartsOfOneClickCountOnce(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router, _, counter := newCounting(t, pool, hosted)
	o := newOwned(t, q, "Acme")
	auth := testutil.AuthHeaderWithRole(o.ownerID, o.tenantID, "owner")
	send := func(continued bool) {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/labels/", strings.NewReader(fmt.Sprintf(`{"name":"Part %d"}`, labels.Add(1))))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", auth)
		if continued {
			req.Header.Set(featureuse.PartHeader, featureuse.PartContinued)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != 201 {
			t.Fatalf("create a label: %d %s", rec.Code, rec.Body)
		}
	}
	send(false)
	send(true)
	send(true)
	wantUses(t, pool, counter, o.tenantID, map[string]int64{featureuse.Projects: 1})
	send(false)
	wantUses(t, pool, counter, o.tenantID, map[string]int64{featureuse.Projects: 2})
}

// A person who only manages the organization (invites, roles, settings) is
// active, with no use of a feature.
func TestIntegrationFeatureUse_ManagingTheOrganizationMakesActive(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	// Self-hosted: on a shared server the Send feature use switch is fixed.
	router, _, counter := newCounting(t, pool, selfHosted)
	o := newOwned(t, q, "Acme")
	o.do(t, router, "GET", "/api/notifications/count", nil)
	flush(t, counter)
	if n := activeRows(t, pool, o.tenantID); n != 0 {
		t.Fatalf("%d active people after the bell's poll, want none", n)
	}
	o.do(t, router, "POST", "/api/invites/", map[string]any{"email": "new@acme.example", "role": "linguist"})
	wantUses(t, pool, counter, o.tenantID, map[string]int64{})
	if n := activeRows(t, pool, o.tenantID); n != 1 {
		t.Fatalf("%d active people after an invite, want 1", n)
	}
	o.do(t, router, "PUT", "/api/app-store/feature-use", map[string]any{"send": true})
	wantUses(t, pool, counter, o.tenantID, map[string]int64{})
}
