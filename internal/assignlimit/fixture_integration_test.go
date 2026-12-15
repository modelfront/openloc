package assignlimit_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// fx is a client with a step library (Translation, Review), a Domain label
// (Technology, Legal), two en→de projects with a Translation → Review
// workflow each (Website has the Domain Technology, Manual has none), a
// vendor org, and another client with its own library and Domain values.
type fx struct {
	pool   *pgxpool.Pool
	q      db.Querier
	router chi.Router

	client db.Tenant
	// owner and pm have no pair; anna has en→de; bob has none.
	owner, admin, pm, anna, bob db.User

	translationDef, reviewDef, aiDef db.StepDefinition
	tech, legal                      int64 // Domain value ids

	website, manual                         db.Project
	webJob, manualJob                       db.Job
	webTranslation, webReview               int64 // tasks
	manualTranslation, manualReview         int64
	webTranslationStep, webReviewStep       int64 // workflow steps
	manualTranslationStep, manualReviewStep int64

	vendor        db.Tenant
	vAdmin, vAnna db.User // vAnna has en→de in the vendor org

	other                db.Tenant
	otherDef, otherValue int64
}

func newFx(t *testing.T) *fx {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	f := &fx{pool: pool, q: q, router: apptest.NewTestRouter(pool)}

	f.client = testutil.SeedTenant(t, q, "Client Org")
	f.owner = testutil.SeedUserWithRole(t, q, f.client.ID, "owner@client.test", "pw", "owner")
	f.admin = testutil.SeedUserWithRole(t, q, f.client.ID, "admin@client.test", "pw", "admin")
	f.pm = testutil.SeedUserWithRole(t, q, f.client.ID, "pm@client.test", "pw", "project_manager")
	f.anna = testutil.SeedUserWithRole(t, q, f.client.ID, "anna@client.test", "pw", "linguist")
	testutil.SeedLanguagePair(t, q, f.client.ID, f.anna.ID, "en", "de")
	f.bob = testutil.SeedUserWithRole(t, q, f.client.ID, "bob@client.test", "pw", "linguist")

	f.translationDef = testutil.SeedStepDefinition(t, q, f.client.ID, "Translation", "human", "", nil)
	f.reviewDef = testutil.SeedStepDefinition(t, q, f.client.ID, "Review", "human", "", nil)
	f.aiDef = testutil.SeedStepDefinition(t, q, f.client.ID, "Robot check", "pretranslate", "", nil)
	domain := f.domainLabel(t, f.client.ID)
	f.tech = f.domainValue(t, domain, "Technology")
	f.legal = f.domainValue(t, domain, "Legal")

	f.website, f.webJob, f.webTranslation, f.webReview, f.webTranslationStep, f.webReviewStep = f.project(t, "Website")
	f.setProjectDomain(t, f.website.ID, domain, f.tech)
	f.manual, f.manualJob, f.manualTranslation, f.manualReview, f.manualTranslationStep, f.manualReviewStep = f.project(t, "Manual")

	f.vendor = testutil.SeedVendorTenant(t, q, f.client.ID, "Vendor One")
	f.vAdmin = testutil.SeedUserWithRole(t, q, f.vendor.ID, "admin@vendor.test", "pw", "admin")
	f.vAnna = testutil.SeedUserWithRole(t, q, f.vendor.ID, "anna@vendor.test", "pw", "linguist")
	testutil.SeedLanguagePair(t, q, f.vendor.ID, f.vAnna.ID, "en", "de")

	f.other = testutil.SeedTenant(t, q, "Other Client")
	f.otherDef = testutil.SeedStepDefinition(t, q, f.other.ID, "Review", "human", "", nil).ID
	f.otherValue = f.domainValue(t, f.domainLabel(t, f.other.ID), "Technology")
	return f
}

// project seeds an en→de project whose job has Translation (in progress,
// with the owner) and Review (pending, nobody), each step tied to its
// library definition.
func (f *fx) project(t *testing.T, name string) (db.Project, db.Job, int64, int64, int64, int64) {
	t.Helper()
	p := testutil.SeedProject(t, f.q, f.client.ID, name, "en", []string{"de"})
	file := testutil.SeedFile(t, f.q, p.ID, strings.ToLower(name)+".txt", db.FileFormatTxt)
	job := testutil.SeedJob(t, f.q, file.ID, "de")
	ids := testutil.SeedWorkflow(t, f.q, p.SettingsProfileID, job.ID,
		testutil.WorkflowStepSpec{Name: "Translation", StepType: "human", Assignee: &f.owner.ID, Status: "in_progress"},
		testutil.WorkflowStepSpec{Name: "Review", StepType: "human"},
	)
	steps, err := f.q.ListSettingsWorkflowSteps(context.Background(), p.SettingsProfileID)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE workflow_steps SET step_definition_id = $1 WHERE id = $2`, f.translationDef.ID, steps[0].ID)
	f.exec(t, `UPDATE workflow_steps SET step_definition_id = $1 WHERE id = $2`, f.reviewDef.ID, steps[1].ID)
	return p, job, ids[0], ids[1], steps[0].ID, steps[1].ID
}

func (f *fx) domainLabel(t *testing.T, tenantID int64) int64 {
	t.Helper()
	var id int64
	if err := f.pool.QueryRow(context.Background(),
		`SELECT id FROM label_definitions WHERE tenant_id = $1 AND system_key = 'domain'`, tenantID).Scan(&id); err != nil {
		t.Fatalf("domain label of %d: %v", tenantID, err)
	}
	return id
}

func (f *fx) domainValue(t *testing.T, labelID int64, value string) int64 {
	t.Helper()
	v, err := f.q.CreateLabelValue(context.Background(), db.CreateLabelValueParams{LabelDefinitionID: labelID, Value: value})
	if err != nil {
		t.Fatal(err)
	}
	return v.ID
}

func (f *fx) setProjectDomain(t *testing.T, projectID, labelID, valueID int64) {
	t.Helper()
	if err := f.q.SetProjectLabel(context.Background(), db.SetProjectLabelParams{ProjectID: projectID, LabelDefinitionID: labelID, LabelValueID: valueID}); err != nil {
		t.Fatal(err)
	}
}

func (f *fx) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// do sends a request as u, in tenant, with role.
func (f *fx) do(t *testing.T, u db.User, tenant db.Tenant, role, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return testutil.DoRequestWithRole(t, f.router, method, path, body, u.ID, tenant.ID, role)
}

// asOwner sends a request as the client's owner.
func (f *fx) asOwner(t *testing.T, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, f.owner, f.client, "owner", method, path, body)
}

// assign is the task matrix's bulk Assign, as the client's owner.
func (f *fx) assign(t *testing.T, projectID int64, to map[string]any, ids ...int64) *httptest.ResponseRecorder {
	t.Helper()
	body := map[string]any{"task_ids": ids}
	for k, v := range to {
		body[k] = v
	}
	return f.asOwner(t, "POST", fmt.Sprintf("/api/projects/%d/tasks/assign", projectID), body)
}

func person(u db.User) map[string]any { return map[string]any{"user_id": u.ID} }

func vendorOrg(v db.Tenant) map[string]any { return map[string]any{"vendor_org_id": v.ID} }

// limits is a limits body: step definition ids and Domain value ids.
func limits(steps, domains []int64) map[string]any {
	if steps == nil {
		steps = []int64{}
	}
	if domains == nil {
		domains = []int64{}
	}
	return map[string]any{"step_definition_ids": steps, "domain_value_ids": domains}
}

// setMember sets a client member's limits as the owner and fails on a refusal.
func (f *fx) setMember(t *testing.T, u db.User, steps, domains []int64) {
	t.Helper()
	testutil.AssertStatus(t, f.asOwner(t, "PUT", fmt.Sprintf("/api/members/%d/limits", u.ID), limits(steps, domains)), 200)
}

// setVendor sets the vendor org's limits as the client's owner.
func (f *fx) setVendor(t *testing.T, steps, domains []int64) {
	t.Helper()
	testutil.AssertStatus(t, f.asOwner(t, "PUT", fmt.Sprintf("/api/vendor-orgs/%d/limits", f.vendor.ID), limits(steps, domains)), 200)
}

// holder is who has a task now: the person and the vendor org (0 for none).
func (f *fx) holder(t *testing.T, taskID int64) (int64, int64) {
	t.Helper()
	var user, vendor *int64
	if err := f.pool.QueryRow(context.Background(),
		`SELECT assigned_to, vendor_tenant_id FROM job_step_assignments WHERE id = $1`, taskID).Scan(&user, &vendor); err != nil {
		t.Fatal(err)
	}
	var u, v int64
	if user != nil {
		u = *user
	}
	if vendor != nil {
		v = *vendor
	}
	return u, v
}

// wantRefused asserts a 400 whose message has every part.
func wantRefused(t *testing.T, rec *httptest.ResponseRecorder, parts ...string) {
	t.Helper()
	if rec.Code != 400 {
		t.Fatalf("got %d, want 400: %s", rec.Code, rec.Body.String())
	}
	for _, p := range parts {
		if !strings.Contains(rec.Body.String(), p) {
			t.Fatalf("message lacks %q: %s", p, rec.Body.String())
		}
	}
}
