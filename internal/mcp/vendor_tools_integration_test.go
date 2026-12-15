package mcp_test

// A vendor organization's members over the real /mcp route: the vendor
// tiers' tool lists, the editor's grant checked on every call that reaches
// the client's job, and the vendor recorded on what they write.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

type vendorMCPFixture struct {
	q      db.Querier
	pool   *pgxpool.Pool
	router http.Handler
	url    string

	client, vendor, otherVendor db.Tenant
	owner                       db.User
	vAdmin, vLing, vReviewer    db.User
	vIdle, otherAdmin, vPM      db.User
	inLinguist                  db.User
	project                     db.Project

	job, otherJob                 db.Job
	translationTask, reviewTask   int64
	tokOwner, tokAdmin, tokLing   string
	tokLingRead, tokReviewer      string
	tokIdle, tokOtherAdmin, tokPM string
}

// newVendorMCPFixture: the client's job has Translation (in progress) and
// Review steps, both sent to the vendor; its admin gave Translation to vLing
// and Review to vReviewer. vIdle holds no task; otherJob has no vendor task.
func newVendorMCPFixture(t *testing.T) *vendorMCPFixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	f := &vendorMCPFixture{q: q, pool: pool, router: apptest.NewTestRouter(pool)}
	srv := httptest.NewServer(f.router)
	t.Cleanup(srv.Close)
	f.url = srv.URL

	f.client = testutil.SeedTenant(t, q, "Client Org")
	f.owner = testutil.SeedUserWithRole(t, q, f.client.ID, "owner@client.test", "pw", "owner")
	f.inLinguist = testutil.SeedUserWithRole(t, q, f.client.ID, "ling@client.test", "pw", "linguist")

	f.vendor = testutil.SeedVendorTenant(t, q, f.client.ID, "Vendor One")
	f.vAdmin = testutil.SeedUserWithRole(t, q, f.vendor.ID, "admin@vendor.test", "pw", "admin")
	f.vLing = testutil.SeedUserWithRole(t, q, f.vendor.ID, "secret-person@vendor.test", "pw", "linguist")
	f.vReviewer = testutil.SeedUserWithRole(t, q, f.vendor.ID, "reviewer@vendor.test", "pw", "linguist")
	f.vIdle = testutil.SeedUserWithRole(t, q, f.vendor.ID, "idle@vendor.test", "pw", "linguist")
	f.vPM = testutil.SeedUserWithRole(t, q, f.vendor.ID, "pm@vendor.test", "pw", "project_manager")
	for _, u := range []db.User{f.vLing, f.vReviewer, f.vIdle} {
		testutil.SeedLanguagePair(t, q, f.vendor.ID, u.ID, "en", "de")
	}
	otherClient := testutil.SeedTenant(t, q, "Other Client")
	f.otherVendor = testutil.SeedVendorTenant(t, q, otherClient.ID, "Vendor Two")
	f.otherAdmin = testutil.SeedUserWithRole(t, q, f.otherVendor.ID, "admin@two.test", "pw", "admin")

	f.project = testutil.SeedProject(t, q, f.client.ID, "Handbook", "en", []string{"de"})
	project := f.project
	f.job = seedJobWithSegments(t, q, project.ID, "handbook.txt", "de", []string{"Hello world", "Second segment"})
	ids := testutil.SeedWorkflow(t, q, project.SettingsProfileID, f.job.ID,
		testutil.WorkflowStepSpec{Name: "Translation", StepType: "human", Assignee: &f.inLinguist.ID, Status: "in_progress"},
		testutil.WorkflowStepSpec{Name: "Review", StepType: "human"},
	)
	f.translationTask, f.reviewTask = ids[0], ids[1]
	f.otherJob = seedJobWithSegments(t, q, project.ID, "other.txt", "de", []string{"Not yours"})

	for _, task := range ids {
		f.http(t, f.owner, f.client, "owner", "POST",
			fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, task), map[string]any{"vendor_org_id": f.vendor.ID})
	}
	f.http(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign",
		map[string]any{"task_ids": []int64{f.translationTask}, "user_id": f.vLing.ID})
	f.http(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign",
		map[string]any{"task_ids": []int64{f.reviewTask}, "user_id": f.vReviewer.ID})

	key := func(tenant db.Tenant, u db.User, capability string) string {
		return testutil.SeedAPIToken(t, q, tenant.ID, u.ID, capability, time.Hour)
	}
	f.tokOwner = key(f.client, f.owner, auth.CapabilityRead)
	f.tokAdmin = key(f.vendor, f.vAdmin, auth.CapabilityWrite)
	f.tokLing = key(f.vendor, f.vLing, auth.CapabilityWrite)
	f.tokLingRead = key(f.vendor, f.vLing, auth.CapabilityRead)
	f.tokReviewer = key(f.vendor, f.vReviewer, auth.CapabilityWrite)
	f.tokIdle = key(f.vendor, f.vIdle, auth.CapabilityWrite)
	f.tokOtherAdmin = key(f.otherVendor, f.otherAdmin, auth.CapabilityWrite)
	f.tokPM = key(f.vendor, f.vPM, auth.CapabilityWrite)
	return f
}

// http makes one app request as a member of an org and wants it to succeed.
func (f *vendorMCPFixture) http(t *testing.T, u db.User, tenant db.Tenant, role, method, path string, body any) {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, f.router, method, path, body, u.ID, tenant.ID, role)
	if rec.Code >= 300 {
		t.Fatalf("%s %s as %s: %d %s", method, path, u.Email, rec.Code, rec.Body.String())
	}
}

// firstTranslation is the id of the job's first segment's translation.
func (f *vendorMCPFixture) firstTranslation(t *testing.T, jobID int64) int64 {
	t.Helper()
	var id int64
	err := f.pool.QueryRow(context.Background(), `
		SELECT t.id FROM translations t JOIN segments s ON s.id = t.segment_id
		JOIN jobs j ON j.file_id = s.file_id AND j.target_language = t.target_language
		WHERE j.id = $1 ORDER BY s.position LIMIT 1`, jobID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func wantVendorRefusal(t *testing.T, label string, isErr bool, text string) {
	t.Helper()
	if !isErr || !strings.Contains(text, "open task") {
		t.Errorf("%s: isErr=%v %q, want the open-task refusal", label, isErr, text)
	}
}

// Regenerate with: go test ./internal/mcp/ -run TestIntegrationMCPVendorToolList -update
func TestIntegrationMCPVendorToolList(t *testing.T) {
	f := newVendorMCPFixture(t)
	ling := connect(t, f.url, f.tokLing)
	checkToolGolden(t, "vendor_linguist", ling)
	checkToolGolden(t, "vendor_manager", connect(t, f.url, f.tokAdmin))

	// The tools that spend the client's money or reach past the vendor's
	// tasks are never on a vendor tier.
	listed := map[string]bool{}
	for _, name := range listToolNames(t, ling) {
		listed[name] = true
	}
	for _, name := range []string{
		"openloc_apply_mt", "openloc_preview_mt", "openloc_clear_job_translations",
		"openloc_get_job_analysis", "openloc_list_projects", "openloc_list_jobs",
		"openloc_rerun_ai_step", "openloc_list_segmentation_profiles", "openloc_read_uploaded_file",
		"openloc_reimport_xliff",
	} {
		if listed[name] {
			t.Errorf("%s is on the vendor linguist's tool list", name)
		}
	}
	res, err := ling.CallTool(context.Background(), &sdk.CallToolParams{Name: "openloc_apply_mt", Arguments: map[string]any{"job_id": f.job.ID}})
	if err == nil && !res.IsError {
		t.Error("a vendor linguist called openloc_apply_mt")
	}
}

// The linguist the vendor gave the task to works it: their tasks, the job,
// a draft, a confirmed segment and a comment, each recorded as the vendor's.
func TestIntegrationMCPVendorLinguistWorksTheTask(t *testing.T) {
	f := newVendorMCPFixture(t)
	ctx := context.Background()
	s := connect(t, f.url, f.tokLing)

	var tasks struct {
		Tasks []struct {
			JobID int64 `json:"job_id"`
		} `json:"tasks"`
	}
	if isErr, text := callTool(t, s, "openloc_list_my_tasks", map[string]any{}, &tasks); isErr {
		t.Fatalf("list_my_tasks: %s", text)
	}
	if len(tasks.Tasks) != 1 || tasks.Tasks[0].JobID != f.job.ID {
		t.Fatalf("tasks = %+v, want job %d only", tasks.Tasks, f.job.ID)
	}

	if isErr, text := callTool(t, s, "openloc_get_job", map[string]any{"job_id": f.job.ID}, nil); isErr {
		t.Fatalf("get_job: %s", text)
	}
	var page struct {
		Segments []struct {
			TranslationID int64 `json:"translation_id"`
		} `json:"segments"`
	}
	if isErr, text := callTool(t, s, "openloc_list_segments", map[string]any{"job_id": f.job.ID}, &page); isErr || len(page.Segments) != 2 {
		t.Fatalf("list_segments: %v %s %+v", isErr, text, page)
	}
	first, second := page.Segments[0].TranslationID, page.Segments[1].TranslationID

	if isErr, text := callTool(t, s, "openloc_save_draft", map[string]any{"translation_id": first, "text": "Hallo Welt"}, nil); isErr {
		t.Fatalf("save_draft: %s", text)
	}
	if isErr, text := confirmedCall(t, s, "openloc_confirm_translation", map[string]any{"translation_id": second, "text": "Zweites Segment"}, nil); isErr {
		t.Fatalf("confirm_translation: %s", text)
	}
	if isErr, text := callTool(t, s, "openloc_add_comment", map[string]any{"translation_id": first, "content": "Checked"}, nil); isErr {
		t.Fatalf("add_comment: %s", text)
	}

	// The client's data carries the vendor, never only the person.
	var historyVendor, commentVendor *int64
	if err := f.pool.QueryRow(ctx, `SELECT vendor_tenant_id FROM translation_history WHERE translation_id = $1 ORDER BY id DESC LIMIT 1`, second).Scan(&historyVendor); err != nil {
		t.Fatal(err)
	}
	if historyVendor == nil || *historyVendor != f.vendor.ID {
		t.Errorf("history of the confirmed segment names vendor %v, want %d", historyVendor, f.vendor.ID)
	}
	if err := f.pool.QueryRow(ctx, `SELECT vendor_tenant_id FROM segment_comments WHERE translation_id = $1 ORDER BY id LIMIT 1`, first).Scan(&commentVendor); err != nil {
		t.Fatal(err)
	}
	if commentVendor == nil || *commentVendor != f.vendor.ID {
		t.Errorf("the comment names vendor %v, want %d", commentVendor, f.vendor.ID)
	}
	// The member's thread is internal: the vendor reads it, the client does
	// not. A linguist's share_with_client is refused; the project manager's
	// thread started with it is the client's to read, by the vendor's name.
	type commentList struct {
		Comments []struct {
			Content    string `json:"content"`
			AuthorName string `json:"author_name"`
			Internal   bool   `json:"internal"`
		} `json:"comments"`
	}
	list := func(label string, session *sdk.ClientSession) commentList {
		t.Helper()
		var out commentList
		if isErr, text := callTool(t, session, "openloc_list_comments", map[string]any{"translation_id": first}, &out); isErr {
			t.Fatalf("%s lists the comments: %s", label, text)
		}
		return out
	}
	owner := connect(t, f.url, f.tokOwner)
	if got := list("the client", owner); len(got.Comments) != 0 {
		t.Errorf("the client reads the vendor's internal thread: %+v", got.Comments)
	}
	if got := list("the member", s); len(got.Comments) != 1 || !got.Comments[0].Internal {
		t.Errorf("the member reads %+v, want their thread marked internal", got.Comments)
	}
	typo := map[string]any{"translation_id": first, "content": "The source has a typo", "share_with_client": true}
	if isErr, text := callTool(t, s, "openloc_add_comment", typo, nil); !isErr || !strings.Contains(text, "admins and project managers") {
		t.Fatalf("the linguist's shared thread: isErr %v %q, want a refusal that names who may share", isErr, text)
	}
	if got := list("the client", owner); len(got.Comments) != 0 {
		t.Errorf("the client reads %+v after the linguist's refused share", got.Comments)
	}
	var thread struct {
		CommentID int64 `json:"comment_id"`
	}
	if isErr, text := callTool(t, connect(t, f.url, f.tokPM), "openloc_add_comment", typo, &thread); isErr {
		t.Fatalf("the project manager's shared thread: %s", text)
	}
	got := list("the client", owner)
	if len(got.Comments) != 1 || got.Comments[0].AuthorName != "Vendor One" || got.Comments[0].Content != "The source has a typo" {
		t.Fatalf("the client reads %+v, want the shared thread by the vendor's name", got.Comments)
	}
	// The linguist's reply in the thread the client reads stays with the vendor.
	if isErr, text := callTool(t, s, "openloc_add_comment", map[string]any{"translation_id": first, "content": "Line 3, I think", "reply_to": thread.CommentID}, nil); isErr {
		t.Fatalf("the linguist's reply: %s", text)
	}
	if got := list("the client", owner); len(got.Comments) != 1 {
		t.Errorf("the client reads %+v, want the thread without the linguist's reply", got.Comments)
	}
	if got := list("the member", s); len(got.Comments) != 3 || !got.Comments[2].Internal || got.Comments[1].Internal {
		t.Errorf("the member reads %+v, want the reply marked internal in the shared thread", got.Comments)
	}

	// The audit row of the member's first comment is the client's, and names
	// the vendor and the member.
	var tenantID, userID int64
	var auditVendor *int64
	err := f.pool.QueryRow(ctx, `SELECT tenant_id, user_id, vendor_tenant_id FROM mcp_tool_calls
		WHERE tool = 'openloc_add_comment' AND outcome = 'ok' ORDER BY id LIMIT 1`).Scan(&tenantID, &userID, &auditVendor)
	if err != nil {
		t.Fatal(err)
	}
	if tenantID != f.client.ID || userID != f.vLing.ID || auditVendor == nil || *auditVendor != f.vendor.ID {
		t.Errorf("audit row = tenant %d, user %d, vendor %v; want tenant %d, user %d, vendor %d",
			tenantID, userID, auditVendor, f.client.ID, f.vLing.ID, f.vendor.ID)
	}

	// Nothing past the task: the client's other job is out of reach.
	isErr, text := callTool(t, s, "openloc_get_job", map[string]any{"job_id": f.otherJob.ID}, nil)
	wantVendorRefusal(t, "the client's other job", isErr, text)
	isErr, text = callTool(t, s, "openloc_save_draft", map[string]any{"translation_id": f.firstTranslation(t, f.otherJob.ID), "text": "x"}, nil)
	wantVendorRefusal(t, "a segment of the client's other job", isErr, text)
}

// Only the member who holds the task works it; a later step's holder reads
// but does not write; a read-only key does not write.
func TestIntegrationMCPVendorGrantPerCall(t *testing.T) {
	f := newVendorMCPFixture(t)
	tr := f.firstTranslation(t, f.job.ID)
	getJob := map[string]any{"job_id": f.job.ID}
	draft := map[string]any{"translation_id": tr, "text": "Hallo"}

	for name, tok := range map[string]string{"a vendor linguist with no task": f.tokIdle, "another vendor's admin": f.tokOtherAdmin} {
		s := connect(t, f.url, tok)
		isErr, text := callTool(t, s, "openloc_get_job", getJob, nil)
		wantVendorRefusal(t, name+" reading the job", isErr, text)
		isErr, text = callTool(t, s, "openloc_save_draft", draft, nil)
		wantVendorRefusal(t, name+" writing a draft", isErr, text)
	}

	reviewer := connect(t, f.url, f.tokReviewer)
	if isErr, text := callTool(t, reviewer, "openloc_get_job", getJob, nil); isErr {
		t.Errorf("the Review step's holder reads the job: %s", text)
	}
	isErr, text := callTool(t, reviewer, "openloc_save_draft", draft, nil)
	wantVendorRefusal(t, "the Review step's holder writing before their step", isErr, text)

	isErr, text = callTool(t, connect(t, f.url, f.tokLingRead), "openloc_save_draft", draft, nil)
	if !isErr || !strings.Contains(text, "write access") {
		t.Errorf("a read-only key wrote a draft: isErr=%v %q", isErr, text)
	}

	// The vendor's admin works any task the vendor holds.
	if isErr, text := callTool(t, connect(t, f.url, f.tokAdmin), "openloc_save_draft", draft, nil); isErr {
		t.Errorf("the vendor's admin saves a draft: %s", text)
	}
}

// A linguist's completion hands the task in and ends their access; the
// vendor's admin delivers it, and the Review step's holder takes over.
func TestIntegrationMCPVendorHandInAndDeliver(t *testing.T) {
	f := newVendorMCPFixture(t)
	advance := map[string]any{"job_id": f.job.ID, "allow_unconfirmed": true}
	ling := connect(t, f.url, f.tokLing)

	var res struct {
		Status string `json:"status"`
	}
	if isErr, text := callTool(t, ling, "openloc_advance_step", advance, &res); isErr || res.Status != "handed_in" {
		t.Fatalf("the linguist completes the step: isErr=%v %q status=%q, want handed_in", isErr, text, res.Status)
	}
	isErr, text := callTool(t, ling, "openloc_get_job", map[string]any{"job_id": f.job.ID}, nil)
	wantVendorRefusal(t, "the linguist after the hand-in", isErr, text)

	res.Status = ""
	if isErr, text := callTool(t, connect(t, f.url, f.tokAdmin), "openloc_advance_step", advance, &res); isErr || res.Status != "advanced" {
		t.Fatalf("the admin delivers: isErr=%v %q status=%q, want advanced", isErr, text, res.Status)
	}
	draft := map[string]any{"translation_id": f.firstTranslation(t, f.job.ID), "text": "Geprüft"}
	if isErr, text := callTool(t, connect(t, f.url, f.tokReviewer), "openloc_save_draft", draft, nil); isErr {
		t.Errorf("the Review step's holder writes once their step is current: %s", text)
	}
}

// A vendor never runs the client's AI step again, which the client pays for:
// not by sending its task back to an AI step, not with rerun_ai. Its admin
// is refused like its linguist, and the job stays on the vendor's step.
func TestIntegrationMCPVendorNeverRerunsTheAIStep(t *testing.T) {
	f := newVendorMCPFixture(t)
	project := testutil.SeedProject(t, f.q, f.client.ID, "AI first", "en", []string{"de"})
	job := seedJobWithSegments(t, f.q, project.ID, "ai.txt", "de", []string{"Hello"})
	ids := testutil.SeedWorkflow(t, f.q, project.SettingsProfileID, job.ID,
		testutil.WorkflowStepSpec{Name: "AI translation", StepType: "ai", Status: "completed"},
		testutil.WorkflowStepSpec{Name: "Post-editing", StepType: "human", Status: "in_progress"},
	)
	aiStep, postEdit := ids[0], ids[1]
	f.http(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", job.ID, postEdit), map[string]any{"vendor_org_id": f.vendor.ID})
	f.http(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign",
		map[string]any{"task_ids": []int64{postEdit}, "user_id": f.vLing.ID})

	for name, tok := range map[string]string{"the vendor's admin": f.tokAdmin, "the vendor's linguist": f.tokLing} {
		s := connect(t, f.url, tok)
		for label, args := range map[string]map[string]any{
			"back to the AI step":      {"job_id": job.ID, "to_step_assignment_id": aiStep},
			"back to it with rerun_ai": {"job_id": job.ID, "to_step_assignment_id": aiStep, "rerun_ai": true},
		} {
			isErr, text := callTool(t, s, "openloc_reject_step", args, nil)
			if !isErr || !strings.Contains(text, "vendor") {
				t.Errorf("%s sending the task %s: isErr=%v %q, want the vendor refusal", name, label, isErr, text)
			}
		}
	}
	var current *int64
	if err := f.pool.QueryRow(context.Background(), `SELECT current_step_id FROM jobs WHERE id = $1`, job.ID).Scan(&current); err != nil {
		t.Fatal(err)
	}
	if current == nil || *current != postEdit {
		t.Errorf("the job's current step is %v, want the vendor's Post-editing step %d", current, postEdit)
	}
}

// With the client's AI-edits switch off, the vendor's AI tools only read the
// client's jobs: reads work, every change is refused, nothing is written; the
// vendor's own queue work goes on.
func TestIntegrationMCPVendorAIEditsOff(t *testing.T) {
	f := newVendorMCPFixture(t)
	if _, err := f.pool.Exec(context.Background(), `UPDATE tenants SET ai_edits_allowed = false WHERE id = $1`, f.vendor.ID); err != nil {
		t.Fatal(err)
	}
	ling := connect(t, f.url, f.tokLing)
	tr := f.firstTranslation(t, f.job.ID)

	if isErr, text := callTool(t, ling, "openloc_get_job", map[string]any{"job_id": f.job.ID}, nil); isErr {
		t.Errorf("reading the job with edits off: %s", text)
	}
	for tool, args := range map[string]map[string]any{
		"openloc_save_draft":   {"translation_id": tr, "text": "Hallo"},
		"openloc_add_comment":  {"translation_id": tr, "content": "Checked"},
		"openloc_advance_step": {"job_id": f.job.ID, "allow_unconfirmed": true},
		"openloc_run_qa":       {"job_id": f.job.ID},
	} {
		isErr, text := callTool(t, ling, tool, args, nil)
		if !isErr || !strings.Contains(text, "doesn't allow changes") {
			t.Errorf("%s with edits off: isErr=%v %q, want the client's refusal", tool, isErr, text)
		}
	}
	var drafted int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM translations WHERE id = $1 AND edited_by IS NOT NULL`, tr).Scan(&drafted); err != nil {
		t.Fatal(err)
	}
	if drafted != 0 {
		t.Error("a draft was written with edits off")
	}
	isErr, text := callTool(t, connect(t, f.url, f.tokAdmin), "openloc_assign_vendor_tasks", map[string]any{"task_ids": []int64{f.translationTask}, "user_id": f.vIdle.ID}, nil)
	if isErr {
		t.Errorf("the vendor's own assignment with edits off: %s", text)
	}
}

// An online-only vendor org gets no file of the client's job over MCP: the
// three export tools refuse its admin and its linguist, the reads go on, and
// the tools work again once the client switches it off.
func TestIntegrationMCPVendorOnlineOnly(t *testing.T) {
	f := newVendorMCPFixture(t)
	exports := map[string]map[string]any{
		"openloc_export_job":      {"job_id": f.job.ID},
		"openloc_export_file":     {"file_id": f.job.FileID, "target_language": "de"},
		"openloc_download_source": {"file_id": f.job.FileID},
	}
	setOnlineOnly := func(on bool) {
		t.Helper()
		f.http(t, f.owner, f.client, "owner", "PUT", fmt.Sprintf("/api/vendor-orgs/%d/online-only", f.vendor.ID), map[string]bool{"online_only": on})
	}
	ling := connect(t, f.url, f.tokLing)
	for tool, args := range exports {
		if isErr, text := callTool(t, ling, tool, args, nil); isErr {
			t.Fatalf("%s with downloads allowed: %s", tool, text)
		}
	}

	setOnlineOnly(true)
	for _, tok := range []string{f.tokLing, f.tokAdmin} {
		s := connect(t, f.url, tok)
		for tool, args := range exports {
			isErr, text := callTool(t, s, tool, args, nil)
			if !isErr || !strings.Contains(text, "online work only") || strings.Contains(text, "Hello world") {
				t.Errorf("%s online only: isErr=%v %q, want the client's refusal", tool, isErr, text)
			}
		}
		if isErr, text := callTool(t, s, "openloc_list_segments", map[string]any{"job_id": f.job.ID}, nil); isErr {
			t.Errorf("reading the segments online only: %s", text)
		}
	}
	setOnlineOnly(false)
	for tool, args := range exports {
		if isErr, text := callTool(t, connect(t, f.url, f.tokLing), tool, args, nil); isErr {
			t.Errorf("%s switched back: %s", tool, text)
		}
	}
}
