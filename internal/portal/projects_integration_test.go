package portal_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"openloc/internal/testutil"
)

// listedIDs reads the project ids of a project list response.
func listedIDs(t *testing.T, body []byte) []int64 {
	t.Helper()
	var out struct {
		Data []struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	ids := make([]int64, 0, len(out.Data))
	for _, p := range out.Data {
		ids = append(ids, p.ID)
	}
	return ids
}

// A customer sees their own portal requests as projects, in the app and by
// access key: the list, one project, its jobs, its downloads and their tasks.
// Another customer's request and a project made in the app stay hidden, and
// the rest of a project's routes stay closed.
func TestIntegrationPortalCustomerProjects(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	rec := f.upload("Mine.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	mine := decodeRequest(t, rec).ID
	rec = testutil.DoMultipartUpload(t, f.router, "/api/portal/requests", "theirs.txt", []byte("Theirs."),
		map[string]string{"source": "en", "targets": "fr"}, f.req2, f.tenant, "requester")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	theirs := decodeRequest(t, rec).ID
	f.run()
	appProject := f.appProject(mine)
	my, their := f.editorRefs(mine, "fr"), f.editorRefs(theirs, "fr")

	// The list holds their own requests only, whatever the filters ask.
	for _, q := range []string{"", "?created_via=app", "?created_via=all", path("?created_by=%d", f.req2)} {
		rec := f.asReq("GET", "/api/projects"+q, nil)
		testutil.AssertStatus(t, rec, http.StatusOK)
		if got := listedIDs(t, rec.Body.Bytes()); !slices.Equal(got, []int64{mine}) {
			t.Errorf("GET /api/projects%s = %v, want only %d", q, got, mine)
		}
	}
	for _, p := range []string{"/api/projects/%d", "/api/projects/%d/jobs"} {
		testutil.AssertStatus(t, f.asReq("GET", path(p, mine), nil), http.StatusOK)
		for _, other := range []int64{theirs, appProject} {
			if rec := f.asReq("GET", path(p, other), nil); rec.Code != http.StatusNotFound {
				t.Errorf("GET %s = %d, want 404", path(p, other), rec.Code)
			}
		}
	}
	testutil.AssertStatus(t, f.asReq("GET", path("/api/files/%d/download", my.file), nil), http.StatusOK)
	if rec := f.asReq("GET", path("/api/files/%d/download", their.file), nil); rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Errorf("download of another customer's file = %d, want 403 or 404", rec.Code)
	}
	testutil.AssertStatus(t, f.asReq("POST", path("/api/projects/%d/download", mine), map[string]any{"format": "source", "job_ids": []int64{my.job}}), http.StatusOK)
	if rec := f.asReq("POST", path("/api/projects/%d/download", mine), map[string]any{"format": "source", "job_ids": []int64{their.job}}); rec.Code < 400 {
		t.Errorf("download of another customer's job through their own project = %d, want refused", rec.Code)
	}
	if rec := f.asReq("POST", path("/api/projects/%d/download", theirs), map[string]any{"format": "source", "job_ids": []int64{their.job}}); rec.Code != http.StatusNotFound {
		t.Errorf("download from another customer's project = %d, want 404", rec.Code)
	}
	// Their tasks are on their own requests only: a task of someone else's
	// project given to them (a manager may assign any member) stays out.
	testutil.AssertStatus(t, f.asReq("PUT", path("/api/files/%d/translations/%d", my.file, my.translation), map[string]any{"human_text": "Le mien."}), http.StatusOK)
	testutil.AssertStatus(t, f.as(f.pm, "project_manager", "PUT", path("/api/files/%d/translations/%d", their.file, their.translation), map[string]any{"human_text": "Le leur."}), http.StatusOK)
	if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_assignments SET assigned_to = $2 WHERE job_id = $1 AND status = 'in_progress'`, their.job, f.req); err != nil {
		t.Fatal(err)
	}
	rec = f.asReq("GET", "/api/tasks", nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var tasks struct {
		Data []struct {
			JobID int64 `json:"job_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tasks); err != nil {
		t.Fatal(err)
	}
	if len(tasks.Data) != 1 || tasks.Data[0].JobID != my.job {
		t.Errorf("GET /api/tasks = %+v, want only their own job %d", tasks.Data, my.job)
	}
	testutil.AssertStatus(t, f.asReq("GET", "/api/tasks/steps", nil), http.StatusOK)

	// The rest of a project stays closed, their own included (the tabs a
	// customer reads are in project_tabs_integration_test.go).
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/projects/creators"},
		{"GET", path("/api/projects/%d/labels", mine)},
		{"GET", path("/api/projects/%d/files", mine)},
		{"GET", path("/api/projects/%d/analysis", mine)},
		{"PATCH", path("/api/projects/%d", mine)},
		{"DELETE", path("/api/projects/%d", mine)},
		{"POST", "/api/projects"},
	} {
		if rec := f.asReq(c.method, c.path, map[string]any{}); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s = %d, want 403", c.method, c.path, rec.Code)
		}
	}
	// The same person as a customer of another org reaches none of these
	// requests there: the gates hold the tenant, not just the user.
	testutil.SeedMembership(t, f.q, f.req, f.other, "requester")
	inOther := func(method, p string, body any) *httptest.ResponseRecorder {
		return testutil.DoRequestWithRole(t, f.router, method, p, body, f.req, f.other, "requester")
	}
	rec = inOther("GET", "/api/projects", nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := listedIDs(t, rec.Body.Bytes()); len(got) != 0 {
		t.Errorf("GET /api/projects in another org = %v, want none", got)
	}
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"GET", path("/api/projects/%d", mine), nil},
		{"GET", path("/api/projects/%d/jobs", mine), nil},
		{"POST", path("/api/projects/%d/download", mine), map[string]any{"format": "source", "job_ids": []int64{my.job}}},
	} {
		if rec := inOther(c.method, c.path, c.body); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s in another org = %d, want 404", c.method, c.path, rec.Code)
		}
	}

	// A linguist still has no project pages.
	ling := testutil.SeedUserWithRole(t, f.q, f.tenant, "ling@portal.test", "pw", "linguist").ID
	if rec := f.as(ling, "linguist", "GET", "/api/projects", nil); rec.Code != http.StatusForbidden {
		t.Errorf("linguist GET /api/projects = %d, want 403", rec.Code)
	}

	// The access-key twins answer the same way.
	key := f.key(f.req)
	rec = f.withKey(key, "GET", "/api/v1/projects", nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := listedIDs(t, rec.Body.Bytes()); !slices.Equal(got, []int64{mine}) {
		t.Errorf("GET /api/v1/projects = %v, want only %d", got, mine)
	}
	for _, p := range []string{"/api/v1/projects/%d", "/api/v1/projects/%d/jobs"} {
		testutil.AssertStatus(t, f.withKey(key, "GET", path(p, mine), nil), http.StatusOK)
		if rec := f.withKey(key, "GET", path(p, theirs), nil); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path(p, theirs), rec.Code)
		}
	}
	testutil.AssertStatus(t, f.withKey(key, "GET", path("/api/v1/files/%d/source", my.file), nil), http.StatusOK)
	if rec := f.withKey(key, "GET", path("/api/v1/files/%d/source", their.file), nil); rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Errorf("v1 source of another customer's file = %d, want 403 or 404", rec.Code)
	}
	if rec := f.withKey(key, "PATCH", path("/api/v1/projects/%d", mine), map[string]any{"name": "x"}); rec.Code != http.StatusForbidden {
		t.Errorf("PATCH /api/v1/projects/%d = %d, want 403", mine, rec.Code)
	}
}
