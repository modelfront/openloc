package portal_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

type setupJSON struct {
	ID              int64    `json:"id"`
	Name            string   `json:"name"`
	IsDefault       bool     `json:"is_default"`
	Kind            string   `json:"kind"`
	Automated       bool     `json:"automated"`
	Text            bool     `json:"text"`
	SourceLanguage  string   `json:"source_language"`
	TargetLanguages []string `json:"target_languages"`
}

func (f *fixture) setups(user int64) []setupJSON {
	f.t.Helper()
	rec := f.as(user, "requester", "GET", "/api/portal/setups", nil)
	testutil.AssertStatus(f.t, rec, http.StatusOK)
	var out struct {
		Data []setupJSON `json:"data"`
	}
	testutil.DecodeJSON(f.t, rec, &out)
	return out.Data
}

// A customer sees the org setups in the admin's order with the default
// marked; a request remembers its setup for the next one without a setup id,
// per user, until the admin stops offering it.
func TestIntegrationPortalSetupsAndLastChoice(t *testing.T) {
	f := newFixture(t)
	legal := f.rawMTTemplate("Legal Raw MT")
	f.enable(map[string]any{"org_setups": []map[string]any{
		{"template_id": f.template, "label": "General", "is_default": true},
		{"template_id": legal.ID, "label": "Legal"},
	}})

	got := f.setups(f.req)
	if len(got) != 2 || got[0].ID != f.template || !got[0].IsDefault || got[1].ID != legal.ID || got[1].IsDefault {
		t.Fatalf("setups = %+v, want General (default) then Legal", got)
	}

	rec := f.upload("Legal text.", []string{"fr"}, legal.ID)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	if r := decodeRequest(t, rec); r.SetupID == nil || *r.SetupID != legal.ID {
		t.Fatalf("setup = %v, want Legal %d", r.SetupID, legal.ID)
	}
	f.run()
	rec = f.upload("Again.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	if r := decodeRequest(t, rec); r.SetupID == nil || *r.SetupID != legal.ID {
		t.Fatalf("setup = %v, want the remembered Legal %d", r.SetupID, legal.ID)
	}
	rec = testutil.DoMultipartUpload(t, f.router, "/api/portal/requests", "theirs.txt", []byte("Theirs."),
		map[string]string{"source": "en", "targets": "fr"}, f.req2, f.tenant, "requester")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	if r := decodeRequest(t, rec); r.SetupID == nil || *r.SetupID != f.template {
		t.Fatalf("another user's setup = %v, want the org default", r.SetupID)
	}

	// The admin stops offering Legal: asking for it is refused, and the
	// remembered choice gives way to the default.
	f.enable(nil)
	testutil.AssertStatus(t, f.upload("Gone.", []string{"fr"}, legal.ID), http.StatusBadRequest)
	rec = f.upload("Fallback.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	if r := decodeRequest(t, rec); r.SetupID == nil || *r.SetupID != f.template {
		t.Fatalf("fallback setup = %v, want the org default", r.SetupID)
	}
}

// The settings list every template with a workflow as a candidate, with its
// router: a Raw MT template translates text, one with a review step takes
// files only. A template with no steps is left out.
func TestIntegrationPortalCandidateTemplates(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	plainTmpl := testutil.SeedTemplate(t, f.q, f.tenant, "No steps")
	if err := f.q.SetSettingsProfileMTRouter(context.Background(), db.SetSettingsProfileMTRouterParams{
		ID: plainTmpl.SettingsProfileID, MtRouterID: &f.router2ID,
	}); err != nil {
		t.Fatal(err)
	}
	human := f.humanTemplate("Reviewed")

	rec := f.as(f.owner, "owner", "GET", "/api/portal/settings", nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var got struct {
		Data struct {
			Candidates []struct {
				TemplateID   int64  `json:"template_id"`
				MTRouterName string `json:"mt_router_name"`
				Text         bool   `json:"text"`
			} `json:"candidates"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &got)
	type cand struct {
		router string
		text   bool
	}
	ids := map[int64]cand{}
	for _, c := range got.Data.Candidates {
		ids[c.TemplateID] = cand{c.MTRouterName, c.Text}
	}
	if c := ids[f.template]; c != (cand{"Portal router", true}) {
		t.Errorf("Raw MT candidate = %+v, want its router, text", c)
	}
	if c, ok := ids[human.ID]; !ok || c.text {
		t.Errorf("reviewed candidate = %+v (listed %v), want files only", c, ok)
	}
	if _, ok := ids[plainTmpl.ID]; ok {
		t.Error("a template with no workflow steps is offered")
	}
}

// A setup's template decides the languages: one with languages takes only
// those, one without takes any real language. Files and texts alike.
func TestIntegrationPortalSetupLanguages(t *testing.T) {
	f := newFixture(t)
	en := "en"
	legal := f.rawMTTemplateFor("Legal Raw MT", &en, "fr")
	f.enable(map[string]any{"org_setups": []map[string]any{
		{"template_id": f.template, "label": "General", "is_default": true},
		{"template_id": legal.ID, "label": "Legal"},
	}})

	got := f.setups(f.req)
	if len(got) != 2 || got[0].SourceLanguage != "" || len(got[0].TargetLanguages) != 0 ||
		got[1].SourceLanguage != "en" || len(got[1].TargetLanguages) != 1 || got[1].TargetLanguages[0] != "fr" {
		t.Fatalf("setups = %+v, want General for any language and Legal en → fr", got)
	}

	// The setup without languages takes any real language, and no made-up one.
	testutil.AssertStatus(t, f.translate("Hello.", []string{"ja"}, f.template), http.StatusOK)
	testutil.AssertStatus(t, f.translate("Hello.", []string{"notalanguage"}, f.template), http.StatusBadRequest)

	// The setup with languages takes only its own.
	testutil.AssertStatus(t, f.translate("Hello.", []string{"fr"}, legal.ID), http.StatusOK)
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"text into another target": f.translate("Hello.", []string{"de"}, legal.ID),
		"file into another target": f.upload("Hello.", []string{"fr", "de"}, legal.ID),
		"text from another source": f.asReq("POST", "/api/portal/translate", map[string]any{
			"text": "Hallo.", "source": "de", "targets": []string{"fr"}, "setup_id": legal.ID}),
	} {
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
		if !strings.Contains(rec.Body.String(), "this portal setup") {
			t.Errorf("%s: %s, want the setup's refusal", name, rec.Body.String())
		}
	}
	if n := f.count(`SELECT count(*) FROM projects WHERE created_via = 'portal'`); n != 0 {
		t.Errorf("a refused file left %d projects", n)
	}
	testutil.AssertStatus(t, f.upload("Hello.", []string{"fr"}, legal.ID), http.StatusCreated)
}

// Another org's published setup never shows up in this org's reads: not in
// the customer's setups or config, not in the owner's settings (neither as a
// published setup nor as a candidate). This org has published nothing, so a
// leak would also flip `ready`.
func TestIntegrationPortalForeignSetupNeverListed(t *testing.T) {
	f := newFixture(t)
	theirs := f.foreignSetup()

	if got := f.setups(f.req); len(got) != 0 {
		t.Errorf("customer's setups = %+v, want none", got)
	}
	if f.ready() {
		t.Error("config is ready from another org's setup")
	}

	rec := f.as(f.owner, "owner", "GET", "/api/portal/settings", nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var got struct {
		Data struct {
			Candidates []struct {
				TemplateID int64 `json:"template_id"`
			} `json:"candidates"`
			OrgSetups []struct {
				TemplateID int64 `json:"template_id"`
			} `json:"org_setups"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &got)
	if len(got.Data.OrgSetups) != 0 {
		t.Errorf("org_setups = %+v, want none", got.Data.OrgSetups)
	}
	// The control: this org's own Raw MT template is a candidate, theirs is not.
	own := false
	for _, c := range got.Data.Candidates {
		if c.TemplateID == theirs.ID {
			t.Errorf("another org's template %d is a candidate", theirs.ID)
		}
		own = own || c.TemplateID == f.template
	}
	if !own {
		t.Errorf("own template %d missing from candidates %+v", f.template, got.Data.Candidates)
	}
}
