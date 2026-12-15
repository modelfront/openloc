package workflow_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"
	"testing"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// editorIndex reads the multi-file editor's index over the view's three
// files as a user: the status, and the translations and files it lists.
func (f viewFixture) editorIndex(t *testing.T, userID int64, role string, query string) (int, []int64, []int64) {
	t.Helper()
	path := fmt.Sprintf("/api/projects/%d/editor/index?jobs=%d,%d,%d%s", f.projectID, f.jobs[0], f.jobs[1], f.jobs[2], query)
	code, body := f.as(t, userID, role, "GET", path, nil)
	if code != http.StatusOK {
		return code, nil, nil
	}
	var resp struct {
		Data struct {
			TranslationIDs []int64 `json:"translation_ids"`
			Files          []struct {
				JobID int64 `json:"job_id"`
			} `json:"files"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("decode index: %v: %s", err, body)
	}
	var jobs []int64
	for _, fl := range resp.Data.Files {
		jobs = append(jobs, fl.JobID)
	}
	return code, resp.Data.TranslationIDs, jobs
}

// The multi-file editor opened on a created task lists that task's rows
// only, and only the files that hold one: for its linguist and for a
// manager. Another linguist's task is refused, as is another org.
// Without a task named, a linguist sees the rows of their open tasks.
func TestIntegrationViewEditorListsOnlyTheTasksRows(t *testing.T) {
	f := newViewFixture(t, "view-editor")
	v := f.standard(t)
	reps, rest := taskOf(t, v, "repetitions"), taskOf(t, v, "rest")
	ling := auth.RoleLinguist
	wantReps := []int64{f.tr["A0"], f.tr["B0"]}

	_, ids, jobs := f.editorIndex(t, f.ling1, ling, fmt.Sprintf("&view_task=%d", reps.ID))
	if !slices.Equal(ids, wantReps) || !slices.Equal(jobs, []int64{f.jobs[0], f.jobs[1]}) {
		t.Errorf("ling1 on their Repetitions task: rows %v of files %v, want %v of A and B", ids, jobs, wantReps)
	}
	if _, ids, _ := f.editorIndex(t, f.owner, auth.RoleOwner, fmt.Sprintf("&view_task=%d", rest.ID)); !slices.Equal(ids, []int64{f.tr["A2"], f.tr["B2"], f.tr["C0"]}) {
		t.Errorf("a manager on the Rest task: rows %v, want A2, B2, C0", ids)
	}
	if code, _, _ := f.editorIndex(t, f.ling2, ling, fmt.Sprintf("&view_task=%d", reps.ID)); code != http.StatusForbidden {
		t.Errorf("ling2 on ling1's task = %d, want 403", code)
	}
	if code, _, _ := f.editorIndex(t, f.ling1, ling, "&view_task=999999999"); code != http.StatusNotFound {
		t.Errorf("an unknown task = %d, want 404", code)
	}
	other, otherTenant := testutil.RegisterUser(t, f.q, "view-editor-other")
	rec := testutil.DoRequestWithRole(t, f.router, "GET", fmt.Sprintf("/api/projects/%d/editor/index?jobs=%d,%d&view_task=%d",
		f.projectID, f.jobs[0], f.jobs[1], reps.ID), nil, other, otherTenant, auth.RoleOwner)
	if rec.Code != http.StatusNotFound {
		t.Errorf("another org's owner = %d, want 404", rec.Code)
	}
	if _, ids, _ := f.editorIndex(t, f.ling1, ling, ""); !slices.Equal(ids, wantReps) {
		t.Errorf("ling1 with no task named: rows %v, want their open task's %v", ids, wantReps)
	}
	if _, ids, _ := f.editorIndex(t, f.owner, auth.RoleOwner, ""); len(ids) != 8 {
		t.Errorf("a manager with no task named: %d rows, want all 8", len(ids))
	}
}

// The editor's QA report on a created task holds the findings of its rows
// only.
func TestIntegrationViewEditorQAReportKeepsToTheTask(t *testing.T) {
	f := newViewFixture(t, "view-editor-qa")
	v := f.standard(t)
	reps := taskOf(t, v, "repetitions")
	for _, id := range []int64{f.tr["A0"], f.tr["A2"]} {
		if _, err := f.pool.Exec(context.Background(), `INSERT INTO qa_results (translation_id, check_type, severity, message, ignored)
			VALUES ($1, 'number_consistency', 'error', 'found', false)`, id); err != nil {
			t.Fatal(err)
		}
	}
	path := fmt.Sprintf("/api/projects/%d/editor/qa-report?jobs=%d,%d,%d&view_task=%d", f.projectID, f.jobs[0], f.jobs[1], f.jobs[2], reps.ID)
	code, body := f.as(t, f.ling1, auth.RoleLinguist, "GET", path, nil)
	if code != http.StatusOK {
		t.Fatalf("QA report = %d %s", code, body)
	}
	var resp struct {
		Data struct {
			Results []struct {
				TranslationID int64 `json:"translation_id"`
			} `json:"results"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Data.Results) != 1 || resp.Data.Results[0].TranslationID != f.tr["A0"] {
		t.Errorf("QA report on the Repetitions task = %+v, want A0's finding only", resp.Data.Results)
	}
}

// The QA export of the editor opened on a created task holds that task's
// findings only, with each file's counts over its rows; the export of the
// same files with no task named covers the whole files, with each file's
// counts over all its rows.
func TestIntegrationViewEditorQAExportKeepsToTheTask(t *testing.T) {
	f := newViewFixture(t, "view-editor-export")
	v := f.standard(t)
	reps := taskOf(t, v, "repetitions")
	f.withQAProfile(t)
	for id, msg := range map[int64]string{f.tr["A0"]: "finding of the task", f.tr["A2"]: "finding of another task"} {
		if _, err := f.pool.Exec(context.Background(), `INSERT INTO qa_results (translation_id, check_type, severity, message, ignored)
			VALUES ($1, 'number_consistency', 'error', $2, false)`, id, msg); err != nil {
			t.Fatal(err)
		}
	}
	export := func(query string) string {
		t.Helper()
		path := fmt.Sprintf("/api/projects/%d/editor/qa-report/export?jobs=%d,%d,%d%s", f.projectID, f.jobs[0], f.jobs[1], f.jobs[2], query)
		code, body := f.as(t, f.owner, auth.RoleOwner, "POST", path, nil)
		if code != http.StatusOK {
			t.Fatalf("export %q = %d %s", query, code, body)
		}
		return body
	}
	scoped := export(fmt.Sprintf("&view_task=%d", reps.ID))
	if !strings.Contains(scoped, "finding of the task") || strings.Contains(scoped, "finding of another task") {
		t.Errorf("the export on the Repetitions task holds another task's finding, or misses its own")
	}
	// A0 in file A and B0 in file B: one segment each; file C holds no row
	// of the task and is left out, as in the editor.
	if n := strings.Count(scoped, "1 segment checked"); n != 2 || strings.Contains(scoped, "view-editor-export-C.txt") {
		t.Errorf("the export on the task: %d files at 1 segment, file C in it %v; want A and B only",
			n, strings.Contains(scoped, "view-editor-export-C.txt"))
	}
	whole := export("")
	if !strings.Contains(whole, "finding of another task") || strings.Count(whole, "3 segments checked") != 2 ||
		!strings.Contains(whole, "2 segments checked") {
		t.Errorf("the export with no task named is not the whole files")
	}
}

// withQAProfile gives the project a QA profile that checks numbers.
func (f viewFixture) withQAProfile(t *testing.T) {
	t.Helper()
	rec := testutil.DoRequest(t, f.router, "POST", "/api/qa-profiles", map[string]string{"name": "View QA"}, f.owner, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	profile := testutil.DecodeData[struct {
		ID int64 `json:"id"`
	}](t, rec)
	testutil.AssertStatus(t, testutil.DoRequest(t, f.router, "POST", fmt.Sprintf("/api/qa-profiles/%d/rules", profile.ID),
		map[string]any{"check_type": "number_consistency", "enabled": true, "severity": "error"}, f.owner, f.tenantID), http.StatusOK)
	testutil.AssertStatus(t, testutil.DoRequest(t, f.router, "PATCH", fmt.Sprintf("/api/projects/%d/settings", f.projectID),
		map[string]any{"qa_profile_id": profile.ID}, f.owner, f.tenantID), http.StatusOK)
}

// A created task of another org's view, named on the caller's own project
// and files, is not found: the lookup keeps to the caller's org and project.
func TestIntegrationViewEditorRefusesAnotherOrgsTask(t *testing.T) {
	f := newViewFixture(t, "view-editor-mine")
	f.standard(t)
	other := buildViewFixture(t, f.pool, f.q, "view-editor-theirs")
	foreign := taskOf(t, other.standard(t), "repetitions")
	if code, _, _ := f.editorIndex(t, f.owner, auth.RoleOwner, fmt.Sprintf("&view_task=%d", foreign.ID)); code != http.StatusNotFound {
		t.Errorf("another org's task on the owner's own files = %d, want 404", code)
	}
}

// A QA run in the editor opened on a created task checks that task's rows
// only: every row of it with no selection, the selected rows it holds, and
// in a one-off scope when the run names one. The files keep their own
// scope, so another linguist's task in the same file keeps its findings
// in view.
func TestIntegrationViewEditorQARunKeepsToTheTask(t *testing.T) {
	f := newViewFixture(t, "view-editor-run")
	v := f.standard(t)
	reps := taskOf(t, v, "repetitions")
	f.withQAProfile(t)
	ctx := context.Background()
	// Every row breaks the numbers rule: a number in the source, none in the
	// target.
	for _, stmt := range []string{
		`UPDATE segments SET source_text = 'Line 7' WHERE file_id = ANY($1)`,
		`UPDATE translations t SET active_text = 'Zeile' FROM segments s WHERE s.id = t.segment_id AND s.file_id = ANY($1)`,
	} {
		if _, err := f.pool.Exec(ctx, stmt, f.files[:]); err != nil {
			t.Fatal(err)
		}
	}
	checked := func() []int64 {
		t.Helper()
		var ids []int64
		rows, err := f.pool.Query(ctx, `SELECT DISTINCT translation_id FROM qa_results WHERE translation_id = ANY($1) ORDER BY 1`,
			[]int64{f.tr["A0"], f.tr["A1"], f.tr["A2"], f.tr["B0"], f.tr["B1"], f.tr["B2"]})
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
		}
		if _, err := f.pool.Exec(ctx, `DELETE FROM qa_results`); err != nil {
			t.Fatal(err)
		}
		return ids
	}
	run := func(body map[string]any) {
		t.Helper()
		path := fmt.Sprintf("/api/projects/%d/editor/run-qa?jobs=%d,%d&view_task=%d", f.projectID, f.jobs[0], f.jobs[1], reps.ID)
		if code, resp := f.as(t, f.ling1, auth.RoleLinguist, "POST", path, body); code != http.StatusOK {
			t.Fatalf("run QA %v = %d %s", body, code, resp)
		}
	}
	run(map[string]any{})
	if got := checked(); !slices.Equal(got, []int64{f.tr["A0"], f.tr["B0"]}) {
		t.Errorf("a run on the task checked %v, want A0 and B0", got)
	}
	run(map[string]any{"translation_ids": []int64{f.tr["A0"], f.tr["A2"]}})
	if got := checked(); !slices.Equal(got, []int64{f.tr["A0"]}) {
		t.Errorf("a run on A0 and another task's A2 checked %v, want A0 only", got)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE translations SET locked = true WHERE id = $1`, f.tr["B0"]); err != nil {
		t.Fatal(err)
	}
	run(map[string]any{"scope": map[string]any{"exclude_locked": true}})
	if got := checked(); !slices.Equal(got, []int64{f.tr["A0"]}) {
		t.Errorf("a run on the task that leaves out locked rows checked %v, want A0 only", got)
	}
	// The run covered one task's rows, not the files: their stored scope,
	// which every task's report reads, stays as it was.
	var stored []byte
	if err := f.pool.QueryRow(ctx, `SELECT qa_run_scope FROM jobs WHERE id = $1`, f.jobs[1]).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != nil {
		t.Errorf("job B keeps the task's one-off scope %s, want none", stored)
	}

	// ling3's Rest task holds A2 in the same file: its locked row's finding
	// stays in ling3's report after ling1's run that leaves out locked rows.
	rest := taskOf(t, v, "rest")
	for _, stmt := range []string{
		`UPDATE translations SET locked = true WHERE id = $1`,
		`INSERT INTO qa_results (translation_id, check_type, severity, message, ignored) VALUES ($1, 'number_consistency', 'error', 'ling3 finding', false)`,
	} {
		if _, err := f.pool.Exec(ctx, stmt, f.tr["A2"]); err != nil {
			t.Fatal(err)
		}
	}
	run(map[string]any{"scope": map[string]any{"exclude_locked": true}})
	report := fmt.Sprintf("/api/projects/%d/editor/qa-report?jobs=%d,%d&view_task=%d", f.projectID, f.jobs[0], f.jobs[1], rest.ID)
	if code, body := f.as(t, f.ling3, auth.RoleLinguist, "GET", report, nil); code != http.StatusOK || !strings.Contains(body, "ling3 finding") {
		t.Errorf("ling3's QA report after ling1's run that leaves out locked rows = %d, without ling3's finding on locked A2: %.300s", code, body)
	}

	// The Rest task's linguist checks the Rest rows.
	if _, err := f.pool.Exec(ctx, `UPDATE translations SET locked = false WHERE id = ANY($1)`, []int64{f.tr["A2"], f.tr["B0"]}); err != nil {
		t.Fatal(err)
	}
	checked()
	restRun := fmt.Sprintf("/api/projects/%d/editor/run-qa?jobs=%d,%d&view_task=%d", f.projectID, f.jobs[0], f.jobs[1], rest.ID)
	if code, resp := f.as(t, f.ling3, auth.RoleLinguist, "POST", restRun, map[string]any{}); code != http.StatusOK {
		t.Fatalf("run QA on the Rest task = %d %s", code, resp)
	}
	if got := checked(); !slices.Equal(got, []int64{f.tr["A2"], f.tr["B2"]}) {
		t.Errorf("a run on the Rest task checked %v, want A2 and B2", got)
	}

	// A file the task holds no row of is left as it was.
	cFindings := func() string {
		t.Helper()
		var s string
		if err := f.pool.QueryRow(ctx, `SELECT COALESCE(string_agg(translation_id || ':' || message, ',' ORDER BY id), '')
			FROM qa_results WHERE translation_id = ANY($1)`, []int64{f.tr["C0"], f.tr["C1"]}).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO qa_results (translation_id, check_type, severity, message, ignored)
		VALUES ($1, 'number_consistency', 'error', 'kept C0', false), ($2, 'number_consistency', 'warning', 'kept C1', true)`,
		f.tr["C0"], f.tr["C1"]); err != nil {
		t.Fatal(err)
	}
	before := cFindings()
	withC := fmt.Sprintf("/api/projects/%d/editor/run-qa?jobs=%d,%d,%d&view_task=%d", f.projectID, f.jobs[0], f.jobs[1], f.jobs[2], reps.ID)
	if code, resp := f.as(t, f.owner, auth.RoleOwner, "POST", withC, map[string]any{}); code != http.StatusOK {
		t.Fatalf("run QA on the Repetitions task with file C = %d %s", code, resp)
	}
	if after := cFindings(); after != before {
		t.Errorf("file C's findings after a run on a task with no row there = %q, want %q", after, before)
	}
}

// Find and replace on a job, named on a created task, keeps to that task's
// rows, also for a manager, who may write anywhere; with no task named it
// covers the job, as the single-file editor lists it. Every named task is
// checked: another linguist's is refused.
func TestIntegrationViewFindReplaceKeepsToTheTask(t *testing.T) {
	f := newViewFixture(t, "view-editor-find")
	v := f.standard(t)
	reps := taskOf(t, v, "repetitions")
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `UPDATE translations SET active_text = 'Wort hier' WHERE id = ANY($1)`, []int64{f.tr["A0"], f.tr["A2"]}); err != nil {
		t.Fatal(err)
	}
	path := func(viewTask string) string {
		return fmt.Sprintf("/api/jobs/%d/find-replace%s", f.jobs[0], viewTask)
	}
	found := func(userID int64, role, viewTask string) []int64 {
		t.Helper()
		code, body := f.as(t, userID, role, "POST", path(viewTask), map[string]any{"find": "Wort", "mode": "find"})
		if code != http.StatusOK {
			t.Fatalf("find %q = %d %s", viewTask, code, body)
		}
		var resp struct {
			Data struct {
				TranslationIDs []int64 `json:"translation_ids"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(body), &resp); err != nil {
			t.Fatal(err)
		}
		return resp.Data.TranslationIDs
	}
	onTask := fmt.Sprintf("?view_task=%d", reps.ID)
	if got := found(f.ling1, auth.RoleLinguist, onTask); !slices.Equal(got, []int64{f.tr["A0"]}) {
		t.Errorf("find on ling1's task = %v, want A0 only", got)
	}
	// The single-file editor names no task: its find covers the file, as its
	// grid lists it.
	if got := found(f.ling1, auth.RoleLinguist, ""); !slices.Equal(got, []int64{f.tr["A0"], f.tr["A2"]}) {
		t.Errorf("find by ling1 with no task named = %v, want every row of the job, A0 and A2", got)
	}
	if got := found(f.owner, auth.RoleOwner, ""); !slices.Equal(got, []int64{f.tr["A0"], f.tr["A2"]}) {
		t.Errorf("find with no task named = %v, want A0 and A2", got)
	}
	// Several tasks, as the multi-file editor names a linguist's open tasks:
	// each adds its rows, a task named twice counts once, and each is checked.
	tm, rest := taskOf(t, v, "tm_match"), taskOf(t, v, "rest")
	if got := found(f.owner, auth.RoleOwner, fmt.Sprintf("?view_task=%d,%d,%d", reps.ID, rest.ID, reps.ID)); !slices.Equal(got, []int64{f.tr["A0"], f.tr["A2"]}) {
		t.Errorf("find on the Repetitions and Rest tasks = %v, want A0 and A2", got)
	}
	if code, _ := f.as(t, f.ling1, auth.RoleLinguist, "POST", path(fmt.Sprintf("?view_task=%d&view_task=%d", reps.ID, tm.ID)), map[string]any{"find": "Wort", "mode": "find"}); code != http.StatusForbidden {
		t.Errorf("find by ling1 naming their task and ling2's = %d, want 403", code)
	}
	many := []string{fmt.Sprint(reps.ID)}
	for i := range 50 {
		many = append(many, fmt.Sprint(900000+i))
	}
	if code, body := f.as(t, f.owner, auth.RoleOwner, "POST", path("?view_task="+strings.Join(many, ",")), map[string]any{"find": "Wort", "mode": "find"}); code != http.StatusBadRequest {
		t.Errorf("find naming 51 tasks = %d %s, want 400", code, body)
	}
	// Refused as soon as the 51st id comes, before the token that is no id:
	// reading the whole list first would answer 404 on it.
	if code, body := f.as(t, f.owner, auth.RoleOwner, "POST", path("?view_task="+strings.Join(append(many, "abc"), ",")), map[string]any{"find": "Wort", "mode": "find"}); code != http.StatusBadRequest || !strings.Contains(body, "at most 50 tasks") {
		t.Errorf("find naming 51 tasks then a token that is no id = %d %.200s, want 400 at most 50 tasks", code, body)
	}
	code, body := f.as(t, f.owner, auth.RoleOwner, "POST", path(onTask), map[string]any{"find": "Wort", "replace": "Satz", "mode": "replace_all"})
	if code != http.StatusOK {
		t.Fatalf("replace all on the task = %d %s", code, body)
	}
	var replaced struct {
		Data struct {
			Replaced int `json:"replaced"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &replaced); err != nil {
		t.Fatal(err)
	}
	var a0, a2 string
	if err := f.pool.QueryRow(ctx, `SELECT (SELECT active_text FROM translations WHERE id = $1), (SELECT active_text FROM translations WHERE id = $2)`,
		f.tr["A0"], f.tr["A2"]).Scan(&a0, &a2); err != nil {
		t.Fatal(err)
	}
	if a0 != "Satz hier" || replaced.Data.Replaced != 1 {
		t.Errorf("a manager's replace all on the Repetitions task: A0 = %q, %d replaced; want \"Satz hier\", 1", a0, replaced.Data.Replaced)
	}
	if a2 != "Wort hier" {
		t.Errorf("a manager's replace all on the Repetitions task wrote the Rest task's A2: %q", a2)
	}
	if code, _ := f.as(t, f.ling2, auth.RoleLinguist, "POST", path(onTask), map[string]any{"find": "Wort", "mode": "find"}); code != http.StatusForbidden {
		t.Errorf("find on ling1's task by ling2 = %d, want 403", code)
	}
}

// A run, and a report, kept to a task whose first rows come after a full
// page of other rows still reach them: a page that holds none of the task's
// rows does not end the run.
func TestIntegrationViewEditorQAPagesPastRowsOfOtherTasks(t *testing.T) {
	f := newViewFixture(t, "view-editor-pages")
	ctx := context.Background()
	// 600 rows before A0, each its own text, so they go to the Rest task.
	if _, err := f.pool.Exec(ctx, `
		WITH s AS (
			INSERT INTO segments (file_id, position, source_text, word_count)
			SELECT $1::bigint, -g, 'Early 7 line ' || g, 3 FROM generate_series(1, 600) g RETURNING id)
		INSERT INTO translations (segment_id, target_language, status, active_text) SELECT id, 'de', 'needs_review', 'Zeile' FROM s`, f.files[0]); err != nil {
		t.Fatal(err)
	}
	v := f.standard(t)
	reps := taskOf(t, v, "repetitions")
	f.withQAProfile(t)
	if _, err := f.pool.Exec(ctx, `UPDATE segments SET source_text = 'Line 7' WHERE id = (SELECT segment_id FROM translations WHERE id = $1)`, f.tr["A0"]); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE translations SET active_text = 'Zeile' WHERE id = $1`, f.tr["A0"]); err != nil {
		t.Fatal(err)
	}
	run := fmt.Sprintf("/api/projects/%d/editor/run-qa?jobs=%d&view_task=%d", f.projectID, f.jobs[0], reps.ID)
	if code, resp := f.as(t, f.owner, auth.RoleOwner, "POST", run, map[string]any{}); code != http.StatusOK {
		t.Fatalf("run QA = %d %s", code, resp)
	}
	var a0, others int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE translation_id = $1), count(*) FILTER (WHERE translation_id <> $1)
		FROM qa_results q JOIN translations t ON t.id = q.translation_id JOIN segments s ON s.id = t.segment_id WHERE s.file_id = $2`,
		f.tr["A0"], f.files[0]).Scan(&a0, &others); err != nil {
		t.Fatal(err)
	}
	if a0 == 0 || others != 0 {
		t.Errorf("a run on the task after a page of other rows: %d findings on A0, %d on other rows; want A0's only", a0, others)
	}
	// The report's pages pass over 600 segments with findings of another task.
	if _, err := f.pool.Exec(ctx, `INSERT INTO qa_results (translation_id, check_type, severity, message, ignored)
		SELECT t.id, 'number_consistency', 'error', 'other task', false FROM translations t JOIN segments s ON s.id = t.segment_id
		WHERE s.file_id = $1 AND s.position < 0`, f.files[0]); err != nil {
		t.Fatal(err)
	}
	export := fmt.Sprintf("/api/projects/%d/editor/qa-report/export?jobs=%d&view_task=%d", f.projectID, f.jobs[0], reps.ID)
	code, body := f.as(t, f.owner, auth.RoleOwner, "POST", export, nil)
	if code != http.StatusOK || !strings.Contains(body, "Line 7") || strings.Contains(body, "other task") {
		t.Errorf("the export on the task = %d, with A0 %v and another task's findings %v; want A0's only",
			code, strings.Contains(body, "Line 7"), strings.Contains(body, "other task"))
	}
}

// A page row no task of a ready view holds (here: the job's current task
// moved off the joined one) reads as not held, for the run and the report.
func TestIntegrationViewQAPagesReadUnheldRowsAsNotHeld(t *testing.T) {
	f := newViewFixture(t, "view-editor-unheld")
	ctx := context.Background()
	v := f.standard(t)
	reps := taskOf(t, v, "repetitions")
	if _, err := f.pool.Exec(ctx, `UPDATE jobs SET current_step_id = $2 WHERE id = $1`, f.jobs[0], f.review[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO qa_results (translation_id, check_type, severity, message, ignored) VALUES ($1, 'number_consistency', 'error', 'x', false)`, f.tr["A0"]); err != nil {
		t.Fatal(err)
	}
	page, err := f.q.ListTranslationsForQAPage(ctx, db.ListTranslationsForQAPageParams{
		ViewTaskIds: []int64{reps.ID}, TargetLanguage: "de", FileID: f.files[0],
		AfterPosition: math.MinInt32, Scope: []byte(`{}`), PageSize: 500,
	})
	if err != nil {
		t.Fatalf("run page: %v", err)
	}
	if len(page) == 0 || slices.ContainsFunc(page, func(r db.ListTranslationsForQAPageRow) bool { return r.Held }) {
		t.Errorf("run page = %d rows, some held; want rows, none held", len(page))
	}
	report, err := f.q.ListQAReportRowsPage(ctx, db.ListQAReportRowsPageParams{
		ViewTaskIds: []int64{reps.ID}, TargetLanguage: "de", FileID: f.files[0], TenantID: f.tenantID,
		AfterPosition: math.MinInt32, PageSize: 500,
	})
	if err != nil {
		t.Fatalf("report page: %v", err)
	}
	if len(report) == 0 || slices.ContainsFunc(report, func(r db.ListQAReportRowsPageRow) bool { return r.Held }) {
		t.Errorf("report page = %d rows, some held; want rows, none held", len(report))
	}
}
