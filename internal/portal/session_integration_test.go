package portal_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// draft sends files with no targets and draft=true as the main requester.
func (f *fixture) draft(files ...testutil.UploadFile) *httptest.ResponseRecorder {
	f.t.Helper()
	return testutil.DoMultipartUploadFiles(f.t, f.router, "/api/portal/requests", files,
		map[string]string{"source": "en", "draft": "true"}, f.req, f.tenant, "requester")
}

// addFiles adds files to a request as the given user.
func (f *fixture) addFiles(userID int64, role string, id int64, files ...testutil.UploadFile) *httptest.ResponseRecorder {
	f.t.Helper()
	tenant := f.tenant
	if userID == f.otherReq {
		tenant = f.other
	}
	return testutil.DoMultipartUploadFiles(f.t, f.router, path("/api/portal/requests/%d/files", id), files, nil, userID, tenant, role)
}

func (f *fixture) jobsOf(projectID int64) int {
	f.t.Helper()
	return f.count(`SELECT count(*) FROM jobs j JOIN files fl ON fl.id = j.file_id WHERE fl.project_id = $1`, projectID)
}

// A draft stores its files and runs nothing; the draft call gives it back
// after a reload, and Send starts it with the languages picked then.
func TestIntegrationPortalDraftRunsOnlyWhenSent(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	rec := f.draft(txt("a.txt", "One line here."))
	testutil.AssertStatus(t, rec, http.StatusCreated)
	d := decodeRequest(t, rec)
	if d.Status != "draft" || len(d.Files) != 1 || d.Files[0].WordCount != 3 {
		t.Fatalf("draft = %+v, want status draft with one file of 3 words", d)
	}
	if n := f.jobsOf(d.ID); n != 0 {
		t.Fatalf("draft has %d jobs, want none before it is sent", n)
	}
	if calls := f.queue.take(); len(calls) != 0 {
		t.Fatalf("draft queued %d runs, want none", len(calls))
	}
	// Recent requests leave the draft out; the draft call has it.
	list := f.asReq("GET", "/api/portal/requests", nil)
	testutil.AssertStatus(t, list, http.StatusOK)
	var page struct {
		Data []requestJSON `json:"data"`
	}
	testutil.DecodeJSON(t, list, &page)
	if len(page.Data) != 0 {
		t.Fatalf("recent requests list %d, want the draft left out", len(page.Data))
	}
	got := decodeRequest(t, f.asReq("GET", "/api/portal/draft", nil))
	if got.ID != d.ID {
		t.Fatalf("draft call gave %d, want %d", got.ID, d.ID)
	}

	sent := f.asReq("POST", path("/api/portal/requests/%d/send", d.ID), map[string]any{"source": "en", "targets": []string{"fr", "de"}})
	testutil.AssertStatus(t, sent, http.StatusOK)
	req := decodeRequest(t, sent)
	if req.Status != "running" || len(req.languages()) != 2 {
		t.Fatalf("sent = %+v, want running in 2 languages", req)
	}
	if n := len(f.queue.take()); n != 2 {
		t.Fatalf("send queued %d runs, want 2", n)
	}
	// A sent draft is a request like any other and cannot be sent again.
	again := f.asReq("POST", path("/api/portal/requests/%d/send", d.ID), map[string]any{"source": "en", "targets": []string{"fr"}})
	testutil.AssertStatus(t, again, http.StatusBadRequest)
	none := f.asReq("GET", "/api/portal/draft", nil)
	testutil.AssertStatus(t, none, http.StatusOK)
	if body := none.Body.String(); body != `{"data":null}`+"\n" && body != `{"data":null}` {
		t.Fatalf("draft after send = %s, want null", body)
	}
}

// Send checks the languages like a new request does, and keeps the draft.
func TestIntegrationPortalSendChecksLanguages(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	d := decodeRequest(t, f.draft(txt("a.txt", "One line.")))
	for name, body := range map[string]map[string]any{
		"no target":      {"source": "en", "targets": []string{}},
		"target = src":   {"source": "en", "targets": []string{"en"}},
		"other workflow": {"source": "en", "targets": []string{"fr"}, "setup_id": d.ID + 1_000_000},
	} {
		rec := f.asReq("POST", path("/api/portal/requests/%d/send", d.ID), body)
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
		if n := f.jobsOf(d.ID); n != 0 {
			t.Fatalf("%s: %d jobs made, want the draft kept", name, n)
		}
	}
}

// Files added to a running request run in its languages; the files already
// there do not run again.
func TestIntegrationPortalAddFilesRunsOnlyNewFiles(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	first := decodeRequest(t, f.uploadFiles([]testutil.UploadFile{txt("a.txt", "One.")}, []string{"fr", "de"}))
	if n := len(f.queue.take()); n != 2 {
		t.Fatalf("first send queued %d runs, want 2", n)
	}
	rec := f.addFiles(f.req, "requester", first.ID, txt("b.txt", "Two."), txt("c.txt", "Three."))
	testutil.AssertStatus(t, rec, http.StatusCreated)
	got := decodeRequest(t, rec)
	if got.ID != first.ID || len(got.Files) != 3 {
		t.Fatalf("after add = %+v, want the same request with 3 files", got)
	}
	calls := f.queue.take()
	if len(calls) != 4 {
		t.Fatalf("add queued %d runs, want 4 (2 new files x 2 languages)", len(calls))
	}
	for _, c := range calls {
		if c.FileID == first.Files[0].ID {
			t.Fatalf("the first file ran again")
		}
	}
	if n := f.count(`SELECT count(*) FROM projects WHERE created_via = 'portal'`); n != 1 {
		t.Fatalf("%d portal projects, want the one request", n)
	}
}

// A request holds at most MaxFiles files, counting those already in it.
func TestIntegrationPortalAddFilesKeepsTheLimit(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	first := decodeRequest(t, f.draft(txt("a.txt", "One.")))
	files := make([]testutil.UploadFile, 100)
	for i := range files {
		files[i] = txt(path("f%d.txt", i), "One.")
	}
	rec := f.addFiles(f.req, "requester", first.ID, files...)
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if n := f.count(`SELECT count(*) FROM files WHERE project_id = $1`, first.ID); n != 1 {
		t.Fatalf("%d files stored, want the first only", n)
	}
}

// Another user's request, in the org or outside it, is not found.
func TestIntegrationPortalSessionRoutesAreOwnersOnly(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	d := decodeRequest(t, f.draft(txt("a.txt", "One.")))
	for _, who := range []struct {
		name string
		id   int64
	}{{"same org", f.req2}, {"other org", f.otherReq}} {
		rec := f.addFiles(who.id, "requester", d.ID, txt("b.txt", "Two."))
		testutil.AssertStatus(t, rec, http.StatusNotFound)
		rec = f.as(who.id, "requester", "POST", path("/api/portal/requests/%d/send", d.ID), map[string]any{"source": "en", "targets": []string{"fr"}})
		testutil.AssertStatus(t, rec, http.StatusNotFound)
		rec = f.as(who.id, "requester", "GET", "/api/portal/draft", nil)
		testutil.AssertStatus(t, rec, http.StatusOK)
		if got := decodeRequest(t, rec); got.ID != 0 {
			t.Fatalf("%s: draft call gave request %d, want none", who.name, got.ID)
		}
	}
	if n := f.count(`SELECT count(*) FROM files WHERE project_id = $1`, d.ID); n != 1 {
		t.Fatalf("%d files in the draft, want the owner's one", n)
	}
	if n := f.jobsOf(d.ID); n != 0 {
		t.Fatalf("draft has %d jobs, want it unsent", n)
	}
}

// tm_words counts the words the TM filled, and only those.
func TestIntegrationPortalTMWords(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	req := decodeRequest(t, f.uploadFiles([]testutil.UploadFile{txt("a.txt", "One two three.\n\nFour five.")}, []string{"fr", "de"}))
	f.run()
	// The test TM finds nothing; mark the first segment's French translation
	// as a TM match, as the pipeline does on a hit. Its German one stays MT.
	tag, err := f.pool.Exec(t.Context(), `
		UPDATE translations SET origin = 'tm', tm_match_percent = 100
		WHERE id = (SELECT t.id FROM translations t JOIN segments s ON s.id = t.segment_id
		            JOIN files fl ON fl.id = s.file_id
		            WHERE fl.project_id = $1 AND t.target_language = 'fr' ORDER BY s.id LIMIT 1)`, req.ID)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("mark TM match: %v (%d rows)", err, tag.RowsAffected())
	}
	rec := f.asReq("GET", path("/api/portal/requests/%d", req.ID), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	// The share is not counted while the request runs (the page polls it
	// then) nor in a list.
	type share struct {
		WordCount int32 `json:"word_count"`
		TMWords   int32 `json:"tm_words"`
		TMPercent int   `json:"tm_percent"`
	}
	var out struct {
		Data struct {
			share
			Files []share `json:"files"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &out)
	// 3 of the 10 words to translate (5 words in 2 languages) came from the TM.
	want := share{WordCount: 5, TMWords: 3, TMPercent: 30}
	if out.Data.share != want || len(out.Data.Files) != 1 || out.Data.Files[0] != want {
		t.Fatalf("got %+v, want request and file at %+v", out.Data, want)
	}

	var list struct {
		Data []share `json:"data"`
	}
	rec = f.asReq("GET", "/api/portal/requests", nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	testutil.DecodeJSON(t, rec, &list)
	if len(list.Data) != 1 || list.Data[0].TMWords != 0 || list.Data[0].TMPercent != 0 {
		t.Fatalf("list = %+v, want the request with no TM share", list.Data)
	}

	// A new file makes the request run again: no share until it is done.
	testutil.AssertStatus(t, f.addFiles(f.req, "requester", req.ID, txt("b.txt", "Six.")), http.StatusCreated)
	rec = f.asReq("GET", path("/api/portal/requests/%d", req.ID), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	out.Data.share = share{}
	testutil.DecodeJSON(t, rec, &out)
	if out.Data.TMWords != 0 || out.Data.TMPercent != 0 {
		t.Fatalf("running request = %+v, want no TM share yet", out.Data.share)
	}
	f.run()
	rec = f.asReq("GET", path("/api/portal/requests/%d", req.ID), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	testutil.DecodeJSON(t, rec, &out)
	// 3 of 12 words now (6 words in 2 languages).
	if got, want := out.Data.share, (share{WordCount: 6, TMWords: 3, TMPercent: 25}); got != want {
		t.Fatalf("done again = %+v, want %+v", got, want)
	}
}

// A setup lists the engines its router may use, one per provider: its
// default and rule engines, MT and AI alike, and says it is AI-run.
func TestIntegrationPortalSetupEngines(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	// A second engine of the default's provider, and an AI engine, on rules.
	second := testutil.SeedMTEngine(t, f.q, f.tenant, "Mock two", "mock").ID
	testutil.SeedMTRouterRule(t, f.q, f.router2ID, "de", &second, nil)
	llm := testutil.SeedAIEngine(t, f.q, f.tenant, "Claude MT", "mt")
	if _, err := f.pool.Exec(t.Context(), `INSERT INTO ai_engine_rows (engine_id, source_lang, target_langs, model, provider)
		VALUES ($1, 'en', '{ja}', 'test-model', 'claude')`, llm.ID); err != nil {
		t.Fatal(err)
	}
	testutil.SeedMTRouterRule(t, f.q, f.router2ID, "ja", nil, &llm.ID)
	// An AI step's router counts too: its engine's provider joins the list.
	review := testutil.SeedAIEngine(t, f.q, f.tenant, "GPT review", "qe_ape")
	if _, err := f.pool.Exec(t.Context(), `INSERT INTO ai_engine_rows (engine_id, source_lang, target_langs, model, provider)
		VALUES ($1, 'en', '{de}', 'test-model', 'openai')`, review.ID); err != nil {
		t.Fatal(err)
	}
	aiRouter := testutil.SeedAIRouter(t, f.q, f.tenant, "Review router", &review.ID)
	tmpl, err := f.q.GetTemplate(t.Context(), db.GetTemplateParams{ID: f.template, TenantID: f.tenant})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.q.CreateSettingsWorkflowStep(t.Context(), db.CreateSettingsWorkflowStepParams{
		SettingsProfileID: tmpl.SettingsProfileID, Name: "AI review", StepOrder: 9, RoleRequired: "linguist",
		AiRouterID: &aiRouter.ID, StepType: "ai",
	}); err != nil {
		t.Fatal(err)
	}

	rec := f.asReq("GET", "/api/portal/setups", nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var out struct {
		Data []struct {
			Kind    string `json:"kind"`
			Engines []struct {
				Provider string `json:"provider"`
				Name     string `json:"name"`
			} `json:"engines"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &out)
	if len(out.Data) != 1 || out.Data[0].Kind != "ai" {
		t.Fatalf("setups = %+v, want one AI setup", out.Data)
	}
	providers := map[string]int{}
	for _, e := range out.Data[0].Engines {
		providers[e.Provider]++
	}
	if len(out.Data[0].Engines) != 3 || providers["mock"] != 1 || providers["claude"] != 1 || providers["openai"] != 1 {
		t.Fatalf("engines = %+v, want one mock, one claude and one openai", out.Data[0].Engines)
	}

	// The admin's settings list the same engines on each saved setup.
	rec = f.as(f.owner, "owner", "GET", "/api/portal/settings", nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var settings struct {
		Data struct {
			OrgSetups []struct {
				Engines []struct {
					Provider string `json:"provider"`
				} `json:"engines"`
			} `json:"org_setups"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &settings)
	if len(settings.Data.OrgSetups) != 1 {
		t.Fatalf("org setups = %+v, want one", settings.Data.OrgSetups)
	}
	got := map[string]int{}
	for _, e := range settings.Data.OrgSetups[0].Engines {
		got[e.Provider]++
	}
	if len(settings.Data.OrgSetups[0].Engines) != 3 || got["mock"] != 1 || got["claude"] != 1 || got["openai"] != 1 {
		t.Fatalf("settings engines = %+v, want one mock, one claude and one openai", settings.Data.OrgSetups[0].Engines)
	}
}

// A finished request takes more files: it runs again, in its languages.
func TestIntegrationPortalAddFilesReopensFinishedRequest(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	first := decodeRequest(t, f.uploadFiles([]testutil.UploadFile{txt("a.txt", "One.")}, []string{"fr"}))
	f.run()
	if s := f.status(first.ID); s != "completed" {
		t.Fatalf("project status after its run = %q, want completed", s)
	}
	rec := f.addFiles(f.req, "requester", first.ID, txt("b.txt", "Two."))
	testutil.AssertStatus(t, rec, http.StatusCreated)
	if got := decodeRequest(t, rec); len(got.Files) != 2 || got.Status != "running" {
		t.Fatalf("after add = %+v, want 2 files, running", got)
	}
	if n := len(f.queue.calls); n != 1 {
		t.Fatalf("add queued %d runs, want 1", n)
	}
	f.run()
	if s := f.status(first.ID); s != "completed" {
		t.Fatalf("project status after the new file ran = %q, want completed again", s)
	}
}

func (f *fixture) status(projectID int64) string {
	f.t.Helper()
	var s string
	if err := f.pool.QueryRow(f.t.Context(), `SELECT status::text FROM projects WHERE id = $1`, projectID).Scan(&s); err != nil {
		f.t.Fatal(err)
	}
	return s
}
