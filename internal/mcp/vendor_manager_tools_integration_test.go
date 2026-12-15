package mcp_test

// A vendor organization's admins and project managers over the real /mcp
// route: the queue, assignment and send-back, the vendor's analyses, its own
// team, and dashboards that read only its own people's work.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"openloc/internal/analysis"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

type vendorTaskOut struct {
	Tasks []struct {
		TaskID int64 `json:"task_id"`
		JobID  int64 `json:"job_id"`
	} `json:"tasks"`
}

func (o vendorTaskOut) ids() []int64 {
	out := []int64{}
	for _, t := range o.Tasks {
		out = append(out, t.TaskID)
	}
	slices.Sort(out)
	return out
}

func mustCall(t *testing.T, label string, isErr bool, text string) {
	t.Helper()
	if isErr {
		t.Fatalf("%s: %s", label, text)
	}
}

// The vendor's admin sees its queue and the client's project, gives a task to
// another linguist, and sends a handed-in task back; each step moves who may
// work the job.
func TestIntegrationMCPVendorManagerRunsTheQueue(t *testing.T) {
	f := newVendorMCPFixture(t)
	admin := connect(t, f.url, f.tokAdmin)

	var all vendorTaskOut
	isErr, text := callTool(t, admin, "openloc_list_vendor_tasks", map[string]any{"view": "all"}, &all)
	mustCall(t, "all tasks", isErr, text)
	if want := []int64{f.translationTask, f.reviewTask}; !slices.Equal(all.ids(), want) {
		t.Fatalf("all tasks = %v, want %v", all.ids(), want)
	}
	var projects struct {
		Projects []struct {
			ProjectID int64 `json:"project_id"`
			OpenTasks int32 `json:"open_tasks"`
		} `json:"projects"`
	}
	isErr, text = callTool(t, admin, "openloc_list_vendor_projects", map[string]any{}, &projects)
	mustCall(t, "projects", isErr, text)
	if len(projects.Projects) != 1 || projects.Projects[0].ProjectID != f.project.ID || projects.Projects[0].OpenTasks != 2 {
		t.Errorf("projects = %+v, want the Handbook with 2 open tasks", projects.Projects)
	}
	// The same project's other job has a step the client keeps and a step of
	// another vendor; neither is this vendor's to list.
	others := testutil.SeedWorkflow(t, f.q, f.project.SettingsProfileID, f.otherJob.ID,
		testutil.WorkflowStepSpec{Name: "Translation", StepType: "human", Assignee: &f.inLinguist.ID, Status: "in_progress"},
		testutil.WorkflowStepSpec{Name: "Review", StepType: "human"},
	)
	otherVendor := testutil.SeedTenant(t, f.q, "Other Vendor")
	if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_assignments SET vendor_tenant_id = $2 WHERE id = $1`, others[1], otherVendor.ID); err != nil {
		t.Fatal(err)
	}
	type projectPage struct {
		Tasks []struct {
			TaskID   int64  `json:"task_id"`
			FileName string `json:"file_name"`
		} `json:"tasks"`
		NextCursor string `json:"next_cursor"`
	}
	var project projectPage
	isErr, text = callTool(t, admin, "openloc_get_vendor_project", map[string]any{"project_id": f.project.ID}, &project)
	mustCall(t, "project", isErr, text)
	mineOnly := []int64{f.translationTask, f.reviewTask}
	slices.Sort(mineOnly)
	pageIDs := func(pages ...projectPage) []int64 {
		var ids []int64
		for _, p := range pages {
			for _, task := range p.Tasks {
				ids = append(ids, task.TaskID)
			}
		}
		slices.Sort(ids)
		return ids
	}
	if got := pageIDs(project); !slices.Equal(got, mineOnly) || project.NextCursor != "" || project.Tasks[0].FileName != "handbook.txt" {
		t.Errorf("project = %+v, want only the vendor's tasks %v with their file on one page", project, mineOnly)
	}
	// A page at a time: the two tasks come one per page, and the pages meet.
	var first, second projectPage
	isErr, text = callTool(t, admin, "openloc_get_vendor_project", map[string]any{"project_id": f.project.ID, "limit": 1}, &first)
	mustCall(t, "project page 1", isErr, text)
	if len(first.Tasks) != 1 || first.NextCursor == "" {
		t.Fatalf("first page = %+v, want 1 task and a cursor", first)
	}
	isErr, text = callTool(t, admin, "openloc_get_vendor_project", map[string]any{"project_id": f.project.ID, "limit": 1, "cursor": first.NextCursor}, &second)
	mustCall(t, "project page 2", isErr, text)
	if got := pageIDs(first, second); len(second.Tasks) != 1 || second.NextCursor != "" || !slices.Equal(got, mineOnly) {
		t.Errorf("pages %+v then %+v, want the vendor's tasks %v one per page and no cursor after", first, second, mineOnly)
	}

	type candidate struct {
		UserID     int64    `json:"user_id"`
		ActiveJobs int      `json:"active_jobs"`
		Match      []string `json:"match"`
	}
	var cands struct {
		Candidates []candidate `json:"candidates"`
	}
	isErr, text = callTool(t, admin, "openloc_list_vendor_task_candidates", map[string]any{"task_ids": []int64{f.translationTask}}, &cands)
	mustCall(t, "candidates", isErr, text)
	// Best match first: the three linguists with the pair lead the admins,
	// and the one who works on the Translation now comes last of them.
	want := []candidate{
		{f.vIdle.ID, 0, []string{"en→de match", "no active jobs"}},
		{f.vReviewer.ID, 0, []string{"en→de match", "no active jobs"}},
		{f.vLing.ID, 1, []string{"en→de match", "1 active job"}},
	}
	if len(cands.Candidates) <= len(want) {
		t.Fatalf("candidates = %+v, want the three linguists and the managers", cands.Candidates)
	}
	for i, w := range want {
		if got := cands.Candidates[i]; got.UserID != w.UserID || got.ActiveJobs != w.ActiveJobs || !slices.Equal(got.Match, w.Match) {
			t.Fatalf("candidate %d = %+v, want %+v (all: %+v)", i, got, w, cands.Candidates)
		}
	}
	// Only members who may take the task: a linguist without its pair is left out.
	noPair := testutil.SeedUserWithRole(t, f.q, f.vendor.ID, "nopair@vendor.test", "pw", "linguist")
	isErr, text = callTool(t, admin, "openloc_list_vendor_task_candidates", map[string]any{"task_ids": []int64{f.translationTask}}, &cands)
	mustCall(t, "candidates again", isErr, text)
	for _, c := range cands.Candidates {
		if c.UserID == noPair.ID {
			t.Fatalf("candidates = %+v, list a linguist without the task's pair", cands.Candidates)
		}
	}

	// The task moves to the idle linguist: they reach the job, its first
	// holder no longer does.
	isErr, text = callTool(t, admin, "openloc_assign_vendor_tasks", map[string]any{"task_ids": []int64{f.translationTask}, "user_id": f.vIdle.ID}, nil)
	mustCall(t, "assign", isErr, text)
	getJob := map[string]any{"job_id": f.job.ID}
	idle := connect(t, f.url, f.tokIdle)
	if isErr, text := callTool(t, idle, "openloc_get_job", getJob, nil); isErr {
		t.Errorf("the new holder reads the job: %s", text)
	}
	isErr, text = callTool(t, connect(t, f.url, f.tokLing), "openloc_get_job", getJob, nil)
	wantVendorRefusal(t, "the former holder", isErr, text)

	// Handed in, then sent back: the linguist works it again.
	isErr, text = callTool(t, idle, "openloc_advance_step", map[string]any{"job_id": f.job.ID, "allow_unconfirmed": true}, nil)
	mustCall(t, "hand in", isErr, text)
	var ready vendorTaskOut
	isErr, text = callTool(t, admin, "openloc_list_vendor_tasks", map[string]any{"view": "ready"}, &ready)
	mustCall(t, "ready tasks", isErr, text)
	if !slices.Equal(ready.ids(), []int64{f.translationTask}) {
		t.Fatalf("ready tasks = %v, want the handed-in Translation task", ready.ids())
	}
	isErr, text = callTool(t, idle, "openloc_get_job", getJob, nil)
	wantVendorRefusal(t, "the linguist after the hand-in", isErr, text)
	isErr, text = callTool(t, admin, "openloc_send_back_vendor_tasks", map[string]any{"task_ids": []int64{f.translationTask}}, nil)
	mustCall(t, "send back", isErr, text)
	if isErr, text := callTool(t, idle, "openloc_get_job", getJob, nil); isErr {
		t.Errorf("the linguist reads the job after the send-back: %s", text)
	}
	isErr, text = callTool(t, admin, "openloc_send_back_vendor_tasks", map[string]any{"task_ids": []int64{f.translationTask}}, nil)
	if !isErr {
		t.Error("a task no longer waiting for delivery was sent back again")
	}

	// The queue tools are a vendor manager's: not its linguist's, not the
	// client's.
	for name, tok := range map[string]string{"the vendor's linguist": f.tokLing, "the client's owner": f.tokOwner} {
		if names := listToolNames(t, connect(t, f.url, tok)); slices.Contains(names, "openloc_list_vendor_tasks") {
			t.Errorf("%s lists openloc_list_vendor_tasks", name)
		}
	}
}

// The vendor runs and deletes analyses of its own jobs; the client's run is
// listed to it but is not its to delete.
func TestIntegrationMCPVendorAnalyses(t *testing.T) {
	f := newVendorMCPFixture(t)
	f.http(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/projects/%d/analyses", f.project.ID),
		map[string]any{"name": "Client run", "job_ids": []int64{f.job.ID, f.otherJob.ID}})
	// The vendor lists the client's runs once they finished.
	var clientRun int64
	if err := f.pool.QueryRow(context.Background(), `SELECT id FROM analyses WHERE name = 'Client run'`).Scan(&clientRun); err != nil {
		t.Fatal(err)
	}
	if err := analysis.NewService(f.q, pipeline.NewPgxTxRunner(f.pool)).Run(context.Background(), clientRun, f.client.ID); err != nil {
		t.Fatal(err)
	}
	pm := connect(t, f.url, f.tokPM)

	var mine struct {
		ID int64 `json:"id"`
	}
	isErr, text := callTool(t, pm, "openloc_save_analysis", map[string]any{"project_id": f.project.ID, "job_ids": []int64{}, "name": "Vendor run"}, &mine)
	mustCall(t, "the vendor's run", isErr, text)
	isErr, text = callTool(t, pm, "openloc_save_analysis", map[string]any{"project_id": f.project.ID, "job_ids": []int64{f.otherJob.ID}}, nil)
	if !isErr || !strings.Contains(text, "your organization's tasks") {
		t.Errorf("a run over the client's own job: isErr=%v %q", isErr, text)
	}

	var list struct {
		Analyses []struct {
			ID         int64   `json:"id"`
			JobIDs     []int64 `json:"job_ids"`
			VendorName string  `json:"vendor_name"`
		} `json:"analyses"`
	}
	isErr, text = callTool(t, pm, "openloc_list_saved_analyses", map[string]any{"project_id": f.project.ID}, &list)
	mustCall(t, "list", isErr, text)
	var ids []int64
	for _, a := range list.Analyses {
		ids = append(ids, a.ID)
	}
	if len(ids) != 2 || !slices.Contains(ids, clientRun) || !slices.Contains(ids, mine.ID) {
		t.Fatalf("analyses = %+v, want the client's and the vendor's", list.Analyses)
	}

	isErr, text = callTool(t, pm, "openloc_delete_saved_analysis", map[string]any{"analysis_id": clientRun}, nil)
	if !isErr || !strings.Contains(text, "own analyses") {
		t.Errorf("deleting the client's run: isErr=%v %q", isErr, text)
	}
	var gone struct {
		Deleted bool `json:"deleted"`
	}
	isErr, text = confirmedCall(t, pm, "openloc_delete_saved_analysis", map[string]any{"analysis_id": mine.ID}, &gone)
	if isErr || !gone.Deleted {
		t.Errorf("deleting the vendor's own run: isErr=%v %q %+v", isErr, text, gone)
	}
}

// The team tools run in the vendor org on its rules: its own people only, no
// owner role, and a project manager handles no invites.
func TestIntegrationMCPVendorTeam(t *testing.T) {
	f := newVendorMCPFixture(t)
	admin := connect(t, f.url, f.tokAdmin)

	var members struct {
		Members []struct {
			UserID int64 `json:"user_id"`
		} `json:"members"`
	}
	isErr, text := callTool(t, admin, "openloc_list_members", map[string]any{}, &members)
	mustCall(t, "members", isErr, text)
	var ids []int64
	for _, m := range members.Members {
		ids = append(ids, m.UserID)
	}
	if !slices.Contains(ids, f.vLing.ID) || slices.Contains(ids, f.owner.ID) || slices.Contains(ids, f.inLinguist.ID) {
		t.Errorf("members = %v, want the vendor's people and not the client's", ids)
	}

	isErr, text = callTool(t, admin, "openloc_invite_member", map[string]any{"email": "new@vendor.test", "role": "owner"}, nil)
	if !isErr || !strings.Contains(text, "'project_manager' or 'linguist'") {
		t.Errorf("a vendor admin inviting an owner: isErr=%v %q", isErr, text)
	}
	isErr, text = callTool(t, connect(t, f.url, f.tokPM), "openloc_invite_member", map[string]any{"email": "new@vendor.test", "role": "linguist"}, nil)
	if !isErr || !strings.Contains(text, "only its admins invite") {
		t.Errorf("a vendor project manager inviting: isErr=%v %q", isErr, text)
	}
	// The vendor's admin does invite a linguist, into the vendor org.
	if isErr, text := confirmedCall(t, admin, "openloc_invite_member", map[string]any{"email": "new@vendor.test", "role": "linguist"}, nil); isErr {
		t.Fatalf("the vendor admin inviting a linguist: %s", text)
	}
	if _, err := f.q.GetPendingInviteByEmailAndTenant(context.Background(), db.GetPendingInviteByEmailAndTenantParams{
		Email: "new@vendor.test", TenantID: f.vendor.ID,
	}); err != nil {
		t.Errorf("no pending invite in the vendor org: %v", err)
	}

	var preview struct {
		Preview struct {
			Effects []string `json:"effects"`
		} `json:"preview"`
	}
	isErr, text = callTool(t, admin, "openloc_remove_member", map[string]any{"user_id": f.vLing.ID}, &preview)
	mustCall(t, "remove preview", isErr, text)
	if !strings.Contains(strings.Join(preview.Preview.Effects, " "), "queue") {
		t.Errorf("remove preview = %+v, want it to say the tasks go back to the queue", preview.Preview.Effects)
	}
}

// A vendor org's metrics and charts read its own people's work in the
// client's projects: never the client's people, never a measure about the
// client's machine translation, and a shared dashboard is its admin's.
func TestIntegrationMCPVendorMetricsReadOwnWork(t *testing.T) {
	f := newVendorMCPFixture(t)
	ctx := context.Background()
	// The vendor's linguist did Translation; the client's linguist did Review.
	if _, err := f.pool.Exec(ctx, `UPDATE job_step_assignments
		SET status = 'completed', started_at = now() - interval '2 hours', completed_at = now() - interval '1 hour'
		WHERE id = $1`, f.translationTask); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE job_step_assignments SET vendor_tenant_id = NULL, assigned_to = $2, status = 'in_progress' WHERE id = $1`,
		f.reviewTask, f.inLinguist.ID); err != nil {
		t.Fatal(err)
	}
	seedEdit(t, f, 10, f.vLing.ID, f.translationTask)
	seedEdit(t, f, 11, f.inLinguist.ID, f.reviewTask)

	from, to := time.Now().AddDate(0, 0, -30).Format("2006-01-02"), time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	byUser := map[string]any{"measure": "words_processed", "dimensions": []string{"user"}, "from": from, "to": to}
	var res struct {
		Rows []map[string]any `json:"rows"`
	}
	isErr, text := callTool(t, connect(t, f.url, f.tokPM), "openloc_query_metrics", byUser, &res)
	mustCall(t, "the vendor's words by person", isErr, text)
	var people []string
	for _, r := range res.Rows {
		people = append(people, fmt.Sprint(r["user"]))
	}
	if !slices.Equal(people, []string{f.vLing.Name}) {
		t.Errorf("the vendor's words by person = %v, want only %q", people, f.vLing.Name)
	}

	admin := connect(t, f.url, f.tokAdmin)
	isErr, text = callTool(t, admin, "openloc_query_metrics", map[string]any{"measure": "mt_engine_usage", "from": from, "to": to}, nil)
	if !isErr {
		t.Errorf("a vendor queried the client's MT usage: %s", text)
	}
	chart := map[string]any{
		"dashboard": "Team", "title": "Words by person", "measure": "words_processed", "dimensions": []string{"user"},
		"last_days": 30, "chart_type": "bar", "x_key": "user", "series": []string{"words"},
	}
	bad := map[string]any{}
	for k, v := range chart {
		bad[k] = v
	}
	bad["measure"], bad["dimensions"], bad["x_key"], bad["series"] = "mt_engine_usage", []string{"mt_engine"}, "mt_engine", []string{"words"}
	if isErr, _ := callTool(t, admin, "openloc_create_chart", bad, nil); !isErr {
		t.Error("a vendor saved a chart on the client's MT usage")
	}
	shared := map[string]any{"shared": true}
	for k, v := range chart {
		shared[k] = v
	}
	if isErr, _ := callTool(t, connect(t, f.url, f.tokPM), "openloc_create_chart", shared, nil); !isErr {
		t.Error("a vendor project manager saved a chart on a shared dashboard")
	}
	if isErr, text := callTool(t, admin, "openloc_create_chart", shared, nil); isErr {
		t.Errorf("the vendor's admin saves a shared chart: %s", text)
	}
	var tenant int64
	if err := f.pool.QueryRow(ctx, `SELECT tenant_id FROM dashboards WHERE name = 'Team'`).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	if tenant != f.vendor.ID {
		t.Errorf("the vendor's dashboard is in tenant %d, want the vendor org %d", tenant, f.vendor.ID)
	}

	// Changing the chart reads the same scope: the client's MT usage stays
	// out, the vendor's own measures go in.
	var chartID int64
	if err := f.pool.QueryRow(ctx, `SELECT id FROM dashboard_charts WHERE tenant_id = $1 AND title = 'Words by person'`, f.vendor.ID).Scan(&chartID); err != nil {
		t.Fatal(err)
	}
	update := map[string]any{"chart_id": chartID}
	for k, v := range bad {
		if k != "dashboard" && k != "last_days" {
			update[k] = v
		}
	}
	if isErr, text := callTool(t, admin, "openloc_update_chart", update, nil); !isErr {
		t.Errorf("a vendor moved its chart to the client's MT usage: %s", text)
	}
	update["title"], update["measure"], update["dimensions"], update["x_key"], update["series"] =
		"Minutes by person", "editing_time", []string{"user"}, "user", []string{"minutes"}
	if isErr, text := confirmedCall(t, admin, "openloc_update_chart", update, nil); isErr {
		t.Fatalf("the vendor's admin changing its chart: %s", text)
	}
	var title, definition string
	if err := f.pool.QueryRow(ctx, `SELECT title, definition::text FROM dashboard_charts WHERE id = $1`, chartID).Scan(&title, &definition); err != nil {
		t.Fatal(err)
	}
	if title != "Minutes by person" || !strings.Contains(definition, "editing_time") || strings.Contains(definition, "mt_engine") {
		t.Errorf("chart after update = %q %s, want the vendor's editing time measure", title, definition)
	}
}

// seedEdit is one human edit of a new segment of the fixture's job, made by
// userID in the task, two words long.
func seedEdit(t *testing.T, f *vendorMCPFixture, pos int32, userID, task int64) {
	t.Helper()
	seg := testutil.SeedSegment(t, f.q, f.job.FileID, fmt.Sprintf("two words %d", pos), pos)
	tr := testutil.SeedTranslation(t, f.q, seg.ID, "de", db.TranslationStatusNeedsReview)
	ms, dist, text := int64(60000), int32(2), "Hallo"
	if _, err := f.q.InsertTranslationHistory(context.Background(), db.InsertTranslationHistoryParams{
		TranslationID: tr.ID, Kind: "human", Text: &text, CreatedBy: &userID,
		EditingTimeMs: &ms, EditDistance: &dist, JobStepAssignmentID: &task, Details: []byte("{}"),
	}); err != nil {
		t.Fatal(err)
	}
}
