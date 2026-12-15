package portal_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// editorRefs are the ids a CAT editor test needs for one finished request in
// one language.
type editorRefs struct {
	project, job, file, translation int64
}

func (f *fixture) editorRefs(projectID int64, lang string) editorRefs {
	f.t.Helper()
	r := editorRefs{project: projectID}
	if err := f.pool.QueryRow(context.Background(), `
		SELECT j.id, fl.id, t.id
		FROM jobs j
		JOIN files fl ON fl.id = j.file_id
		JOIN segments s ON s.file_id = fl.id
		JOIN translations t ON t.segment_id = s.id AND t.target_language = j.target_language
		WHERE fl.project_id = $1 AND j.target_language = $2
		ORDER BY s.id LIMIT 1`, projectID, lang).Scan(&r.job, &r.file, &r.translation); err != nil {
		f.t.Fatal(err)
	}
	return r
}

// A customer opens their own finished request in the CAT editor, edits a
// segment, which reopens the task and gives it to them, and completes it:
// their confirmed segment reaches the setup's TM, the untouched MT does not.
func TestIntegrationPortalCustomerEditsOwnRequest(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	tmpl, err := f.q.GetTemplate(ctx, db.GetTemplateParams{ID: f.template, TenantID: f.tenant})
	if err != nil {
		t.Fatal(err)
	}
	tm := testutil.SeedTM(t, f.q, f.tenant, "Portal TM")
	testutil.SeedTMAssignment(t, f.q, tmpl.SettingsProfileID, tm.ID, "read_write", 1)
	f.enable(nil)

	rec := f.upload("Hello world.\n\nSecond line.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	id := decodeRequest(t, rec).ID
	f.run()
	r := f.editorRefs(id, "fr")
	if n := f.count(`SELECT count(*) FROM translation_memory WHERE tm_id = $1`, tm.ID); n != 0 {
		t.Fatalf("TM rows after the MT run = %d, want 0", n)
	}

	for _, p := range []string{"/api/jobs/%d", "/api/jobs/%d/editor/index", "/api/jobs/%d/workflow/steps"} {
		testutil.AssertStatus(t, f.asReq("GET", path(p, r.job), nil), http.StatusOK)
	}

	rec = f.asReq("PUT", path("/api/files/%d/translations/%d", r.file, r.translation), map[string]any{"human_text": "Bonjour le monde."})
	testutil.AssertStatus(t, rec, http.StatusOK)
	if n := f.count(`SELECT count(*) FROM job_step_assignments WHERE job_id = $1 AND status = 'in_progress' AND assigned_to = $2`, r.job, f.req); n != 1 {
		t.Fatalf("the edit should reopen the task and give it to the customer (%d tasks)", n)
	}
	// While the task is open again the request reads editing, and the
	// download carries the edit.
	rec = f.asReq("GET", path("/api/portal/requests/%d", id), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := decodeRequest(t, rec); got.Status != "editing" || len(got.languages()) != 1 || got.languages()[0].JobID != r.job {
		t.Fatalf("while editing: %+v, want status editing with the job id %d", got, r.job)
	}
	rec = f.asReq("GET", path("/api/portal/requests/%d/download?lang=fr", id), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), "Bonjour le monde.") {
		t.Fatalf("download while editing = %q, want the edit", rec.Body.String())
	}
	testutil.AssertStatus(t, f.asReq("POST", path("/api/jobs/%d/workflow/advance", r.job), nil), http.StatusOK)
	testutil.AssertStatus(t, f.asReq("POST", path("/api/jobs/%d/complete", r.job), nil), http.StatusOK)

	if n := f.count(`SELECT count(*) FROM translation_memory WHERE tm_id = $1`, tm.ID); n != 1 {
		t.Fatalf("TM rows after completing = %d, want only the confirmed segment", n)
	}
	if n := f.count(`SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND target_text = 'Bonjour le monde.' AND status = 'confirmed'`, tm.ID); n != 1 {
		t.Fatal("the TM row should hold the customer's own translation, confirmed")
	}
	if n := f.count(`SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND status = 'pending'`, tm.ID); n != 0 {
		t.Fatalf("pending TM rows after completing = %d, want 0", n)
	}
	rec = f.asReq("GET", path("/api/portal/requests/%d", id), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := decodeRequest(t, rec); got.Status != "done" {
		t.Fatalf("after completing: status %q, want done", got.Status)
	}
}

// A request a manager reopened first stays the customer's to finish: they
// edit the unassigned task and complete it. The editor never offers them to
// add terms, which their role cannot do.
func TestIntegrationPortalCustomerCompletesManagerReopen(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	rec := f.upload("Hello world.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	id := decodeRequest(t, rec).ID
	f.run()
	r := f.editorRefs(id, "fr")

	edit := path("/api/files/%d/translations/%d", r.file, r.translation)
	testutil.AssertStatus(t, f.as(f.pm, "project_manager", "PUT", edit, map[string]any{"human_text": "Bonjour."}), http.StatusOK)
	if n := f.count(`SELECT count(*) FROM job_step_assignments WHERE job_id = $1 AND status = 'in_progress' AND assigned_to IS NULL`, r.job); n != 1 {
		t.Fatalf("the manager's edit should reopen the task unassigned (%d)", n)
	}
	testutil.AssertStatus(t, f.asReq("PUT", edit, map[string]any{"human_text": "Bonjour le monde."}), http.StatusOK)
	testutil.AssertStatus(t, f.asReq("POST", path("/api/jobs/%d/workflow/advance", r.job), nil), http.StatusOK)
	testutil.AssertStatus(t, f.asReq("POST", path("/api/jobs/%d/complete", r.job), nil), http.StatusOK)
	rec = f.asReq("GET", path("/api/portal/requests/%d", id), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := decodeRequest(t, rec); got.Status != "done" {
		t.Fatalf("after completing: status %q, want done", got.Status)
	}

	rec = f.asReq("GET", path("/api/jobs/%d/term-bases", r.job), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if strings.Contains(rec.Body.String(), `"can_add":true`) {
		t.Errorf("term bases tell a customer they may add terms: %s", rec.Body.String())
	}
}

// The editor opens only on the customer's own portal requests: another
// customer, another org's customer and a project made in the app are
// refused; concordance and term lookup name only their own projects.
func TestIntegrationPortalCustomerEditorBarrier(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	rec := f.upload("Mine.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	id := decodeRequest(t, rec).ID
	f.run()
	r := f.editorRefs(id, "fr")

	reads := []string{
		path("/api/jobs/%d", r.job),
		path("/api/jobs/%d/editor/index", r.job),
		path("/api/files/%d/comment-counts?lang=fr", r.file),
		path("/api/translations/%d/history", r.translation),
		path("/api/translations/%d/comments", r.translation),
		path("/api/translations/%d/comments/mentionable", r.translation),
	}
	edit := path("/api/files/%d/translations/%d", r.file, r.translation)
	// The owner reaches each of them: every gate passes their own request.
	for _, p := range reads {
		testutil.AssertStatus(t, f.asReq("GET", p, nil), http.StatusOK)
	}
	// Another customer of the same org passes the route list and is refused
	// by the gate on the request itself (403, not requester_restricted).
	// Another org's customer is refused by the tenant check (404) or the
	// gate.
	for _, tc := range []struct {
		name  string
		user  int64
		codes []int
	}{
		{"another customer", f.req2, []int{http.StatusForbidden}},
		{"a customer of another org", f.otherReq, []int{http.StatusForbidden, http.StatusNotFound}},
	} {
		check := func(what string, rec *httptest.ResponseRecorder) {
			t.Helper()
			if !slices.Contains(tc.codes, rec.Code) || strings.Contains(rec.Body.String(), "requester_restricted") {
				t.Errorf("%s: %s = %d %s, want %v from the request's own gate", tc.name, what, rec.Code, rec.Body.String(), tc.codes)
			}
		}
		for _, p := range reads {
			check("GET "+p, f.as(tc.user, "requester", "GET", p, nil))
		}
		check("edit", f.as(tc.user, "requester", "PUT", edit, map[string]any{"human_text": "Not mine."}))
		check("complete", f.as(tc.user, "requester", "POST", path("/api/jobs/%d/complete", r.job), nil))
	}
	// A manager demoted to customer whose browser token still says manager
	// is checked as a customer, not let through as a manager.
	for _, p := range reads {
		if rec := f.as(f.req2, "project_manager", "GET", p, nil); rec.Code != http.StatusForbidden {
			t.Errorf("demoted, token says manager: GET %s = %d, want 403", p, rec.Code)
		}
	}
	if rec := f.as(f.req2, "project_manager", "PUT", edit, map[string]any{"human_text": "Not mine."}); rec.Code != http.StatusForbidden {
		t.Errorf("demoted, token says manager: edit = %d, want 403", rec.Code)
	}
	if n := f.count(`SELECT count(*) FROM translations WHERE id = $1 AND active_text = 'Not mine.'`, r.translation); n != 0 {
		t.Fatal("another user's edit landed")
	}

	// A project the customer did not make in the portal: the manager's.
	appProject := int64(f.count(`INSERT INTO projects (tenant_id, name, source_language, target_languages, settings_profile_id, created_by)
		SELECT tenant_id, 'App project', source_language, target_languages, settings_profile_id, $2
		FROM projects WHERE id = $1 RETURNING id`, id, f.pm))
	for _, p := range []string{
		path("/api/tms/concordance?project_id=%d&q=Mine", appProject),
		path("/api/terminology/lookup?project_id=%d&source_text=Mine&source_language=en&target_language=fr", appProject),
		path("/api/tms/concordance?template_id=%d&q=Mine", f.template),
	} {
		if rec := f.asReq("GET", p, nil); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, rec.Code)
		}
	}
	// Another customer's portal request is not theirs either; another org's
	// customer does not reach this one's.
	rec = testutil.DoMultipartUpload(t, f.router, "/api/portal/requests", "theirs.txt", []byte("Theirs."),
		map[string]string{"source": "en", "targets": "fr"}, f.req2, f.tenant, "requester")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	theirs := decodeRequest(t, rec).ID
	for _, c := range []struct {
		user    int64
		project int64
	}{{f.req, theirs}, {f.otherReq, id}} {
		for _, p := range []string{
			path("/api/tms/concordance?project_id=%d&q=Mine", c.project),
			path("/api/terminology/lookup?project_id=%d&source_text=Mine&source_language=en&target_language=fr", c.project),
		} {
			if rec := f.as(c.user, "requester", "GET", p, nil); rec.Code != http.StatusNotFound {
				t.Errorf("user %d: GET %s = %d, want 404", c.user, p, rec.Code)
			}
		}
	}
	for _, p := range []string{
		path("/api/tms/concordance?project_id=%d&q=Mine", id),
		path("/api/terminology/lookup?project_id=%d&source_text=Mine&source_language=en&target_language=fr", id),
	} {
		if rec := f.asReq("GET", p, nil); rec.Code != http.StatusOK {
			t.Errorf("GET %s on their own request = %d, want 200 (%s)", p, rec.Code, rec.Body.String())
		}
	}
	// MT preview takes only one of their own segments with its own source:
	// it is not a free text box onto the org's engines.
	var source string
	if err := f.pool.QueryRow(context.Background(), `SELECT s.source_text FROM translations t JOIN segments s ON s.id = t.segment_id WHERE t.id = $1`, r.translation).Scan(&source); err != nil {
		t.Fatal(err)
	}
	preview := func(text string, tid int64) *httptest.ResponseRecorder {
		q := "/api/jobs/%d/mt-preview?source_text=" + url.QueryEscape(text)
		if tid != 0 {
			q += fmt.Sprintf("&translation_id=%d", tid)
		}
		return f.asReq("GET", path(q, r.job), nil)
	}
	testutil.AssertStatus(t, preview(source, r.translation), http.StatusOK)
	testutil.AssertStatus(t, preview("Translate anything else for free.", r.translation), http.StatusBadRequest)
	testutil.AssertStatus(t, preview(source, 0), http.StatusBadRequest)
	// What only managers do stays closed even on their own request.
	for _, c := range []struct{ method, path string }{
		{"POST", path("/api/jobs/%d/translations/lock", r.job)},
		{"POST", path("/api/jobs/%d/mt-apply", r.job)},
		{"POST", path("/api/jobs/%d/ai-step", r.job)},
	} {
		if rec := f.asReq(c.method, c.path, nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s = %d, want 403", c.method, c.path, rec.Code)
		}
	}
}

// A customer completes only a task that an edit reopened: never the MT step
// while it runs, nor one left open because no engine could translate.
func TestIntegrationPortalCustomerCannotCompleteMTStep(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	rec := f.upload("Hello world.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	id := decodeRequest(t, rec).ID
	job := int64(f.count(`SELECT j.id FROM jobs j JOIN files fl ON fl.id = j.file_id WHERE fl.project_id = $1`, id))
	if n := f.count(`SELECT count(*) FROM job_step_assignments WHERE job_id = $1 AND status <> 'completed'`, job); n == 0 {
		t.Fatal("the MT step should be open before the run")
	}
	for _, p := range []string{"/api/jobs/%d/workflow/advance", "/api/jobs/%d/complete"} {
		if rec := f.asReq("POST", path(p, job), nil); rec.Code != http.StatusForbidden {
			t.Errorf("POST %s before the run = %d %s, want 403", path(p, job), rec.Code, rec.Body.String())
		}
	}
	if n := f.count(`SELECT count(*) FROM jobs WHERE id = $1 AND status = 'completed'`, job); n != 0 {
		t.Fatal("the customer completed the MT step")
	}

	// The run leaves the MT step open and unassigned, as it does when no
	// engine could translate the language.
	f.run()
	if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_assignments SET status = 'in_progress', assigned_to = NULL WHERE job_id = $1`, job); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(context.Background(), `UPDATE jobs SET status = 'in_progress', current_step = 'Pre-translation' WHERE id = $1`, job); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/api/jobs/%d/workflow/advance", "/api/jobs/%d/complete"} {
		if rec := f.asReq("POST", path(p, job), nil); rec.Code != http.StatusForbidden {
			t.Errorf("POST %s on an open MT step = %d %s, want 403", path(p, job), rec.Code, rec.Body.String())
		}
	}
}

// A customer's edit reopens a task someone holds without taking it from
// them.
func TestIntegrationPortalCustomerKeepsAssignee(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	rec := f.upload("Hello world.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	id := decodeRequest(t, rec).ID
	f.run()
	r := f.editorRefs(id, "fr")
	if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_assignments SET assigned_to = $2 WHERE job_id = $1`, r.job, f.pm); err != nil {
		t.Fatal(err)
	}
	testutil.AssertStatus(t, f.asReq("PUT", path("/api/files/%d/translations/%d", r.file, r.translation), map[string]any{"human_text": "Bonjour."}), http.StatusOK)
	if n := f.count(`SELECT count(*) FROM job_step_assignments WHERE job_id = $1 AND status = 'in_progress' AND assigned_to = $2`, r.job, f.pm); n != 1 {
		t.Fatalf("the reopened task should stay with its assignee (%d)", n)
	}
}

// A customer downloads the QA report of their own request from the editor,
// as they run QA there; another customer is refused by the request's own
// gate, not the route list.
func TestIntegrationPortalCustomerExportsQAReport(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	rec := f.upload("Mine.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	id := decodeRequest(t, rec).ID
	f.run()
	r := f.editorRefs(id, "fr")

	rec = f.as(f.owner, "owner", "POST", "/api/qa-profiles", map[string]string{"name": "Portal QA"})
	testutil.AssertStatus(t, rec, http.StatusCreated)
	profile := testutil.DecodeData[struct {
		ID int64 `json:"id"`
	}](t, rec)
	testutil.AssertStatus(t, f.as(f.owner, "owner", "POST", path("/api/qa-profiles/%d/rules", profile.ID),
		map[string]any{"check_type": "number_consistency", "enabled": true, "severity": "error"}), http.StatusOK)
	testutil.AssertStatus(t, f.as(f.owner, "owner", "PATCH", path("/api/projects/%d/settings", id),
		map[string]any{"qa_profile_id": profile.ID}), http.StatusOK)

	export := path("/api/jobs/%d/qa-report/export", r.job)
	rec = f.asReq("POST", export, nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if body := rec.Body.String(); !strings.Contains(body, "1 segment checked") || !strings.HasSuffix(strings.TrimSpace(body), "</html>") {
		t.Errorf("the customer's report: want the whole page on their segment: %s", body)
	}
	rec = f.as(f.req2, "requester", "POST", export, nil)
	if rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "requester_restricted") {
		t.Errorf("another customer: %d %s, want 403 from the request's own gate", rec.Code, rec.Body.String())
	}
}

// A customer on their own portal request works the comment threads like
// anyone on the segment: they reply, resolve and reopen. Another customer
// of the org is refused by the request's own gate.
func TestIntegrationPortalCustomerCommentThreads(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	rec := f.upload("Mine.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	id := decodeRequest(t, rec).ID
	f.run()
	r := f.editorRefs(id, "fr")

	comments := path("/api/translations/%d/comments", r.translation)
	rec = f.asReq("POST", comments, map[string]any{"content": "Is this right?"})
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var root struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &root); err != nil {
		t.Fatal(err)
	}
	testutil.AssertStatus(t, f.asReq("POST", comments, map[string]any{"content": "Yes.", "parent_id": root.Data.ID}), http.StatusCreated)

	// The @ list names the org's staff on the request, never another
	// customer.
	rec = f.asReq("GET", comments+"/mentionable", nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	wantList := fmt.Sprintf(`{"data":[{"kind":"user","id":%d,"name":"owner@portal.test"},{"kind":"user","id":%d,"name":"pm@portal.test"}]}`, f.owner, f.pm)
	if got := strings.TrimSpace(rec.Body.String()); got != wantList {
		t.Fatalf("the customer's mention list = %s, want %s", got, wantList)
	}

	resolve := path("%s/%d/resolve", comments, root.Data.ID)
	reopen := path("%s/%d/reopen", comments, root.Data.ID)
	for _, p := range []string{resolve, reopen} {
		if rec := f.as(f.req2, "requester", "POST", p, nil); rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "requester_restricted") {
			t.Errorf("another customer: POST %s = %d %s, want 403 from the request's own gate", p, rec.Code, rec.Body.String())
		}
	}
	testutil.AssertStatus(t, f.asReq("POST", resolve, nil), http.StatusNoContent)
	if n := f.count(`SELECT count(*) FROM segment_comments WHERE id = $1 AND resolved_at IS NOT NULL`, root.Data.ID); n != 1 {
		t.Fatal("the customer's resolve did not land")
	}
	testutil.AssertStatus(t, f.asReq("POST", reopen, nil), http.StatusNoContent)
	if n := f.count(`SELECT count(*) FROM segment_comments WHERE id = $1 AND resolved_at IS NULL`, root.Data.ID); n != 1 {
		t.Fatal("the customer's reopen did not land")
	}
}

// A customer sees the document preview of their own request in the editor,
// as they export it; another customer is refused by the request's own gate,
// not the route list.
func TestIntegrationPortalCustomerPreviewsOwnRequest(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	rec := f.upload("Mine.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	id := decodeRequest(t, rec).ID
	f.run()
	r := f.editorRefs(id, "fr")

	preview := path("/api/jobs/%d/preview?side=source", r.job)
	rec = f.asReq("GET", preview, nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	doc := testutil.DecodeData[struct {
		Kind string `json:"kind"`
		HTML string `json:"html"`
	}](t, rec)
	if doc.Kind != "html" || !strings.Contains(doc.HTML, "Mine.") {
		t.Errorf("the customer's preview: want the source as HTML, got kind %q: %s", doc.Kind, doc.HTML)
	}
	rec = f.as(f.req2, "requester", "GET", preview, nil)
	if rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "requester_restricted") {
		t.Errorf("another customer: %d %s, want 403 from the request's own gate", rec.Code, rec.Body.String())
	}
}
