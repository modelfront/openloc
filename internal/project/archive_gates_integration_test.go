package project_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// codedErrorResp is the error envelope with a machine-readable code.
type codedErrorResp struct {
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}

// An archived project is read-only: one write per gated route group answers
// 409 project_archived and changes nothing, as a role the route admits. Reads,
// a saved analysis, letting go of a segment hold, stopping a run and deleting
// the project stay open. Once unarchived, every refused write goes through and changes its row.
func TestIntegrationProjectArchive_ReadOnly(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	enq := &testutil.RecordingEnqueuer{}
	router := apptest.NewTestRouterWithEnqueuer(pool, enq)
	tenant := testutil.SeedTenant(t, q, "TestCorp")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@test.com", "pass", "owner")
	pm := testutil.SeedUserWithRole(t, q, tenant.ID, "pm@test.com", "pass", "project_manager")
	customer := testutil.SeedUserWithRole(t, q, tenant.ID, "customer@test.com", "pass", "requester")

	// A portal request the customer sent. Each write changes a row of its own
	// (the two renames set different names), so the writes after unarchive
	// pass in any order.
	p := testutil.SeedProject(t, q, tenant.ID, "Request", "en", []string{"de", "fr"})
	mustExecArchive(t, pool, `UPDATE projects SET created_via = 'portal', created_by = $2 WHERE id = $1`, p.ID, customer.ID)
	fileA := testutil.SeedFile(t, q, p.ID, "a.txt", db.FileFormatTxt)
	fileB := testutil.SeedFile(t, q, p.ID, "b.txt", db.FileFormatTxt)
	seg := testutil.SeedSegment(t, q, fileA.ID, "Hello", 0)
	tr := testutil.SeedTranslation(t, q, seg.ID, "de", db.TranslationStatusNeedsReview)
	mustExecArchive(t, pool, `UPDATE translations SET active_text = 'Hallo', locked = true WHERE id = $1`, tr.ID)
	// A French segment with two stored findings: one to ignore and un-ignore,
	// and one no QA check makes, which a fresh run prunes.
	trFR := testutil.SeedTranslation(t, q, seg.ID, "fr", db.TranslationStatusNeedsReview)
	mustExecArchive(t, pool, `INSERT INTO qa_results (translation_id, check_type, severity, message)
		VALUES ($1, 'punctuation', 'info', 'Check the end'), ($1, 'stale', 'info', 'Pruned by a run')`, trFR.ID)
	jobDE := testutil.SeedJob(t, q, fileA.ID, "de")
	jobFR := testutil.SeedJob(t, q, fileA.ID, "fr")
	task := testutil.SeedJobStep(t, q, p.SettingsProfileID, jobFR.ID, nil)
	scopeJob := testutil.SeedJob(t, q, fileB.ID, "de")
	// A Domain value, picked on another project, for the label write.
	labelled := testutil.SeedProject(t, q, tenant.ID, "Labelled", "en", []string{"de"})
	domain := testutil.SeedProjectSystemLabel(t, q, tenant.ID, labelled.ID, "domain", "Legal")

	as := func(u db.User, role, method, path string, body any) func() *httptest.ResponseRecorder {
		return func() *httptest.ResponseRecorder {
			return testutil.DoRequestWithRole(t, router, method, path, body, u.ID, tenant.ID, role)
		}
	}
	upload := func() *httptest.ResponseRecorder {
		return testutil.DoMultipartUpload(t, router, fmt.Sprintf("/api/projects/%d/files", p.ID),
			"c.txt", []byte("Good morning."), nil, owner.ID, tenant.ID, "owner")
	}
	// state reads, as text, the one value the write changes.
	state := func(sql string, arg int64) string {
		t.Helper()
		var v string
		if err := pool.QueryRow(ctx, sql, arg).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}

	gates := []struct {
		name   string
		do     func() *httptest.ResponseRecorder
		read   string
		arg    int64
		wantOK int
	}{
		{"rename project", as(pm, "project_manager", "PATCH", fmt.Sprintf("/api/projects/%d", p.ID), map[string]any{"name": "Renamed by a manager"}),
			`SELECT name FROM projects WHERE id = $1`, p.ID, http.StatusOK},
		{"set labels", as(pm, "project_manager", "PUT", fmt.Sprintf("/api/projects/%d/labels", p.ID), map[string]any{
			"labels": []map[string]int64{{"label_definition_id": domain.LabelDefinitionID, "label_value_id": domain.ID}}}),
			`SELECT count(*)::text FROM project_labels WHERE project_id = $1`, p.ID, http.StatusOK},
		{"upload file", upload,
			`SELECT count(*)::text FROM files WHERE project_id = $1`, p.ID, http.StatusCreated},
		{"unlock segment", as(owner, "owner", "POST", fmt.Sprintf("/api/files/%d/translations/%d/unlock", fileA.ID, tr.ID), nil),
			`SELECT locked::text FROM translations WHERE id = $1`, tr.ID, http.StatusOK},
		{"complete job", as(owner, "owner", "POST", fmt.Sprintf("/api/jobs/%d/complete", jobDE.ID), nil),
			`SELECT status FROM jobs WHERE id = $1`, jobDE.ID, http.StatusOK},
		{"comment", as(owner, "owner", "POST", fmt.Sprintf("/api/translations/%d/comments", tr.ID), map[string]any{"content": "Check the greeting."}),
			`SELECT count(*)::text FROM segment_comments WHERE translation_id = $1`, tr.ID, http.StatusCreated},
		{"assign task", as(pm, "project_manager", "POST", fmt.Sprintf("/api/projects/%d/tasks/assign", p.ID), map[string]any{
			"task_ids": []int64{task}, "user_id": owner.ID}),
			`SELECT coalesce(assigned_to::text, '') FROM job_step_assignments WHERE id = $1`, task, http.StatusOK},
		{"pre-translate", as(pm, "project_manager", "POST", fmt.Sprintf("/api/projects/%d/pretranslate", p.ID), nil),
			`SELECT count(*)::text FROM project_events WHERE project_id = $1 AND event_type = 'project.pretranslate_started'`, p.ID, http.StatusAccepted},
		{"complete editor scope", as(owner, "owner", "POST", fmt.Sprintf("/api/projects/%d/editor/complete?jobs=%d", p.ID, scopeJob.ID), map[string]any{}),
			`SELECT status FROM jobs WHERE id = $1`, scopeJob.ID, http.StatusOK},
		{"rename portal request", as(customer, "requester", "PATCH", fmt.Sprintf("/api/portal/requests/%d", p.ID), map[string]any{"name": "Renamed by the customer"}),
			`SELECT name FROM projects WHERE id = $1`, p.ID, http.StatusOK},
		// The segment QA writes are gated route by route, not as a group.
		{"ignore QA finding", as(owner, "owner", "POST", fmt.Sprintf("/api/translations/%d/qa/punctuation/ignore", trFR.ID), nil),
			`SELECT ignored::text FROM qa_results WHERE translation_id = $1 AND check_type = 'punctuation'`, trFR.ID, http.StatusOK},
		{"un-ignore QA finding", as(owner, "owner", "DELETE", fmt.Sprintf("/api/translations/%d/qa/punctuation/ignore", trFR.ID), nil),
			`SELECT ignored::text FROM qa_results WHERE translation_id = $1 AND check_type = 'punctuation'`, trFR.ID, http.StatusOK},
		{"run segment QA", as(owner, "owner", "POST", fmt.Sprintf("/api/translations/%d/qa", trFR.ID), nil),
			`SELECT count(*)::text FROM qa_results WHERE translation_id = $1 AND check_type = 'stale'`, trFR.ID, http.StatusOK},
	}

	setArchived(t, router, "archive", p.ID, owner.ID, tenant.ID)

	for _, g := range gates {
		before := state(g.read, g.arg)
		rec := g.do()
		var body codedErrorResp
		testutil.DecodeJSON(t, rec, &body)
		if rec.Code != http.StatusConflict || body.Error.Code != "project_archived" {
			t.Errorf("%s on an archived project: got %d code %q, want 409 project_archived (body=%s)",
				g.name, rec.Code, body.Error.Code, rec.Body.String())
		}
		if after := state(g.read, g.arg); after != before {
			t.Errorf("%s on an archived project changed %q to %q", g.name, before, after)
		}
	}
	if len(enq.Pipelines) != 0 {
		t.Errorf("writes on an archived project queued %d pipeline runs, want none", len(enq.Pipelines))
	}

	// A linguist outside the editor scope is refused for that, as on a project
	// not archived: the gate tells them nothing about the project.
	outsider := testutil.SeedUserWithRole(t, q, tenant.ID, "linguist@test.com", "pass", "linguist")
	rec := as(outsider, "linguist", "POST", fmt.Sprintf("/api/projects/%d/editor/propagate?jobs=%d", p.ID, scopeJob.ID), map[string]any{})()
	var refused codedErrorResp
	testutil.DecodeJSON(t, rec, &refused)
	if rec.Code != http.StatusForbidden || refused.Error.Code != "forbidden" {
		t.Errorf("editor scope write by an unassigned linguist: got %d code %q, want 403 forbidden (body=%s)",
			rec.Code, refused.Error.Code, rec.Body.String())
	}

	// Another customer's write to the request answers the portal's 404, as
	// for any request not theirs: the gate tells them nothing about it.
	other := testutil.SeedUserWithRole(t, q, tenant.ID, "other@test.com", "pass", "requester")
	probe := as(other, "requester", "PATCH", fmt.Sprintf("/api/portal/requests/%d", p.ID), map[string]any{"name": "Probed"})()
	testutil.AssertStatus(t, probe, http.StatusNotFound)

	// Open on an archived project.
	rec = testutil.DoRequestWithRole(t, router, "GET", fmt.Sprintf("/api/projects/%d", p.ID), nil, pm.ID, tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var project archiveResp
	testutil.DecodeJSON(t, rec, &project)
	if project.Data.ArchivedAt == nil {
		t.Errorf("GET project: archived_at is null, want the stamp")
	}

	rec = testutil.DoRequestWithRole(t, router, "GET", fmt.Sprintf("/api/jobs/%d", jobDE.ID), nil, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var job struct {
		Data struct {
			ProjectArchived bool `json:"project_archived"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &job)
	if !job.Data.ProjectArchived {
		t.Errorf("GET job: project_archived is false, want true")
	}

	analyses := `SELECT count(*)::text FROM analyses WHERE project_id = $1`
	rec = testutil.DoRequestWithRole(t, router, "POST", fmt.Sprintf("/api/projects/%d/analyses", p.ID),
		map[string]any{"job_ids": []int64{jobDE.ID}}, pm.ID, tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	if n := state(analyses, p.ID); n != "1" {
		t.Errorf("save analysis: %s analyses stored, want 1", n)
	}

	testutil.SeedHold(t, q, tenant.ID, jobDE.ID, tr.ID, owner.ID)
	holds := `SELECT count(*)::text FROM translation_holds WHERE translation_id = $1`
	rec = testutil.DoRequestWithRole(t, router, "DELETE", fmt.Sprintf("/api/jobs/%d/holds/%d?tab_id=tab-1", jobDE.ID, tr.ID),
		nil, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusNoContent)
	if n := state(holds, tr.ID); n != "0" {
		t.Errorf("release hold: %s holds left, want 0", n)
	}

	// Stopping a run halts automation rather than changing the work.
	running := testutil.SeedJob(t, q, fileB.ID, "fr")
	mustExecArchive(t, pool, `UPDATE jobs SET status = 'queued', current_step = 'Queued for pre-translation' WHERE id = $1`, running.ID)
	rec = testutil.DoRequestWithRole(t, router, "POST", fmt.Sprintf("/api/jobs/%d/stop", running.ID), nil, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusAccepted)
	if v := state(`SELECT (stop_requested_at IS NOT NULL)::text FROM jobs WHERE id = $1`, running.ID); v != "true" {
		t.Errorf("stop: stop_requested = %s, want true", v)
	}

	doomed := testutil.SeedProject(t, q, tenant.ID, "Doomed", "en", []string{"de"})
	setArchived(t, router, "archive", doomed.ID, owner.ID, tenant.ID)
	rec = testutil.DoRequestWithRole(t, router, "DELETE", fmt.Sprintf("/api/projects/%d", doomed.ID), nil, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusNoContent)
	rec = testutil.DoRequestWithRole(t, router, "GET", fmt.Sprintf("/api/projects/%d", doomed.ID), nil, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusNotFound)

	// Unarchived, every refused write goes through.
	setArchived(t, router, "unarchive", p.ID, owner.ID, tenant.ID)
	for _, g := range gates {
		before := state(g.read, g.arg)
		rec := g.do()
		if rec.Code != g.wantOK {
			t.Errorf("%s after unarchive: got %d, want %d (body=%s)", g.name, rec.Code, g.wantOK, rec.Body.String())
		}
		if after := state(g.read, g.arg); after == before {
			t.Errorf("%s after unarchive left %q unchanged", g.name, before)
		}
	}
}
