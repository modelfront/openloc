package portal_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/settings"
	"openloc/internal/systemworkflow"
	"openloc/internal/template"
	"openloc/internal/testutil"
)

// A customer uploads a file, the Raw MT project translates it with the
// setup's engine and finishes on its own, the customer downloads the
// translation, and nothing reaches a TM.
func TestIntegrationPortalFileTranslates(t *testing.T) {
	f := newFixture(t)

	// The portal is always on, but translates nothing until an admin has
	// published a setup.
	if ready := f.ready(); ready {
		t.Fatal("config ready before any setup, want false")
	}
	rec := f.upload("Hello world.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusConflict)
	if code := errorCode(t, rec); code != "portal_not_set_up" {
		t.Fatalf("before the admin sets it up: code %q, want portal_not_set_up", code)
	}
	rec = f.translate("Hello world.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusConflict)
	if code := errorCode(t, rec); code != "portal_not_set_up" {
		t.Fatalf("text before the admin sets it up: code %q, want portal_not_set_up", code)
	}
	f.enable(map[string]any{"org_setups": []any{}})
	if ready := f.ready(); ready {
		t.Fatal("config ready with no setup saved, want false")
	}
	testutil.AssertStatus(t, f.upload("Hello world.", []string{"fr"}, 0), http.StatusConflict)

	f.enable(nil)
	if ready := f.ready(); !ready {
		t.Fatal("config not ready with a setup")
	}
	tmBefore := f.count(`SELECT count(*) FROM translation_memory`)

	rec = f.upload("Hello world.", []string{"fr", "de"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	created := decodeRequest(t, rec)
	if created.Status != "running" {
		t.Fatalf("new request = %+v, want a running request", created)
	}
	if created.SetupID == nil || *created.SetupID != f.template {
		t.Fatalf("setup = %v, want the org default %d", created.SetupID, f.template)
	}
	if n := f.count(`SELECT count(*) FROM projects WHERE id = $1 AND created_via = 'portal' AND created_by = $2 AND name = 'note.txt'`, created.ID, f.req); n != 1 {
		t.Fatalf("the request should be a portal project of the customer named after the file")
	}

	rec = f.asReq("GET", path("/api/portal/requests/%d/download?lang=fr", created.ID), nil)
	testutil.AssertStatus(t, rec, http.StatusConflict)

	f.run()
	rec = f.asReq("GET", path("/api/portal/requests/%d", created.ID), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := decodeRequest(t, rec); got.Status != "done" {
		t.Fatalf("after the run: status %q, want done (%s)", got.Status, rec.Body.String())
	}
	for _, lang := range []string{"fr", "de"} {
		rec = f.asReq("GET", path("/api/portal/requests/%d/download?lang=%s", created.ID, lang), nil)
		testutil.AssertStatus(t, rec, http.StatusOK)
		if want := "[" + strings.ToUpper(lang) + "] Hello world."; strings.TrimSpace(rec.Body.String()) != want {
			t.Fatalf("download %s = %q, want %q", lang, rec.Body.String(), want)
		}
	}
	if after := f.count(`SELECT count(*) FROM translation_memory`); after != tmBefore {
		t.Fatalf("TM rows went from %d to %d; portal MT must never reach a TM", tmBefore, after)
	}

	rec = f.asReq("GET", "/api/portal/requests", nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"status":"done"`) {
		t.Fatalf("list should show the finished request: %s", rec.Body.String())
	}
}

// A request is its owner's alone: another customer, a manager in the
// portal, and another org get 404.
func TestIntegrationPortalRequestOwnership(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	rec := f.upload("Mine.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	id := decodeRequest(t, rec).ID

	for _, tc := range []struct {
		name string
		user int64
		role string
	}{
		{"another customer", f.req2, "requester"},
		{"a project manager", f.pm, "project_manager"},
		{"a customer of another org", f.otherReq, "requester"},
	} {
		for _, p := range []string{"/api/portal/requests/%d", "/api/portal/requests/%d/download?lang=fr", "/api/portal/requests/archive?ids=%d"} {
			rec := f.as(tc.user, tc.role, "GET", path(p, id), nil)
			if rec.Code != http.StatusNotFound {
				t.Errorf("%s: GET %s = %d, want 404", tc.name, path(p, id), rec.Code)
			}
		}
		if rec := f.as(tc.user, tc.role, "DELETE", path("/api/portal/requests/%d", id), nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s: DELETE = %d, want 404", tc.name, rec.Code)
		}
		rec := f.as(tc.user, tc.role, "GET", "/api/portal/requests", nil)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var list struct {
			Data []requestJSON `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &list)
		for _, r := range list.Data {
			if r.ID == id {
				t.Errorf("%s sees the request in their list", tc.name)
			}
		}
	}
	// The owner deletes it: soft-deleted, gone from their list.
	testutil.AssertStatus(t, f.asReq("DELETE", path("/api/portal/requests/%d", id), nil), http.StatusNoContent)
	testutil.AssertStatus(t, f.asReq("GET", path("/api/portal/requests/%d", id), nil), http.StatusNotFound)
	if n := f.count(`SELECT count(*) FROM projects WHERE id = $1 AND deleted_at IS NOT NULL`, id); n != 1 {
		t.Fatal("a deleted request should stay as a soft-deleted project")
	}
}

// A customer reaches the portal (and the editor on their own requests, see
// editor_integration_test.go) and nothing else, on a browser session and an
// access key.
func TestIntegrationPortalCustomerBarrier(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	rec := f.upload("Barrier.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	projectID := decodeRequest(t, rec).ID
	var fileID int64
	if err := f.pool.QueryRow(t.Context(), `SELECT id FROM files WHERE project_id = $1`, projectID).Scan(&fileID); err != nil {
		t.Fatal(err)
	}
	key := f.key(f.req)
	for _, p := range []string{
		path("/api/projects/%d/labels", projectID), path("/api/projects/%d/files", projectID),
		path("/api/files/%d/export?lang=fr", fileID), path("/api/v1/projects/%d/files", projectID),
		"/api/tms", "/api/templates", "/api/members", "/api/portal/settings",
		// The org lists stay closed: the read-only tabs take names from the
		// project settings instead.
		"/api/terminology", "/api/qa-profiles", "/api/tm-profiles", "/api/mt-routers", "/api/workflows",
		"/api/ai/routers", "/api/assignable-vendors", "/api/filter-profiles", "/api/segmentation-profiles",
	} {
		if rec := f.asReq("GET", p, nil); rec.Code != http.StatusForbidden {
			t.Errorf("session GET %s = %d, want 403", p, rec.Code)
		}
		if rec := f.withKey(key, "GET", p, nil); rec.Code != http.StatusForbidden {
			t.Errorf("key GET %s = %d, want 403", p, rec.Code)
		}
	}
	// The MCP server lets a requester in; its requester tier holds the
	// portal's tools and the docs only (internal/mcp).
	if rec := f.withKey(key, "POST", "/mcp", map[string]any{}); rec.Code == http.StatusForbidden {
		t.Errorf("key POST /mcp = 403, want the requester let in to their MCP tier")
	}
}

func TestIntegrationPortalSettingsGates(t *testing.T) {
	f := newFixture(t)
	body := map[string]any{"org_setups": []any{}}
	for _, tc := range []struct {
		user int64
		role string
		want int
	}{
		{f.req, "requester", http.StatusForbidden},
		{f.pm, "project_manager", http.StatusForbidden},
		{f.owner, "owner", http.StatusOK},
	} {
		if rec := f.as(tc.user, tc.role, "PUT", "/api/portal/settings", body); rec.Code != tc.want {
			t.Errorf("%s PUT settings = %d, want %d", tc.role, rec.Code, tc.want)
		}
		if rec := f.as(tc.user, tc.role, "GET", "/api/portal/settings", nil); rec.Code != tc.want {
			t.Errorf("%s GET settings = %d, want %d", tc.role, rec.Code, tc.want)
		}
	}

	// A setup must be a template of the org.
	rec := f.as(f.owner, "owner", "PUT", "/api/portal/settings", map[string]any{
		"org_setups": []map[string]any{{"template_id": f.template + 9999, "label": "X", "is_default": true}},
	})
	testutil.AssertStatus(t, rec, http.StatusBadRequest)

	// Another org's template is not this org's to publish.
	ctx := context.Background()
	foreignEngine := testutil.SeedMTEngine(t, f.q, f.other, "Theirs", "mock").ID
	foreignRouter, err := f.q.CreateMTRouter(ctx, db.CreateMTRouterParams{TenantID: f.other, Name: "Theirs", DefaultMtEngineID: &foreignEngine})
	if err != nil {
		t.Fatal(err)
	}
	if err := systemworkflow.EnsurePretranslate(ctx, f.q, f.other); err != nil {
		t.Fatal(err)
	}
	wf, err := systemworkflow.Pretranslate(ctx, f.q, f.other)
	if err != nil {
		t.Fatal(err)
	}
	foreignTmpl, _, err := template.Create(ctx, f.q, f.pool, f.other, template.CreateInput{
		Name: "Their Raw MT", Setup: settings.Setup{MTRouterID: &foreignRouter.ID, WorkflowID: &wf.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	withSetup := func(id int64) map[string]any {
		return map[string]any{"org_setups": []map[string]any{{"template_id": id, "label": "X", "is_default": true}}}
	}
	testutil.AssertStatus(t, f.as(f.owner, "owner", "PUT", "/api/portal/settings", withSetup(foreignTmpl.ID)), http.StatusBadRequest)
	if n := f.count(`SELECT count(*) FROM portal_org_setups WHERE template_id = $1`, foreignTmpl.ID); n != 0 {
		t.Fatalf("another org's template was saved (%d rows)", n)
	}
}

// A template the portal publishes cannot be deleted from under it.
func TestIntegrationPortalPublishedTemplateDelete(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	rec := f.as(f.pm, "project_manager", "DELETE", path("/api/templates/%d", f.template), nil)
	testutil.AssertStatus(t, rec, http.StatusConflict)
	f.enable(map[string]any{"org_setups": []any{}})
	rec = f.as(f.pm, "project_manager", "DELETE", path("/api/templates/%d", f.template), nil)
	testutil.AssertStatus(t, rec, http.StatusNoContent)
}

// A language whose translation cannot be queued is failed at once instead of
// waiting forever; the languages that were queued go on.
func TestIntegrationPortalQueueDown(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	f.queue.failLang = "de"
	rec := f.upload("Queue down.", []string{"fr", "de"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	id := decodeRequest(t, rec).ID
	f.run()
	rec = f.asReq("GET", path("/api/portal/requests/%d", id), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	got := decodeRequest(t, rec)
	states := map[string]string{}
	for _, l := range got.languages() {
		states[l.Language] = l.Status
	}
	if states["fr"] != "done" || states["de"] != "failed" || got.Status != "failed" {
		t.Fatalf("request = %+v, want fr done, de failed", got)
	}
	// Managers see the failure on the project list.
	rec = f.as(f.pm, "project_manager", "GET", "/api/projects?created_via=portal", nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var list struct {
		Data []struct {
			ID             int64 `json:"id"`
			FailedJobCount int   `json:"failed_job_count"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &list)
	if len(list.Data) != 1 || list.Data[0].ID != id || list.Data[0].FailedJobCount != 1 {
		t.Fatalf("project list = %+v, want the request with 1 failed job", list.Data)
	}
	// A bilingual file with translations the request cannot use is a note,
	// not a queue failure: the request runs.
	f.queue.failLang = ""
	xliff := `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2"><file source-language="en" target-language="es" datatype="plaintext" original="a.txt"><body>
<trans-unit id="1"><source>Hello.</source><target>Hola.</target></trans-unit>
</body></file></xliff>`
	rec = testutil.DoMultipartUpload(t, f.router, "/api/portal/requests", "notes.xlf", []byte(xliff),
		map[string]string{"source": "en", "targets": "fr"}, f.req, f.tenant, "requester")
	testutil.AssertStatus(t, rec, http.StatusCreated)
}

func TestIntegrationPortalRequestValidation(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"no text", map[string]any{"source": "en", "targets": []string{"fr"}}},
		{"source not a language", map[string]any{"text": "x", "source": "zzz", "targets": []string{"fr"}}},
		{"target not a language", map[string]any{"text": "x", "source": "en", "targets": []string{"zzz"}}},
		{"no target", map[string]any{"text": "x", "source": "en", "targets": []string{}}},
		{"target equals source", map[string]any{"text": "x", "source": "en", "targets": []string{"en"}}},
		{"setup not published", map[string]any{"text": "x", "source": "en", "targets": []string{"fr"}, "setup_id": f.template + 9999}},
		{"text too long", map[string]any{"text": strings.Repeat("a", 10_001), "source": "en", "targets": []string{"fr"}}},
	} {
		if rec := f.asReq("POST", "/api/portal/translate", tc.body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s, want 400", tc.name, rec.Code, rec.Body.String())
		}
	}
	// A file request takes a file: text sent there is refused, and a form
	// without a file too.
	rec := f.asReq("POST", "/api/portal/requests", map[string]any{"text": "x", "source": "en", "targets": []string{"fr"}})
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	rec = testutil.DoMultipartUpload(t, f.router, "/api/portal/requests", "empty.txt", nil,
		map[string]string{"source": "en", "targets": "fr"}, f.req, f.tenant, "requester")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)

	// A PDF cannot be given back as a PDF, so the portal refuses it.
	rec = testutil.DoMultipartUpload(t, f.router, "/api/portal/requests", "brochure.pdf", []byte("%PDF-1.4\n"),
		map[string]string{"source": "en", "targets": "fr"}, f.req, f.tenant, "requester")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if n := f.count(`SELECT count(*) FROM projects WHERE created_via = 'portal' AND deleted_at IS NULL`); n != 0 {
		t.Fatalf("refused requests left %d projects", n)
	}
}

// The API twin works with an access key and stops when the admin turns API
// access off.
func TestIntegrationPortalAPI(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	key := f.key(f.req)
	rec := f.withKey(key, "POST", "/api/v1/portal/translate", map[string]any{"text": "By API.", "source": "en", "targets": []string{"fr"}})
	testutil.AssertStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), "[FR] By API.") {
		t.Fatalf("API text = %s", rec.Body.String())
	}

	readKey := testutil.SeedAPIToken(t, f.q, f.tenant, f.req, "read", 3600e9)
	rec = f.withKey(readKey, "POST", "/api/v1/portal/translate", map[string]any{"text": "x", "source": "en", "targets": []string{"fr"}})
	testutil.AssertStatus(t, rec, http.StatusForbidden)
}

func itoa(n int64) string { return path("%d", n) }

// A workbook whose language columns do not fit the request is refused at
// upload, instead of failing at download; a plain workbook goes through.
func TestIntegrationPortalWorkbookColumns(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	send := func(content []byte) *httptest.ResponseRecorder {
		return testutil.DoMultipartUpload(t, f.router, "/api/portal/requests", "catalog.xlsx", content,
			map[string]string{"source": "en", "targets": "fr"}, f.req, f.tenant, "requester")
	}
	rec := send(workbook(t, []string{"en", "es"}, []string{"Hello", ""}))
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "No target column") {
		t.Fatalf("message = %s", rec.Body.String())
	}
	testutil.AssertStatus(t, send(workbook(t, []string{"en", "Notes"}, []string{"Hello", "x"})), http.StatusBadRequest)
	testutil.AssertStatus(t, send(workbook(t, []string{"Product"}, []string{"Travel mug"})), http.StatusCreated)
}

// A translated XLIFF names the language it was translated into, not the one
// the uploaded file named.
func TestIntegrationPortalXLIFFTargetLanguage(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	xliff := `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2"><file source-language="en" target-language="es" datatype="plaintext" original="a.txt"><body>
<trans-unit id="1"><source>Hello.</source></trans-unit>
</body></file></xliff>`
	rec := testutil.DoMultipartUpload(t, f.router, "/api/portal/requests", "strings.xlf", []byte(xliff),
		map[string]string{"source": "en", "targets": "de"}, f.req, f.tenant, "requester")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	id := decodeRequest(t, rec).ID
	f.run()
	rec = f.asReq("GET", path("/api/portal/requests/%d/download", id), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	body := rec.Body.String()
	if !strings.Contains(body, `target-language="de"`) || strings.Contains(body, `target-language="es"`) {
		t.Fatalf("exported XLIFF header names the wrong language:\n%s", body)
	}
	if !strings.Contains(body, "[DE] Hello.") {
		t.Fatalf("exported XLIFF misses the translation:\n%s", body)
	}
}
