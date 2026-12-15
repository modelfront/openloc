package publicapi_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/file"
	"openloc/internal/systemworkflow"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

var roles = []string{"owner", "admin", "project_manager", "linguist", "customer"}

// fixture is one organization with a member of every role, each holding a
// read-and-write access key, and a project with one file and one job. The
// job's current step is assigned to the linguist.
type fixture struct {
	q      db.Querier
	router chi.Router
	client *v1Client

	tenant  db.Tenant
	users   map[string]db.User
	keys    map[string]string // role → read-and-write key
	readKey string            // the owner's read-only key

	project db.Project
	file    db.File
	job     db.Job
	// ids fills every other path parameter: one live item of each kind.
	ids map[string]int64
}

func newFixture(t *testing.T, q db.Querier, router chi.Router, name string) *fixture {
	t.Helper()
	f := &fixture{
		q: q, router: router, client: newV1Client(t, router),
		tenant: testutil.SeedTenant(t, q, name),
		users:  map[string]db.User{},
		keys:   map[string]string{},
	}
	for _, role := range roles {
		u := testutil.SeedUserWithRole(t, q, f.tenant.ID, fmt.Sprintf("%s@%s.example.com", role, strings.ToLower(name)), "pass", auth.StoredRole(role))
		f.users[role] = u
		f.keys[role] = testutil.SeedAPIToken(t, q, f.tenant.ID, u.ID, "write", time.Hour)
	}
	f.readKey = testutil.SeedAPIToken(t, q, f.tenant.ID, f.users["owner"].ID, "read", time.Hour)

	f.project = testutil.SeedProject(t, q, f.tenant.ID, name+" project", "en", []string{"de"})
	f.file = testutil.SeedFile(t, q, f.project.ID, fixtureFileName, db.FileFormatTxt)
	f.job = testutil.SeedJob(t, q, f.file.ID, "de")
	linguist := f.users["linguist"].ID
	step := testutil.SeedJobStep(t, q, f.project.SettingsProfileID, f.job.ID, &linguist)
	f.ids = seedItems(t, q, f)
	f.ids["stepID"] = step
	f.enablePortal(t)
	return f
}

// enablePortal sets the translation portal up (en → de) with a Raw MT
// template on a mock engine as its default setup.
func (f *fixture) enablePortal(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	owner := f.users["owner"].ID
	engine := testutil.SeedMTEngine(t, f.q, f.tenant.ID, "Portal mock", "mock")
	rt, err := f.q.CreateMTRouter(ctx, db.CreateMTRouterParams{TenantID: f.tenant.ID, Name: "Portal router", DefaultMtEngineID: &engine.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := systemworkflow.EnsurePretranslate(ctx, f.q, f.tenant.ID); err != nil {
		t.Fatal(err)
	}
	wf, err := systemworkflow.Pretranslate(ctx, f.q, f.tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	rec := testutil.DoRequestWithRole(t, f.router, "POST", "/api/templates", map[string]any{
		"name": "Portal Raw MT", "workflow_id": wf.ID, "settings": map[string]any{"mt_router_id": rt.ID},
	}, owner, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var tmpl struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &tmpl)
	rec = testutil.DoRequestWithRole(t, f.router, "PUT", "/api/portal/settings", map[string]any{
		"org_setups": []map[string]any{{"template_id": tmpl.Data.ID, "label": "General", "is_default": true}},
	}, owner, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
}

// portalRequest makes a finished text request owned by role and returns its
// id: the portal's request routes answer only their owner.
func (f *fixture) portalRequest(t *testing.T, role string) int64 {
	t.Helper()
	ctx := context.Background()
	rec := testutil.DoMultipartUpload(t, f.router, "/api/portal/requests", "hello.txt", []byte("Hello world."),
		map[string]string{"source": "en", "targets": "de"}, f.users[role].ID, f.tenant.ID, role)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var req struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &req)
	jobs, err := f.q.ListPortalProjectJobs(ctx, req.Data.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range jobs {
		if err := f.q.UpdateJobStatus(ctx, db.UpdateJobStatusParams{ID: j.ID, Status: "completed"}); err != nil {
			t.Fatal(err)
		}
	}
	return req.Data.ID
}

// portalDraft makes a draft owned by role, its file stored and not sent, and
// returns its id.
func (f *fixture) portalDraft(t *testing.T, role string) int64 {
	t.Helper()
	rec := testutil.DoMultipartUpload(t, f.router, "/api/portal/requests", "hello.txt", []byte("Hello world."),
		map[string]string{"source": "en", "draft": "true"}, f.users[role].ID, f.tenant.ID, role)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var req struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &req)
	return req.Data.ID
}

// seedItems creates one item of every kind a v1 path names and returns the
// ids by path parameter.
func seedItems(t *testing.T, q db.Querier, f *fixture) map[string]int64 {
	t.Helper()
	ctx := context.Background()
	tenantID, owner := f.tenant.ID, f.users["owner"].ID
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	// Keyed as an upload keys a TXT line, so a split can rebuild it on export.
	key := "line:1"
	seg, err := q.CreateSegment(ctx, db.CreateSegmentParams{FileID: f.file.ID, SourceText: "Hello world.", SegmentKey: &key, Position: 0})
	must(err)
	tr := testutil.SeedTranslation(t, q, seg.ID, "de", db.TranslationStatusNeedsReview)
	comment, err := q.CreateComment(ctx, db.CreateCommentParams{TranslationID: tr.ID, UserID: &owner, Content: "check this"})
	must(err)
	base := testutil.SeedTermBase(t, q, tenantID, "Glossary", "en", "de")
	concept, err := q.CreateTermConcept(ctx, db.CreateTermConceptParams{TermBaseID: base.ID, Definition: "a greeting"})
	must(err)
	// The workflow uses its own step, so the step the paths name is free to
	// be replaced or deleted.
	step := testutil.SeedStepDefinition(t, q, tenantID, "Translate", "human", "", nil)
	used := testutil.SeedStepDefinition(t, q, tenantID, "Review", "human", "", nil)
	wf, err := q.CreateWorkflow(ctx, db.CreateWorkflowParams{TenantID: tenantID, Name: "Standard"})
	must(err)
	_, err = q.CreateWorkflowDefinitionStep(ctx, db.CreateWorkflowDefinitionStepParams{WorkflowID: wf.ID, StepDefinitionID: used.ID})
	must(err)
	lbl, err := q.CreateLabelDefinition(ctx, db.CreateLabelDefinitionParams{TenantID: tenantID, Name: "Priority"})
	must(err)
	val, err := q.CreateLabelValue(ctx, db.CreateLabelValueParams{LabelDefinitionID: lbl.ID, Value: "High"})
	must(err)
	// A member no key belongs to, so changing or removing it leaves the
	// callers intact.
	target := testutil.SeedUserWithRole(t, q, tenantID, fmt.Sprintf("target-%d@example.com", tenantID), "pass", "linguist")
	inv, err := q.CreateInvite(ctx, db.CreateInviteParams{Kind: "member", TenantID: tenantID, Email: fmt.Sprintf("new-%d@example.com", tenantID),
		Role: "linguist", InvitedBy: owner, Token: fmt.Sprintf("invite-token-%d", tenantID),
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true}})
	must(err)
	prompt, err := q.CreateAIPrompt(ctx, db.CreateAIPromptParams{TenantID: tenantID, Name: "Review prompt", PromptText: "Check the translation.", OutStatus: true, OutNote: true})
	must(err)
	engine, err := q.CreateAIEngine(ctx, db.CreateAIEngineParams{TenantID: tenantID, Name: "Reviewer", Purpose: "qe_ape"})
	must(err)

	// An empty memory has nothing to export, so it holds one entry.
	tm := testutil.SeedTM(t, q, tenantID, "Memory")
	_, err = q.InsertTM(ctx, db.InsertTMParams{TmID: tm.ID, SourceLanguage: "en", TargetLanguage: "de",
		SourceText: "Good morning.", TargetText: "Guten Morgen.", CreatedBy: "test"})
	must(err)

	segmentationProfile, err := q.CreateSegmentationProfile(ctx, db.CreateSegmentationProfileParams{TenantID: tenantID, Name: "House rules",
		SourceLanguages: []string{"en"}, Definition: []byte(`{"mode":"sentence","rules":[],"abbreviations":[],"number_abbreviations":[]}`)})
	must(err)

	vendor := testutil.SeedVendorTenant(t, q, tenantID, fmt.Sprintf("Probe vendor %d", tenantID))

	filterProfile, err := q.CreateFilterProfile(ctx, db.CreateFilterProfileParams{TenantID: tenantID, Name: "House sheet",
		Format: "xlsx", Options: []byte(`{"inline_html":true,"xlsx":{"sheets":[],"header_row":false,"columns":[]}}`)})
	must(err)

	return map[string]int64{
		"translationID":    tr.ID,
		"commentID":        comment.ID,
		"tmID":             tm.ID,
		"glossaryID":       base.ID,
		"conceptID":        concept.ID,
		"templateID":       testutil.SeedTemplate(t, q, tenantID, "Template").ID,
		"workflowID":       wf.ID,
		"stepDefinitionID": step.ID,
		"vendorID":         vendor.ID,
		"labelID":          lbl.ID,
		"valueID":          val.ID,
		"userID":           target.ID,
		"inviteID":         inv.ID,
		"promptID":         prompt.ID,
		"engineID":         engine.ID,
		"profileID":        segmentationProfile,
		"filterProfileID":  filterProfile,
		// Not a path parameter: the AI connection an engine body names.
		"tokenID": seedCustomProviderToken(t, q, tenantID),
	}
}

// path fills a spec path template with this fixture's ids and prefixes /api/v1.
func (f *fixture) path(template string) string {
	return "/api/v1" + f.fill(template)
}

// fill replaces every path parameter in a route with this fixture's ids. An
// unknown parameter is left in place, so the request 404s and the test that
// sent it fails loudly.
func (f *fixture) fill(template string) string {
	pairs := []string{
		"{projectID}", fmt.Sprint(f.project.ID),
		"{fileID}", fmt.Sprint(f.file.ID),
		"{jobID}", fmt.Sprint(f.job.ID),
	}
	for name, id := range f.ids {
		pairs = append(pairs, "{"+name+"}", fmt.Sprint(id))
	}
	return strings.NewReplacer(pairs...).Replace(template)
}

// fixtureFileName is the fixture's file; its stored original is
// fixtureFileContent.
const (
	fixtureFileName    = "brochure.txt"
	fixtureFileContent = "Hello world.\n"
)

// newRouter is the app router with in-memory file storage that holds the
// original of every fixture's file (they share a storage path).
func newRouter(t *testing.T) (db.Querier, chi.Router, func()) {
	t.Helper()
	_, q, router, cleanup := newRouterWithPool(t)
	return q, router, cleanup
}

// newRouterWithPool is newRouter plus the pool, for a test that sets up rows
// no query writes.
func newRouterWithPool(t *testing.T) (*pgxpool.Pool, db.Querier, chi.Router, func()) {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	integrationRan.Store(true)
	store := file.NewMemoryStore()
	if err := store.Put(context.Background(), "test/"+fixtureFileName, strings.NewReader(fixtureFileContent)); err != nil {
		t.Fatal(err)
	}
	return pool, q, apptest.NewTestRouterWithStorage(pool, &testutil.RecordingEnqueuer{}, store), cleanup
}

// key mints a new read-and-write key for role, so a long walk of calls does
// not run into the per-key rate limit.
func (f *fixture) key(t *testing.T, role string) string {
	t.Helper()
	return testutil.SeedAPIToken(t, f.q, f.tenant.ID, f.users[role].ID, "write", time.Hour)
}

// seedCustomProviderToken installs the mock custom provider and returns a key
// for it: an engine on it needs no prompt, so engine bodies stay minimal.
func seedCustomProviderToken(t *testing.T, q db.Querier, tenantID int64) int64 {
	t.Helper()
	apptest.SeedExtension(t, q, tenantID, apptest.MockExtensionID)
	return testutil.SeedAIVendorToken(t, q, tenantID, extension.Provider(apptest.MockExtensionID), "Default", "enc").ID
}

// proposeVendorDeadline sends the job's step to a vendor of the fixture's
// organization, which proposes another deadline for it.
func (f *fixture) proposeVendorDeadline(t *testing.T) {
	t.Helper()
	if _, done := f.ids["deadlineVendorID"]; done {
		return
	}
	ctx := context.Background()
	vendor := testutil.SeedVendorTenant(t, f.q, f.tenant.ID, fmt.Sprintf("Vendor of %d", f.tenant.ID))
	f.ids["deadlineVendorID"] = vendor.ID
	step := f.ids["stepID"]
	if n, err := f.q.AssignStepToVendor(ctx, db.AssignStepToVendorParams{ID: step, VendorTenantID: &vendor.ID, VendorID: vendor.ID}); err != nil || n != 1 {
		t.Fatalf("AssignStepToVendor: %d rows, %v", n, err)
	}
	if _, err := f.q.AnswerVendorTasks(ctx, db.AnswerVendorTasksParams{
		Answer: "proposed", Ids: []int64{step}, VendorTenantID: vendor.ID, ClientTenantID: f.tenant.ID,
		ProposedDeadline: pgtype.Timestamptz{Time: time.Now().Add(72 * time.Hour), Valid: true},
	}); err != nil {
		t.Fatal(err)
	}
}

// repeatedTask seeds a job of its own in the fixture's project, its task
// assigned to the linguist, with two segments of the same source text, so a
// filtered view's repetitions take both. Returns the task.
func (f *fixture) repeatedTask(t *testing.T) int64 {
	t.Helper()
	file := testutil.SeedFile(t, f.q, f.project.ID, fmt.Sprintf("repeated-%d.txt", len(f.ids)), db.FileFormatTxt)
	job := testutil.SeedJob(t, f.q, file.ID, "de")
	for pos := int32(0); pos < 2; pos++ {
		seg := testutil.SeedSegment(t, f.q, file.ID, "Hello again.", pos)
		testutil.SeedTranslation(t, f.q, seg.ID, "de", db.TranslationStatusNeedsReview)
	}
	linguist := f.users["linguist"].ID
	return testutil.SeedJobStep(t, f.q, f.project.SettingsProfileID, job.ID, &linguist)
}

// filteredView joins a repeatedTask in a filtered view whose one task, the
// repetitions, is the linguist's, once per fixture. It sets the viewID and
// taskID path parameters.
func (f *fixture) filteredView(t *testing.T) {
	t.Helper()
	if f.ids["viewID"] != 0 {
		return
	}
	testutil.SeedLanguagePair(t, f.q, f.tenant.ID, f.users["linguist"].ID, "en", "de")
	rec := testutil.DoRequestWithRole(t, f.router, "POST", fmt.Sprintf("/api/projects/%d/views", f.project.ID), map[string]any{
		"task_ids": []int64{f.repeatedTask(t)},
		"tasks":    []map[string]any{{"kind": "repetitions", "assigned_to": f.users["linguist"].ID}},
	}, f.users["owner"].ID, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var view struct {
		Data struct {
			ID    int64 `json:"id"`
			Tasks []struct {
				ID int64 `json:"id"`
			} `json:"tasks"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &view)
	if len(view.Data.Tasks) != 1 {
		t.Fatalf("view tasks = %d, want 1 (no rest)", len(view.Data.Tasks))
	}
	f.ids["viewID"] = view.Data.ID
	f.ids["taskID"] = view.Data.Tasks[0].ID
}
