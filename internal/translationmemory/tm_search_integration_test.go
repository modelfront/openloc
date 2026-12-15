package translationmemory_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"openloc/internal/api"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/tmsearch"
	"openloc/internal/translationmemory"
)

// panelFixture is a job whose project reads one TM, and a user who may open
// it.
type panelFixture struct {
	tenant, user, job, tm int64
}

func seedPanel(t *testing.T, q db.Querier, name string) panelFixture {
	t.Helper()
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, q, name)
	user := testutil.SeedUser(t, q, tenant.ID, name+"@test.com", "pass")
	project := testutil.SeedProject(t, q, tenant.ID, "P", "en", []string{"es"})
	file := testutil.SeedFile(t, q, project.ID, "doc.txt", db.FileFormatTxt)
	job := testutil.SeedJob(t, q, file.ID, "es")
	tm := testutil.SeedTM(t, q, tenant.ID, "TM")
	if _, err := q.CreateSettingsTMAssignment(ctx, db.CreateSettingsTMAssignmentParams{
		SettingsProfileID: project.SettingsProfileID, TmID: tm.ID, Mode: "read", Priority: 0,
	}); err != nil {
		t.Fatalf("assign TM: %v", err)
	}
	return panelFixture{tenant: tenant.ID, user: user.ID, job: job.ID, tm: tm.ID}
}

// The rows behind the index's hits are read tenant-scoped: another tenant's
// entry ids, under its own TM or under the caller's, return nothing.
func TestIntegrationGetTMEntriesByIDs_TenantScoped(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	a := seedPanel(t, q, "tenant-a")
	b := seedPanel(t, q, "tenant-b")
	entryB, err := q.InsertTM(ctx, db.InsertTMParams{TmID: b.tm, SourceLanguage: "en", TargetLanguage: "es", SourceText: "Secret", TargetText: "Secreto", CreatedBy: "test"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tmID := range []int64{a.tm, b.tm} {
		rows, err := q.GetTMEntriesByIDs(ctx, db.GetTMEntriesByIDsParams{Ids: []int64{entryB.ID}, TmID: tmID, TenantID: a.tenant})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 0 {
			t.Errorf("tenant A read tenant B's entry through TM %d: %+v", tmID, rows)
		}
	}
	rows, err := q.GetTMEntriesByIDs(ctx, db.GetTMEntriesByIDsParams{Ids: []int64{entryB.ID}, TmID: b.tm, TenantID: b.tenant})
	if err != nil || len(rows) != 1 {
		t.Fatalf("tenant B's own read: %v, %v", rows, err)
	}
}

// foreignHits is an index that answers with an id of another tenant's entry.
type foreignHits struct{ id int64 }

func (f foreignHits) Find(_ context.Context, lookups []tmsearch.Lookup) ([][]tmsearch.Hit, error) {
	out := make([][]tmsearch.Hit, len(lookups))
	for i := range out {
		out[i] = []tmsearch.Hit{{EntryID: f.id}}
	}
	return out, nil
}

// A wrong hit from the index never becomes a candidate.
func TestIntegrationFindCandidates_ForeignHitDropped(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	a := seedPanel(t, q, "tenant-a")
	b := seedPanel(t, q, "tenant-b")
	entryB, err := q.InsertTM(ctx, db.InsertTMParams{TmID: b.tm, SourceLanguage: "en", TargetLanguage: "es", SourceText: "Reset your password", TargetText: "x", CreatedBy: "test"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := translationmemory.FindCandidates(ctx, q, foreignHits{entryB.ID}, a.tenant,
		[]translationmemory.CandidateLookup{{TMID: a.tm, SourceLang: "en", TargetLang: "es", Query: "Reset your password"}}, 30)
	if err != nil {
		t.Fatal(err)
	}
	if len(got[0]) != 0 {
		t.Fatalf("a foreign hit became a candidate: %+v", got[0])
	}
}

// With Elasticsearch down the panel answers 503 with the message, never an
// empty list, and the job's other data is untouched.
func TestIntegrationTMMatches_SearchDownIs503(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := seedPanel(t, q, "search-down")
	down, err := tmsearch.New(tmsearch.Config{URL: "http://127.0.0.1:1", Alias: "unused"})
	if err != nil {
		t.Fatal(err)
	}
	router := apptest.NewTestRouterWithTMSearch(pool, nil, apptest.TMSearch{Client: down, Index: tmsearch.NewIndexer(pool, down, nil)})
	path := fmt.Sprintf("/api/jobs/%d/tm-matches?source_text=%s", f.job, url.QueryEscape("Reset your password"))
	rec := testutil.DoRequest(t, router, "GET", path, nil, f.user, f.tenant)
	testutil.AssertStatus(t, rec, http.StatusServiceUnavailable)
	if !strings.Contains(rec.Body.String(), tmsearch.UnavailableMessage) || !strings.Contains(rec.Body.String(), "tm_search_unavailable") {
		t.Fatalf("body %s, want the unavailable message and code", rec.Body.String())
	}
}

// The panel finds an entry through the index, and finds an edit made in the
// TM browser under its new text.
func TestIntegrationTMMatches_FromTheIndex(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := seedPanel(t, q, "from-index")
	entry, err := q.InsertTM(ctx, db.InsertTMParams{TmID: f.tm, SourceLanguage: "en", TargetLanguage: "es", SourceText: "Reset your password.", TargetText: "Restablece tu contraseña.", CreatedBy: "test"})
	if err != nil {
		t.Fatal(err)
	}
	router := apptest.NewTestRouterWithTMSearch(pool, nil, apptest.SetupTMSearch(t, pool))
	matches := func(source string) string {
		path := fmt.Sprintf("/api/jobs/%d/tm-matches?source_text=%s", f.job, url.QueryEscape(source))
		rec := testutil.DoRequest(t, router, "GET", path, nil, f.user, f.tenant)
		testutil.AssertStatus(t, rec, http.StatusOK)
		return rec.Body.String()
	}
	if body := matches("Reset your passwords."); !strings.Contains(body, "Restablece tu contraseña.") {
		t.Fatalf("panel did not find the entry: %s", body)
	}
	// A manager edits the entry in the TM browser.
	manager := testutil.SeedUserWithRole(t, q, f.tenant, "manager@from-index.test", "pass", "project_manager")
	rec := testutil.DoRequest(t, router, "PATCH", fmt.Sprintf("/api/tms/%d/entries/%d", f.tm, entry.ID),
		map[string]any{"source_text": "Change your email address.", "target_text": "Cambia tu correo."}, manager.ID, f.tenant)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if body := matches("Change your email adress."); !strings.Contains(body, "Cambia tu correo.") {
		t.Fatalf("panel did not find the edited entry: %s", body)
	}
	if body := matches("Reset your passwords."); strings.Contains(body, "Cambia tu correo.") {
		t.Fatalf("the old text still finds the edited entry: %s", body)
	}
}

// A segment confirmed a moment ago shows in the panel at once: the lookup
// indexes its TMs' few queued changes before it searches. A large backlog (a
// TMX import being indexed) is left to the drain.
func TestIntegrationTMMatches_CatchesUpOnTheLatestChanges(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	f := seedPanel(t, q, "catch-up")
	s := apptest.SetupTMSearch(t, pool)
	router := apptest.NewTestRouterWith(pool, func(d *api.Deps) { d.TMSearch, d.TMIndex = s.Client, s.Index })
	matches := func(source string) string {
		path := fmt.Sprintf("/api/jobs/%d/tm-matches?source_text=%s", f.job, url.QueryEscape(source))
		rec := testutil.DoRequest(t, router, "GET", path, nil, f.user, f.tenant)
		testutil.AssertStatus(t, rec, http.StatusOK)
		return rec.Body.String()
	}
	if _, err := q.InsertTM(ctx, db.InsertTMParams{TmID: f.tm, SourceLanguage: "en", TargetLanguage: "es", SourceText: "Reset your password.", TargetText: "Restablece tu contraseña.", CreatedBy: "test"}); err != nil {
		t.Fatal(err)
	}
	if body := matches("Reset your passwords."); !strings.Contains(body, "Restablece tu contraseña.") {
		t.Fatalf("the panel missed the entry saved before the lookup: %s", body)
	}

	if _, err := pool.Exec(ctx, `INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text, created_by)
		SELECT $1, 'en', 'es', 'Imported line ' || g, 'Línea ' || g, 'test' FROM generate_series(1, 1001) g`, f.tm); err != nil {
		t.Fatal(err)
	}
	matches("Imported line 5")
	var queued int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM tm_index_outbox WHERE tm_id = $1", f.tm).Scan(&queued); err != nil {
		t.Fatal(err)
	}
	if queued != 1001 {
		t.Fatalf("%d changes left queued after the lookup, want the 1001 of the import left to the drain", queued)
	}
}
