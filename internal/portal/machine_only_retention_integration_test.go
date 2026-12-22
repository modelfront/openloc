package portal_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"openloc/internal/machineonly"
	"openloc/internal/testutil"
)

const age31 = 31 * 24 * time.Hour

// A Raw MT request is a machine-only project: nothing its real paths write
// keeps it past 30 days. The request runs, is done and is downloaded in the
// portal; a manager exports its finished file and downloads its source in
// the app.
func TestIntegrationPortalRawMTRequestIsDeletedAfter30Days(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.enable(nil)

	rec := f.upload("Hello world.", []string{"fr", "de"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	req := decodeRequest(t, rec)
	f.run()
	rec = f.asReq("GET", path("/api/portal/requests/%d", req.ID), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	got := decodeRequest(t, rec)
	if got.Status != "done" {
		t.Fatalf("status %q, want done", got.Status)
	}
	testutil.AssertStatus(t, f.asReq("GET", path("/api/portal/requests/%d/download?lang=fr", req.ID), nil), http.StatusOK)
	fileID, jobID := got.Files[0].ID, got.languages()[0].JobID
	testutil.AssertStatus(t, f.as(f.pm, "project_manager", "GET", path("/api/files/%d/export?lang=fr", fileID), nil), http.StatusOK)
	testutil.AssertStatus(t, f.as(f.pm, "project_manager", "GET", path("/api/jobs/%d/export", jobID), nil), http.StatusOK)
	testutil.AssertStatus(t, f.as(f.pm, "project_manager", "GET", path("/api/files/%d/download", fileID), nil), http.StatusOK)

	if n := f.count(`SELECT count(*) FROM workflow_steps ws JOIN projects p ON p.settings_profile_id = ws.settings_profile_id
		WHERE p.id = $1`, req.ID); n == 0 {
		t.Fatal("the request has no workflow steps: the sweep would keep it forever")
	}
	testutil.AgeProject(t, f.pool, req.ID, age31)
	if err := machineonly.New(f.q).Sweep(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if f.count(`SELECT count(*) FROM projects WHERE id = $1 AND deleted_at IS NOT NULL`, req.ID) != 1 {
		t.Errorf("the request idle 31 days was kept: %s", testutil.MachineOnlyState(t, f.pool, req.ID))
	}
}

// A failed Raw MT request a manager re-ran is kept: the re-run is a person's
// action, and an unlock before it leaves no other trace once the re-run
// closes the job. A lock is refused on the failed run's empty rows.
func TestIntegrationPortalRerunKeepsRawMTRequest(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.enable(nil)
	setEngine := func(engineType string) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, `UPDATE mt_engines SET engine_type = $2 WHERE id = $1`, f.mockEngine, engineType); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name   string
		before func(fileID, translationID int64)
	}{
		{"re-run", func(int64, int64) {}},
		{"unlock, then re-run", func(fileID, translationID int64) {
			if _, err := f.pool.Exec(ctx, `UPDATE translations SET locked = true WHERE id = $1`, translationID); err != nil {
				t.Fatal(err)
			}
			testutil.AssertStatus(t, f.as(f.pm, "project_manager", "POST", path("/api/files/%d/translations/%d/unlock", fileID, translationID), nil), http.StatusOK)
		}},
	}
	ids := make([]int64, len(cases))
	for i, c := range cases {
		setEngine("deepl") // not installed: the run fails
		rec := f.upload("Good morning.", []string{"fr"}, 0)
		testutil.AssertStatus(t, rec, http.StatusCreated)
		req := decodeRequest(t, rec)
		f.runAllowingFailures()
		setEngine("mock")
		jobID, fileID := req.languages()[0].JobID, req.Files[0].ID
		if n := f.count(`SELECT count(*) FROM jobs WHERE id = $1 AND status = 'failed'`, jobID); n != 1 {
			t.Fatalf("%s: the run with no engine did not fail: %s", c.name, testutil.MachineOnlyState(t, f.pool, req.ID))
		}
		var translationID int64
		if err := f.pool.QueryRow(ctx, `SELECT tr.id FROM translations tr JOIN segments s ON s.id = tr.segment_id
			WHERE s.file_id = $1 ORDER BY tr.id LIMIT 1`, fileID).Scan(&translationID); err != nil {
			t.Fatalf("%s: no translation row on the failed job: %v", c.name, err)
		}
		c.before(fileID, translationID)
		testutil.AssertStatus(t, f.as(f.pm, "project_manager", "POST", path("/api/jobs/%d/rerun", jobID), nil), http.StatusAccepted)
		f.run()
		if n := f.count(`SELECT count(*) FROM jobs WHERE id = $1 AND status = 'completed'`, jobID); n != 1 {
			t.Fatalf("%s: the re-run did not complete the job: %s", c.name, testutil.MachineOnlyState(t, f.pool, req.ID))
		}
		testutil.AgeProject(t, f.pool, req.ID, 400*24*time.Hour)
		ids[i] = req.ID
	}
	if err := machineonly.New(f.q).Sweep(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		if f.count(`SELECT count(*) FROM projects WHERE id = $1 AND deleted_at IS NOT NULL`, ids[i]) != 0 {
			t.Errorf("%s: the request was deleted: %s", c.name, testutil.MachineOnlyState(t, f.pool, ids[i]))
		}
	}
}

// A person's action in a finished Raw MT request, through the real handler,
// keeps the request at any age.
func TestIntegrationPortalPersonActionKeepsRawMTRequest(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.enable(nil)
	type target struct{ project, file, job, translation int64 }
	pm := func(method, url string, body any) {
		t.Helper()
		rec := f.as(f.pm, "project_manager", method, url, body)
		if rec.Code >= 300 {
			t.Fatalf("%s %s: status %d: %s", method, url, rec.Code, rec.Body.String())
		}
	}
	sql := func(query string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name string
		act  func(target)
	}{
		{"edit and confirm a segment", func(x target) {
			pm("PUT", path("/api/files/%d/translations/%d", x.file, x.translation), map[string]any{"human_text": "Bonjour tout le monde."})
		}},
		{"confirm a selection", func(x target) {
			pm("POST", path("/api/jobs/%d/translations/confirm", x.job), map[string]any{"translation_ids": []int64{x.translation}})
		}},
		{"approve all", func(x target) { pm("POST", path("/api/jobs/%d/translations/confirm-all", x.job), nil) }},
		{"export the XLIFF", func(x target) { pm("GET", path("/api/jobs/%d/export?format=xliff", x.job), nil) }},
		{"export a review file", func(x target) { pm("GET", path("/api/jobs/%d/export?format=review_docx", x.job), nil) }},
		{"export the SDLXLIFF of the file", func(x target) {
			pm("GET", path("/api/files/%d/export?lang=fr&format=sdlxliff", x.file), nil)
		}},
		{"lock", func(x target) { pm("POST", path("/api/files/%d/translations/%d/lock", x.file, x.translation), nil) }},
		{"unlock", func(x target) {
			sql(`UPDATE translations SET locked = true WHERE id = $1`, x.translation)
			pm("POST", path("/api/files/%d/translations/%d/unlock", x.file, x.translation), nil)
		}},
		{"clear", func(x target) { pm("POST", path("/api/files/%d/translations/%d/clear", x.file, x.translation), nil) }},
		{"comment", func(x target) {
			pm("POST", path("/api/translations/%d/comments", x.translation), map[string]any{"content": "Check the tone."})
		}},
		{"ignore a QA finding", func(x target) {
			sql(`INSERT INTO qa_results (translation_id, check_type, severity, message) VALUES ($1, 'trailing_punctuation', 'warning', 'Ends differently')`, x.translation)
			pm("POST", path("/api/translations/%d/qa/trailing_punctuation/ignore", x.translation), nil)
		}},
	}
	targets := make([]target, len(cases))
	for i := range cases {
		rec := f.upload("Hello world.", []string{"fr"}, 0)
		testutil.AssertStatus(t, rec, http.StatusCreated)
		req := decodeRequest(t, rec)
		f.run()
		x := target{project: req.ID, file: req.Files[0].ID, job: req.languages()[0].JobID}
		if err := f.pool.QueryRow(ctx, `SELECT tr.id FROM translations tr JOIN segments s ON s.id = tr.segment_id
			WHERE s.file_id = $1 ORDER BY tr.id LIMIT 1`, x.file).Scan(&x.translation); err != nil {
			t.Fatal(err)
		}
		targets[i] = x
	}
	for i, c := range cases {
		c.act(targets[i])
		testutil.AgeProject(t, f.pool, targets[i].project, 400*24*time.Hour)
	}
	if err := machineonly.New(f.q).Sweep(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		state := testutil.MachineOnlyState(t, f.pool, targets[i].project)
		if f.count(`SELECT count(*) FROM projects WHERE id = $1 AND deleted_at IS NOT NULL`, targets[i].project) != 0 {
			t.Errorf("%s: the request was deleted: %s", c.name, state)
			continue
		}
		t.Logf("%s: kept: %s", c.name, state)
	}
}

// A person's lock, unlock, unconfirm, bulk Confirm or "Approve all" of
// machine-approved rows while the job's machine run is still open keeps the
// request, after the run closes the job later. The control request goes
// through the same steps with no action and is deleted. So is every case but
// an unconfirm with markPersonWrite a no-op, and an unconfirm that records no
// history event.
func TestIntegrationPortalPersonWriteDuringRunKeepsRawMTRequest(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.enable(nil)
	type target struct{ project, file, job, translation int64 }
	pm := func(method, url string, body any) {
		t.Helper()
		rec := f.as(f.pm, "project_manager", method, url, body)
		if rec.Code >= 300 {
			t.Fatalf("%s %s: status %d: %s", method, url, rec.Code, rec.Body.String())
		}
	}
	sql := func(query string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name   string
		locked bool
		// wrote holds when the person's write landed.
		wrote string
		act   func(target)
	}{
		{"lock", false, "locked", func(x target) {
			pm("POST", path("/api/files/%d/translations/%d/lock", x.file, x.translation), nil)
		}},
		{"lock a selection", false, "locked", func(x target) {
			pm("POST", path("/api/jobs/%d/translations/lock", x.job), map[string]any{"translation_ids": []int64{x.translation}})
		}},
		{"unlock", true, "NOT locked", func(x target) {
			pm("POST", path("/api/files/%d/translations/%d/unlock", x.file, x.translation), nil)
		}},
		{"unlock a selection", true, "NOT locked", func(x target) {
			pm("POST", path("/api/jobs/%d/translations/unlock", x.job), map[string]any{"translation_ids": []int64{x.translation}})
		}},
		{"confirm a selection", false, "status = 'auto_approved'", func(x target) {
			pm("POST", path("/api/jobs/%d/translations/confirm", x.job), map[string]any{"translation_ids": []int64{x.translation}})
		}},
		{"approve all", false, "status = 'auto_approved'", func(x target) { pm("POST", path("/api/jobs/%d/translations/confirm-all", x.job), nil) }},
		{"unconfirm", false, "status = 'needs_review'", func(x target) {
			sql(`UPDATE translations SET status = 'auto_approved' WHERE id = $1`, x.translation)
			pm("POST", path("/api/files/%d/translations/%d/unconfirm", x.file, x.translation), nil)
		}},
		{"unconfirm a selection", false, "status = 'needs_review'", func(x target) {
			sql(`UPDATE translations SET status = 'auto_approved' WHERE id = $1`, x.translation)
			pm("POST", path("/api/jobs/%d/translations/unconfirm", x.job), map[string]any{"translation_ids": []int64{x.translation}})
		}},
	}
	prepare := func(name string, locked bool, wrote string, act func(target)) target {
		t.Helper()
		rec := f.upload("Hello world.", []string{"fr"}, 0)
		testutil.AssertStatus(t, rec, http.StatusCreated)
		req := decodeRequest(t, rec)
		f.run()
		x := target{project: req.ID, file: req.Files[0].ID, job: req.languages()[0].JobID}
		if err := f.pool.QueryRow(ctx, `SELECT tr.id FROM translations tr JOIN segments s ON s.id = tr.segment_id
			WHERE s.file_id = $1 ORDER BY tr.id LIMIT 1`, x.file).Scan(&x.translation); err != nil {
			t.Fatal(err)
		}
		// The machine approved the row, and its run is still open.
		sql(`UPDATE translations SET status = 'needs_review', predict_outcome = 'approved', edited_by = NULL, locked = $2 WHERE id = $1`,
			x.translation, locked)
		sql(`UPDATE jobs SET status = 'in_progress' WHERE id = $1`, x.job)
		sql(`UPDATE job_step_assignments SET status = 'in_progress', completed_at = NULL WHERE job_id = $1`, x.job)
		act(x)
		if n := f.count(`SELECT count(*) FROM translations WHERE id = $1 AND `+wrote, x.translation); n != 1 {
			t.Fatalf("%s: the write did not land", name)
		}
		if n := f.count(`SELECT count(*) FROM translations WHERE id = $1 AND edited_by IS NULL`, x.translation); n != 1 {
			t.Fatalf("%s: the write marked the row as a person's edit; the case tests nothing", name)
		}
		// The run closes the job after the person's write.
		sql(`UPDATE job_step_assignments SET status = 'completed', completed_at = clock_timestamp() WHERE job_id = $1`, x.job)
		sql(`UPDATE jobs SET status = 'completed', updated_at = clock_timestamp() + interval '1 second' WHERE id = $1`, x.job)
		testutil.AgeProject(t, f.pool, x.project, age31)
		return x
	}
	targets := make([]target, len(cases))
	for i, c := range cases {
		targets[i] = prepare(c.name, c.locked, c.wrote, c.act)
	}
	control := prepare("no action", false, "status = 'needs_review'", func(target) {})
	if err := machineonly.New(f.q).Sweep(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if f.count(`SELECT count(*) FROM projects WHERE id = $1 AND deleted_at IS NOT NULL`, control.project) != 1 {
		t.Fatalf("the request with no action was kept: every case below proves nothing: %s", testutil.MachineOnlyState(t, f.pool, control.project))
	}
	for i, c := range cases {
		if f.count(`SELECT count(*) FROM projects WHERE id = $1 AND deleted_at IS NOT NULL`, targets[i].project) != 0 {
			t.Errorf("%s: the request was deleted: %s", c.name, testutil.MachineOnlyState(t, f.pool, targets[i].project))
		}
	}
}
