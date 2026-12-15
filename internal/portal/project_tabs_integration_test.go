package portal_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/projectevents"
	"openloc/internal/testutil"
)

// appProject makes a project in the app, not through the portal, on the
// settings of the given project.
func (f *fixture) appProject(from int64) int64 {
	f.t.Helper()
	return int64(f.count(`INSERT INTO projects (tenant_id, name, source_language, target_languages, settings_profile_id, created_by)
		SELECT tenant_id, 'App project', source_language, target_languages, settings_profile_id, $2
		FROM projects WHERE id = $1 RETURNING id`, from, f.pm))
}

// setName gives a user a display name.
func (f *fixture) setName(userID int64, name string) {
	f.t.Helper()
	if _, err := f.pool.Exec(context.Background(), `UPDATE users SET name = $2 WHERE id = $1`, userID, name); err != nil {
		f.t.Fatal(err)
	}
}

// tabsSetup is a customer's finished request next to another customer's,
// an app project, and an analysis on each request.
type tabsSetup struct {
	mine, theirs, appProject  int64
	myAnalysis, theirAnalysis int64
}

func newTabsSetup(t *testing.T, f *fixture) tabsSetup {
	t.Helper()
	f.enable(nil)
	rec := f.upload("Mine.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	s := tabsSetup{mine: decodeRequest(t, rec).ID}
	rec = testutil.DoMultipartUpload(t, f.router, "/api/portal/requests", "theirs.txt", []byte("Theirs."),
		map[string]string{"source": "en", "targets": "fr"}, f.req2, f.tenant, "requester")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	s.theirs = decodeRequest(t, rec).ID
	f.run()
	s.appProject = f.appProject(s.mine)
	for _, p := range []struct {
		project int64
		out     *int64
	}{{s.mine, &s.myAnalysis}, {s.theirs, &s.theirAnalysis}} {
		rec := f.as(f.pm, "project_manager", "POST", path("/api/projects/%d/analyses", p.project),
			map[string]any{"job_ids": []int64{f.editorRefs(p.project, "fr").job}})
		testutil.AssertStatus(t, rec, http.StatusCreated)
		*p.out = dataID(t, rec)
	}
	if _, err := f.pool.Exec(context.Background(), `UPDATE analyses SET status = 'completed', completed_at = now() WHERE id = ANY($1)`,
		[]int64{s.myAnalysis, s.theirAnalysis}); err != nil {
		t.Fatal(err)
	}
	return s
}

// A customer reads the History, Analyses, Workflow and Settings of their own
// portal request, and of nothing else: another customer's request, an app
// project and the same request from another org read as not found. Changing
// any of it stays closed.
func TestIntegrationPortalCustomerProjectTabs(t *testing.T) {
	f := newFixture(t)
	s := newTabsSetup(t, f)

	reads := []string{
		"/api/projects/%d/events",
		"/api/projects/%d/settings",
		"/api/projects/%d/analyses",
	}
	for _, p := range reads {
		testutil.AssertStatus(t, f.asReq("GET", path(p, s.mine), nil), http.StatusOK)
		for _, other := range []int64{s.theirs, s.appProject} {
			if rec := f.asReq("GET", path(p, other), nil); rec.Code != http.StatusNotFound {
				t.Errorf("GET %s = %d, want 404", path(p, other), rec.Code)
			}
		}
	}
	testutil.AssertStatus(t, f.asReq("GET", path("/api/analyses/%d", s.myAnalysis), nil), http.StatusOK)
	rec := f.asReq("GET", path("/api/analyses/%d/export?format=csv", s.myAnalysis), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	for _, p := range []string{"/api/analyses/%d", "/api/analyses/%d/export?format=csv"} {
		if rec := f.asReq("GET", path(p, s.theirAnalysis), nil); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s of another customer's analysis = %d, want 404", path(p, s.theirAnalysis), rec.Code)
		}
		// Someone else's analysis answers exactly like one that does not
		// exist, so a customer cannot probe which ids are taken.
		missing := s.theirAnalysis + 1_000_000
		theirs, none := f.asReq("GET", path(p, s.theirAnalysis), nil), f.asReq("GET", path(p, missing), nil)
		if theirs.Code != none.Code || theirs.Body.String() != none.Body.String() {
			t.Errorf("GET %s: another customer's analysis answers %d %s, a missing one %d %s",
				p, theirs.Code, theirs.Body.String(), none.Code, none.Body.String())
		}
	}
	// The analysis list holds the request's own analyses.
	rec = f.asReq("GET", path("/api/projects/%d/analyses", s.mine), nil)
	var list struct {
		Data []struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Data) != 1 || list.Data[0].ID != s.myAnalysis {
		t.Errorf("analyses of their request = %+v, want only %d", list.Data, s.myAnalysis)
	}

	// Managers read the same routes on any project as before.
	for _, p := range reads {
		testutil.AssertStatus(t, f.as(f.pm, "project_manager", "GET", path(p, s.theirs), nil), http.StatusOK)
	}
	testutil.AssertStatus(t, f.as(f.pm, "project_manager", "GET", path("/api/analyses/%d", s.theirAnalysis), nil), http.StatusOK)

	// Changing anything stays closed, on their own request too.
	for _, c := range []struct{ method, path string }{
		{"POST", path("/api/projects/%d/analyses", s.mine)},
		{"DELETE", path("/api/analyses/%d", s.myAnalysis)},
		{"PATCH", path("/api/projects/%d/settings", s.mine)},
		{"PUT", path("/api/projects/%d/tms", s.mine)},
		{"PUT", path("/api/projects/%d/terminology", s.mine)},
		{"PUT", path("/api/projects/%d/workflow-steps", s.mine)},
		{"POST", path("/api/projects/%d/workflow/apply", s.mine)},
		{"GET", path("/api/projects/%d/tasks", s.mine)},
		{"GET", path("/api/projects/%d/analysis", s.mine)},
	} {
		if rec := f.asReq(c.method, c.path, map[string]any{}); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s = %d, want 403", c.method, c.path, rec.Code)
		}
	}
	if n := f.count(`SELECT count(*) FROM analyses WHERE id = $1 AND deleted_at IS NULL`, s.myAnalysis); n != 1 {
		t.Errorf("their analysis was deleted")
	}

	// The same person as a customer of another org reaches none of it there.
	testutil.SeedMembership(t, f.q, f.req, f.other, "requester")
	inOther := func(p string) *httptest.ResponseRecorder {
		return testutil.DoRequestWithRole(t, f.router, "GET", p, nil, f.req, f.other, "requester")
	}
	for _, p := range []string{
		path("/api/projects/%d/events", s.mine),
		path("/api/projects/%d/settings", s.mine),
		path("/api/projects/%d/analyses", s.mine),
		path("/api/analyses/%d", s.myAnalysis),
		path("/api/analyses/%d/export?format=csv", s.myAnalysis),
	} {
		if rec := inOther(p); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s in another org = %d, want 404", p, rec.Code)
		}
	}
}

// A customer's history names staff by name only: no email anywhere, in the
// actor or the details, and no raw error text. A manager still sees both.
func TestIntegrationPortalCustomerHistoryWithoutContacts(t *testing.T) {
	f := newFixture(t)
	s := newTabsSetup(t, f)
	f.setName(f.pm, "Pat Manager")
	ling := testutil.SeedUserWithRole(t, f.q, f.tenant, "lina@portal.test", "pw", "linguist")
	const errText = "dial tcp 10.0.0.7:5432: connection refused"
	ctx := context.Background()
	for _, ev := range []projectevents.Event{{
		Type: "job.assigned", ActorID: &f.pm, ActorName: "pm@portal.test",
		Details: map[string]any{
			"file_name":      "note.txt",
			"assignee_id":    ling.ID,
			"assignee_email": ling.Email,
			"assignee_name":  ling.Email, // a user without a name is named by their email
			"error":          errText,
			"changes":        map[string]any{"owner": map[string]any{"before": "a", "after": "b", "email": "nested@test.com"}},
		},
	}, {
		// The linguist's name is their email: the actor reads as nobody.
		Type: "file.renamed", ActorID: &ling.ID, ActorName: ling.Email,
		Details: map[string]any{"file_name": "note.txt"},
	}} {
		ev.ProjectID, ev.TenantID = s.mine, f.tenant
		if err := projectevents.EmitInTx(ctx, f.q, ev); err != nil {
			t.Fatal(err)
		}
	}
	emails := []string{"pm@portal.test", ling.Email, "nested@test.com", "10.0.0.7"}

	rec := f.asReq("GET", path("/api/projects/%d/events", s.mine), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	body := rec.Body.String()
	for _, leaked := range emails {
		if strings.Contains(body, leaked) {
			t.Errorf("customer history leaks %q: %s", leaked, body)
		}
	}
	var page struct {
		Data []struct {
			EventType string `json:"event_type"`
			Actor     *struct {
				Name string `json:"name"`
			} `json:"actor"`
			Details map[string]any `json:"details"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, ev := range page.Data {
		switch ev.EventType {
		case "job.assigned":
			seen++
			if ev.Actor == nil || ev.Actor.Name != "Pat Manager" {
				t.Errorf("job.assigned actor = %+v, want Pat Manager", ev.Actor)
			}
			if ev.Details["file_name"] != "note.txt" || ev.Details["assignee_id"] == nil {
				t.Errorf("product facts dropped: %v", ev.Details)
			}
			if _, ok := ev.Details["error"].(string); ok {
				t.Errorf("raw error text kept: %v", ev.Details)
			}
		case "file.renamed":
			seen++
			if ev.Actor != nil && ev.Actor.Name != "" {
				t.Errorf("file.renamed actor = %+v, want no name", ev.Actor)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("want both events, got %s", body)
	}

	// A manager's history is unchanged.
	rec = f.as(f.pm, "project_manager", "GET", path("/api/projects/%d/events", s.mine), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	for _, want := range []string{"pm@portal.test", ling.Email, errText} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("manager history lost %q", want)
		}
	}
}

// GET /settings names what the project's settings point at, so a read-only
// view needs no org-wide list: its TMs, term bases, QA profile, template,
// step assignees (by name, never by email), AI routers and vendor orgs.
// Another org's rows stay out even when an id points at them.
func TestIntegrationProjectSettingsNames(t *testing.T) {
	f := newFixture(t)
	s := newTabsSetup(t, f)
	ctx := context.Background()
	project, err := f.q.GetProject(ctx, db.GetProjectParams{ID: s.mine, TenantID: f.tenant})
	if err != nil {
		t.Fatal(err)
	}
	profile := project.SettingsProfileID
	tm := testutil.SeedTM(t, f.q, f.tenant, "Portal TM")
	foreignTM := testutil.SeedTM(t, f.q, f.other, "Elsewhere TM")
	testutil.SeedTMAssignment(t, f.q, profile, tm.ID, "read", 1)
	testutil.SeedTMAssignment(t, f.q, profile, foreignTM.ID, "read", 2)
	tb := testutil.SeedTermBase(t, f.q, f.tenant, "Portal terms", "en", "fr")
	qa := f.count(`INSERT INTO qa_profiles (tenant_id, name) VALUES ($1, 'Strict QA') RETURNING id`, f.tenant)
	f.setName(f.pm, "Pat Manager")
	nameless := testutil.SeedUserWithRole(t, f.q, f.tenant, "nameless@portal.test", "pw", "linguist")
	aiRouter := testutil.SeedAIRouter(t, f.q, f.tenant, "Review router", nil)
	vendor := testutil.SeedVendorTenant(t, f.q, f.tenant, "Acme Vendor")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	exec(`INSERT INTO settings_terminology_assignments (settings_profile_id, term_base_id, source_language, target_language, mode, priority) VALUES ($1, $2, 'en', 'fr', 'read', 1)`, profile, tb.ID)
	exec(`UPDATE settings_profiles SET qa_profile_id = $2 WHERE id = $1`, profile, qa)
	exec(`UPDATE projects SET template_id = $2 WHERE id = $1`, s.mine, f.template)
	exec(`INSERT INTO workflow_steps (settings_profile_id, name, step_order, role_required, default_assignee, step_type) VALUES ($1, 'Review', 50, 'linguist', $2, 'human')`, profile, f.pm)
	exec(`INSERT INTO workflow_steps (settings_profile_id, name, step_order, role_required, default_assignee, step_type) VALUES ($1, 'Proof', 51, 'linguist', $2, 'human')`, profile, nameless.ID)
	exec(`INSERT INTO workflow_steps (settings_profile_id, name, step_order, role_required, default_assignee, step_type) VALUES ($1, 'Outsider', 52, 'linguist', $2, 'human')`, profile, f.otherReq)
	exec(`INSERT INTO workflow_steps (settings_profile_id, name, step_order, role_required, ai_router_id, step_type) VALUES ($1, 'AI check', 53, 'linguist', $2, 'hybrid')`, profile, aiRouter.ID)
	exec(`INSERT INTO workflow_steps (settings_profile_id, name, step_order, role_required, default_vendor_tenant_id, step_type) VALUES ($1, 'Vendor', 54, 'linguist', $2, 'human')`, profile, vendor.ID)

	// One row of each kind in another org, pointed at by this project's
	// settings. The API refuses such ids, so they go in by SQL.
	foreignTB := testutil.SeedTermBase(t, f.q, f.other, "Elsewhere terms", "en", "fr")
	foreignRouter := testutil.SeedAIRouter(t, f.q, f.other, "Elsewhere router", nil)
	foreignVendor := testutil.SeedVendorTenant(t, f.q, f.other, "Elsewhere Vendor")
	foreignQA := f.count(`INSERT INTO qa_profiles (tenant_id, name) VALUES ($1, 'Elsewhere QA') RETURNING id`, f.other)
	foreignTemplate := f.count(`INSERT INTO templates (tenant_id, name, settings_profile_id)
		SELECT $2, 'Elsewhere template', settings_profile_id FROM templates WHERE id = $1 RETURNING id`, f.template, f.other)
	exec(`INSERT INTO settings_terminology_assignments (settings_profile_id, term_base_id, source_language, target_language, mode, priority) VALUES ($1, $2, 'en', 'fr', 'read', 2)`, profile, foreignTB.ID)
	exec(`INSERT INTO workflow_steps (settings_profile_id, name, step_order, role_required, ai_router_id, step_type) VALUES ($1, 'Foreign AI', 55, 'linguist', $2, 'hybrid')`, profile, foreignRouter.ID)
	exec(`INSERT INTO workflow_steps (settings_profile_id, name, step_order, role_required, default_vendor_tenant_id, step_type) VALUES ($1, 'Foreign vendor', 56, 'linguist', $2, 'human')`, profile, foreignVendor.ID)

	type names struct {
		TMs        map[string]string `json:"tms"`
		TermBases  map[string]string `json:"term_bases"`
		QAProfiles map[string]string `json:"qa_profiles"`
		Templates  map[string]string `json:"templates"`
		Users      map[string]string `json:"users"`
		AIRouters  map[string]string `json:"ai_routers"`
		Vendors    map[string]string `json:"vendors"`
	}
	id := func(n int64) string { return strconv.FormatInt(n, 10) }
	fetch := func(role string, user int64) (names, string) {
		t.Helper()
		rec := f.as(user, role, "GET", path("/api/projects/%d/settings", s.mine), nil)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var out struct {
			Data struct {
				Names names `json:"names"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Data.Names, rec.Body.String()
	}
	type absent struct {
		what string
		got  map[string]string
		id   int64
	}
	assertAbsent := func(role string, cases []absent) {
		t.Helper()
		for _, c := range cases {
			if _, ok := c.got[id(c.id)]; ok {
				t.Errorf("%s: another org's %s %d is named: %v", role, c.what, c.id, c.got)
			}
		}
	}
	readers := []struct {
		role string
		user int64
	}{{"requester", f.req}, {"project_manager", f.pm}}
	for _, who := range readers {
		n, body := fetch(who.role, who.user)
		for _, c := range []struct {
			what string
			got  map[string]string
			id   int64
			want string
		}{
			{"tm", n.TMs, tm.ID, "Portal TM"},
			{"term base", n.TermBases, tb.ID, "Portal terms"},
			{"qa profile", n.QAProfiles, int64(qa), "Strict QA"},
			{"template", n.Templates, f.template, "Raw MT"},
			{"assignee", n.Users, f.pm, "Pat Manager"},
			{"nameless assignee", n.Users, nameless.ID, ""},
			{"ai router", n.AIRouters, aiRouter.ID, "Review router"},
			{"vendor", n.Vendors, vendor.ID, "Acme Vendor"},
		} {
			if got, ok := c.got[id(c.id)]; !ok || got != c.want {
				t.Errorf("%s: names[%d] = %q (present %v), want %q", who.role, c.id, got, ok, c.want)
			}
		}
		assertAbsent(who.role, []absent{
			{"TM", n.TMs, foreignTM.ID},
			{"user", n.Users, f.otherReq},
			{"term base", n.TermBases, foreignTB.ID},
			{"AI router", n.AIRouters, foreignRouter.ID},
			{"vendor", n.Vendors, foreignVendor.ID},
		})
		if strings.Contains(body, nameless.Email) {
			t.Errorf("%s: settings carry an assignee's email", who.role)
		}
	}

	// The QA profile and the template are one per project: point them at
	// the other org's.
	exec(`UPDATE settings_profiles SET qa_profile_id = $2 WHERE id = $1`, profile, foreignQA)
	exec(`UPDATE projects SET template_id = $2 WHERE id = $1`, s.mine, foreignTemplate)
	for _, who := range readers {
		n, _ := fetch(who.role, who.user)
		assertAbsent(who.role, []absent{
			{"QA profile", n.QAProfiles, int64(foreignQA)},
			{"template", n.Templates, int64(foreignTemplate)},
		})
	}
}
